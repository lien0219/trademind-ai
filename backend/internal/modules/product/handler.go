package product

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/trademind-ai/trademind/backend/internal/modules/files"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/collectquality"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"github.com/trademind-ai/trademind/backend/internal/pkg/pagination"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"gorm.io/gorm"
)

// Handler exposes product draft HTTP API.
type Handler struct {
	Svc   *Service
	Files *files.Service
}

func failProductPlatformConfig(c *gin.Context, err error) {
	var ce *shop.DouyinCategoryError
	if errors.As(err, &ce) {
		response.JSON(c, 400, response.CodeBadRequest, ce.Message, gin.H{"errorCode": ce.Code})
		return
	}
	response.Fail(c, 400, response.CodeBadRequest, err.Error())
}

func adminUUID(c *gin.Context) *uuid.UUID {
	if v, ok := c.Get(ctxkey.AdminID); ok {
		if s, ok := v.(string); ok {
			if u, err := uuid.Parse(strings.TrimSpace(s)); err == nil {
				return &u
			}
		}
	}
	return nil
}

func (h *Handler) denyWrite(c *gin.Context) bool {
	if h == nil || h.Svc == nil || h.Svc.DB == nil {
		return false
	}
	if !adminperm.CanWriteProduct(c, h.Svc.DB) {
		response.Fail(c, 403, response.CodeForbidden, "当前账号为只读权限，无法执行此操作")
		return true
	}
	return false
}

func (h *Handler) requireProductVisible(c *gin.Context, productID uuid.UUID) bool {
	if _, err := h.Svc.ensureProductTenantVisible(c, productID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, 404, response.CodeNotFound, "product not found")
		} else {
			response.HandleError(c, err)
		}
		return false
	}
	return true
}

func (h *Handler) requireMappingShopVisible(c *gin.Context, rawShopID string) bool {
	shopID, err := parseOptionalUUID(rawShopID)
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid shopId")
		return false
	}
	if err := adminperm.EnsureStoreVisible(c, h.Svc.DB, shopID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, 404, response.CodeNotFound, "shop not found")
		} else {
			response.HandleError(c, err)
		}
		return false
	}
	return true
}

func (h *Handler) requireDouyinImageWrite(c *gin.Context, productID uuid.UUID) bool {
	if !h.requireProductVisible(c, productID) {
		return false
	}
	mapping, err := h.Svc.GetDouyinDraftMapping(c.Request.Context(), productID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, 404, response.CodeNotFound, "mapping not found")
		} else {
			response.HandleError(c, err)
		}
		return false
	}
	shopID, err := uuid.Parse(strings.TrimSpace(mapping.ShopID))
	if err != nil || shopID == uuid.Nil {
		response.Fail(c, 400, response.CodeBadRequest, "douyin shopId required")
		return false
	}
	return adminperm.RequireStoreOperate(c, h.Svc.DB, shopID)
}

func atoiQP(c *gin.Context, key string, def int) int {
	s := strings.TrimSpace(c.Query(key))
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return def
	}
	return n
}

func queryTruthy(c *gin.Context, key string) bool {
	v := strings.TrimSpace(strings.ToLower(c.Query(key)))
	return v == "1" || v == "true" || v == "yes"
}

// List GET /api/v1/products
func (h *Handler) List(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	q := ListQuery{
		Page:                 atoiQP(c, "page", 1),
		PageSize:             atoiQP(c, "pageSize", 20),
		Cursor:               strings.TrimSpace(c.Query("cursor")),
		Limit:                atoiQP(c, "limit", 0),
		Status:               c.Query("status"),
		Source:               c.Query("source"),
		Keyword:              c.Query("keyword"),
		OperationStep:        c.Query("operationStep"),
		Quality:              strings.TrimSpace(c.Query("quality")),
		MissingField:         strings.TrimSpace(c.Query("missingField")),
		MissingAiTitle:       queryTruthy(c, "missingAiTitle"),
		MissingAiDescription: queryTruthy(c, "missingAiDescription"),
		ReadinessBlocked:     strings.TrimSpace(strings.ToLower(c.Query("readiness"))) == "blocked",
		Publishable:          queryTruthy(c, "publishable"),
	}
	for name, target := range map[string]**time.Time{"updatedFrom": &q.UpdatedFrom, "updatedTo": &q.UpdatedTo} {
		if value := strings.TrimSpace(c.Query(name)); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				response.Fail(c, 400, response.CodeBadRequest, "invalid "+name)
				return
			}
			*target = &parsed
		}
	}
	if q.UpdatedFrom != nil && q.UpdatedTo != nil && q.UpdatedTo.Before(*q.UpdatedFrom) {
		response.Fail(c, 400, response.CodeBadRequest, "invalid updated range")
		return
	}
	q.UseCursor = q.Cursor != "" || q.Limit > 0
	res, err := h.Svc.List(c, q)
	if err != nil {
		if errors.Is(err, collectquality.ErrFilter) {
			response.Fail(c, 400, response.CodeBadRequest, collectquality.ErrFilter.Error())
			return
		}
		if code := pagination.ErrorCode(err); code != "" {
			response.JSON(c, 400, response.CodeBadRequest, code, gin.H{"errorCode": code})
			return
		}
		response.HandleError(c, err)
		return
	}
	response.OK(c, gin.H{
		"items":      res.Items,
		"nextCursor": res.NextCursor,
		"hasMore":    res.HasMore,
		"limit":      res.Limit,
		"list":       res.Items,
		"pagination": gin.H{
			"page":       res.Page,
			"pageSize":   res.PageSize,
			"total":      res.Total,
			"totalPages": res.TotalPages,
		},
	})
}

