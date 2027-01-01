package configstatus

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/config"
	"github.com/trademind-ai/trademind/backend/internal/modules/customersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/settings"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/modules/worker"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"github.com/trademind-ai/trademind/backend/internal/pkg/storagepublic"
	aigate "github.com/trademind-ai/trademind/backend/internal/providers/ai"
	"github.com/trademind-ai/trademind/backend/internal/providers/image"
	"github.com/trademind-ai/trademind/backend/internal/rdb"
	"gorm.io/gorm"
)

const (
	StatusConfigured         = "已配置"
	StatusNotConfigured      = "未配置"
	StatusConfigError        = "配置异常"
	StatusAwaitingCredential = "待真实凭证"
	StatusAwaitingPublicURL  = "待公网 Storage"
	StatusDegraded           = "当前能力降级"
	StatusUnsupported        = "当前服务暂不支持"
	StatusDisabled           = "已关闭"
	StatusRunning            = "运行中"
	StatusAbnormal           = "异常"
)

// Item is one config health row for the status center.
type Item struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	Summary     string `json:"summary,omitempty"`
	ImpactScope string `json:"impactScope,omitempty"`
	NextAction  string `json:"nextAction,omitempty"`
	SettingsURL string `json:"settingsUrl,omitempty"`
}

// Overview is GET /api/v1/settings/config-status.
type Overview struct {
	GeneratedAt string `json:"generatedAt"`
	Items       []Item `json:"items"`
}

// Service aggregates configuration health.
type Service struct {
	DB       *gorm.DB
	Settings *settings.Service
	Redis    *rdb.Client
	Config   *config.Config
	Shops    *shop.Service
	read     *statusRead
}

// Each build owns its read set. Three status items consume each of image,
// storage and Douyin settings. Never retain decrypted values on the service.
type statusRead struct {
	tenant  *int64
	shops   []uuid.UUID
	summary bool
	groups  map[string]map[string]string
	err     error
}

func (s *Service) group(ctx context.Context, name string) (map[string]string, error) {
	if s.read == nil {
		return s.Settings.PlainByGroup(ctx, 0, name)
	}
	if s.read.err != nil && s.read.summary {
		return nil, s.read.err
	}
	if values, ok := s.read.groups[name]; ok {
		return values, nil
	}
	values, err := s.Settings.PlainByGroup(ctx, 0, name)
	if err != nil {
		s.read.err = err
	} else if name == "image" || name == "storage" || name == "platform_douyin_shop" {
		s.read.groups[name] = values
	}
	return values, err
}

func (s *Service) shopQuery(ctx context.Context) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&shop.Shop{})
	if s.read != nil && s.read.tenant != nil {
		tx = tx.Where("tenant_id = ?", *s.read.tenant)
		if s.read.shops != nil {
			tx = tx.Where("id IN ?", s.read.shops)
		}
	}
	return tx
}

// Handler serves config status HTTP API.
type Handler struct {
	Svc *Service
}

func (h *Handler) requireView(c *gin.Context) bool {
	if h == nil || h.Svc == nil || h.Svc.DB == nil {
		response.Fail(c, 500, response.CodeInternalError, "配置状态中心不可用")
		return false
	}
	return adminperm.RequirePermission(c, h.Svc.DB, adminperm.PermSettingsManage)
}

// GetOverview GET /api/v1/settings/config-status
func (h *Handler) GetOverview(c *gin.Context) {
	if !h.requireView(c) {
		return
	}
	p, err := adminperm.LoadPrincipal(c, h.Svc.DB)
	if err != nil || p == nil || p.Disabled {
		response.Fail(c, 403, response.CodeForbidden, "permission denied")
		return
	}
	out, err := h.Svc.build(c.Request.Context(), statusRead{tenant: &p.TenantID, shops: p.AllowedStoreIDs()})
	if err != nil {
		response.HandleError(c, err)
		return
	}
	response.OK(c, out)
}

