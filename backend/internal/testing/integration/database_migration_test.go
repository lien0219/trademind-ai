//go:build integration || inventorypostgres

package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/database"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/modules/advertisingfee"
	"github.com/trademind-ai/trademind/backend/internal/modules/aioperationbatch"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproducttext"
	"github.com/trademind-ai/trademind/backend/internal/modules/aitask"
	"github.com/trademind-ai/trademind/backend/internal/modules/collect"
	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
	"github.com/trademind-ai/trademind/backend/internal/modules/customersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/imagetask"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/order"
	"github.com/trademind-ai/trademind/backend/internal/modules/procurement"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productioncontrol"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/modules/salesreturn"
	"github.com/trademind-ai/trademind/backend/internal/modules/settlement"
	"github.com/trademind-ai/trademind/backend/internal/modules/warehousefee"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"github.com/trademind-ai/trademind/backend/internal/testing/postgrestest"
	"github.com/trademind-ai/trademind/backend/internal/testing/safeenv"
	"github.com/trademind-ai/trademind/backend/migrations"
	"gorm.io/gorm"
)

func TestMigrationLockSerializesCallersSharingPostgresPool(t *testing.T) {
	db := postgrestest.Require(t).DB
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	entered := make(chan struct{})
	finish := make(chan struct{})
	first := make(chan error, 1)
	go func() {
		first <- database.RunMigrateWithLock(ctx, db, 3*time.Second, func(*gorm.DB) error {
			close(entered)
			select {
			case <-finish:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	select {
	case <-entered:
	case err := <-first:
		t.Fatalf("first migration exited before it acquired the lock: %v", err)
	case <-ctx.Done():
		t.Fatal("first migration never acquired the lock")
	}
	var secondRan bool
	secondErr := database.RunMigrateWithLock(ctx, db, 250*time.Millisecond, func(*gorm.DB) error {
		secondRan = true
		return nil
	})
	close(finish)
	require.NoError(t, <-first)
	require.False(t, secondRan, "a pooled session must not reenter a migration in progress")
	require.Error(t, secondErr)

	// A separate pool must be able to take the lock after the first migration releases it.
	otherDB := postgrestest.Require(t).DB
	migrationErr := errors.New("synthetic migration failure")
	require.ErrorIs(t, database.RunMigrateWithLock(ctx, otherDB, time.Second, func(*gorm.DB) error {
		return migrationErr
	}), migrationErr)
	require.NoError(t, database.RunMigrateWithLock(ctx, db, time.Second, func(tx *gorm.DB) error {
		var holdsLock bool
		if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND pid = pg_backend_pid())").Scan(&holdsLock).Error; err != nil {
			return err
		}
		require.True(t, holdsLock, "the migration must use the locked session")
		return tx.AutoMigrate(&legacyRuntimeControl{})
	}))
}

type legacyRuntimeControl struct {
	ID                 uuid.UUID `gorm:"type:char(36);primaryKey"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
	TenantID           int64 `gorm:"not null;uniqueIndex"`
	ProviderKillActive bool  `gorm:"not null;default:true"`
	TenantKillActive   bool  `gorm:"not null;default:true"`
	ShopKillActive     bool  `gorm:"not null;default:true"`
	ReadKillActive     bool  `gorm:"not null;default:true"`
	WriteKillActive    bool  `gorm:"not null;default:true"`
	Revision           int   `gorm:"not null;default:1"`
}

func TestTenantBackfillKeepsGeneratedTenantIDsAvailable(t *testing.T) {
	db := postgrestest.Require(t).DB
	legacyAdmin := admin.AdminUser{
		TenantID:     1,
		Username:     admin.NewInternalUsername(),
		Email:        "tenant-sequence@example.test",
		PasswordHash: "test-only",
		Role:         admin.RoleAdmin,
		Status:       admin.StatusActive,
		TokenVersion: 1,
	}
	require.NoError(t, db.AutoMigrate(&admin.AdminUser{}))
	require.NoError(t, db.Create(&legacyAdmin).Error)

	require.NoError(t, database.AutoMigrate(db))
	var backfilled admin.Tenant
	require.NoError(t, db.First(&backfilled, "id = ?", legacyAdmin.TenantID).Error)

	newTenant := admin.Tenant{Code: "sequence-probe", Name: "Sequence Probe", Status: admin.TenantActive, SettingsJSON: "{}", Version: 1}
	require.NoError(t, db.Create(&newTenant).Error)
	require.Greater(t, newTenant.ID, backfilled.ID)
}

type legacyImageTaskItem imagetask.ImageTaskItem

func TestAutoMigrateAIBatchOwnershipRequiresCompleteConsistentEvidence(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL AI batch tenant migration")
	}
	db := postgrestest.Require(t).DB
	require.NoError(t, db.AutoMigrate(&admin.AdminUser{}, &product.Product{}, &aioperationbatch.AIOperationBatch{}, &aitask.AITask{}, &imagetask.ImageTask{}))
	creator := admin.AdminUser{TenantID: 21, Username: admin.NewInternalUsername(), Role: admin.RoleAdmin, Status: admin.StatusActive}
	require.NoError(t, db.Create(&creator).Error)
	type expectedBatch struct {
		name      string
		id        uuid.UUID
		tenantID  int64
		textCount int
	}
	var expected []expectedBatch
	for _, tc := range []struct {
		name          string
		textTenants   []int64
		imageTenants  []int64
		missingSource bool
		initialTenant int64
		wantTenant    int64
	}{
		{name: "conflicting child kinds", textTenants: []int64{21}, imageTenants: []int64{22}},
		{name: "unknown text owner", textTenants: []int64{21, 0}},
		{name: "unknown image owner", imageTenants: []int64{21, 0}},
		{name: "missing product", textTenants: []int64{21}, missingSource: true},
		{name: "consistent children", textTenants: []int64{21}, imageTenants: []int64{21}, wantTenant: 21},
		{name: "childless creator fallback", wantTenant: 21},
		{name: "existing ownership is preserved", initialTenant: 22, textTenants: []int64{21}, wantTenant: 22},
	} {
		batch := aioperationbatch.AIOperationBatch{TenantID: tc.initialTenant, BatchNo: uuid.NewString(), OperationType: aioperationbatch.OperationTitleOptimize, Status: aioperationbatch.StatusFailed, CreatedBy: &creator.ID}
		require.NoError(t, db.Create(&batch).Error, tc.name)
		for _, tenantID := range tc.textTenants {
			p := product.Product{TenantID: tenantID, Source: "manual", Title: "Tenant migration fixture", Status: product.StatusDraft}
			require.NoError(t, db.Create(&p).Error, tc.name)
			require.NoError(t, db.Create(&aitask.AITask{TaskType: "title_optimize", Status: aitask.StatusSuccess, ProductID: &p.ID, BatchID: &batch.ID}).Error, tc.name)
		}
		if tc.missingSource {
			missingID := uuid.New()
			require.NoError(t, db.Create(&aitask.AITask{TaskType: "title_optimize", Status: aitask.StatusSuccess, ProductID: &missingID, BatchID: &batch.ID}).Error, tc.name)
		}
		for _, tenantID := range tc.imageTenants {
			require.NoError(t, db.Create(&imagetask.ImageTask{TenantID: tenantID, BatchID: &batch.ID, TaskType: imagetask.TaskTypeGenerateScene, Provider: "local", Status: imagetask.StatusSuccess}).Error, tc.name)
		}
		expected = append(expected, expectedBatch{name: tc.name, id: batch.ID, tenantID: tc.wantTenant, textCount: len(tc.textTenants)})
	}
	for pass := 0; pass < 2; pass++ {
		require.NoError(t, database.AutoMigrate(db))
		for _, want := range expected {
			var row aioperationbatch.AIOperationBatch
			require.NoError(t, db.First(&row, "id = ?", want.id).Error)
			require.Equal(t, want.tenantID, row.TenantID, "%s after migration %d", want.name, pass+1)
		}
	}
	ctx := security.WithTenantContext(context.Background(), &security.TenantContext{TenantID: 21})
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/ai/batches", nil).WithContext(ctx)
	svc := &aioperationbatch.Service{DB: db}
	for _, want := range expected {
		rows, total, err := svc.ListBatchAITasks(c, want.id, 1, 10)
		require.NoError(t, err, want.name)
		wantCount := 0
		if want.tenantID == 21 {
			wantCount = want.textCount
		}
		require.EqualValues(t, wantCount, total, want.name)
		require.Len(t, rows, wantCount, want.name)
	}
}

func TestAutoMigrateTenantSecurityBackfillPreservesAmbiguousOwnership(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL tenant security backfill migration")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))

	owner21 := admin.AdminUser{TenantID: 21, Username: admin.NewInternalUsername(), Role: admin.RoleAdmin, Status: admin.StatusActive}
	owner22 := admin.AdminUser{TenantID: 22, Username: admin.NewInternalUsername(), Role: admin.RoleAdmin, Status: admin.StatusActive}
	require.NoError(t, db.Create(&owner21).Error)
	require.NoError(t, db.Create(&owner22).Error)

	product21 := product.Product{TenantID: 21, Source: "manual", Title: "Tenant 21 migration source", Status: product.StatusDraft}
	product22 := product.Product{TenantID: 22, Source: "manual", Title: "Tenant 22 migration source", Status: product.StatusDraft}
	require.NoError(t, db.Create(&product21).Error)
	require.NoError(t, db.Create(&product22).Error)

	textSame := aiproducttext.AIProductTextBatch{
		BatchNo: uuid.NewString(), IdempotencyKey: uuid.NewString(), Status: aiproducttext.BatchFailed,
	}
	textMixed := aiproducttext.AIProductTextBatch{
		BatchNo: uuid.NewString(), IdempotencyKey: uuid.NewString(), Status: aiproducttext.BatchFailed,
	}
	require.NoError(t, db.Create(&textSame).Error)
	require.NoError(t, db.Create(&textMixed).Error)
	require.NoError(t, db.Create(&aiproducttext.AIProductTextItem{
		BatchID: textSame.ID, ProductID: product21.ID, OperationType: aiproducttext.OpTitle, Status: aiproducttext.ItemFailed,
	}).Error)
	require.NoError(t, db.Create(&aiproducttext.AIProductTextItem{
		BatchID: textMixed.ID, ProductID: product21.ID, OperationType: aiproducttext.OpTitle, Status: aiproducttext.ItemFailed,
	}).Error)
	require.NoError(t, db.Create(&aiproducttext.AIProductTextItem{
		BatchID: textMixed.ID, ProductID: product22.ID, OperationType: aiproducttext.OpTitle, Status: aiproducttext.ItemFailed,
	}).Error)

	collectBatch := collect.CollectBatch{
		Source: "manual", TotalCount: 2, PendingCount: 2, Status: collect.BatchStatusRunning, CreatedBy: &owner21.ID,
	}
	require.NoError(t, db.Create(&collectBatch).Error)
	consistentTask := collect.CollectTask{
		Source: "manual", SourceURL: "https://example.test/tenant-21", Status: collect.StatusSuccess,
		CreatedBy: &owner21.ID, BatchID: &collectBatch.ID, ResultProductID: &product21.ID,
	}
	conflictingTask := collect.CollectTask{
		Source: "manual", SourceURL: "https://example.test/mixed", Status: collect.StatusSuccess,
		CreatedBy: &owner21.ID, BatchID: &collectBatch.ID, ResultProductID: &product22.ID,
	}
	require.NoError(t, db.Create(&consistentTask).Error)
	require.NoError(t, db.Create(&conflictingTask).Error)

	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, database.AutoMigrate(db))

	var storedText []aiproducttext.AIProductTextBatch
	require.NoError(t, db.Order("batch_no").Find(&storedText).Error)
	textByID := make(map[uuid.UUID]aiproducttext.AIProductTextBatch, len(storedText))
	for _, row := range storedText {
		textByID[row.ID] = row
	}
	require.EqualValues(t, 21, textByID[textSame.ID].TenantID)
	require.Zero(t, textByID[textMixed.ID].TenantID)

	var storedTasks []collect.CollectTask
	require.NoError(t, db.Where("id IN ?", []uuid.UUID{consistentTask.ID, conflictingTask.ID}).Find(&storedTasks).Error)
	tasksByID := make(map[uuid.UUID]collect.CollectTask, len(storedTasks))
	for _, row := range storedTasks {
		tasksByID[row.ID] = row
	}
	require.EqualValues(t, 21, tasksByID[consistentTask.ID].TenantID)
	require.Zero(t, tasksByID[conflictingTask.ID].TenantID)
}

func TestCustomerAutoReplyReliabilityConstraints(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping customer auto-reply PostgreSQL constraints")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, database.AutoMigrate(db))

	shopID := uuid.New()
	conversationID := uuid.New()
	externalMessageID := "platform-message-1"
	first := customerchat.CustomerMessage{ConversationID: conversationID, Role: customerchat.RoleCustomer, Content: "hello", Language: "en", MessageType: customerchat.MessageTypeText, Source: customerchat.SourcePlatform, ExternalMessageID: &externalMessageID}
	require.NoError(t, db.Create(&first).Error)
	second := first
	second.ID = uuid.Nil
	require.Error(t, db.Create(&second).Error)

	task := customersync.CustomerMessageSyncTask{ShopID: shopID, Platform: "mock", TaskType: customersync.TaskTypeCustomerMessageSync, Status: customersync.StatusPending, Mode: customersync.ModeIncremental}
	require.NoError(t, db.Create(&task).Error)
	duplicateTask := task
	duplicateTask.ID = uuid.New()
	require.Error(t, db.Create(&duplicateTask).Error)
}

func TestCustomerAutoReplyMigrationRejectsDuplicateReferencedAsSentMessage(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping customer auto-reply PostgreSQL migration guard")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, db.AutoMigrate(
		&customerchat.CustomerMessage{},
		&customerchat.CustomerReplySuggestion{},
		&customerchat.CustomerAutoReplyRun{},
	))
	conversationID := uuid.New()
	externalMessageID := "duplicate-platform-message"
	keeper := customerchat.CustomerMessage{
		ConversationID: conversationID, Role: customerchat.RoleAgent, Content: "sent reply", Language: "en",
		MessageType: customerchat.MessageTypeText, Source: customerchat.SourcePlatform, ExternalMessageID: &externalMessageID,
		CreatedAt: time.Now().UTC().Add(-time.Minute),
	}
	require.NoError(t, db.Create(&keeper).Error)
	duplicate := keeper
	duplicate.ID = uuid.Nil
	duplicate.CreatedAt = time.Now().UTC()
	require.NoError(t, db.Create(&duplicate).Error)
	sourceMessageID := uuid.New()
	run := customerchat.CustomerAutoReplyRun{
		TenantID: 7, ShopID: uuid.New(), ConversationID: conversationID, MessageID: sourceMessageID,
		SentMessageID: &duplicate.ID, Status: customerchat.AutoReplyRunSent,
	}
	require.NoError(t, db.Create(&run).Error)

	err = database.AutoMigrate(db)
	require.ErrorContains(t, err, "duplicate rows are referenced")
	var duplicateCount int64
	require.NoError(t, db.Model(&customerchat.CustomerMessage{}).Where("conversation_id = ? AND external_message_id = ?", conversationID, externalMessageID).Count(&duplicateCount).Error)
	require.Equal(t, int64(2), duplicateCount)
}

func (legacyRuntimeControl) TableName() string { return "p10_runtime_controls" }

func (legacyImageTaskItem) TableName() string { return "ai_image_task_items" }

func TestSQLMigrationFailureRollsBackConstraintAndHistory(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	db := postgrestest.Require(t).DB
	// An incompatible row forces the second ALTER in 0001 to fail. The first
	// ALTER must roll back, leaving the original constraint and data in place.
	err := migrations.Apply(db, func(tx *gorm.DB) error {
		return tx.Exec(`
			CREATE TABLE inventory_sync_runs (
				provider_mode text CONSTRAINT chk_inventory_sync_runs_provider_mode CHECK (provider_mode = 'legacy')
			);
			INSERT INTO inventory_sync_runs (provider_mode) VALUES ('legacy');`).Error
	})
	require.ErrorContains(t, err, "0001_inventory_sync_provider_mode.sql")
	require.ErrorContains(t, err, "SQLSTATE 23514")
	var count int64
	require.NoError(t, db.Table("schema_migrations").Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Table("inventory_sync_runs").Where("provider_mode = ?", "legacy").Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.Contains(t, inventoryProviderConstraint(t, db), "legacy")
}

func inventoryProviderConstraint(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var definition string
	require.NoError(t, db.Raw(`SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'inventory_sync_runs'::regclass AND conname = 'chk_inventory_sync_runs_provider_mode'`).Scan(&definition).Error)
	return definition
}

func TestAutoMigrateAgainstIsolatedPostgres(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration migration test")
	}

	harness := postgrestest.Require(t)
	db := harness.DB

	require.NoError(t, database.AutoMigrateProductionSchema(db))
	require.Contains(t, inventoryProviderConstraint(t, db), "real_readonly")
	var checksum string
	require.NoError(t, db.Raw("SELECT checksum FROM schema_migrations WHERE version = 1 AND filename = '0001_inventory_sync_provider_mode.sql'").Scan(&checksum).Error)
	require.Len(t, checksum, 64)
	// Neither the bootstrap nor a completed migration should be repeated.
	neverBootstrap := func(*gorm.DB) error { return errors.New("unexpected repeated legacy bootstrap") }
	require.NoError(t, migrations.Apply(db, neverBootstrap))
	require.NoError(t, db.Exec("UPDATE schema_migrations SET checksum = repeat('0', 64) WHERE version = 1").Error)
	require.ErrorContains(t, database.AutoMigrateProductionSchema(db), "checksum mismatch")

	for _, table := range []string{
		"admin_users",
		"products",
		"product_skus",
		"product_publish_tasks",
		"order_shipments",
		"inventory_sync_tasks",
		"image_task_items",
		"inventory_sync_runs",
		"inventory_snapshot_items",
		"sku_bindings",
		"sku_binding_calibrations",
		"manual_binding_requests",
		"manual_binding_decisions",
		"platform_credentials",
		"platform_oauth_credentials",
		"platform_credential_bindings",
		"platform_credential_versions",
		"platform_credential_lifecycle_events",
		"platform_oauth_states",
		"production_runtime_controls",
		"production_scope_allowlists",
		"production_rollout_policies",
		"production_control_audit_events",
		"purchase_returns",
		"purchase_return_items",
		"purchase_payable_entries",
		"purchase_return_actions",
		"sales_returns",
		"refund_executions",
		"refund_execution_events",
		"sales_return_items",
		"sales_return_actions",
		"sales_return_inventory_effects",
		"settlement_imports",
		"settlement_receipt_entries",
		"settlement_transactions",
		"order_item_cost_snapshots",
		"warehouse_fee_rate_cards",
		"warehouse_fee_rate_card_revisions",
		"warehouse_fee_snapshots",
		"warehouse_fee_adjustments",
		"advertising_fee_imports",
		"advertising_fee_spends",
		"advertising_fee_allocations",
		"advertising_fee_adjustments",
	} {
		require.Truef(t, db.Migrator().HasTable(table), "expected migrated table %s", table)
	}
	for _, legacy := range []string{
		"p9_inventory_sync_runs",
		"p9_inventory_snapshot_items",
		"p9_sku_bindings",
		"p9_sku_binding_calibrations",
		"p9_manual_binding_requests",
		"p9_manual_binding_decisions",
		"p10_platform_credentials",
		"p10_oauth_credentials",
		"p10_credential_bindings",
		"p10_credential_versions",
		"p10_credential_lifecycle_events",
		"p10_oauth_states",
		"p10_runtime_controls",
		"p10_scope_allowlists",
		"p10_gray_policies",
		"p10_control_audit_events",
		"ai_image_task_items",
	} {
		require.Falsef(t, db.Migrator().HasTable(legacy), "legacy table must not be created: %s", legacy)
	}
	require.True(t, db.Migrator().HasColumn(&inventory.InventorySyncTask{}, "publication_sku_id"))
	require.False(t, db.Migrator().HasColumn(&inventory.InventorySyncTask{}, "publication_sk_uid"))
	require.True(t, db.Migrator().HasIndex(&procurement.PurchaseReturn{}, "ux_purchase_return_idempotency"))
	require.True(t, db.Migrator().HasIndex(&procurement.PurchaseReturnItem{}, "ux_purchase_return_receipt_item"))
	for _, index := range []string{"ux_receipt_seq", "ux_receipt_command", "ux_receipt_reference"} {
		require.True(t, db.Migrator().HasIndex(&settlement.ReceiptEntry{}, index))
	}
	for _, index := range []string{"ux_payable_sequence", "ux_payable_key", "ux_payable_reference"} {
		require.True(t, db.Migrator().HasIndex(&procurement.PayableEntry{}, index))
	}
	require.True(t, db.Migrator().HasIndex(&procurement.PurchaseReturnAction{}, "ux_purchase_return_action_event"))
	require.True(t, db.Migrator().HasIndex(&procurement.PurchaseReturnAction{}, "ux_purchase_return_action_key"))
	require.True(t, db.Migrator().HasIndex(&salesreturn.SalesReturn{}, "ux_sales_return_idempotency"))
	require.True(t, db.Migrator().HasIndex(&salesreturn.SalesReturnItem{}, "ux_sales_return_order_item"))
	require.True(t, db.Migrator().HasIndex(&salesreturn.SalesReturnAction{}, "ux_sales_return_action_event"))
	require.True(t, db.Migrator().HasIndex(&salesreturn.SalesReturnAction{}, "ux_sales_return_action_key"))
	require.True(t, db.Migrator().HasIndex(&settlement.Import{}, "ux_settlement_import_idempotency"))
	require.True(t, db.Migrator().HasIndex(&settlement.Import{}, "ux_settlement_import_file"))
	require.True(t, db.Migrator().HasIndex(&settlement.Transaction{}, "ux_settlement_external_transaction"))
	require.True(t, db.Migrator().HasIndex(&order.OrderItemCostSnapshot{}, "ux_order_item_cost_snapshot"))
	require.True(t, db.Migrator().HasIndex(&warehousefee.RateCard{}, "ux_warehouse_fee_rate_card_code"))
	require.True(t, db.Migrator().HasIndex(&warehousefee.RateCardRevision{}, "ux_warehouse_fee_rate_revision"))
	require.True(t, db.Migrator().HasIndex(&warehousefee.Snapshot{}, "ux_warehouse_fee_snapshot_order"))
	require.True(t, db.Migrator().HasIndex(&warehousefee.Snapshot{}, "ux_warehouse_fee_snapshot_key"))
	require.True(t, db.Migrator().HasIndex(&warehousefee.Adjustment{}, "ux_warehouse_fee_adjustment_key"))
	require.True(t, db.Migrator().HasIndex(&warehousefee.Adjustment{}, "ux_warehouse_fee_adjustment_reversal"))
	require.True(t, db.Migrator().HasIndex(&advertisingfee.Import{}, "ux_ad_fee_import_key"))
	require.True(t, db.Migrator().HasIndex(&advertisingfee.Import{}, "ux_ad_fee_import_file"))
	require.True(t, db.Migrator().HasIndex(&advertisingfee.Spend{}, "ux_ad_fee_spend_day"))
	require.True(t, db.Migrator().HasIndex(&advertisingfee.Allocation{}, "ux_ad_fee_allocation_order"))
	require.True(t, db.Migrator().HasIndex(&advertisingfee.Adjustment{}, "ux_ad_fee_adjustment_key"))
	require.True(t, db.Migrator().HasIndex(&advertisingfee.Adjustment{}, "ux_ad_fee_adjustment_reversal"))
	require.True(t, db.Migrator().HasColumn(&inventory.InventoryMovement{}, "before_damaged"))
	require.True(t, db.Migrator().HasColumn(&inventory.InventoryMovement{}, "after_damaged"))
}

func TestAutoMigrateRenamesLegacyInventoryPublicationSKUColumnWithoutDataLoss(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL inventory column migration test")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, db.Exec(`
CREATE TABLE inventory_sync_tasks (
  id CHAR(36) PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  tenant_id BIGINT NOT NULL DEFAULT 0,
  product_id CHAR(36) NOT NULL,
  publication_sk_uid CHAR(36),
  shop_id CHAR(36) NOT NULL,
  platform VARCHAR(64) NOT NULL,
  task_type VARCHAR(64) NOT NULL,
  status VARCHAR(32) NOT NULL,
  mode VARCHAR(32) NOT NULL,
  target_stock INTEGER NOT NULL
)`).Error)
	require.NoError(t, db.Exec(`CREATE INDEX idx_inventory_sync_tasks_publication_sk_uid ON inventory_sync_tasks (publication_sk_uid)`).Error)

	taskID := uuid.New()
	publicationSKUID := uuid.New()
	now := time.Now().UTC()
	require.NoError(t, db.Exec(`
INSERT INTO inventory_sync_tasks (
  id, created_at, updated_at, tenant_id, product_id, publication_sk_uid,
  shop_id, platform, task_type, status, mode, target_stock
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		taskID, now, now, 7, uuid.New(), publicationSKUID,
		uuid.New(), "douyin_shop", inventory.TaskTypeInventorySync, inventory.StatusFailed, inventory.ModeManual, 3,
	).Error)

	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, database.AutoMigrate(db))
	require.True(t, db.Migrator().HasColumn(&inventory.InventorySyncTask{}, "publication_sku_id"))
	require.False(t, db.Migrator().HasColumn(&inventory.InventorySyncTask{}, "publication_sk_uid"))
	require.True(t, db.Migrator().HasIndex(&inventory.InventorySyncTask{}, "idx_inventory_sync_tasks_publication_sku_id"))
	require.False(t, db.Migrator().HasIndex(&inventory.InventorySyncTask{}, "idx_inventory_sync_tasks_publication_sk_uid"))

	var migratedPublicationSKUIDRaw string
	require.NoError(t, db.Raw(
		`SELECT publication_sku_id FROM inventory_sync_tasks WHERE id = ?`, taskID,
	).Scan(&migratedPublicationSKUIDRaw).Error)
	migratedPublicationSKUID, err := uuid.Parse(migratedPublicationSKUIDRaw)
	require.NoError(t, err)
	require.Equal(t, publicationSKUID, migratedPublicationSKUID)
}