// GetOperationProgress GET /api/v1/products/:id/operation-progress
func (h *Handler) GetOperationProgress(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	if !h.requireProductVisible(c, id) {
		return
	}
	out, err := h.Svc.GetOperationProgress(c.Request.Context(), id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		response.HandleError(c, err)
		return
	}
	if h.Svc.OpLog != nil {
		_ = h.Svc.OpLog.Write(c, operationlog.WriteOpts{
			AdminUserID: adminUUID(c),
			Action:      "product.operation_progress.view",
			Resource:    "product",
			ResourceID:  id.String(),
			Status:      "success",
			Message:     fmt.Sprintf("step=%s percent=%d", out.CurrentStep, out.CompletionPercent),
		})
	}
	response.OK(c, out)
}

// Create POST /api/v1/products
func (h *Handler) Create(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	var body CreateBody
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
		return
	}
	out, err := h.Svc.Create(c, body, adminUUID(c))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// UndoAITitle POST /api/v1/products/:id/undo-ai-title
func (h *Handler) UndoAITitle(c *gin.Context) {
	h.undoAIContent(c, AIContentFieldTitle)
}

// UndoAIDescription POST /api/v1/products/:id/undo-ai-description
func (h *Handler) UndoAIDescription(c *gin.Context) {
	h.undoAIContent(c, AIContentFieldDescription)
}

func (h *Handler) undoAIContent(c *gin.Context, field string) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body UndoAIContentBody
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
			return
		}
	}
	out, err := h.Svc.UndoAIContent(c, id, field, body, adminUUID(c))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		if strings.Contains(strings.ToLower(err.Error()), "conflict") {
			response.JSON(c, 409, response.CodeBadRequest, err.Error(), gin.H{"errorCode": "AI_CONTENT_UNDO_CONFLICT"})
			return
		}
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// Get GET /api/v1/products/:id
func (h *Handler) Get(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	out, err := h.Svc.Get(c, id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		response.HandleError(c, err)
		return
	}
	response.OK(c, out)
}

// Put PUT /api/v1/products/:id
func (h *Handler) Put(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body UpdateBody
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
		return
	}
	out, err := h.Svc.Update(c, id, body, adminUUID(c))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		response.HandleError(c, err)
		return
	}
	response.OK(c, out)
}

// GetPlatformPublishConfig GET /api/v1/products/:id/platform-configs/:platform
func (h *Handler) GetPlatformPublishConfig(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	out, err := h.Svc.GetPlatformPublishConfig(c, id, c.Param("platform"))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.OK(c, gin.H{
				"productId":          id,
				"platform":           strings.TrimSpace(strings.ToLower(c.Param("platform"))),
				"platformAttributes": gin.H{},
			})
			return
		}
		response.HandleError(c, err)
		return
	}
	response.OK(c, out)
}

// PutPlatformPublishConfig PUT /api/v1/products/:id/platform-configs/:platform
func (h *Handler) PutPlatformPublishConfig(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body PlatformPublishConfigBody
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
		return
	}
	out, err := h.Svc.PutPlatformPublishConfig(c, id, c.Param("platform"), body, adminUUID(c))
	if err != nil {
		failProductPlatformConfig(c, err)
		return
	}
	response.OK(c, out)
}