// Build returns config status center snapshot.
func (s *Service) Build(ctx context.Context) (*Overview, error) {
	return s.build(ctx, statusRead{})
}

func (s *Service) build(ctx context.Context, snapshot statusRead) (*Overview, error) {
	if s == nil || s.Settings == nil {
		return nil, fmt.Errorf("configstatus: unavailable")
	}
	local := *s
	snapshot.groups = make(map[string]map[string]string, 3)
	local.read = &snapshot
	s = &local
	out := &Overview{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Items:       make([]Item, 0, 20),
	}
	out.Items = append(out.Items, s.environmentItem(ctx))
	out.Items = append(out.Items, s.productionSafetyItem(ctx))
	out.Items = append(out.Items, s.storageProductionItem(ctx))
	out.Items = append(out.Items, s.aiTextItem(ctx))
	out.Items = append(out.Items, s.aiImageItem(ctx))
	out.Items = append(out.Items, s.dashscopeWhiteBgItem(ctx))
	out.Items = append(out.Items, s.ocrItem(ctx))
	out.Items = append(out.Items, s.storageItem(ctx))
	out.Items = append(out.Items, s.storagePublicItem(ctx))
	out.Items = append(out.Items, s.redisWorkerItem(ctx))
	out.Items = append(out.Items, s.collectorItem(ctx))
	out.Items = append(out.Items, s.douyinCredentialItem(ctx))
	out.Items = append(out.Items, s.platformPublishItem(ctx))
	out.Items = append(out.Items, s.orderSyncItem(ctx))
	out.Items = append(out.Items, s.inventorySyncItem(ctx))
	out.Items = append(out.Items, s.customerSyncItem(ctx))
	out.Items = append(out.Items, s.reliabilityFoundationItem(ctx))
	out.Items = append(out.Items, s.idempotencyServiceItem(ctx))
	out.Items = append(out.Items, s.domainIdempotencyItem(ctx))
	out.Items = append(out.Items, s.orderSyncIdempotencyItem(ctx))
	out.Items = append(out.Items, s.orderImportIdempotencyItem(ctx))
	out.Items = append(out.Items, s.inventoryDeductIdempotencyItem(ctx))
	out.Items = append(out.Items, s.inventoryPushIdempotencyItem(ctx))
	out.Items = append(out.Items, s.publishIdempotencyItem(ctx))
	out.Items = append(out.Items, s.customerSendIdempotencyItem(ctx))
	out.Items = append(out.Items, s.aiBatchIdempotencyItem(ctx))
	out.Items = append(out.Items, s.taskLeaseItem(ctx))
	out.Items = append(out.Items, s.aiTextApplyIdempotencyItem(ctx))
	out.Items = append(out.Items, s.aiTextUndoIdempotencyItem(ctx))
	out.Items = append(out.Items, s.aiImageApplyIdempotencyItem(ctx))
	out.Items = append(out.Items, s.aiImageUndoIdempotencyItem(ctx))
	out.Items = append(out.Items, s.webhookHTTPReceiverItem(ctx))
	out.Items = append(out.Items, s.webhookSignatureItem(ctx))
	out.Items = append(out.Items, s.webhookReplayProtectionItem(ctx))
	out.Items = append(out.Items, s.collectWorkerLeaseItem(ctx))
	out.Items = append(out.Items, s.imageTaskWorkerLeaseItem(ctx))
	out.Items = append(out.Items, s.customerSyncWorkerLeaseItem(ctx))
	out.Items = append(out.Items, s.allWorkersLeaseItem(ctx))
	out.Items = append(out.Items, s.providerHealthItem(ctx))
	out.Items = append(out.Items, s.circuitBreakerItem(ctx))
	// Douyin adapter capability items.
	out.Items = append(out.Items, s.douyinOAuthItem(ctx))
	out.Items = append(out.Items, s.douyinTokenItem(ctx))
	out.Items = append(out.Items, s.douyinCatalogItem(ctx))
	out.Items = append(out.Items, s.douyinImageItem(ctx))
	out.Items = append(out.Items, s.douyinDraftItem(ctx))
	out.Items = append(out.Items, s.douyinOrderItem(ctx))
	out.Items = append(out.Items, s.douyinInventoryItem(ctx))
	out.Items = append(out.Items, s.douyinCustomerItem(ctx))
	out.Items = append(out.Items, s.douyinWebhookItem(ctx))
	out.Items = append(out.Items, s.douyinReliabilitySummaryItem(ctx))
	out.Items = append(out.Items, s.douyinOrderWebhookItem(ctx))
	out.Items = append(out.Items, s.aiApplyReconciliationItem(ctx))
	out.Items = append(out.Items, s.douyinDraftReconciliationItem(ctx))
	out.Items = append(out.Items, s.douyinTokenRecoveryItem(ctx))
	out.Items = append(out.Items, s.douyinBrandItem(ctx))
	out.Items = append(out.Items, s.douyinWebhookContractItem(ctx))
	out.Items = append(out.Items, s.webhookResolverItem(ctx))
	out.Items = append(out.Items, s.webhookAppBindingItem(ctx))
	out.Items = append(out.Items, s.webhookTenantIsolationItem(ctx))
	out.Items = append(out.Items, s.webhookProductionFallbackItem(ctx))
	out.Items = append(out.Items, s.webhookConcurrencyItem(ctx))
	out.Items = append(out.Items, s.webhookRaceVerificationItem(ctx))
	out.Items = appendSecurityItems(out.Items, s.Config)
	out.Items = appendTenantSecurityItems(out.Items, s.Config)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if snapshot.summary && snapshot.err != nil {
		return nil, snapshot.err
	}
	return out, nil
}

