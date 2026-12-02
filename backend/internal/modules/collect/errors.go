package collect

import "errors"

var (
	// ErrRedisQueueUnavailable is returned when the collect queue cannot accept jobs.
	ErrRedisQueueUnavailable = errors.New("Redis queue unavailable")
	// ErrCollectQueueDisabled is returned when COLLECT_QUEUE_ENABLED is false.
	ErrCollectQueueDisabled = errors.New("collect queue is disabled")
	// ErrCollectCatalogUnavailable prevents offline metadata from authorizing a new task.
	ErrCollectCatalogUnavailable = errors.New("collector catalog unavailable; retry after the collector service recovers")
	errCollectSourceBusy         = errors.New("collect source dispatch budget is busy; try again later")
)
