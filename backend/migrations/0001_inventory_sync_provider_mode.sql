-- Preserve the read-only provider mode on top of the original inventory sync schema.
ALTER TABLE inventory_sync_runs
    DROP CONSTRAINT IF EXISTS chk_inventory_sync_runs_provider_mode;

ALTER TABLE inventory_sync_runs
    ADD CONSTRAINT chk_inventory_sync_runs_provider_mode
    CHECK (provider_mode IN ('mock', 'sandbox', 'local_draft_only', 'real_readonly'));
