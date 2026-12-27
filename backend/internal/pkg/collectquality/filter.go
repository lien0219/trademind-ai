package collectquality

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

var ErrFilter = errors.New("invalid collection quality or missing field filter")

var missingFieldGroups = map[string][]string{
	"title": {"title"}, "price": {"price"}, "currency": {"currency"}, "stock": {"stock"},
	"skus": {"skus", "sku"}, "attributes": {"attributes", "attributescount"},
	"mainimages":   {"mainimage", "mainimages", "main_images"},
	"detailimages": {"detailimages", "descriptionimages", "detail_images", "description_images", "detailimagescount"},
}

// FilterTaskResults and FilterDraftSources keep identifiers fixed; neither
// changes caller scope or runs a query. Apply before COUNT and pagination.
func FilterTaskResults(tx *gorm.DB, quality, field string) (*gorm.DB, error) {
	return filter(tx, "(raw_result -> 'raw')", quality, field)
}

func FilterDraftSources(tx *gorm.DB, quality, field string) (*gorm.DB, error) {
	return filter(tx, "(products.raw_data -> 'raw')", quality, field)
}

func filter(tx *gorm.DB, raw, quality, field string) (*gorm.DB, error) {
	quality = strings.ToLower(strings.TrimSpace(quality))
	field = strings.ToLower(strings.TrimSpace(field))
	if quality == "" && field == "" {
		return tx, nil
	}
	if quality != "" && quality != Partial && quality != Unknown && quality != Complete {
		return nil, ErrFilter
	}
	aliases, known := missingFieldGroups[field]
	if field != "" && !known {
		return nil, ErrFilter
	}
	sqlite := tx.Dialector.Name() == "sqlite"
	report := "(" + raw + " -> 'accessReport')"
	// All expressions below are fixed identifiers. User values are bound separately.
	kind := func(expr string) string {
		if sqlite {
			return "json_type(" + expr + ")"
		}
		return "jsonb_typeof(" + expr + ")"
	}
	arrayRows := func(expr string) string {
		safe := "CASE WHEN " + kind(expr) + " = 'array' THEN " + expr + " ELSE '[]' END"
		if sqlite {
			return "json_each(" + safe + ")"
		}
		return "jsonb_array_elements(" + safe + ") AS entries(value)"
	}
	// Arrays of mixed types cannot be decoded into []string. The DTO treats
	// a malformed primary report as unknown, but ignores a bad access report.
	invalidItem := "jsonb_typeof(value) NOT IN ('string','null')"
	text := "TRIM(value #>> '{}')"
	if sqlite {
		invalidItem = "type NOT IN ('text','null')"
		text = "TRIM(value)"
	}
	badArray := func(expr string) string {
		return "(" + kind(expr) + " NOT IN ('null','array') OR EXISTS (SELECT 1 FROM " + arrayRows(expr) + " WHERE " + invalidItem + "))"
	}
	hasText := func(expr string) string {
		return "EXISTS (SELECT 1 FROM " + arrayRows(expr) + " WHERE " + text + " <> '')"
	}
	missing := raw + " -> 'missingFields'"
	nested := report + " -> 'missingFields'"
	nestedWarnings := report + " -> 'warnings'"
	validReport := "NOT COALESCE((" + badArray(nested) + " OR " + badArray(nestedWarnings) + "), FALSE)"
	score := raw + " -> 'completeness'"
	status := "LOWER(TRIM(" + raw + " ->> 'collectStatus'))"
	invalid := []string{kind(raw+" -> 'collectStatus'") + " NOT IN ('null','string','text')", kind(score) + " NOT IN ('null','integer','real','number')"}
	partial := []string{status + " IN ('partial','partial_success','failed')", "CAST(" + raw + " ->> 'completeness' AS NUMERIC) < 1"}
	for _, expr := range []string{missing, raw + " -> 'qualityWarnings'", raw + " -> 'warnings'"} {
		invalid = append(invalid, badArray(expr))
		partial = append(partial, hasText(expr))
	}
	partial = append(partial, "("+validReport+" AND ("+hasText(nested)+" OR "+hasText(nestedWarnings)+"))")
	if field != "" {
		match := func(expr string) string {
			return "EXISTS (SELECT 1 FROM " + arrayRows(expr) + " WHERE LOWER(" + text + ") IN ?)"
		}
		tx = tx.Where("("+match(missing)+" OR ("+validReport+" AND "+match(nested)+"))", aliases, aliases)
		// A missing field is itself evidence of a partial result. Never match
		// an unknown or malformed record just because it contains that text.
		if quality != "" && quality != Partial {
			return tx.Where("1 = 0"), nil
		}
		return tx.Where("NOT COALESCE((" + strings.Join(invalid, " OR ") + "), FALSE)"), nil
	}
	result := "CASE WHEN " + strings.Join(invalid, " OR ") + " THEN 'unknown' WHEN " + strings.Join(partial, " OR ") + " THEN 'partial' WHEN " + status + " IN ('complete','success') THEN 'complete' ELSE 'unknown' END"
	return tx.Where("("+result+") = ?", quality), nil
}
