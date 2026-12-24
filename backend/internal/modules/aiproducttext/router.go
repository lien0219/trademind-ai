package aiproducttext

import (
	"github.com/gin-gonic/gin"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
)

// Register mounts JWT-protected AI product text batch routes under /products/ai-text.
func Register(r gin.IRouter, h *Handler) {
	if h == nil {
		return
	}
	g := r.Group("/products/ai-text")
	guard := func(write bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			if h.Svc == nil || h.Svc.DB == nil {
				response.Fail(c, 500, response.CodeInternalError, "服务不可用")
				c.Abort()
				return
			}
			if (write && !adminperm.RequireWrite(c, h.Svc.DB, adminperm.PermAITextApply)) || (!write && !adminperm.RequirePermission(c, h.Svc.DB, adminperm.PermProductView)) {
				c.Abort()
				return
			}
			principal, err := adminperm.LoadPrincipal(c, h.Svc.DB)
			if err != nil || security.BindGinShopScope(c, principal.AllowedStoreIDs()) != nil {
				response.Fail(c, 401, response.CodeUnauthorized, "tenant context required")
				c.Abort()
				return
			}
			c.Next()
		}
	}
	view, write := guard(false), guard(true)
	g.POST("/batches/check", view, h.CheckBatch)
	g.POST("/batches", write, h.CreateBatch)
	g.GET("/batches", view, h.ListBatches)
	g.GET("/batches/:id", view, h.GetBatch)
	g.POST("/batches/:id/retry-failed", write, h.RetryFailed)
	g.POST("/batches/:id/cancel-pending", write, h.CancelPending)
	g.POST("/batches/:id/apply-selected", write, h.ApplySelected)
	g.POST("/batches/:id/undo-applied", write, h.UndoApplied)
	g.POST("/items/:id/regenerate", write, h.RegenerateItem)
	g.POST("/items/:id/update-edited-text", write, h.UpdateEditedText)
	g.POST("/items/:id/apply", write, h.ApplyItem)
	g.POST("/items/:id/reject", write, h.RejectItem)
}
