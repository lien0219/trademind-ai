package inventory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/modules/auth"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/modules/settings"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/modules/tenantconfig"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
)

func warehouseLedgerHTTPRouter(t *testing.T, fixture *warehouseLedgerFixture, tenantID int64, role string) *gin.Engine {
	t.Helper()
	actorID := uuid.New()
	if err := fixture.db.Create(&admin.AdminUser{
		Base: model.Base{ID: actorID}, TenantID: tenantID, Username: admin.NewInternalUsername(),
		PasswordHash: "test", Role: role, Status: admin.StatusActive,
	}).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(ctxkey.TraceID, "trace-warehouse-ledger-test")
		c.Set(ctxkey.TenantID, tenantID)
		c.Set(ctxkey.AdminID, actorID.String())
		c.Set(auth.ContextTokenVersionKey, 1)
		security.SetGin(c, &security.TenantContext{
			TenantID: tenantID, UserID: actorID, RequestID: "trace-warehouse-ledger-test", AuthSource: security.AuthSourceAccessToken,
		})
		c.Next()
	})
	Register(router.Group("/api/v1"), &Handler{Svc: fixture.service})
	return router
}

func performWarehouseLedgerRequest(t *testing.T, router http.Handler, method, path, body string) (*httptest.ResponseRecorder, response.Envelope) {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	router.ServeHTTP(recorder, request)
	var envelope response.Envelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	return recorder, envelope
}

func adjustmentPath(fixture *warehouseLedgerFixture) string {
	return fmt.Sprintf("/api/v1/products/%s/skus/%s/adjust-stock", fixture.product.ID, fixture.sku.ID)
}

func adjustmentBody(fixture *warehouseLedgerFixture, stock int, key string) string {
	return fmt.Sprintf(`{"warehouseId":%q,"stock":%d,"idempotencyKey":%q,"reason":"count"}`, fixture.main.ID, stock, key)
}

func TestWarehouseAdjustmentHTTPEnforcesPermissionTenantAndDTO(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("readonly", func(t *testing.T) {
		fixture := newWarehouseLedgerFixture(t, true)
		router := warehouseLedgerHTTPRouter(t, fixture, 1, adminperm.RoleReadonly)
		recorder, envelope := performWarehouseLedgerRequest(t, router, http.MethodPost, adjustmentPath(fixture), adjustmentBody(fixture, 7, "readonly-adjust-001"))
		if recorder.Code != http.StatusForbidden || envelope.Code != response.CodeForbidden {
			t.Fatalf("unexpected readonly response: status=%d envelope=%#v", recorder.Code, envelope)
		}
	})

	t.Run("cross tenant", func(t *testing.T) {
		fixture := newWarehouseLedgerFixture(t, true)
		router := warehouseLedgerHTTPRouter(t, fixture, 2, admin.RoleAdmin)
		recorder, envelope := performWarehouseLedgerRequest(t, router, http.MethodPost, adjustmentPath(fixture), adjustmentBody(fixture, 7, "cross-tenant-adjust-001"))
		if recorder.Code != http.StatusNotFound || envelope.Code != response.CodeNotFound {
			t.Fatalf("unexpected cross-tenant response: status=%d envelope=%#v", recorder.Code, envelope)
		}
	})

	t.Run("invalid dto", func(t *testing.T) {
		fixture := newWarehouseLedgerFixture(t, true)
		router := warehouseLedgerHTTPRouter(t, fixture, 1, admin.RoleAdmin)
		recorder, envelope := performWarehouseLedgerRequest(t, router, http.MethodPost, adjustmentPath(fixture), `{"stock":7}`)
		if recorder.Code != http.StatusBadRequest || envelope.Code != response.CodeBadRequest {
			t.Fatalf("unexpected invalid DTO response: status=%d envelope=%#v", recorder.Code, envelope)
		}
	})
}

func TestWarehouseAdjustmentHTTPReturnsConflictEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fixture := newWarehouseLedgerFixture(t, true)
	router := warehouseLedgerHTTPRouter(t, fixture, 1, admin.RoleAdmin)
	path := adjustmentPath(fixture)

	recorder, envelope := performWarehouseLedgerRequest(t, router, http.MethodPost, path, adjustmentBody(fixture, 7, "conflict-adjust-001"))
	if recorder.Code != http.StatusOK || envelope.Code != response.CodeOK {
		t.Fatalf("unexpected initial adjustment response: status=%d envelope=%#v", recorder.Code, envelope)
	}
	recorder, envelope = performWarehouseLedgerRequest(t, router, http.MethodPost, path, adjustmentBody(fixture, 8, "conflict-adjust-001"))
	if recorder.Code != http.StatusConflict || envelope.Code == response.CodeOK || envelope.Data != nil {
		t.Fatalf("unexpected conflict response: status=%d envelope=%#v", recorder.Code, envelope)
	}
}

func TestWarehouseBalancesHTTPReturnsNotFoundForCrossTenantSKU(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fixture := newWarehouseLedgerFixture(t, true)
	router := warehouseLedgerHTTPRouter(t, fixture, 2, admin.RoleAdmin)
	path := fmt.Sprintf("/api/v1/products/%s/skus/%s/warehouse-balances", fixture.product.ID, fixture.sku.ID)

	recorder, envelope := performWarehouseLedgerRequest(t, router, http.MethodGet, path, "")
	if recorder.Code != http.StatusNotFound || envelope.Code != response.CodeNotFound || envelope.Data != nil {
		t.Fatalf("unexpected cross-tenant balance response: status=%d envelope=%#v", recorder.Code, envelope)
	}
}