func (s *Service) aiTextItem(ctx context.Context) Item {
	it := Item{
		Key:         "ai_text_provider",
		Title:       "AI 文案 Provider",
		SettingsURL: "/settings/ai",
		NextAction:  "前往 AI 设置配置 Provider、Base URL 与 API Key",
	}
	ai, err := s.group(ctx, "ai")
	if err != nil {
		it.Status = StatusConfigError
		it.Summary = "读取 AI 配置失败"
		return it
	}
	pname := strings.TrimSpace(ai["provider"])
	if pname == "" {
		pname = "openai_compatible"
	}
	if aigate.ResolveProviderAPIKey(ai, pname) == "" || aigate.ResolveProviderBaseURL(ai, pname) == "" {
		it.Status = StatusNotConfigured
		it.Summary = "API Key 或 Base URL 未配置"
		return it
	}
	it.Status = StatusConfigured
	it.Summary = fmt.Sprintf("Provider=%s Model=%s", pname, aigate.ResolveProviderModel(ai, pname, ""))
	return it
}

func (s *Service) aiImageItem(ctx context.Context) Item {
	it := Item{
		Key:         "ai_image_provider",
		Title:       "AI 图片 Provider",
		SettingsURL: "/settings/image",
		NextAction:  "前往图片 AI 设置选择 Provider 并填写密钥",
		ImpactScope: "影响去背景、白底图、去水印、图片翻译等批量处理能力",
	}
	img, err := s.group(ctx, "image")
	if err != nil {
		it.Status = StatusConfigError
		it.Summary = "读取图片 AI 配置失败"
		return it
	}
	prov := strings.TrimSpace(img["provider"])
	if prov == "" {
		it.Status = StatusNotConfigured
		it.Summary = "未选择图片 Provider"
		return it
	}
	st := image.ConfigStatus(prov, img)
	switch st {
	case "configured", "ready":
		it.Status = StatusConfigured
		it.Summary = fmt.Sprintf("Provider=%s", prov)
	default:
		it.Status = StatusDegraded
		it.Summary = fmt.Sprintf("Provider=%s 凭证待补全，部分能力将降级", prov)
	}
	return it
}

