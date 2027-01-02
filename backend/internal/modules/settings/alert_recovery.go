package settings

import (
	"context"
	"errors"
	"strings"
)

const alertRecoveryKey = "alert_recovery_enabled"

func parseAlertRecovery(value string) (*bool, error) {
	switch value {
	case "":
		return nil, nil
	case "true", "false":
		enabled := value == "true"
		return &enabled, nil
	default:
		return nil, errors.New("alert_recovery_enabled must be true, false or empty")
	}
}

func validateAlertRecoveryChanges(items []PutItem) error {
	seen := false
	for _, it := range items {
		if strings.TrimSpace(it.GroupKey) != "system" || strings.TrimSpace(it.ItemKey) != alertRecoveryKey {
			continue
		}
		if seen || it.TenantID != 0 || it.IsEncrypted || (it.ValueType != "" && it.ValueType != "boolean") {
			return errors.New("invalid alert recovery setting")
		}
		seen = true
		if _, err := parseAlertRecovery(it.ItemValue); err != nil {
			return err
		}
	}
	return nil
}

// AlertRecoveryOverride reads only the global system alert policy. A missing
// or cleared override inherits the deployment default without seeding a row.
func (s *Service) AlertRecoveryOverride(ctx context.Context) (*bool, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("alert recovery settings unavailable")
	}
	var row Setting
	err := s.DB.WithContext(ctx).Select("item_value", "is_encrypted").
		Where("tenant_id = ? AND group_key = ? AND item_key = ?", 0, "system", alertRecoveryKey).
		Limit(1).Find(&row).Error
	if err != nil {
		return nil, err
	}
	if row.IsEncrypted {
		return nil, errors.New("invalid encrypted alert recovery setting")
	}
	return parseAlertRecovery(row.ItemValue)
}
