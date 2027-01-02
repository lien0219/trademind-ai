package database

import (
	"github.com/trademind-ai/trademind/backend/internal/modules/platformcredential"
	"github.com/trademind-ai/trademind/backend/internal/modules/productioncontrol"
	"github.com/trademind-ai/trademind/backend/migrations"
	"gorm.io/gorm"
)

// AutoMigrateProductionSchema runs on the session supplied by RunMigrateWithLock.
func AutoMigrateProductionSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return migrateLegacyProductionSchema(db)
	}
	if err := migrations.Apply(db, migrateLegacyProductionSchema); err != nil {
		return err
	}
	// Some older databases could not create this index until operators
	// resolved duplicate keys. Preserve that retry without replaying the schema.
	return ensurePublishBatchIdempotencyIndex(db)
}

// Keep the former schema and backfills for first adoption only. Append new
// PostgreSQL changes to backend/migrations, never to this bootstrap chain.
func migrateLegacyProductionSchema(db *gorm.DB) error {
	if err := AutoMigrate(db); err != nil {
		return err
	}
	if err := migrateLegacyTableNames(db, productionLegacyTableRenames); err != nil {
		return err
	}
	if err := platformcredential.Migrate(db); err != nil {
		return err
	}
	return productioncontrol.Migrate(db)
}