func TestInventoryCenterHTTPRejectsMalformedWarehouseID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fixture := newWarehouseLedgerFixture(t, true)
	router := warehouseLedgerHTTPRouter(t, fixture, 1, admin.RoleAdmin)

	recorder, envelope := performWarehouseLedgerRequest(t, router, http.MethodGet, "/api/v1/inventory?warehouseId=not-a-uuid", "")
	if recorder.Code != http.StatusBadRequest || envelope.Code != response.CodeBadRequest || envelope.Data != nil {
		t.Fatalf("unexpected malformed warehouse response: status=%d envelope=%#v", recorder.Code, envelope)
	}
}

func TestThresholdHTTPPreviewUsesOperatorGrantAndRechecksItOnApply(t *testing.T) {
	fx := newWarehouseLedgerFixture(t, true)
	db := fx.db
	require.NoError(t, db.AutoMigrate(&productpublish.ProductPublication{}, &productpublish.ProductPublicationSKU{}, &settings.Setting{}, &tenantconfig.ShopInventoryOverride{}))
	fx.service.Settings = &settings.Service{DB: db}
	require.NoError(t, db.Create(&settings.Setting{GroupKey: "inventory", ItemKey: "inventory_stock_settings_batch_max_size", ItemValue: "23"}).Error)
	store := shop.Shop{TenantID: 1, Platform: "mock", ShopName: "owned", Status: shop.StatusActive}
	require.NoError(t, db.Create(&store).Error)
	pub := productpublish.ProductPublication{TenantID: 1, ShopID: store.ID, ProductID: fx.product.ID, Platform: store.Platform, Status: "published"}
	require.NoError(t, db.Create(&pub).Error)
	require.NoError(t, db.Create(&productpublish.ProductPublicationSKU{PublicationID: pub.ID, ProductSKUID: &fx.sku.ID}).Error)
	router := warehouseLedgerHTTPRouter(t, fx, 1, adminperm.RoleOperator)
	var user admin.AdminUser
	require.NoError(t, db.First(&user, "role=?", adminperm.RoleOperator).Error)
	grant := admin.UserStorePermission{UserID: user.ID, StoreID: store.ID, PermissionScope: admin.StorePermScopeOperate}
	require.NoError(t, db.Create(&grant).Error)
	const endpoint = "/api/v1/inventory/stock-settings/batch-"
	filter := fmt.Sprintf(`"productSkuIds":[%q],"includeNormal":true`, fx.sku.ID)
	recorder, envelope := performWarehouseLedgerRequest(t, router, http.MethodPost, endpoint+"preview", "{"+filter+"}")
	require.Equal(t, http.StatusOK, recorder.Code)
	data := envelope.Data.(map[string]any)
	require.EqualValues(t, 23, data["batchMaxSize"])
	require.EqualValues(t, 1, data["matchedCount"])
	require.Len(t, data["scopeDigest"], 64)
	require.NotContains(t, data, "allowedShops")
	require.NotContains(t, data, "actor")
	body := fmt.Sprintf(`{%s,"warningStock":12,"safetyStock":1,"confirm":true,"scopeDigest":%q}`, filter, data["scopeDigest"])
	// Without an audit table the update must roll back, leaving the original
	// preview valid for a retry once the log is writable again.
	fx.service.OpLog = &operationlog.Service{DB: db}
	recorder, _ = performWarehouseLedgerRequest(t, router, http.MethodPost, endpoint+"update", body)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.NotContains(t, recorder.Body.String(), "operation_logs")
	var before product.ProductSKU
	require.NoError(t, db.First(&before, "id=?", fx.sku.ID).Error)
	require.Equal(t, fx.sku.WarningStock, before.WarningStock)
	require.NoError(t, db.AutoMigrate(&operationlog.OperationLog{}))
	require.NoError(t, db.Model(&user).UpdateColumn("token_version", 2).Error)
	recorder, _ = performWarehouseLedgerRequest(t, router, http.MethodPost, endpoint+"update", body)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.NoError(t, db.Model(&user).UpdateColumn("token_version", 1).Error)
	recorder, _ = performWarehouseLedgerRequest(t, router, http.MethodPost, endpoint+"update", body)
	require.Equal(t, http.StatusOK, recorder.Code)
	recorder, _ = performWarehouseLedgerRequest(t, router, http.MethodPost, endpoint+"update", body)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.NoError(t, db.Where("user_id=? AND store_id=?", user.ID, store.ID).Delete(&admin.UserStorePermission{}).Error)
	recorder, _ = performWarehouseLedgerRequest(t, router, http.MethodPost, endpoint+"update", body)
	require.Equal(t, http.StatusForbidden, recorder.Code)
	var sku product.ProductSKU
	require.NoError(t, db.First(&sku, "id=?", fx.sku.ID).Error)
	require.Equal(t, 12, sku.WarningStock)
	require.Equal(t, fx.sku.Stock, sku.Stock)
	var logs []operationlog.OperationLog
	require.NoError(t, db.Find(&logs, "action=?", "inventory.stock_alert.batch_update").Error)
	require.Len(t, logs, 1)
	require.Equal(t, &user.ID, logs[0].AdminUserID)
	require.Contains(t, logs[0].Message, "batchMaxSize=23")
}