// BuildDouyinDraftMapping POST /api/v1/products/:id/platform-configs/douyin_shop/build-mapping
func (h *Handler) BuildDouyinDraftMapping(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body struct {
		ShopID string `json:"shopId"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
			return
		}
	}
	if !h.requireProductVisible(c, id) {
		return
	}
	out, err := h.Svc.BuildDouyinDraftMapping(c.Request.Context(), id, body.ShopID)
	if err == nil {
		if !h.requireMappingShopVisible(c, out.ShopID) {
			return
		}
		err = h.Svc.SaveDouyinDraftMapping(c.Request.Context(), id, out)
	}
	if err != nil {
		if h.Svc.OpLog != nil {
			_ = h.Svc.OpLog.Write(c, operationlog.WriteOpts{
				AdminUserID: adminUUID(c),
				Action:      "douyin.mapping.failed",
				Resource:    "product",
				ResourceID:  id.String(),
				Status:      "failed",
				Message:     "build failed: " + err.Error(),
			})
		}
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	if h.Svc.OpLog != nil {
		_ = h.Svc.OpLog.Write(c, operationlog.WriteOpts{
			AdminUserID: adminUUID(c),
			Action:      "douyin.mapping.build",
			Resource:    "product",
			ResourceID:  id.String(),
			Status:      "success",
			Message:     fmt.Sprintf("errors=%d warnings=%d", len(out.Errors), len(out.Warnings)),
		})
	}
	response.OK(c, out)
}

// GetDouyinDraftMapping GET /api/v1/products/:id/platform-configs/douyin_shop/mapping
func (h *Handler) GetDouyinDraftMapping(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	if !h.requireProductVisible(c, id) {
		return
	}
	out, err := h.Svc.GetDouyinDraftMapping(c.Request.Context(), id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.OK(c, gin.H{"platform": "douyin_shop", "productId": id.String(), "warnings": []DouyinMappingIssue{}, "errors": []DouyinMappingIssue{}})
			return
		}
		response.HandleError(c, err)
		return
	}
	if !h.requireMappingShopVisible(c, out.ShopID) {
		return
	}
	response.OK(c, out)
}

// PutDouyinDraftMapping PUT /api/v1/products/:id/platform-configs/douyin_shop/mapping
func (h *Handler) PutDouyinDraftMapping(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body DouyinDraftMapping
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
		return
	}
	if !h.requireProductVisible(c, id) || !h.requireMappingShopVisible(c, body.ShopID) {
		return
	}
	if err := h.Svc.SaveDouyinDraftMapping(c.Request.Context(), id, &body); err != nil {
		if h.Svc.OpLog != nil {
			_ = h.Svc.OpLog.Write(c, operationlog.WriteOpts{
				AdminUserID: adminUUID(c),
				Action:      "douyin.mapping.failed",
				Resource:    "product",
				ResourceID:  id.String(),
				Status:      "failed",
				Message:     "save failed: " + err.Error(),
			})
		}
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	out, _ := h.Svc.GetDouyinDraftMapping(c.Request.Context(), id)
	if h.Svc.OpLog != nil {
		_ = h.Svc.OpLog.Write(c, operationlog.WriteOpts{
			AdminUserID: adminUUID(c),
			Action:      "douyin.mapping.save",
			Resource:    "product",
			ResourceID:  id.String(),
			Status:      "success",
			Message:     fmt.Sprintf("errors=%d warnings=%d", len(body.Errors), len(body.Warnings)),
		})
	}
	response.OK(c, out)
}

// ValidateDouyinDraftMapping POST /api/v1/products/:id/platform-configs/douyin_shop/validate
func (h *Handler) ValidateDouyinDraftMapping(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	if !h.requireProductVisible(c, id) {
		return
	}
	var mapping *DouyinDraftMapping
	if c.Request.ContentLength > 0 {
		var body DouyinDraftMapping
		if err := c.ShouldBindJSON(&body); err != nil {
			response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
			return
		}
		body.ProductID = id.String()
		mapping = &body
	} else {
		mapping, err = h.Svc.GetDouyinDraftMapping(c.Request.Context(), id)
		if err != nil {
			response.HandleError(c, err)
			return
		}
	}
	if !h.requireMappingShopVisible(c, mapping.ShopID) {
		return
	}
	out, err := h.Svc.ValidateDouyinDraftMapping(c.Request.Context(), mapping)
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	if h.Svc.OpLog != nil {
		action := "douyin.mapping.validate"
		status := "success"
		if out.ErrorCount > 0 {
			action = "douyin.mapping.failed"
			status = "failed"
		}
		_ = h.Svc.OpLog.Write(c, operationlog.WriteOpts{
			AdminUserID: adminUUID(c),
			Action:      action,
			Resource:    "product",
			ResourceID:  id.String(),
			Status:      status,
			Message:     fmt.Sprintf("errors=%d warnings=%d", out.ErrorCount, out.WarningCount),
		})
	}
	response.OK(c, out)
}

// UploadDouyinImages POST /api/v1/products/:id/platform-configs/douyin_shop/images/upload
func (h *Handler) UploadDouyinImages(c *gin.Context) {
	if h == nil || h.Svc == nil || h.Files == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body DouyinImageUploadBody
	if !h.requireDouyinImageWrite(c, id) {
		return
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
			return
		}
	}
	out, err := h.Svc.UploadDouyinImages(c, id, body, adminUUID(c), h.Files)
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// RetryDouyinImage POST /api/v1/products/:id/platform-configs/douyin_shop/images/:imageKey/retry
func (h *Handler) RetryDouyinImage(c *gin.Context) {
	if h == nil || h.Svc == nil || h.Files == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	if !h.requireDouyinImageWrite(c, id) {
		return
	}
	out, err := h.Svc.RetryDouyinImage(c, id, c.Param("imageKey"), adminUUID(c), h.Files)
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// GetDouyinImageStatus GET /api/v1/products/:id/platform-configs/douyin_shop/images/status
func (h *Handler) GetDouyinImageStatus(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	if !h.requireProductVisible(c, id) {
		return
	}
	out, err := h.Svc.GetDouyinImageStatus(c.Request.Context(), id)
	if err != nil {
		response.HandleError(c, err)
		return
	}
	if out.Mapping != nil && !h.requireMappingShopVisible(c, out.Mapping.ShopID) {
		return
	}
	response.OK(c, out)
}

// Delete DELETE /api/v1/products/:id
func (h *Handler) Delete(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	if err := h.Svc.Delete(c, id, adminUUID(c)); err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		response.HandleError(c, err)
		return
	}
	response.OK(c, gin.H{"ok": true})
}

// OptimizeTitle POST /api/v1/products/:id/ai/optimize-title
func (h *Handler) OptimizeTitle(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body OptimizeTitleBody
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
			return
		}
	}
	out, err := h.Svc.OptimizeTitle(c, id, body, adminUUID(c))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// ApplyAITitle POST /api/v1/products/:id/apply-ai-title
func (h *Handler) ApplyAITitle(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body ApplyAITitleBody
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
		return
	}
	out, err := h.Svc.ApplyAITitle(c, id, body, adminUUID(c))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		if strings.Contains(strings.ToLower(err.Error()), "content conflict") {
			response.JSON(c, 409, response.CodeBadRequest, err.Error(), gin.H{"errorCode": "AI_CONTENT_APPLY_CONFLICT"})
			return
		}
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// GenerateDescription POST /api/v1/products/:id/ai/generate-description
func (h *Handler) GenerateDescription(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body GenerateDescriptionBody
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
			return
		}
	}
	out, err := h.Svc.GenerateDescription(c, id, body, adminUUID(c))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// ApplyAIDescription POST /api/v1/products/:id/apply-ai-description
func (h *Handler) ApplyAIDescription(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body ApplyAIDescriptionBody
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
		return
	}
	out, err := h.Svc.ApplyAIDescription(c, id, body, adminUUID(c))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		if strings.Contains(strings.ToLower(err.Error()), "content conflict") {
			response.JSON(c, 409, response.CodeBadRequest, err.Error(), gin.H{"errorCode": "AI_CONTENT_APPLY_CONFLICT"})
			return
		}
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// ListAITasks GET /api/v1/products/:id/ai/tasks
func (h *Handler) ListAITasks(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	items, err := h.Svc.ListRecentAITasks(c, id, 15)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		response.HandleError(c, err)
		return
	}
	response.OK(c, gin.H{"list": items})
}

// SyncImages POST /api/v1/products/:id/sync-images
func (h *Handler) SyncImages(c *gin.Context) {
	if h == nil || h.Svc == nil || h.Files == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	if h.denyWrite(c) {
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid id")
		return
	}
	var body SyncImagesBody
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			response.Fail(c, 400, response.CodeBadRequest, "invalid json body")
			return
		}
	}
	out, err := h.Svc.SyncImages(c, id, body, adminUUID(c), h.Files)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			response.Fail(c, 404, response.CodeNotFound, "not found")
			return
		}
		response.Fail(c, 400, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

func failSKUSearch(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errSKUSearchAuthenticationRequired):
		response.JSON(c, 401, response.CodeUnauthorized, "authentication required", gin.H{"errorCode": "authentication_required"})
	case errors.Is(err, errSKUSearchPermissionDenied):
		response.JSON(c, 403, response.CodePermissionDenied, "permission denied", gin.H{"errorCode": "permission_denied"})
	default:
		response.HandleError(c, err)
	}
}

// SearchSKUs GET /api/v1/product-skus/search
func (h *Handler) SearchSKUs(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "products unavailable")
		return
	}
	tenantID, err := h.Svc.RequireSKUSearchTenant(c)
	if err != nil {
		failSKUSearch(c, err)
		return
	}
	q := SearchSKUsQuery{
		Keyword: c.Query("keyword"),
		Limit:   atoiQP(c, "limit", 20),
	}
	if raw := strings.TrimSpace(c.Query("productId")); raw != "" {
		q.ProductID = &raw
	}
	list, err := h.Svc.SearchSKUs(c.Request.Context(), tenantID, q)
	if err != nil {
		failSKUSearch(c, err)
		return
	}
	response.OK(c, gin.H{"list": list})
}
