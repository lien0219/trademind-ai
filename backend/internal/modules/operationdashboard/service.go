package operationdashboard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/aioperationbatch"
	"github.com/trademind-ai/trademind/backend/internal/modules/aitask"
	"github.com/trademind-ai/trademind/backend/internal/modules/collect"
	"github.com/trademind-ai/trademind/backend/internal/modules/configstatus"
	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
	"github.com/trademind-ai/trademind/backend/internal/modules/imagetask"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/orderexception"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/modules/taskcenter"
	"github.com/trademind-ai/trademind/backend/internal/modules/taskcenter/failureclassifier"
	"gorm.io/gorm"
)

const (
	recentLimit = 10
	descShort   = 60
)

var errDraftQualityUnavailable = errors.New("draft quality unavailable")

func dashboardTenantID(q Query) int64 {
	if q.Scope.TenantID != nil {
		return *q.Scope.TenantID
	}
	return 0
}

// Service builds read-only product operations dashboard aggregates.
type Service struct {
	DB              *gorm.DB
	Inventory       *inventory.Service
	TaskCenter      *taskcenter.Service
	OrderExceptions *orderexception.Service
	ConfigStatus    *configstatus.Service
}

// GetProductOperationDashboard returns dashboard data (local DB only; no side effects).
func (s *Service) GetProductOperationDashboard(ctx context.Context, q Query, sc Scope) (*ProductOperationsDTO, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("operationdashboard: no db")
	}
	// Keep the service-level scope authoritative for callers that construct Query directly.
	if sc.TenantID == nil || *sc.TenantID < 0 {
		return nil, errDashboardScope
	}
	if sc.IsAdmin {
		sc.AllowedShopIDs = nil
	} else if sc.AllowedShopIDs == nil {
		sc.AllowedShopIDs = []uuid.UUID{}
	}
	q.Scope = sc
	tenantID := *sc.TenantID
	var shopPtr *uuid.UUID
	if raw := strings.TrimSpace(q.ShopID); raw != "" {
		u, err := uuid.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid shopId")
		}
		if !sc.permitsShop(u) {
			return nil, errDashboardScope
		}
		shopPtr = &u
		q.ShopID = u.String()
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out := &ProductOperationsDTO{
		MetricIssues: MetricIssues{},
		Charts:       map[string]any{},
		QuickLinks:   defaultQuickLinks(),
		FiltersEcho: map[string]any{
			"platform": strings.TrimSpace(q.Platform),
			"shopId":   strings.TrimSpace(q.ShopID),
			"source":   strings.TrimSpace(q.Source),
		},
	}
	if q.Start != nil {
		out.FiltersEcho["start"] = q.Start.UTC().Format(time.RFC3339)
	}
	if q.End != nil {
		out.FiltersEcho["end"] = q.End.UTC().Format(time.RFC3339)
	}

	sum := &out.Summary
	issues := out.MetricIssues
	noShops := !sc.IsAdmin && len(sc.AllowedShopIDs) == 0
	if !noShops {
		if _, err := dashboardRead(ctx, "products", func(ctx context.Context) (struct{}, error) { return struct{}{}, s.productCounts(ctx, q, sum) }); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !q.healthOnly {
				return nil, fmt.Errorf("%w: %w", errDraftQualityUnavailable, err)
			}
			issues["readinessBlocked"] = unavailable
		}

		issues.statusCounts(s.publishTaskScope(ctx, q),
			statusMetric{productpublish.TaskPending, "publishPendingTasks", &sum.PublishPendingTasks},
			statusMetric{productpublish.TaskRunning, "publishRunningTasks", &sum.PublishRunningTasks},
			statusMetric{productpublish.TaskFailed, "publishFailedTasks", &sum.PublishFailedTasks})

		if !q.healthOnly {
			pubRec := s.publicationScope(ctx, q).Where("status = ? AND deleted_at IS NULL", productpublish.StatusPublishedRecord)
			issues.count("publishedPublicationCount", pubRec.Session(&gorm.Session{}), &sum.PublishedPublicationCount)

			// AI tasks (product text; exclude customer_reply_generate noise for this MVP board)
			aiFailTx := s.DB.WithContext(ctx).Model(&aitask.AITask{}).
				Where("ai_tasks.product_id IN (SELECT id FROM products WHERE tenant_id = ?)", tenantID).
				Where("ai_tasks.status = ?", aitask.StatusFailed).
				Where("ai_tasks.task_type IN ?", []string{"title_optimize", "product_description_generate"})
			aiFailTx = q.Scope.applyProductIDScope(aiFailTx, tenantID, "ai_tasks.product_id")
			if q.Start != nil {
				aiFailTx = aiFailTx.Where("ai_tasks.updated_at >= ?", *q.Start)
			}
			if q.End != nil {
				aiFailTx = aiFailTx.Where("ai_tasks.updated_at <= ?", *q.End)
			}
			issues.count("aiTaskFailedCount", aiFailTx, &sum.AiTaskFailedCount)

			batchScope := s.DB.WithContext(ctx).Model(&aioperationbatch.AIOperationBatch{}).
				Where("tenant_id = ?", tenantID)
			batchScope = q.Scope.applyBatchScope(batchScope, tenantID)
			issues.statusCounts(batchScope,
				statusMetric{aioperationbatch.StatusRunning, "aiBatchRunningCount", &sum.AiBatchRunningCount},
				statusMetric{aioperationbatch.StatusFailed, "aiBatchFailedCount", &sum.AiBatchFailedCount})

		}
	}
	if noShops {
		issues.mark(restricted, "publishPendingTasks", "publishRunningTasks", "publishFailedTasks", "publishedPublicationCount")
	}
	if noShops || sc.denyCustomer || !sc.CanViewCustomer && !sc.IsAdmin {
		issues.mark(restricted, "customerSendFailedCount", "customerOpenConversations", "customerPendingReplyCount", "aiReplySuggestionPendingCount")
	} else {
		if !sc.CanViewCustomer {
			issues["customerSendFailedCount"] = restricted
		} else {
			issues.count("customerSendFailedCount", customerchat.WithOpenSendFailure(s.customerConvScope(ctx, q)), &sum.CustomerSendFailedCount)
		}
		issues.statusCounts(s.customerConvScope(ctx, q),
			statusMetric{customerchat.StatusOpen, "customerOpenConversations", &sum.CustomerOpenConversations},
			statusMetric{customerchat.StatusPendingReply, "customerPendingReplyCount", &sum.CustomerPendingReplyCount})
		if !q.healthOnly {
			issues.count("aiReplySuggestionPendingCount", s.suggestionPendingScope(ctx, q), &sum.AiReplySuggestionPendingCount)
		}
	}
	sum.CustomerPendingConversations = sum.CustomerOpenConversations + sum.CustomerPendingReplyCount
	issues.derive("customerPendingConversations", "customerOpenConversations", "customerPendingReplyCount")
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	inventorySample := inventoryTotals(ctx, q, shopPtr, out, s.Inventory.ReadAlertSummary)

	lastOrderException := s.readTaskAndOrderMetrics(ctx, q, shopPtr, noShops, out)
	s.readSupportingMetrics(ctx, q, noShops, out)
	// Compact KPI aliases
	sum.DraftTotal = sum.DraftProducts + sum.ReadyProducts
	sum.MissingAiTitle = sum.MissingAiTitleCount
	sum.MissingAiDescription = sum.MissingAiDescriptionCount
	sum.ReadinessBlockedKPI = sum.ReadinessBlocked
	sum.Published = sum.PublishedProducts
	sum.InventoryAlerts = sum.LowStockSKUs + sum.OutOfStockSKUs
	sum.OrderExceptions = sum.OrderExceptionTotal

	// Summary consumers do not need recent records or per-card timestamps.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if q.summaryOnly {
		return out, nil
	}
	out.Todos = buildTodoCards(sum)
	for i, item := range out.Todos {
		out.Todos[i].Link = q.drillDown(item.Link)
		out.Todos[i].Issue = issues.item(item.Key)
	}
	out.Funnel = buildFunnel(sum)
	if !noShops {
		out.Recent = s.buildRecent(ctx, q, shopPtr)
		out.Recent.InventoryAlerts = inventorySample
		if out.Recent.incomplete {
			out.RecentIssue = partial
		}
	} else {
		out.RecentIssue = restricted
	}
	out.Exceptions = s.buildExceptions(ctx, q, sum, out.Recent, lastOrderException)
	for i, item := range out.Exceptions {
		out.Exceptions[i].Link = q.drillDown(item.Link)
		out.Exceptions[i].Issue = issues.item(item.Key)
	}
	for i, item := range out.Funnel {
		out.Funnel[i].Link = q.drillDown(item.Link)
		out.Funnel[i].Issue = issues.item(item.Key)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return out, nil
}