func (s *Service) dashscopeWhiteBgItem(ctx context.Context) Item {
	it := Item{
		Key:         "dashscope_white_bg",
		Title:       "通义万相白底图 Key",
		SettingsURL: "/settings/image",
		NextAction:  "在图片 AI 设置中填写 dashscope_image_api_key",
		ImpactScope: "影响白底图、背景优化；缺失时相关批次项将标记为配置阻断",
	}
	img, err := s.group(ctx, "image")
	if err != nil {
		it.Status = StatusConfigError
		return it
	}
	prov := strings.TrimSpace(strings.ToLower(img["provider"]))
	if prov != "dashscope_image" {
		it.Status = StatusUnsupported
		it.Summary = "当前未使用通义万相作为图片 Provider"
		return it
	}
	if strings.TrimSpace(img["dashscope_image_api_key"]) == "" {
		it.Status = StatusAwaitingCredential
		it.Summary = "通义万相 API Key 未配置"
		return it
	}
	it.Status = StatusConfigured
	it.Summary = "通义万相白底图能力可用"
	return it
}

func (s *Service) ocrItem(ctx context.Context) Item {
	it := Item{
		Key:         "ocr_provider",
		Title:       "OCR Provider",
		SettingsURL: "/settings/image",
		NextAction:  "在图片 AI 设置中配置 OCR Provider 凭证",
	}
	img, err := s.group(ctx, "image")
	if err != nil {
		it.Status = StatusConfigError
		return it
	}
	ocrProv := strings.TrimSpace(img["ocr_provider"])
	if ocrProv == "" {
		it.Status = StatusNotConfigured
		it.Summary = "未选择 OCR Provider"
		return it
	}
	if strings.TrimSpace(img["ocr_api_key"]) == "" && strings.TrimSpace(img["ocr_access_key_id"]) == "" {
		it.Status = StatusAwaitingCredential
		it.Summary = fmt.Sprintf("OCR=%s 待填写密钥", ocrProv)
		return it
	}
	it.Status = StatusConfigured
	it.Summary = fmt.Sprintf("OCR=%s", ocrProv)
	return it
}

func (s *Service) storageItem(ctx context.Context) Item {
	it := Item{
		Key:         "storage",
		Title:       "Storage",
		SettingsURL: "/settings/storage",
		NextAction:  "配置存储 Provider；本地存储默认可用",
	}
	st, err := s.group(ctx, "storage")
	if err != nil {
		it.Status = StatusConfigError
		return it
	}
	kind := strings.TrimSpace(st["kind"])
	if kind == "" {
		kind = "local"
	}
	if kind == "local" {
		it.Status = StatusConfigured
		it.Summary = "本地存储已启用"
		return it
	}
	if settingsStorageConfigured(kind, st) {
		it.Status = StatusConfigured
		it.Summary = fmt.Sprintf("云存储 %s 凭证已填写", kind)
		return it
	}
	it.Status = StatusAwaitingCredential
	it.Summary = fmt.Sprintf("云存储 %s 凭证不完整", kind)
	return it
}

func settingsStorageConfigured(kind string, m map[string]string) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "s3", "r2", "minio":
		return strings.TrimSpace(m["s3_bucket"]) != "" &&
			strings.TrimSpace(m["s3_access_key_id"]) != "" &&
			strings.TrimSpace(m["s3_secret_access_key"]) != ""
	case "cos":
		return strings.TrimSpace(m["cos_bucket"]) != "" &&
			strings.TrimSpace(m["cos_secret_id"]) != "" &&
			strings.TrimSpace(m["cos_secret_key"]) != ""
	case "oss":
		return strings.TrimSpace(m["oss_bucket"]) != "" &&
			strings.TrimSpace(m["oss_access_key_id"]) != "" &&
			strings.TrimSpace(m["oss_access_key_secret"]) != ""
	default:
		return false
	}
}

