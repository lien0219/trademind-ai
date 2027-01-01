package adminperm

import (
	"testing"

	"github.com/google/uuid"
)

func TestPermissionsForRole(t *testing.T) {
	if !HasPermission(RoleAdmin, PermUserManage) {
		t.Fatal("admin should manage users")
	}
	if len(PermissionsForRole(RoleAdmin)) < 10 {
		t.Fatal("admin perms too short")
	}
	if HasPermission(RoleOperator, PermSettingsManage) {
		t.Fatal("operator must not manage settings")
	}
	if !HasPermission(RoleOperator, PermOrderOperate) {
		t.Fatal("operator should operate orders")
	}
	if HasPermission(RoleReadonly, PermProductWrite) {
		t.Fatal("readonly must not write products")
	}
	if !HasPermission(RoleReadonly, PermOrderView) {
		t.Fatal("readonly should view orders")
	}
	if !StrictHasPermission(RoleReviewer, PermOperationTaskReview) {
		t.Fatal("reviewer should review operation tasks")
	}
	if !StrictHasPermission(RoleReviewer, PermOperationTaskExecute) || !StrictHasPermission(RoleReviewer, PermOperationTaskRetry) {
		t.Fatal("reviewer should execute and retry operation tasks")
	}
	if StrictHasPermission(RoleReviewer, PermOperationTaskEdit) {
		t.Fatal("reviewer must not edit operation tasks")
	}
	if !StrictHasPermission(RoleOperator, PermOperationTaskEdit) {
		t.Fatal("operator should edit operation tasks")
	}
	if StrictHasPermission(RoleOperator, PermOperationTaskReview) || StrictHasPermission(RoleOperator, PermOperationTaskExecute) || StrictHasPermission(RoleOperator, PermOperationTaskRetry) {
		t.Fatal("operator must not review, execute, or retry operation tasks")
	}
	if !StrictHasPermission(RoleOperator, PermInventorySyncRun) || !StrictHasPermission(RoleOperator, PermInventorySyncRerun) || !StrictHasPermission(RoleOperator, PermSKUBindingManage) {
		t.Fatal("operator should run fixture inventory sync and manage SKU bindings")
	}
	if StrictHasPermission(RoleOperator, PermSKUBindingResolveManual) || StrictHasPermission(RoleOperator, PermInventorySyncAuditRead) {
		t.Fatal("operator must not resolve manual bindings or read inventory sync audit")
	}
	if !StrictHasPermission(RoleReviewer, PermSKUBindingResolveManual) || !StrictHasPermission(RoleReviewer, PermInventorySyncAuditRead) {
		t.Fatal("reviewer should resolve manual bindings and read inventory sync audit")
	}
	if StrictHasPermission(RoleReviewer, PermInventorySyncRun) || StrictHasPermission(RoleReviewer, PermInventorySyncRerun) || StrictHasPermission(RoleReadonly, PermInventorySyncRun) {
		t.Fatal("reviewer and readonly must not run inventory sync")
	}
	if !StrictHasPermission(RoleReadonly, PermInventorySyncRead) || !StrictHasPermission(RoleReadonly, PermInventorySnapshotRead) || !StrictHasPermission(RoleReadonly, PermSKUBindingRead) {
		t.Fatal("readonly should read inventory sync, snapshots, and SKU bindings")
	}
	if !StrictHasPermission(RoleOperator, PermProcurementManage) || !StrictHasPermission(RoleOperator, PermProcurementReceive) || !StrictHasPermission(RoleOperator, PermProcurementReturn) || StrictHasPermission(RoleOperator, PermProcurementApprove) {
		t.Fatal("operator should manage, receive, and return purchase orders but must not approve them")
	}
	if !StrictHasPermission(RoleReviewer, PermProcurementApprove) || StrictHasPermission(RoleReviewer, PermProcurementManage) || StrictHasPermission(RoleReviewer, PermProcurementReceive) || StrictHasPermission(RoleReviewer, PermProcurementReturn) {
		t.Fatal("reviewer should approve purchase orders without editing, receiving, or returning them")
	}
	if !StrictHasPermission(RoleReadonly, PermWarehouseView) || !StrictHasPermission(RoleReadonly, PermSupplierView) || !StrictHasPermission(RoleReadonly, PermProcurementView) {
		t.Fatal("readonly should view ERP master data and purchase orders")
	}
	if StrictHasPermission(RoleReadonly, PermWarehouseManage) || StrictHasPermission(RoleReadonly, PermSupplierManage) || StrictHasPermission(RoleReadonly, PermProcurementManage) {
		t.Fatal("readonly must not mutate ERP resources")
	}
	if !StrictHasPermission(RoleOperator, PermLogisticsManage) || !StrictHasPermission(RoleReviewer, PermLogisticsView) || !StrictHasPermission(RoleReadonly, PermLogisticsView) {
		t.Fatal("ERP roles should receive the intended logistics permissions")
	}
	if StrictHasPermission(RoleReviewer, PermLogisticsManage) || StrictHasPermission(RoleReadonly, PermLogisticsManage) {
		t.Fatal("reviewer and readonly must not mutate logistics configuration")
	}
	if !StrictHasPermission(RoleOperator, PermSalesReturnRefund) || StrictHasPermission(RoleReviewer, PermSalesReturnRefund) || StrictHasPermission(RoleReadonly, PermSalesReturnRefund) {
		t.Fatal("only operator and admin roles should execute sales refunds")
	}
	if !StrictHasPermission(RoleOperator, PermSettlementImport) || !StrictHasPermission(RoleOperator, PermSettlementExport) {
		t.Fatal("operator should import and export settlement facts")
	}
	if !StrictHasPermission(RoleReviewer, PermSettlementView) || !StrictHasPermission(RoleReviewer, PermSettlementExport) || StrictHasPermission(RoleReviewer, PermSettlementImport) {
		t.Fatal("reviewer should inspect and export settlements without importing")
	}
	if !StrictHasPermission(RoleReadonly, PermSettlementView) || StrictHasPermission(RoleReadonly, PermSettlementImport) || StrictHasPermission(RoleReadonly, PermSettlementExport) {
		t.Fatal("readonly should inspect settlements without importing or exporting")
	}
	if !StrictHasPermission(RoleOperator, PermWarehouseFeeView) || !StrictHasPermission(RoleOperator, PermWarehouseFeeManage) {
		t.Fatal("operator should inspect and manage warehouse fees")
	}
	if !StrictHasPermission(RoleReviewer, PermWarehouseFeeView) || StrictHasPermission(RoleReviewer, PermWarehouseFeeManage) {
		t.Fatal("reviewer should inspect warehouse fees without managing them")
	}
	if !StrictHasPermission(RoleReadonly, PermWarehouseFeeView) || StrictHasPermission(RoleReadonly, PermWarehouseFeeManage) {
		t.Fatal("readonly should inspect warehouse fees without managing them")
	}
	if !StrictHasPermission(RoleOperator, PermAdvertisingFeeView) || !StrictHasPermission(RoleOperator, PermAdvertisingFeeImport) || !StrictHasPermission(RoleOperator, PermAdvertisingFeeManage) {
		t.Fatal("operator should inspect, import, and correct advertising fees")
	}
	if !StrictHasPermission(RoleReviewer, PermAdvertisingFeeView) || StrictHasPermission(RoleReviewer, PermAdvertisingFeeImport) || StrictHasPermission(RoleReviewer, PermAdvertisingFeeManage) {
		t.Fatal("reviewer should inspect advertising fees without mutating them")
	}
	if !StrictHasPermission(RoleReadonly, PermAdvertisingFeeView) || StrictHasPermission(RoleReadonly, PermAdvertisingFeeImport) || StrictHasPermission(RoleReadonly, PermAdvertisingFeeManage) {
		t.Fatal("readonly should inspect advertising fees without mutating them")
	}
	if StrictHasPermission("surprise", PermOperationTaskReview) || StrictHasPermission("surprise", PermUserManage) || StrictHasPermission("surprise", PermInventorySyncRun) || StrictHasPermission(RoleAdmin, "inventory.run") {
		t.Fatal("unknown roles and synonymous permissions must not inherit permissions on strict path")
	}
}