func startOfDayUTC(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *Service) applyProductJoinScope(tx *gorm.DB, q Query, alias string) *gorm.DB {
	if v := strings.TrimSpace(q.Source); v != "" {
		tx = tx.Where(alias+".source = ?", v)
	}
	if q.Start != nil {
		tx = tx.Where(alias+".updated_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where(alias+".updated_at <= ?", *q.End)
	}
	return q.Scope.applyProductIDScope(tx, dashboardTenantID(q), alias+".id")
}

func (s *Service) collectTaskScope(ctx context.Context, q Query) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&collect.CollectTask{}).
		Where("tenant_id = ?", dashboardTenantID(q))
	if v := strings.TrimSpace(q.Source); v != "" {
		tx = tx.Where("source = ?", v)
	}
	if q.Start != nil {
		tx = tx.Where("updated_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("updated_at <= ?", *q.End)
	}
	return tx
}

func (s *Service) applyProductScope(tx *gorm.DB, q Query) *gorm.DB {
	if v := strings.TrimSpace(q.Source); v != "" {
		tx = tx.Where("products.source = ?", v)
	}
	if q.Start != nil {
		tx = tx.Where("products.updated_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("products.updated_at <= ?", *q.End)
	}
	return tx
}

func (s *Service) publishTaskScope(ctx context.Context, q Query) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&productpublish.ProductPublishTask{}).
		Where("tenant_id = ?", dashboardTenantID(q))
	if pl := strings.TrimSpace(q.Platform); pl != "" {
		tx = tx.Where("LOWER(platform) = ?", strings.ToLower(pl))
	}
	if v := strings.TrimSpace(q.ShopID); v != "" {
		tx = tx.Where("shop_id = ?", v)
	}
	if q.Start != nil {
		tx = tx.Where("created_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("created_at <= ?", *q.End)
	}
	return q.Scope.applyShopColumn(tx, "shop_id")
}

func (s *Service) publicationScope(ctx context.Context, q Query) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&productpublish.ProductPublication{}).
		Where("tenant_id = ?", dashboardTenantID(q))
	if pl := strings.TrimSpace(q.Platform); pl != "" {
		tx = tx.Where("LOWER(platform) = ?", strings.ToLower(pl))
	}
	if v := strings.TrimSpace(q.ShopID); v != "" {
		tx = tx.Where("shop_id = ?", v)
	}
	if q.Start != nil {
		tx = tx.Where("updated_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("updated_at <= ?", *q.End)
	}
	return q.Scope.applyShopColumn(tx, "shop_id")
}

