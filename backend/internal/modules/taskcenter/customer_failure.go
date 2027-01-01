package taskcenter

import (
	"context"
	"strings"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

// An event does not carry a tenant. Its conversation must belong to the
// tenant and, for a store-scoped user, to the same authorized shop.
func customerFailureScope(tx *gorm.DB, p ListFailureParams) *gorm.DB {
	tx = tx.Where("EXISTS (SELECT 1 FROM customer_conversations c WHERE c.id=customer_failure_events.conversation_id AND c.tenant_id=? AND c.deleted_at IS NULL AND (c.shop_id=customer_failure_events.shop_id OR (c.shop_id IS NULL AND customer_failure_events.shop_id IS NULL)))", p.TenantID)
	tx = tx.Where("(shop_id IS NULL OR shop_id IN (SELECT id FROM shops WHERE tenant_id=? AND deleted_at IS NULL))", p.TenantID)
	if p.RestrictShopScope {
		return tx.Where("(shop_id IS NULL OR shop_id IN ?)", repository.UUIDSet(tx, p.AllowedShopIDs))
	}
	return tx
}

func (s *Service) listCustomerFailures(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeCustomerFailure, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []customerchat.CustomerFailureEvent
	if err := q.Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeCustomerFailure, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		dto := mapCustomerFailureEvent(&rows[i], ms, now)
		dto.TenantID = p.TenantID
		out = append(out, dto)
	}
	return out, nil
}

func mapCustomerFailureEvent(row *customerchat.CustomerFailureEvent, marks markSet, now time.Time) UnifiedTaskDTO {
	if row == nil {
		return UnifiedTaskDTO{}
	}
	norm := NormFailed
	title := truncateRunes(row.Category, 120)
	dto := UnifiedTaskDTO{
		ID:                  row.ID.String(),
		TaskType:            TaskTypeCustomerFailure,
		SourceTable:         SourceTableCustomerFailureEvents,
		SourceID:            row.ID.String(),
		Platform:            strings.TrimSpace(row.Platform),
		Title:               title,
		Status:              row.Status,
		NormalizedStatus:    norm,
		Retryable:           true,
		ErrorMessage:        truncateRunes(row.ErrorMessage, maxErrorMessageLen),
		ErrorCode:           row.Category,
		FailureCategory:     row.Category,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
		DetailURL:           customerFailureDetailURL(row),
		RetryAction:         retryActionFor(TaskTypeCustomerFailure),
		RawSummary:          truncateRunes("conversationId="+row.ConversationID.String()+" category="+row.Category, maxRawSummaryLen),
		SortKey:             row.UpdatedAt,
		RelatedResourceType: "customer_conversation",
		RelatedResourceID:   row.ConversationID.String(),
	}
	if row.ShopID != nil {
		dto.ShopID = row.ShopID.String()
	}
	if row.SuggestionID != nil {
		dto.RawSummary = truncateRunes(dto.RawSummary+" suggestionId="+row.SuggestionID.String(), maxRawSummaryLen)
	}
	applyMarks(&dto, TaskTypeCustomerFailure, row.ID.String(), marks)
	_ = now
	return dto
}

func customerFailureDetailURL(row *customerchat.CustomerFailureEvent) string {
	if row == nil {
		return ""
	}
	base := "/customer/conversations/" + row.ConversationID.String()
	if row.SuggestionID != nil {
		return base + "?suggestionId=" + row.SuggestionID.String()
	}
	return base
}
