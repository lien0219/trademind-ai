package taskcenter

import (
	"container/heap"
	"context"
	"strings"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/pkg/pagination"
	"gorm.io/gorm"
)

type sourceBuffer struct {
	rows []UnifiedTaskDTO
	next TaskSourceCursor
	// Classified sources count the full population even on later cursor pages.
	// This boundary affects emission only. The SQL read cursor advances independently.
	skipThrough time.Time
	skipID      string
	summaryOnly bool
}

type mergeHeapItem struct {
	dto      UnifiedTaskDTO
	sourceID string
	priority int
}

type mergeHeap []*mergeHeapItem

func (h mergeHeap) Len() int { return len(h) }

func (h mergeHeap) Less(i, j int) bool {
	return compareMergeItems(h[i], h[j]) > 0
}

func (h mergeHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *mergeHeap) Push(x any) {
	*h = append(*h, x.(*mergeHeapItem))
}

func (h *mergeHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func compareMergeItems(a, b *mergeHeapItem) int {
	if a == nil || b == nil {
		return 0
	}
	if a.dto.SortKey.After(b.dto.SortKey) {
		return 1
	}
	if a.dto.SortKey.Before(b.dto.SortKey) {
		return -1
	}
	if a.priority < b.priority {
		return 1
	}
	if a.priority > b.priority {
		return -1
	}
	ai := strings.TrimSpace(a.dto.ID)
	bi := strings.TrimSpace(b.dto.ID)
	if ai > bi {
		return 1
	}
	if ai < bi {
		return -1
	}
	return strings.Compare(b.sourceID, a.sourceID)
}

func applySourceKeysetQuery(q *gorm.DB, cur TaskSourceCursor) (*gorm.DB, error) {
	if cur.Exhausted {
		return nil, nil
	}
	payload := applyTaskSourceKeyset(cur)
	if strings.TrimSpace(payload.SortValue) == "" {
		return q, nil
	}
	tie := strings.TrimSpace(payload.TieID)
	if tie == "" {
		return nil, pagination.ErrCursorSignatureInvalid
	}
	sortVal := strings.TrimSpace(payload.SortValue)
	if instant, err := time.Parse(time.RFC3339Nano, sortVal); err == nil {
		if q.Dialector.Name() == "sqlite" {
			return q.Where("(updated_at < ? OR (updated_at = ? AND id < ?))", instant, instant, tie), nil
		}
		// Use the original string with an explicit timestamptz cast so PostgreSQL keeps
		// microsecond precision; binding time.Time truncates to milliseconds in the driver.
		return q.Where("(updated_at < ?::timestamptz OR (updated_at = ?::timestamptz AND id < ?))", sortVal, sortVal, tie), nil
	}
	return q.Where("(updated_at < ? OR (updated_at = ? AND id < ?))", sortVal, sortVal, tie), nil
}

const taskReadBatch = 128

func taskPosition(d UnifiedTaskDTO) TaskSourceCursor {
	return TaskSourceCursor{SourceID: d.TaskType, SortTime: d.SortKey.UTC().Format(time.RFC3339Nano), ID: d.ID}
}

// Read ahead independently of the externally visible cursor. Only a consumed
// row may advance that cursor. A page of nonmatches is not end of source.
func (s *Service) nextMatch(ctx context.Context, b *sourceBuffer, p ListFailureParams, now time.Time, limit int) (*UnifiedTaskDTO, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(b.rows) == 0 {
			if b.next.Exhausted {
				return nil, nil
			}
			rows, err := s.listOneType(ctx, b.next.SourceID, p, now, limit, b.next)
			if err != nil {
				return nil, err
			}
			if len(rows) == 0 {
				return nil, nil
			}
			b.next = taskPosition(rows[len(rows)-1])
			b.next.Exhausted = len(rows) < limit
			b.rows = rows
		}
		d := b.rows[0]
		b.rows = b.rows[1:]
		applyClassification(&d)
		if passesUnifiedFilters(d, p) {
			return &d, nil
		}
	}
}

func (s *Service) mergeTaskSources(ctx context.Context, p ListFailureParams, cur *TaskMergeCursorPayload, offset int, now time.Time, summary *FailuresSummary, stream map[string]bool) ([]UnifiedTaskDTO, map[string]TaskSourceCursor, bool, error) {
	types := taskTypesFor(p)
	positions := initSourceCursors(types, cur)
	buffers := map[string]*sourceBuffer{}
	h := mergeHeap{}
	next := func(tt string) (*UnifiedTaskDTO, error) {
		if !stream[tt] {
			return s.nextMatch(ctx, buffers[tt], p, now, min(taskReadBatch, offset+p.PageSize+1))
		}
		all := p
		all.IncludeMarked, all.RequireIgnored, all.RequireHandled = true, false, false
		for {
			d, err := s.nextMatch(ctx, buffers[tt], all, now, taskReadBatch)
			if err != nil || d == nil {
				return nil, err
			}
			if summary.visible(p, d.Ignored, d.Handled, 1) {
				summary.fillFromMerged([]UnifiedTaskDTO{*d})
				b := buffers[tt]
				if b.summaryOnly || b.skipID != "" && (d.SortKey.After(b.skipThrough) || d.SortKey.Equal(b.skipThrough) && d.ID >= b.skipID) {
					continue
				}
				b.skipID = ""
				return d, nil
			}
		}
	}
	advance := func(tt string) error {
		d, err := next(tt)
		if err != nil {
			return err
		}
		if d == nil {
			positions[tt] = TaskSourceCursor{SourceID: tt, Exhausted: true}
			return nil
		}
		priority := sourcePriority(tt)
		if !p.UseCursor {
			priority = 0
		} // ordinary pagination uses time, id, kind
		heap.Push(&h, &mergeHeapItem{dto: *d, sourceID: tt, priority: priority})
		return nil
	}
	for _, tt := range types {
		if !stream[tt] && summary.ByType[tt] == 0 {
			continue
		}
		pos := positions[tt]
		b := &sourceBuffer{next: pos}
		if stream[tt] {
			b.next = TaskSourceCursor{SourceID: tt}
			b.summaryOnly = pos.Exhausted
			if !pos.Exhausted && (pos.SortTime != "" || pos.ID != "") {
				boundary, err := time.Parse(time.RFC3339Nano, pos.SortTime)
				if err != nil || pos.ID == "" {
					return nil, nil, false, pagination.ErrCursorSignatureInvalid
				}
				b.skipThrough, b.skipID = boundary, pos.ID
			}
		}
		buffers[tt] = b
		if err := advance(tt); err != nil {
			return nil, nil, false, err
		}
	}
	out := make([]UnifiedTaskDTO, 0, p.PageSize)
	for h.Len() > 0 && len(out) < p.PageSize {
		item := heap.Pop(&h).(*mergeHeapItem)
		if offset > 0 {
			offset--
		} else {
			out = append(out, item.dto)
		}
		positions[item.sourceID] = taskPosition(item.dto)
		if err := advance(item.sourceID); err != nil {
			return nil, nil, false, err
		}
	}
	// Heads already in the heap were counted on read. Drain the remaining
	// bounded windows for the exact totals without retaining additional DTOs.
	for _, tt := range types {
		if !stream[tt] || positions[tt].Exhausted {
			continue
		}
		buffers[tt].summaryOnly = true
		if _, err := next(tt); err != nil {
			return nil, nil, false, err
		}
	}
	return out, positions, h.Len() > 0, nil
}