func (s *Service) customerConvScope(ctx context.Context, q Query) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&customerchat.CustomerConversation{}).
		Where("customer_conversations.tenant_id = ?", dashboardTenantID(q)).
		Where("customer_conversations.deleted_at IS NULL")
	if pl := strings.TrimSpace(q.Platform); pl != "" {
		tx = tx.Where("LOWER(customer_conversations.platform) = ?", strings.ToLower(pl))
	}
	if v := strings.TrimSpace(q.ShopID); v != "" {
		tx = tx.Where("customer_conversations.shop_id = ?", v)
	}
	if q.Start != nil {
		tx = tx.Where("customer_conversations.updated_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("customer_conversations.updated_at <= ?", *q.End)
	}
	return q.Scope.applyShopColumn(tx, "customer_conversations.shop_id")
}

func (s *Service) suggestionPendingScope(ctx context.Context, q Query) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&customerchat.CustomerReplySuggestion{}).
		Joins(`INNER JOIN customer_conversations c ON c.id = customer_reply_suggestions.conversation_id AND c.deleted_at IS NULL`).
		Where("c.tenant_id = ?", dashboardTenantID(q)).
		Where("customer_reply_suggestions.status IN ?", []string{customerchat.SuggestionGenerated, customerchat.SuggestionEdited})
	if pl := strings.TrimSpace(q.Platform); pl != "" {
		tx = tx.Where("LOWER(c.platform) = ?", strings.ToLower(pl))
	}
	if v := strings.TrimSpace(q.ShopID); v != "" {
		tx = tx.Where("c.shop_id = ?", v)
	}
	if q.Start != nil {
		tx = tx.Where("customer_reply_suggestions.updated_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("customer_reply_suggestions.updated_at <= ?", *q.End)
	}
	return q.Scope.applyShopColumn(tx, "c.shop_id")
}

func (s *Service) openAlerts(ctx context.Context, q Query) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&taskcenter.TaskAlert{}).Where("tenant_id = ? AND status = ?", dashboardTenantID(q), taskcenter.TaskAlertStatusOpen)
	if pl := strings.TrimSpace(q.Platform); pl != "" {
		tx = tx.Where("LOWER(platform) = ?", strings.ToLower(pl))
	}
	if q.Start != nil {
		tx = tx.Where("last_seen_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("last_seen_at <= ?", *q.End)
	}
	return taskcenter.DashboardAlertScope(tx, dashboardTenantID(q), q.Scope.AllowedShopIDs)
}

func buildTodoCards(sum *Summary) []TodoCard {
	return []TodoCard{
		todoCard("missing_ai_title", "待补 AI 标题", sum.MissingAiTitleCount, failureclassifier.SeverityMedium,
			"这些商品还没有 AI 标题", "/product/drafts?missingAiTitle=1"),
		todoCard("missing_ai_description", "待补 AI 描述", sum.MissingAiDescriptionCount, failureclassifier.SeverityMedium,
			"这些商品还没有 AI 描述", "/product/drafts?missingAiDescription=1"),
		todoCard("readiness_blocked", "基础资料待完善", sum.ReadinessBlocked, failureclassifier.SeverityHigh,
			"缺标题、主图、规格或价格等，需先补齐", "/product/drafts?readiness=blocked"),
		todoCard("inventory_alerts", "库存预警", sum.LowStockSKUs+sum.OutOfStockSKUs, failureclassifier.SeverityHigh,
			"低库存或缺货，建议尽快补货或调整", "/inventory/alerts?alertType=low_or_out"),
		todoCard("ai_image_failed", "AI 图片任务失败", sum.ImageTaskFailed, failureclassifier.SeverityHigh,
			"图片处理失败，可在任务页重试", "/ai/image-tasks?status=failed"),
		todoCard("collect_failed", "采集失败", sum.CollectFailedCount, failureclassifier.SeverityHigh,
			"商品链接采集未成功，可重试", "/collect/tasks?status=failed"),
		todoCard("publish_failed", "刊登失败", sum.PublishFailedTasks, failureclassifier.SeverityHigh,
			"刊登到平台时出错，请查看详情后重试", "/product/publish-tasks?status=failed"),
		todoCard("order_exceptions", "订单异常", sum.OrderExceptionTotal, failureclassifier.SeverityHigh,
			"含未匹配 SKU 等需人工处理的订单问题", "/orders/exceptions"),
		todoCard("customer_pending", "客服待回复", sum.CustomerPendingReplyCount, failureclassifier.SeverityHigh,
			"买家消息等待人工处理", "/customer/conversations?status=pending_reply"),
		todoCard("failed_tasks", "失败任务待处理", sum.FailedTaskTotal, failureclassifier.SeverityCritical,
			"统一失败任务中心有待处理项", "/ops/task-center/failures?normalizedStatus=failed"),
	}
}

func todoCard(id, title string, count int64, severity, desc, link string) TodoCard {
	return TodoCard{
		ID:          id,
		Key:         id,
		Title:       title,
		Count:       count,
		Severity:    severity,
		Level:       severityToLevel(severity),
		Description: desc,
		Link:        link,
	}
}