func TestPrincipalStoreAccess(t *testing.T) {
	sid := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	other := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	p := &Principal{
		Role: RoleOperator,
		StoreGrants: []StoreGrant{
			{StoreID: sid, PermissionScope: "operate"},
		},
	}
	if !p.CanViewStore(sid) {
		t.Fatal("should view granted store")
	}
	if !p.CanOperateStore(sid) {
		t.Fatal("should operate granted store")
	}
	if p.CanViewStore(other) {
		t.Fatal("must not view other store")
	}
	if p.CanOperateStore(other) {
		t.Fatal("must not operate other store")
	}
}

func TestRoleMatrixRejectsUnknownWithoutRemovingAdministrator(t *testing.T) {
	if !HasPermission(RoleAdmin, PermUserManage) || !StrictHasPermission(RoleAdmin, PermUserManage) {
		t.Fatal("recognized administrators must retain user management")
	}
	for _, role := range []string{"", "unexpected", "administrator", "custom-not-configured"} {
		if got := PermissionsForRole(role); len(got) != 0 {
			t.Fatalf("unknown role %q granted permissions: %v", role, got)
		}
		if HasPermission(role, PermUserManage) || StrictHasPermission(role, PermUserManage) {
			t.Fatalf("unknown role %q granted user management", role)
		}
		p := &Principal{Role: role}
		if p.IsAdmin() || p.Can(PermUserManage) || p.CanOperateStore(uuid.New()) {
			t.Fatalf("unknown role %q escalated privileges", role)
		}
	}
}

func TestOperableStoreIDsMatchSingleGrantChecks(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	p := &Principal{Role: RoleOperator, StoreGrants: []StoreGrant{
		{StoreID: a, PermissionScope: "view"}, {StoreID: a, PermissionScope: "operate"},
		{StoreID: b, PermissionScope: "manage"}, {StoreID: c, PermissionScope: " OPERATE "},
	}}
	ids := p.OperableStoreIDs()
	if len(ids) != 2 || ids[0] != b || ids[1] != c || p.CanOperateStore(a) {
		t.Fatal("mismatched writable shops")
	}
	p.Role = RoleReadonly
	if ids := p.OperableStoreIDs(); ids == nil || len(ids) != 0 {
		t.Fatal("readonly scope must be explicitly empty")
	}
}
