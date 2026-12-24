package pricing

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
)

// Handler exposes pricing HTTP API.
type Handler struct {
	Svc *Service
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

// Bind the resolved shop scope only to the current request.
func (h *Handler) scoped(c *gin.Context, write bool) *Service {
	if write {
		if !adminperm.RequireWrite(c, h.Svc.DB, adminperm.PermProductWrite) {
			return nil
		}
	} else if !adminperm.RequirePermission(c, h.Svc.DB, adminperm.PermProductView) {
		return nil
	}
	principal, err := adminperm.LoadPrincipal(c, h.Svc.DB)
	if err != nil {
		response.HandleError(c, err)
		return nil
	}
	if security.BindGinShopScope(c, principal.AllowedStoreIDs()) != nil {
		response.Fail(c, 401, response.CodeUnauthorized, "tenant context required")
		return nil
	}
	return h.Svc
}

func pricingError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errStalePricing):
		response.JSON(c, 409, response.CodeConflict, "pricing preview changed", gin.H{"errorCode": "PRICING_PREVIEW_CHANGED"})
	case errors.Is(err, errPricingScope):
		response.Fail(c, 400, response.CodeBadRequest, errPricingScope.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.Fail(c, 404, response.CodeNotFound, "not found")
	default:
		response.HandleError(c, err)
	}
}

// Calculate POST /api/v1/pricing/calculate
func (h *Handler) Calculate(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "pricing unavailable")
		return
	}
	var body CalculateBody
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid body")
		return
	}
	svc := h.scoped(c, false)
	if svc == nil {
		return
	}
	out, err := svc.Calculate(c.Request.Context(), body)
	if err != nil {
		pricingError(c, err)
		return
	}
	response.OK(c, out)
}

// ApplyProduct POST /api/v1/products/:id/pricing/apply
func (h *Handler) ApplyProduct(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "pricing unavailable")
		return
	}
	pid, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid product id")
		return
	}
	var body ProductApplyBody
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid body")
		return
	}
	svc := h.scoped(c, body.Confirm)
	if svc == nil {
		return
	}
	if !body.Confirm {
		out, err := svc.PreviewProduct(c.Request.Context(), pid, body)
		if err != nil {
			pricingError(c, err)
			return
		}
		response.OK(c, out)
		return
	}
	out, err := svc.ApplyProduct(c.Request.Context(), pid, body, adminUUID(c))
	if err != nil {
		pricingError(c, err)
		return
	}
	response.OK(c, out)
}

// BatchApply POST /api/v1/products/pricing/batch-apply
func (h *Handler) BatchApply(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "pricing unavailable")
		return
	}
	var body BatchApplyBody
	if err := c.ShouldBindJSON(&body); err != nil {
		response.Fail(c, 400, response.CodeBadRequest, "invalid body")
		return
	}
	svc := h.scoped(c, body.Confirm)
	if svc == nil {
		return
	}
	if !body.Confirm {
		out, err := svc.BatchPreview(c.Request.Context(), body)
		if err != nil {
			pricingError(c, err)
			return
		}
		response.OK(c, out)
		return
	}
	out, err := svc.BatchApply(c.Request.Context(), body, adminUUID(c))
	if err != nil {
		pricingError(c, err)
		return
	}
	response.OK(c, out)
}