func buildFunnel(sum *Summary) []FunnelStep {
	return []FunnelStep{
		{Key: "collected", Title: "采集商品", Count: sum.CollectedProducts, Link: "/collect/hub",
			Description: "已从链接采集并生成草稿的商品"},
		{Key: "draft", Title: "商品草稿", Count: sum.DraftTotal, Link: "/product/drafts",
			Description: "草稿与就绪状态的商品"},
		{Key: "ai_text", Title: "AI 标题 / 描述", Count: sum.AiTextCompleted, Link: "/product/drafts",
			Description: "已完成 AI 标题与描述的商品"},
		{Key: "ai_image", Title: "AI 图片处理", Count: sum.ImageProcessedCount, Link: "/ai/image-tasks",
			Description: "已有 AI 处理图片的商品"},
		{Key: "readiness_pass", Title: "基础资料完整", Count: sum.ReadinessPassed, Link: "/product/drafts?publishable=1",
			Description: "平台要求需另行检查"},
		{Key: "published", Title: "已刊登", Count: sum.Published, Link: "/product/drafts?status=published",
			Description: "已刊登到平台的商品"},
	}
}

func lastFailure(recent RecentBuckets, kind string, n int64) *time.Time {
	if n > 0 {
		for _, item := range recent.FailedTasks {
			if item.Type == kind {
				return &item.OccurredAt
			}
		}
	}
	return nil
}

func (s *Service) buildExceptions(ctx context.Context, q Query, sum *Summary, recent RecentBuckets, lastOrderException *time.Time) []ExceptionItem {
	tenantID := dashboardTenantID(q)
	var out []ExceptionItem

	// Collect failures
	{
		last := lastFailure(recent, "failed_collect", sum.CollectFailedCount)
		out = append(out, ExceptionItem{
			Key: "collect_failed", Title: "采集失败", Count: sum.CollectFailedCount, LastOccurred: last,
			Link:        "/collect/tasks?status=failed",
			Description: "商品链接采集未成功，可重试或检查登录状态",
		})
	}

	// AI text failures
	{
		tx := s.DB.WithContext(ctx).Model(&aitask.AITask{}).
			Where("ai_tasks.product_id IN (SELECT id FROM products WHERE tenant_id = ?)", tenantID).
			Where("ai_tasks.status = ?", aitask.StatusFailed).
			Where("ai_tasks.task_type IN ?", []string{"title_optimize", "product_description_generate"})
		tx = q.Scope.applyProductIDScope(tx, tenantID, "ai_tasks.product_id")
		if q.Start != nil {
			tx = tx.Where("ai_tasks.updated_at >= ?", *q.Start)
		}
		if q.End != nil {
			tx = tx.Where("ai_tasks.updated_at <= ?", *q.End)
		}
		last := scanOptionalMaxTime(tx, sum.AiTaskFailedCount)
		out = append(out, ExceptionItem{
			Key: "ai_text_failed", Title: "AI 文本任务失败", Count: sum.AiTaskFailedCount, LastOccurred: last,
			Link:        "/ai/tasks?status=failed",
			Description: "标题优化或描述生成失败，可在 AI 任务页重试",
		})
	}

	// AI image failures
	{
		tx := s.DB.WithContext(ctx).Model(&imagetask.ImageTask{}).
			Where("tenant_id = ?", tenantID).
			Where("status = ?", imagetask.StatusFailed)
		tx = q.Scope.applyProductIDScope(tx, tenantID, "image_tasks.product_id")
		if q.Start != nil {
			tx = tx.Where("updated_at >= ?", *q.Start)
		}
		if q.End != nil {
			tx = tx.Where("updated_at <= ?", *q.End)
		}
		last := scanOptionalMaxTime(tx, sum.ImageTaskFailed)
		out = append(out, ExceptionItem{
			Key: "ai_image_failed", Title: "AI 图片任务失败", Count: sum.ImageTaskFailed, LastOccurred: last,
			Link:        "/ai/image-tasks?status=failed",
			Description: "去水印、去背景等图片处理失败，可重试任务",
		})
	}

	// Publish failures
	{
		last := lastFailure(recent, "failed_publish", sum.PublishFailedTasks)
		out = append(out, ExceptionItem{
			Key: "publish_failed", Title: "商品刊登失败", Count: sum.PublishFailedTasks, LastOccurred: last,
			Link:        "/product/publish-tasks?status=failed",
			Description: "刊登到平台时出错，请查看错误详情后重试",
		})
	}

	// Inventory sync failures
	{
		last := lastFailure(recent, "failed_inventory_sync", sum.InventorySyncFailedCount)
		out = append(out, ExceptionItem{
			Key: "inventory_sync_failed", Title: "库存同步失败", Count: sum.InventorySyncFailedCount, LastOccurred: last,
			Link:        "/inventory/alerts?alertType=inventory_sync_failed",
			Description: "平台库存同步未成功，可在同步任务页重试",
		})
	}

	// Order exceptions
	{
		desc := fmt.Sprintf("含未匹配 SKU（%d 行）等需人工处理的订单问题", sum.SKUUnmatchedOrderItems)
		out = append(out, ExceptionItem{
			Key: "order_exceptions", Title: "订单异常 / SKU 未匹配", Count: sum.OrderExceptionTotal, LastOccurred: lastOrderException,
			Link:        "/orders/exceptions",
			Description: desc,
		})
	}

	return out
}

