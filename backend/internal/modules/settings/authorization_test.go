package settings

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/config"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"gorm.io/gorm"
)

func TestPlatformSettingsAreRootTenantScoped(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:settings_security?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Setting{}, &admin.AdminUser{}))
	root := admin.AdminUser{TenantID: 0, Username: admin.NewInternalUsername(), Role: adminperm.RoleAdmin, Status: admin.StatusActive}
	other := admin.AdminUser{TenantID: 12, Username: admin.NewInternalUsername(), Role: adminperm.RoleAdmin, Status: admin.StatusActive}
	require.NoError(t, db.Create(&root).Error)
	require.NoError(t, db.Create(&other).Error)
	require.NoError(t, db.Create(&Setting{TenantID: 0, GroupKey: "test", ItemKey: "root", ItemValue: "root-value"}).Error)
	require.NoError(t, db.Create(&Setting{TenantID: 12, GroupKey: "test", ItemKey: "other", ItemValue: "other-value"}).Error)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		id := root.ID.String()
		tenantID := int64(0)
		if c.GetHeader("X-Test-Tenant") == "12" {
			id = other.ID.String()
			tenantID = 12
		}
		c.Set(ctxkey.AdminID, id)
		c.Set(ctxkey.TenantID, tenantID)
		c.Next()
	})
	h := &Handler{Svc: &Service{DB: db}, DB: db}
	r.GET("/settings", h.List)
	r.PUT("/settings", h.Put)

	rootList := httptest.NewRecorder()
	r.ServeHTTP(rootList, httptest.NewRequest(http.MethodGet, "/settings", nil))
	require.Equal(t, http.StatusOK, rootList.Code, rootList.Body.String())
	require.Contains(t, rootList.Body.String(), "root")
	require.NotContains(t, rootList.Body.String(), "other")

	spoof := httptest.NewRecorder()
	body, err := json.Marshal(map[string]any{"items": []map[string]any{{
		"tenantId": 12, "groupKey": "test", "itemKey": "root", "itemValue": "spoofed",
	}}})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(spoof, req)
	require.Equal(t, http.StatusForbidden, spoof.Code, spoof.Body.String())

	otherList := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.Header.Set("X-Test-Tenant", "12")
	r.ServeHTTP(otherList, req)
	require.Equal(t, http.StatusForbidden, otherList.Code, otherList.Body.String())

	var row Setting
	require.NoError(t, db.First(&row, "tenant_id = ? AND group_key = ? AND item_key = ?", 0, "test", "root").Error)
	require.Equal(t, "root-value", row.ItemValue)
}