func (s *Service) storagePublicItem(ctx context.Context) Item {
	it := Item{
		Key:         "storage_public_access",
		Title:       "Storage 公网访问",
		SettingsURL: "/settings/storage",
		NextAction:  "在存储设置填写 public_base 并执行公网访问测试",
		ImpactScope: "抖店图片上传、平台刊登外链图片需公网 HTTPS 可访问",
	}
	st, err := s.group(ctx, "storage")
	if err != nil {
		it.Status = StatusConfigError
		return it
	}
	pub := storagepublic.ResolvePublicBase(st)
	kind := strings.TrimSpace(st["kind"])
	if kind == "" {
		kind = "local"
	}
	if pub == "" {
		it.Status = StatusAwaitingPublicURL
		it.Summary = "未配置 public_base"
		return it
	}
	if kind == "local" && (strings.HasPrefix(pub, "/") || strings.Contains(pub, "localhost")) {
		it.Status = StatusAwaitingPublicURL
		it.Summary = "本地存储默认路径不可用于抖店等外网平台，需配置公网 HTTPS 地址"
		return it
	}
	if strings.HasPrefix(pub, "/") {
		it.Status = StatusAwaitingPublicURL
		it.Summary = "当前为相对路径，外网平台无法访问"
		return it
	}
	it.Status = StatusConfigured
	it.Summary = "已配置公网访问前缀（建议点击「测试公网访问」确认）"
	return it
}

func (s *Service) redisWorkerItem(ctx context.Context) Item {
	it := Item{
		Key:         "redis_worker",
		Title:       "Redis / Worker",
		SettingsURL: "/workers/monitor",
	}
	redisOK := false
	if s.Redis != nil && s.Redis.Client != nil {
		redisOK = s.Redis.Client.Ping(ctx).Err() == nil
	}
	wb := worker.BuildHealthWorkersBlock(ctx, s.DB, s.Config)
	if redisOK && !wb.Degraded {
		it.Status = StatusRunning
		it.Summary = fmt.Sprintf("Redis 可用；Worker 运行 %d / 过期 %d", wb.Running, wb.Stale)
		return it
	}
	it.Status = StatusAbnormal
	parts := make([]string, 0, 2)
	if !redisOK {
		parts = append(parts, "Redis 不可用或未连接")
	}
	if wb.Degraded {
		parts = append(parts, "Worker 心跳异常")
	}
	it.Summary = strings.Join(parts, "；")
	it.NextAction = "检查 docker-compose Redis 与 Worker 进程"
	return it
}

func (s *Service) collectorItem(ctx context.Context) Item {
	it := Item{
		Key:         "collector",
		Title:       "采集服务",
		SettingsURL: "/settings/collector",
	}
	enabled := s.Config != nil && s.Config.CollectorBaseURL != ""
	if !enabled {
		it.Status = StatusNotConfigured
		it.Summary = "未配置采集服务地址"
		it.NextAction = "启动 collector 服务并配置 COLLECTOR_BASE_URL"
		return it
	}
	it.Status = StatusRunning
	it.Summary = fmt.Sprintf("采集服务地址 %s（健康检查见 /health）", strings.TrimSpace(s.Config.CollectorBaseURL))
	return it
}

func (s *Service) douyinCredentialItem(ctx context.Context) Item {
	it := Item{
		Key:         "douyin_credential",
		Title:       "抖店凭证",
		SettingsURL: "/settings/platforms?platform=douyin_shop",
		NextAction:  "配置抖店开放平台应用并完成店铺 OAuth 授权",
		ImpactScope: "真实抖店 E2E、平台草稿创建、订单/库存同步；缺失时仅可本地 Demo 与前置检查",
	}
	plain, err := s.group(ctx, "platform_douyin_shop")
	if err != nil {
		it.Status = StatusConfigError
		return it
	}
	appKey := strings.TrimSpace(plain["app_key"])
	if appKey == "" {
		it.Status = StatusAwaitingCredential
		it.Summary = "抖店 App Key 未配置"
		return it
	}
	var authed int64
	if s.DB != nil {
		tx := s.shopQuery(ctx).Where("platform = ? AND auth_status = ?", "douyin_shop", "authorized")

		if err := tx.Count(&authed).Error; err != nil {
			if s.read != nil {
				s.read.err = err
			}
			it.Status = StatusConfigError
			return it
		}
	}
	if authed > 0 {
		it.Status = StatusConfigured
		it.Summary = fmt.Sprintf("应用已配置；已授权店铺 %d 家", authed)
		return it
	}
	it.Status = StatusAwaitingCredential
	it.Summary = "应用已配置；尚无已授权抖店店铺"
	return it
}