func defaultQuickLinks() []QuickLink {
	return []QuickLink{
		{Title: "采集中心", Link: "/collect/hub", Description: "输入商品链接开始采集"},
		{Title: "商品草稿", Link: "/product/drafts", Description: "查看和编辑商品草稿"},
		{Title: "批量文案任务", Link: "/ai/text-batches", Description: "批量生成并复核标题与描述"},
		{Title: "AI 图片任务", Link: "/ai/image-tasks", Description: "去水印、营销图等图片处理"},
		{Title: "发布检查", Link: "/product/drafts?readiness=blocked", Description: "查看基础资料待完善的商品"},
		{Title: "商品刊登任务", Link: "/product/publish-tasks", Description: "管理刊登到平台的任务"},
		{Title: "库存预警", Link: "/inventory/alerts", Description: "低库存与缺货提醒"},
		{Title: "失败任务中心", Link: "/ops/task-center/failures?normalizedStatus=failed", Description: "统一查看各类失败任务"},
		{Title: "订单异常工作台", Link: "/orders/exceptions", Description: "处理 SKU 未匹配等订单问题"},
		{Title: "设置 AI", Link: "/settings/ai", Description: "配置 AI 模型与 API"},
		{Title: "设置图片 AI", Link: "/settings/image", Description: "配置图片处理 Provider"},
		{Title: "设置存储", Link: "/settings/storage", Description: "配置图片与文件存储"},
	}
}