func TestAutoMigrateRemovesEquivalentLegacyInventoryPublicationSKUIndex(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL equivalent index migration test")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, db.Exec(`
CREATE TABLE inventory_sync_tasks (
  id CHAR(36) PRIMARY KEY,
  publication_sku_id CHAR(36)
)`).Error)
	require.NoError(t, db.Exec(`CREATE INDEX idx_inventory_sync_tasks_publication_sku_id ON inventory_sync_tasks (publication_sku_id)`).Error)
	require.NoError(t, db.Exec(`CREATE INDEX idx_inventory_sync_tasks_publication_sk_uid ON inventory_sync_tasks (publication_sku_id)`).Error)

	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, database.AutoMigrate(db))
	require.True(t, db.Migrator().HasIndex(&inventory.InventorySyncTask{}, "idx_inventory_sync_tasks_publication_sku_id"))
	require.False(t, db.Migrator().HasIndex(&inventory.InventorySyncTask{}, "idx_inventory_sync_tasks_publication_sk_uid"))
}

func TestAutoMigrateProductionSchemaRenamesLegacySchemaWithoutDataLoss(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration migration test")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, db.AutoMigrate(&legacyRuntimeControl{}))
	legacy := legacyRuntimeControl{
		ID:                 uuid.New(),
		TenantID:           900101,
		ProviderKillActive: true,
		TenantKillActive:   true,
		ShopKillActive:     true,
		ReadKillActive:     true,
		WriteKillActive:    true,
		Revision:           7,
	}
	require.NoError(t, db.Create(&legacy).Error)

	// Historic duplicates defer the unique index until manual reconciliation.
	batch := &productpublish.ProductPublishBatch{}
	require.NoError(t, db.AutoMigrate(batch))
	duplicates := []productpublish.ProductPublishBatch{
		{Status: "pending", IdempotencyKey: "test_duplicate"},
		{Status: "pending", IdempotencyKey: "test_duplicate"},
	}
	require.NoError(t, db.Create(&duplicates).Error)
	require.NoError(t, database.RunMigrateWithLock(context.Background(), db, 10*time.Second, database.AutoMigrateProductionSchema))
	require.False(t, db.Migrator().HasIndex(batch, "ux_publish_batches_idempotency_active"))
	require.NoError(t, db.Model(&duplicates[1]).Update("status", "failed").Error)
	require.NoError(t, database.RunMigrateWithLock(context.Background(), db, 10*time.Second, database.AutoMigrateProductionSchema))
	require.True(t, db.Migrator().HasIndex(batch, "ux_publish_batches_idempotency_active"))
	require.False(t, db.Migrator().HasTable("p10_runtime_controls"))
	require.True(t, db.Migrator().HasTable("production_runtime_controls"))
	require.True(t, db.Migrator().HasIndex(&productioncontrol.RuntimeControl{}, "idx_production_runtime_controls_tenant_id"))

	var migrated productioncontrol.RuntimeControl
	require.NoError(t, db.Where("id = ?", legacy.ID).First(&migrated).Error)
	require.Equal(t, legacy.TenantID, migrated.TenantID)
	require.Equal(t, legacy.Revision, migrated.Revision)
}

func TestAutoMigrateRenamesLegacyImageTaskItemsWithoutDataLoss(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL image task table migration test")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, db.AutoMigrate(&legacyImageTaskItem{}))

	item := imagetask.ImageTaskItem{
		TaskID:         uuid.New(),
		SourceImageURL: "https://example.test/source.png",
		Status:         imagetask.ItemStatusSuccess,
	}
	item.ID = uuid.New()
	legacy := legacyImageTaskItem(item)
	require.NoError(t, db.Create(&legacy).Error)

	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, database.AutoMigrate(db))
	require.False(t, db.Migrator().HasTable("ai_image_task_items"))
	require.True(t, db.Migrator().HasTable("image_task_items"))
	require.True(t, db.Migrator().HasIndex(&imagetask.ImageTaskItem{}, "idx_image_task_items_task_id"))

	var migrated imagetask.ImageTaskItem
	require.NoError(t, db.Where("id = ?", item.ID).First(&migrated).Error)
	require.Equal(t, item.TaskID, migrated.TaskID)
	require.Equal(t, item.SourceImageURL, migrated.SourceImageURL)
	require.Equal(t, item.Status, migrated.Status)
}

func TestAutoMigrateRenamesLegacyPerformanceIndex(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL database object migration test")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, db.Exec(`ALTER INDEX idx_products_tenant_created_id RENAME TO idx_products_p7_tenant_created_id`).Error)

	require.NoError(t, database.AutoMigrate(db))
	require.True(t, db.Migrator().HasIndex("products", "idx_products_tenant_created_id"))
	require.False(t, db.Migrator().HasIndex("products", "idx_products_p7_tenant_created_id"))
}

func TestAutoMigrateRejectsSplitPerformanceIndexNames(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL database object conflict test")
	}

	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, db.Exec(`CREATE INDEX idx_products_p7_tenant_created_id ON products (tenant_id)`).Error)

	err = database.AutoMigrate(db)
	require.ErrorContains(t, err, "legacy index migration conflict: both idx_products_p7_tenant_created_id and idx_products_tenant_created_id exist with different definitions")
	require.True(t, db.Migrator().HasIndex("products", "idx_products_tenant_created_id"))
	require.True(t, db.Migrator().HasIndex("products", "idx_products_p7_tenant_created_id"))
}