func TestSettingsMutationRollsBackWhenAuditInsertFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:settings_audit_atomic?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Setting{}, &admin.AdminUser{}, &operationlog.OperationLog{}))
	root := admin.AdminUser{TenantID: 0, Username: admin.NewInternalUsername(), Role: adminperm.RoleAdmin, Status: admin.StatusActive}
	require.NoError(t, db.Create(&root).Error)
	require.NoError(t, db.Create(&Setting{TenantID: 0, GroupKey: "test", ItemKey: "atomic", ItemValue: "before"}).Error)
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_operation_log BEFORE INSERT ON operation_logs BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END`).Error)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(ctxkey.AdminID, root.ID.String())
		c.Set(ctxkey.TenantID, int64(0))
		c.Next()
	})
	limits, err := LoadRuntimeLimits(t.Context(), db, &config.Config{UploadMaxMB: 10})
	require.NoError(t, err)
	h := &Handler{
		Svc:   &Service{DB: db, Runtime: limits},
		OpLog: &operationlog.Service{DB: db},
		DB:    db,
	}
	r.PUT("/settings", h.Put)

	body, err := json.Marshal(map[string]any{"items": []map[string]any{{
		"groupKey": "test", "itemKey": "atomic", "itemValue": "after",
	}, {
		"groupKey": "runtime_limits", "itemKey": "upload_max_mb", "itemValue": "12", "valueType": "number",
	}, {
		"groupKey": "system", "itemKey": alertRecoveryKey, "itemValue": "false", "valueType": "boolean",
	}}})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)

	require.Equal(t, http.StatusInternalServerError, res.Code, res.Body.String())
	var setting Setting
	require.NoError(t, db.First(&setting, "tenant_id = ? AND group_key = ? AND item_key = ?", 0, "test", "atomic").Error)
	require.Equal(t, "before", setting.ItemValue)
	var count int64
	require.NoError(t, db.Model(&Setting{}).Where("group_key = ?", runtimeGroup).Count(&count).Error)
	require.Zero(t, count)
	override, err := h.Svc.AlertRecoveryOverride(t.Context())
	require.NoError(t, err)
	require.Nil(t, override)
	var auditCount int64
	require.NoError(t, db.Model(&operationlog.OperationLog{}).Count(&auditCount).Error)
	require.Zero(t, auditCount)
}

// Root may administer tenant-zero system configuration while its session is
// scoped to a positive business tenant. Ordinary tenant admins remain denied,
// and even Root cannot spoof a different settings tenant in a PUT payload.
func TestRootWorkspaceCanManageGlobalSettingsWithoutTenantLeak(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:settings_root_workspace?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&Setting{}, &admin.AdminUser{}, &admin.RootAccount{},
		&admin.Tenant{}, &admin.TenantMembership{}, &operationlog.OperationLog{}))

	root := admin.AdminUser{TenantID: 0, Username: admin.NewInternalUsername(), Role: adminperm.RoleAdmin, Status: admin.StatusActive}
	other := admin.AdminUser{TenantID: 27, Username: admin.NewInternalUsername(), Role: adminperm.RoleAdmin, Status: admin.StatusActive}
	require.NoError(t, db.Create(&root).Error)
	require.NoError(t, db.Create(&other).Error)
	require.NoError(t, db.Create(&admin.RootAccount{ID: 1, UserID: root.ID}).Error)
	require.NoError(t, db.Create(&admin.Tenant{ID: 17, Code: admin.RootWorkspaceCode, Name: admin.RootWorkspaceName, Status: admin.TenantActive}).Error)
	require.NoError(t, db.Create(&admin.Tenant{ID: 27, Code: "external-team", Name: "Team", Status: admin.TenantActive}).Error)
	require.NoError(t, db.Create(&admin.TenantMembership{TenantID: 17, UserID: root.ID, Role: adminperm.RoleAdmin, Status: admin.MembershipActive}).Error)
	require.NoError(t, db.Create(&admin.TenantMembership{TenantID: 27, UserID: other.ID, Role: adminperm.RoleAdmin, Status: admin.MembershipActive}).Error)
	require.NoError(t, db.Create(&Setting{TenantID: 0, GroupKey: "system", ItemKey: "site_name", ItemValue: "initial"}).Error)
	require.NoError(t, db.Create(&Setting{TenantID: 27, GroupKey: "system", ItemKey: "site_name", ItemValue: "private"}).Error)

	limits, err := LoadRuntimeLimits(t.Context(), db, &config.Config{
		UploadMaxMB: 10, JWTSecret: "test-never-show",
		ProductionCapabilities: config.ProductionCapabilityConfig{ProviderConcurrency: 2, LocalCredentialKey: "platform-never-show"},
	})
	require.NoError(t, err)
	h := &Handler{Svc: &Service{DB: db, Runtime: limits}, OpLog: &operationlog.Service{DB: db}, DB: db}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-User") == "other" {
			c.Set(ctxkey.AdminID, other.ID.String())
			c.Set(ctxkey.TenantID, int64(27))
		} else {
			c.Set(ctxkey.AdminID, root.ID.String())
			c.Set(ctxkey.TenantID, int64(17))
		}
		c.Next()
	})
	r.GET("/settings", h.List)
	r.PUT("/settings", h.Put)

	rootList := httptest.NewRecorder()
	r.ServeHTTP(rootList, httptest.NewRequest(http.MethodGet, "/settings", nil))
	require.Equal(t, http.StatusOK, rootList.Code, rootList.Body.String())
	require.Contains(t, rootList.Body.String(), "initial")
	require.Contains(t, rootList.Body.String(), "runtimeLimits")
	require.Contains(t, rootList.Body.String(), `"alertRecoveryDefault":false`)
	require.NotContains(t, rootList.Body.String(), "test-never-show")
	require.Contains(t, rootList.Body.String(), "platform_provider_concurrency")
	require.Contains(t, rootList.Body.String(), "worker_stale_after_seconds")
	require.Contains(t, rootList.Body.String(), "webhook_max_body_kb")
	require.Contains(t, rootList.Body.String(), "auth_access_token_ttl_minutes")
	require.NotContains(t, rootList.Body.String(), "auth_secure_cookie")
	require.NotContains(t, rootList.Body.String(), "worker_reaper_enabled")
	require.NotContains(t, rootList.Body.String(), "platform-never-show")
	require.NotContains(t, rootList.Body.String(), "platform_real_network_enabled")
	require.NotContains(t, rootList.Body.String(), "private")

	otherRequest := httptest.NewRequest(http.MethodGet, "/settings", nil)
	otherRequest.Header.Set("X-Test-User", "other")
	otherList := httptest.NewRecorder()
	r.ServeHTTP(otherList, otherRequest)
	require.Equal(t, http.StatusForbidden, otherList.Code, otherList.Body.String())

	put := func(tenantID int64, group, key, value string) *httptest.ResponseRecorder {
		body, marshalErr := json.Marshal(map[string]any{"items": []map[string]any{{
			"tenantId": tenantID, "groupKey": group, "itemKey": key, "itemValue": value,
		}}})
		require.NoError(t, marshalErr)
		req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		return res
	}
	require.Equal(t, http.StatusForbidden, put(27, "system", "site_name", "spoof").Code)
	require.Equal(t, http.StatusForbidden, put(27, "system", alertRecoveryKey, "true").Code)
	require.Equal(t, http.StatusBadRequest, put(0, "system", alertRecoveryKey, "yes").Code)
	recovery := put(0, "system", alertRecoveryKey, "true")
	require.Equal(t, http.StatusOK, recovery.Code, recovery.Body.String())
	require.Contains(t, recovery.Body.String(), `"alertRecoveryDefault":false`)
	require.Contains(t, recovery.Body.String(), `"itemKey":"alert_recovery_enabled"`)
	require.Contains(t, recovery.Body.String(), `"valueType":"boolean"`)
	require.Equal(t, http.StatusForbidden, put(27, runtimeGroup, "auth_login_max_attempts", "3").Code)
	require.Equal(t, http.StatusBadRequest, put(0, runtimeGroup, "auth_login_max_attempts", "6").Code)
	require.Equal(t, http.StatusOK, put(0, runtimeGroup, "auth_login_max_attempts", "3").Code)
	require.Equal(t, http.StatusForbidden, put(27, runtimeGroup, "upload_max_mb", "12").Code)
	require.Equal(t, http.StatusForbidden, put(27, runtimeGroup, "webhook_max_body_kb", "128").Code)
	require.Equal(t, http.StatusBadRequest, put(0, runtimeGroup, "worker_stale_after_seconds", "10").Code)
	require.Equal(t, http.StatusOK, put(0, runtimeGroup, "worker_stale_after_seconds", "45").Code)
	require.Equal(t, http.StatusBadRequest, put(0, runtimeGroup, "jwt_secret", "12").Code)
	require.Equal(t, http.StatusBadRequest, put(0, runtimeGroup, "platform_real_network_enabled", "1").Code)
	require.Equal(t, http.StatusOK, put(0, runtimeGroup, "upload_max_mb", "12").Code)
	good := put(0, "system", "site_name", "updated")
	require.Equal(t, http.StatusOK, good.Code, good.Body.String())

	var global, private Setting
	require.NoError(t, db.First(&global, "tenant_id = ? AND group_key = ? AND item_key = ?", 0, "system", "site_name").Error)
	require.NoError(t, db.First(&private, "tenant_id = ? AND group_key = ? AND item_key = ?", 27, "system", "site_name").Error)
	require.Equal(t, "updated", global.ItemValue)
	require.Equal(t, "private", private.ItemValue)

	require.NoError(t, db.Model(&admin.RootAccount{}).Where("id = ?", 1).Update("user_id", other.ID).Error)
	rootAfterRevocation := httptest.NewRecorder()
	r.ServeHTTP(rootAfterRevocation, httptest.NewRequest(http.MethodGet, "/settings", nil))
	require.Equal(t, http.StatusForbidden, rootAfterRevocation.Code)
}