func (s *Service) buildRecent(ctx context.Context, q Query, shopPtr *uuid.UUID) RecentBuckets {
	tenantID := dashboardTenantID(q)
	var b RecentBuckets

	// Collected products
	{
		qb := s.DB.WithContext(ctx).Table("collect_tasks AS t").
			Select("t.id, t.result_product_id AS result_product_id, t.updated_at, t.source, p.title AS prod_title, t.status").
			Joins("INNER JOIN products p ON p.id = t.result_product_id").
			Where("t.tenant_id = ? AND p.tenant_id = ? AND t.status = ? AND t.result_product_id IS NOT NULL", tenantID, tenantID, collect.StatusSuccess)
		qb = q.Scope.applyProductIDScope(qb, tenantID, "t.result_product_id")
		qb = qb.Where("p.deleted_at IS NULL")
		if v := strings.TrimSpace(q.Source); v != "" {
			qb = qb.Where("t.source = ?", v)
		}
		if q.Start != nil {
			qb = qb.Where("t.updated_at >= ?", *q.Start)
		}
		if q.End != nil {
			qb = qb.Where("t.updated_at <= ?", *q.End)
		}
		var r2 []struct {
			ResultProduct uuid.UUID `gorm:"column:result_product_id"`
			UpdatedAt     time.Time `gorm:"column:updated_at"`
			Source        string    `gorm:"column:source"`
			ProdTitle     string    `gorm:"column:prod_title"`
			Status        string    `gorm:"column:status"`
		}
		b.track(readRecent(qb.Order("t.updated_at DESC").Limit(recentLimit), "collected", "", &r2))
		for _, r := range r2 {
			item := RecentItem{
				Type:       "collect",
				Title:      clip(r.ProdTitle, 120),
				Subtitle:   humanizeProductSource(r.Source),
				Status:     humanizeTaskStatus(r.Status),
				OccurredAt: r.UpdatedAt,
				Link:       fmt.Sprintf("/product/drafts/%s", r.ResultProduct.String()),
			}
			b.CollectedProducts = append(b.CollectedProducts, item)
			b.Products = append(b.Products, item)
		}
	}

	// AI text tasks
	{
		var rows []aitask.AITask
		tx := s.DB.WithContext(ctx).Model(&aitask.AITask{}).
			Where("ai_tasks.product_id IN (SELECT id FROM products WHERE tenant_id = ?)", tenantID).
			Where("ai_tasks.task_type IN ?", []string{"title_optimize", "product_description_generate"}).
			Order("ai_tasks.updated_at DESC").Limit(recentLimit)
		tx = q.Scope.applyProductIDScope(tx, tenantID, "ai_tasks.product_id")
		if q.Start != nil {
			tx = tx.Where("ai_tasks.updated_at >= ?", *q.Start)
		}
		if q.End != nil {
			tx = tx.Where("ai_tasks.updated_at <= ?", *q.End)
		}
		b.track(readRecent(tx, "ai", "id, task_type, status, error_message, updated_at", &rows))
		for _, r := range rows {
			title := r.TaskType
			switch r.TaskType {
			case "title_optimize":
				title = "AI 标题优化"
			case "product_description_generate":
				title = "AI 描述生成"
			}
			link := "/ai/tasks"
			if r.ID != uuid.Nil {
				link = fmt.Sprintf("/ai/tasks?keyword=%s", r.ID.String())
			}
			item := RecentItem{
				Type:       "ai_task",
				Title:      title,
				Subtitle:   clip(r.ErrorMessage, 80),
				Status:     humanizeTaskStatus(r.Status),
				OccurredAt: r.UpdatedAt,
				Link:       link,
			}
			b.AiTasks = append(b.AiTasks, item)
		}
	}

	// AI batches
	{
		var rows []aioperationbatch.AIOperationBatch
		tx := s.DB.WithContext(ctx).Model(&aioperationbatch.AIOperationBatch{}).Where("deleted_at IS NULL AND tenant_id = ?", dashboardTenantID(q)).Order("updated_at DESC").Limit(recentLimit)
		tx = q.Scope.applyBatchScope(tx, tenantID)
		if q.Start != nil {
			tx = tx.Where("updated_at >= ?", *q.Start)
		}
		if q.End != nil {
			tx = tx.Where("updated_at <= ?", *q.End)
		}
		b.track(readRecent(tx, "batches", "id, batch_no, operation_type, status, updated_at", &rows))
		for _, r := range rows {
			b.AiBatches = append(b.AiBatches, RecentItem{
				Type:       "ai_batch",
				Title:      r.BatchNo,
				Subtitle:   humanizeBatchOperationType(r.OperationType),
				Status:     humanizeTaskStatus(r.Status),
				OccurredAt: r.UpdatedAt,
				Link:       fmt.Sprintf("/ai/batches?id=%s", r.ID.String()),
			})
		}
	}

	// Image tasks
	{
		var rows []imagetask.ImageTask
		tx := s.DB.WithContext(ctx).Model(&imagetask.ImageTask{}).
			Where("tenant_id = ?", tenantID).
			Order("updated_at DESC").Limit(recentLimit)
		tx = q.Scope.applyProductIDScope(tx, tenantID, "image_tasks.product_id")
		if q.Start != nil {
			tx = tx.Where("updated_at >= ?", *q.Start)
		}
		if q.End != nil {
			tx = tx.Where("updated_at <= ?", *q.End)
		}
		// Only translated images with warnings use the quality projection.
		if tx.Dialector.Name() == "postgres" {
			tx = tx.Select(`id, task_type, status, error_message, updated_at,
    CASE WHEN task_type=? AND status=? THEN
      jsonb_build_object('quality', jsonb_build_object('warnings',output->'quality'->'warnings',
        'layout',jsonb_build_object('warnings',output->'quality'->'layout'->'warnings')))
    END AS output`, imagetask.TaskTypeTranslateImageText, imagetask.StatusSuccessWithWarnings)
		} else {
			tx = tx.Select("id, task_type, status, output, error_message, updated_at")
		}
		b.track(readRecent(tx, "images", "", &rows))
		for _, r := range rows {
			sub := humanizeImageTaskSubtitle(r.TaskType, r.Status, r.Output, r.ErrorMessage)
			b.ImageTasks = append(b.ImageTasks, RecentItem{
				Type:       "image_task",
				Title:      humanizeImageTaskType(r.TaskType),
				Subtitle:   sub,
				Status:     humanizeTaskStatus(r.Status),
				OccurredAt: r.UpdatedAt,
				Link:       fmt.Sprintf("/ai/image-tasks?keyword=%s", r.ID.String()),
			})
		}
	}

	// Publish tasks
	{
		var rows []productpublish.ProductPublishTask
		tx := s.publishTaskScope(ctx, q).Order("updated_at DESC").Limit(recentLimit)
		b.track(readRecent(tx, "publish", "id, platform, status, error_message, updated_at", &rows))
		for _, r := range rows {
			sub := humanizeTaskStatus(r.Status)
			if r.Status == productpublish.TaskFailed {
				sub = clip(r.ErrorMessage, 100)
			}
			b.PublishTasks = append(b.PublishTasks, RecentItem{
				Type:       "product_publish",
				Title:      r.Platform + " 刊登",
				Subtitle:   sub,
				Status:     humanizeTaskStatus(r.Status),
				OccurredAt: r.UpdatedAt,
				Link:       fmt.Sprintf("/product/publish-tasks?keyword=%s", r.ID.String()),
			})
		}
	}

	// Customer conversations
	if q.Scope.CanViewCustomer {
		var rows []customerchat.CustomerConversation
		tx := s.customerConvScope(ctx, q).Order("updated_at DESC").Limit(recentLimit)
		b.track(readRecent(tx, "customer", "id, customer_name, platform, status, updated_at", &rows))
		for _, r := range rows {
			b.CustomerConversations = append(b.CustomerConversations, RecentItem{
				Type:       "customer_conversation",
				Title:      clip(r.CustomerName, 64),
				Subtitle:   r.Platform,
				Status:     humanizeTaskStatus(r.Status),
				OccurredAt: r.UpdatedAt,
				Link:       fmt.Sprintf("/customer/conversations/%s", r.ID.String()),
			})
		}
	}

	// Recent hard failures (publish, inventory sync and collect)
	{
		var pubF []productpublish.ProductPublishTask
		tx := s.publishTaskScope(ctx, q).Where("status = ?", productpublish.TaskFailed).Order("updated_at DESC").Limit(recentLimit)
		b.track(readRecent(tx, "publish_failed", "platform, error_message, updated_at", &pubF))
		for _, r := range pubF {
			b.FailedTasks = append(b.FailedTasks, RecentItem{
				Type:       "failed_publish",
				Title:      r.Platform + " · 刊登失败",
				Subtitle:   clip(r.ErrorMessage, 100),
				Status:     "失败",
				OccurredAt: r.UpdatedAt,
				Link:       "/product/publish-tasks?status=failed",
			})
		}
		if !q.Scope.denyInventory {
			var invF []inventory.InventorySyncTask
			invTx := s.DB.WithContext(ctx).Model(&inventory.InventorySyncTask{}).Where("status = ? AND tenant_id = ?", inventory.StatusFailed, tenantID).Order("updated_at DESC").Limit(recentLimit)
			invTx = q.Scope.applyShopColumn(invTx, "shop_id")
			if pl := strings.TrimSpace(q.Platform); pl != "" {
				invTx = invTx.Where("LOWER(platform) = ?", strings.ToLower(pl))
			}
			if shopPtr != nil {
				invTx = invTx.Where("shop_id = ?", *shopPtr)
			}
			if q.Start != nil {
				invTx = invTx.Where("updated_at >= ?", *q.Start)
			}
			if q.End != nil {
				invTx = invTx.Where("updated_at <= ?", *q.End)
			}
			b.track(readRecent(invTx, "inventory_failed", "platform, error_message, updated_at", &invF))
			for _, r := range invF {
				b.FailedTasks = append(b.FailedTasks, RecentItem{
					Type:       "failed_inventory_sync",
					Title:      r.Platform + " · 库存同步失败",
					Subtitle:   clip(r.ErrorMessage, 100),
					Status:     "失败",
					OccurredAt: r.UpdatedAt,
					Link:       "/inventory/sync-tasks?status=failed",
				})
			}
		}
		var collectF []collect.CollectTask
		cTx := s.collectTaskScope(ctx, q).Where("status = ?", collect.StatusFailed).Order("updated_at DESC").Limit(recentLimit)
		b.track(readRecent(cTx, "collect_failed", "id, error_message, updated_at", &collectF))
		for _, r := range collectF {
			code := collect.InferErrorCodeFromMessage(r.ErrorMessage)
			label := humanizeCollectorError(code)
			if label == "" {
				label = clip(r.ErrorMessage, 80)
			}
			b.FailedTasks = append(b.FailedTasks, RecentItem{
				Type:       "failed_collect",
				Title:      "采集失败",
				Subtitle:   label,
				Status:     "失败",
				OccurredAt: r.UpdatedAt,
				Link:       fmt.Sprintf("/collect/tasks?keyword=%s", r.ID.String()),
			})
		}
	}

	// Open alerts
	if !q.Scope.denyAlerts && shopPtr == nil && (q.Scope.IsAdmin || len(q.Scope.AllowedShopIDs) > 0) {
		var rows []taskcenter.TaskAlert
		tx := s.openAlerts(ctx, q).Order("last_seen_at DESC").Limit(recentLimit)
		b.track(readRecent(tx, "alerts", "title, task_type, last_seen_at", &rows))
		for _, r := range rows {
			b.Alerts = append(b.Alerts, RecentItem{
				Type:       "task_alert",
				Title:      clip(r.Title, 120),
				Subtitle:   r.TaskType,
				Status:     "开放",
				OccurredAt: r.LastSeenAt,
				Link:       "/ops/task-center/alerts",
			})
		}
	}

	return b
}

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}