func (s *Service) platformPublishItem(ctx context.Context) Item {
	it := Item{
		Key:         "platform_publish",
		Title:       "平台发布能力",
		SettingsURL: "/settings/platform-publish",
	}
	sys, err := s.group(ctx, "system")
	if err != nil {
		it.Status = StatusConfigError
		return it
	}
	if strings.EqualFold(strings.TrimSpace(sys["product_publish_enabled"]), "false") {
		it.Status = StatusDisabled
		it.Summary = "平台刊登功能已关闭"
		return it
	}
	it.Status = StatusConfigured
	it.Summary = "平台刊登功能已开启（真实 E2E 需人工验收）"
	return it
}

func (s *Service) orderSyncItem(ctx context.Context) Item {
	it := Item{
		Key:         "order_sync",
		Title:       "订单同步开关",
		SettingsURL: "/settings/inventory",
	}
	enabled := s.Config != nil && s.Config.OrderSyncQueueEnabled
	if !enabled {
		it.Status = StatusDisabled
		it.Summary = "订单同步队列未启用"
		return it
	}
	block := ordersync.BuildOrderSyncQueueHealthBlock(ctx, s.Redis, enabled, "order:sync:tasks", 1)
	if block.RedisAvailable {
		it.Status = StatusRunning
		it.Summary = "订单同步队列已启用"
		return it
	}
	it.Status = StatusAbnormal
	it.Summary = "订单同步已启用但 Redis 队列不可用"
	return it
}

func (s *Service) inventorySyncItem(ctx context.Context) Item {
	it := Item{
		Key:         "inventory_sync",
		Title:       "库存同步开关",
		SettingsURL: "/settings/inventory",
	}
	inv, err := s.group(ctx, "inventory")
	if err != nil {
		it.Status = StatusConfigError
		return it
	}
	if strings.EqualFold(strings.TrimSpace(inv["inventory_sync_enabled"]), "false") {
		it.Status = StatusDisabled
		it.Summary = "库存同步已关闭"
		return it
	}
	enabled := s.Config != nil && s.Config.InventorySyncQueueEnabled
	block := inventory.BuildInventorySyncQueueHealthBlock(ctx, s.Redis, enabled, "inventory:sync:tasks", 1)
	if enabled && block.RedisAvailable {
		it.Status = StatusRunning
		it.Summary = "库存同步队列运行中"
		return it
	}
	if !enabled {
		it.Status = StatusDisabled
		it.Summary = "库存同步 Worker 未启用"
		return it
	}
	it.Status = StatusAbnormal
	it.Summary = "库存同步队列异常"
	return it
}

func (s *Service) customerSyncItem(ctx context.Context) Item {
	it := Item{
		Key:         "customer_sync",
		Title:       "客服消息队列",
		SettingsURL: "/customer/auto-reply-settings",
	}
	enabled := s.Redis != nil && s.Redis.Client != nil
	if !enabled {
		it.Status = StatusDisabled
		it.Summary = "客服消息队列不可用"
		return it
	}
	block := customersync.BuildCustomerMessageSyncQueueHealthBlock(ctx, s.Redis, enabled, "customer:message:sync:tasks", 1)
	if block.RedisAvailable {
		it.Status = StatusRunning
		it.Summary = "客服消息同步队列运行中"
		return it
	}
	it.Status = StatusAbnormal
	it.Summary = "客服消息队列异常"
	return it
}
