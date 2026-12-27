package procurement

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRegisterExposesPurchaseOrderWorkflowRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	Register(engine.Group("/api/v1"), &Handler{})
	want := map[string]bool{
		"GET /api/v1/procurement/payables":                         false,
		"GET /api/v1/procurement/supplier-statement":               false,
		"GET /api/v1/purchase-orders/:id/payable":                  false,
		"POST /api/v1/purchase-orders/:id/payable-entries":         false,
		"GET /api/v1/procurement/supplier-performance":             false,
		"GET /api/v1/purchase-orders":                              false,
		"GET /api/v1/procurement/replenishment-suggestions":        false,
		"POST /api/v1/purchase-orders":                             false,
		"POST /api/v1/purchase-orders/from-replenishment":          false,
		"GET /api/v1/purchase-orders/:id":                          false,
		"POST /api/v1/purchase-orders/:id/submit":                  false,
		"POST /api/v1/purchase-orders/:id/approve":                 false,
		"POST /api/v1/purchase-orders/:id/cancel":                  false,
		"POST /api/v1/purchase-orders/:id/close":                   false,
		"POST /api/v1/purchase-orders/:id/receipts":                false,
		"GET /api/v1/purchase-orders/:id/returnable-receipt-items": false,
		"GET /api/v1/purchase-returns":                             false,
		"POST /api/v1/purchase-returns":                            false,
		"GET /api/v1/purchase-returns/:id":                         false,
		"POST /api/v1/purchase-returns/:id/submit":                 false,
		"POST /api/v1/purchase-returns/:id/approve":                false,
		"POST /api/v1/purchase-returns/:id/complete":               false,
		"POST /api/v1/purchase-returns/:id/cancel":                 false,
	}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for route, found := range want {
		if !found {
			t.Fatalf("missing route %s", route)
		}
	}
}