func (s *Service) readTaskAndOrderMetrics(ctx context.Context, q Query, shopPtr *uuid.UUID, noShops bool, out *ProductOperationsDTO) *time.Time {
	sc, tenantID := q.Scope, dashboardTenantID(q)
	issues, sum := out.MetricIssues, &out.Summary
	// Task center failure + alerts
	if sc.denyTasks || noShops {
		issues["failedTaskTotal"] = restricted
	} else if s.TaskCenter == nil {
		issues["failedTaskTotal"] = unavailable
	} else {
		p := taskcenter.ListFailureParams{
			TenantScopeSet:    true,
			TenantID:          tenantID,
			Platform:          strings.TrimSpace(q.Platform),
			ShopID:            strings.TrimSpace(q.ShopID),
			IncludeResolved:   false,
			IncludeMarked:     false,
			Start:             q.Start,
			End:               q.End,
			AllowedShopIDs:    q.Scope.AllowedShopIDs,
			RestrictShopScope: !sc.IsAdmin,
		}
		if n, err := dashboardRead(ctx, "tasks", func(ctx context.Context) (int64, error) { return s.TaskCenter.DashboardFailedCount(ctx, p) }); err == nil {
			sum.FailedTaskTotal = n
			sum.FailedTasks = n
		} else {
			issues["failedTaskTotal"] = unavailable
		}
	}
	issues.derive("failedTasks", "failedTaskTotal")
	if sc.denyAlerts || noShops || shopPtr != nil || q.healthOnly {
		// Alerts have no shop key. Never expose tenant-wide titles or counts as scoped data.
		issues.mark(restricted, "criticalAlertCount", "openAlertCount")
	} else {
		counts, err := dashboardRead(ctx, "alerts", func(ctx context.Context) (struct{ Total, Critical int64 }, error) {
			var counts struct{ Total, Critical int64 }
			err := s.openAlerts(ctx, q).Select("COUNT(*) AS total, COUNT(CASE WHEN severity=? THEN 1 END) AS critical", failureclassifier.SeverityCritical).Scan(&counts).Error
			return counts, err
		})
		if err != nil {
			issues.mark(unavailable, "criticalAlertCount", "openAlertCount")
		} else {
			sum.OpenAlertCount, sum.CriticalAlertCount = counts.Total, counts.Critical
		}
	}

	var lastOrderException *time.Time
	if noShops || sc.denyOrders {
		issues["orderExceptionTotal"] = restricted
	} else if s.OrderExceptions == nil {
		issues["orderExceptionTotal"] = unavailable
	} else {
		exReq := orderexception.ListOrderExceptionsRequest{
			TenantID:       q.Scope.TenantID,
			Platform:       strings.TrimSpace(q.Platform),
			ShopID:         strings.TrimSpace(q.ShopID),
			Start:          q.Start,
			End:            q.End,
			AllowedShopIDs: q.Scope.AllowedShopIDs,
		}
		if res, err := dashboardRead(ctx, "orders", func(ctx context.Context) (orderexception.OpenResult, error) {
			return s.OrderExceptions.OpenSummary(ctx, exReq, !q.summaryOnly)
		}); err == nil {
			ex := res.Counts
			sum.OrderExceptionTotal = ex.TotalOpen
			sum.SKUUnmatchedOrderItems = ex.SKUUnmatched
			sum.InventoryDeductFailedOrders = ex.InsufficientStock + ex.InventoryDeductFailed
			lastOrderException = res.Latest
		} else {
			issues["orderExceptionTotal"] = unavailable
		}
	}
	issues.derive("orderExceptions", "orderExceptionTotal")
	issues.derive("skuUnmatchedOrderItems", "orderExceptionTotal")
	issues.derive("inventoryDeductFailedOrders", "orderExceptionTotal")

	return lastOrderException
}

