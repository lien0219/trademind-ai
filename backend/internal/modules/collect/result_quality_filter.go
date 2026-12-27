package collect

import (
	"strings"

	"github.com/trademind-ai/trademind/backend/internal/pkg/collectquality"
	"gorm.io/gorm"
)

var errQualityFilter = collectquality.ErrFilter

func filterResultQuality(tx *gorm.DB, q ListQuery) (*gorm.DB, error) {
	if strings.TrimSpace(q.Quality) == "" && strings.TrimSpace(q.MissingField) == "" {
		return tx, nil
	}
	return collectquality.FilterTaskResults(tx.Where("status = ?", StatusSuccess), q.Quality, q.MissingField)
}