func (s *Service) readSupportingMetrics(ctx context.Context, q Query, noShops bool, out *ProductOperationsDTO) {
	sc, tenantID := q.Scope, dashboardTenantID(q)
	issues, sum := out.MetricIssues, &out.Summary
	if !q.healthOnly && !noShops {
		// Image tasks (local DB only)
		imgPendingTx := s.DB.WithContext(ctx).Model(&imagetask.ImageTask{}).
			Where("tenant_id = ?", tenantID).
			Where("status IN ?", []string{imagetask.StatusPending, imagetask.StatusRunning, imagetask.StatusRetrying})
		imgPendingTx = q.Scope.applyProductIDScope(imgPendingTx, tenantID, "image_tasks.product_id")
		if q.Start != nil {
			imgPendingTx = imgPendingTx.Where("created_at >= ?", *q.Start)
		}
		if q.End != nil {
			imgPendingTx = imgPendingTx.Where("created_at <= ?", *q.End)
		}
		issues.count("imageTaskPending", imgPendingTx, &sum.ImageTaskPending)

		imgFailedTx := s.DB.WithContext(ctx).Model(&imagetask.ImageTask{}).
			Where("tenant_id = ?", tenantID).
			Where("status = ?", imagetask.StatusFailed)
		imgFailedTx = q.Scope.applyProductIDScope(imgFailedTx, tenantID, "image_tasks.product_id")
		if q.Start != nil {
			imgFailedTx = imgFailedTx.Where("updated_at >= ?", *q.Start)
		}
		if q.End != nil {
			imgFailedTx = imgFailedTx.Where("updated_at <= ?", *q.End)
		}
		issues.count("imageTaskFailed", imgFailedTx, &sum.ImageTaskFailed)

		// Products with AI-processed images
		imgProdTx := s.DB.WithContext(ctx).Table("product_images AS pi").
			Joins("INNER JOIN products p ON p.id = pi.product_id").
			Where("p.tenant_id = ?", tenantID).
			Where(`(pi.source = ? OR pi.image_type IN ? OR pi.source_task_id IS NOT NULL)`,
				product.ImageSourceAI, []string{product.ImageTypeAIGenerated, product.ImageTypeMarketing})
		imgProdTx = imgProdTx.Where("p.deleted_at IS NULL")
		imgProdTx = s.applyProductJoinScope(imgProdTx, q, "p")
		issues.count("imageProcessedProducts", imgProdTx.Distinct("pi.product_id"), &sum.ImageProcessedCount)

		// Collected products (have source URL or known collector source)
		collectedTx := s.productTimeScope(ctx, q).
			Where("products.status <> ?", product.StatusArchived).
			Where(`(TRIM(COALESCE(products.source_url,'')) <> '' OR products.source IN ?)`,
				[]string{"1688", "pinduoduo", "pdd", "taobao", "custom", "aliexpress"})
		issues.count("collectedProductsCount", collectedTx, &sum.CollectedProducts)

		sum.ReadinessPassed = sum.Publishable // Legacy response key: local draft completeness only.
	}

	// Collect failures
	if noShops {
		issues["collectFailedCount"] = restricted
	} else {
		collectFailTx := s.collectTaskScope(ctx, q).Where("status = ?", collect.StatusFailed)
		issues.count("collectFailedCount", collectFailTx, &sum.CollectFailedCount)
	}

	if sc.denyConfig || noShops {
		issues["configRiskCount"] = restricted
	} else if s.ConfigStatus == nil {
		issues["configRiskCount"] = unavailable
	} else {
		if cs, err := dashboardRead(ctx, "config", func(ctx context.Context) (*configstatus.DashboardSummary, error) {
			return s.ConfigStatus.TenantDashboardSummary(ctx, tenantID, sc.AllowedShopIDs)
		}); err == nil && cs != nil {
			sum.ConfigRiskCount = int64(cs.RiskCount)
			out.config = cs
		} else {
			issues["configRiskCount"] = unavailable
		}
	}

	if !q.healthOnly && !noShops {
		// Today new products
		todayStart := startOfDayUTC(time.Now().UTC())
		todayNewTx := s.productTimeScope(ctx, q)
		if q.Start != nil || q.End != nil {
			if q.Start != nil {
				todayNewTx = todayNewTx.Where("products.created_at >= ?", *q.Start)
			}
			if q.End != nil {
				todayNewTx = todayNewTx.Where("products.created_at <= ?", *q.End)
			}
		} else {
			todayNewTx = todayNewTx.Where("products.created_at >= ?", todayStart)
		}
		issues.count("todayNewProducts", todayNewTx, &sum.TodayNewProducts)

	} else if noShops {
		issues.mark(restricted, "totalProducts", "draftProducts", "readyProducts", "publishedProducts", "archivedProducts", "draftTotal", "published", "aiPendingProducts", "readinessBlockedProducts", "readinessBlocked", "publishable", "readinessPassedCount", "readinessWarningProducts", "readinessReadyProducts", "missingAiTitle", "missingAiDescription", "missingAiTitleCount", "missingAiDescriptionCount", "todayNewProducts", "collectedProductsCount", "aiTitleCompletedCount", "aiDescriptionCompletedCount", "aiTextCompletedCount", "aiTaskFailedCount", "aiBatchRunningCount", "aiBatchFailedCount", "imageTaskPending", "imageTaskFailed", "imageProcessedProducts")
	}
}
