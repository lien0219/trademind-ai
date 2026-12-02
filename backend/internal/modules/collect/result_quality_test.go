package collect

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

func TestDeriveCollectResultQuality(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want CollectResultQualityDTO
	}{
		{name: "legacy metadata is unknown", raw: `{"title":"legacy","raw":{}}`, want: CollectResultQualityDTO{Status: CollectResultQualityUnknown}},
		{name: "explicit complete result", raw: `{"raw":{"collectStatus":"success","missingFields":[],"qualityWarnings":[]}}`, want: CollectResultQualityDTO{Status: CollectResultQualityComplete}},
		{name: "explicit partial and missing fields", raw: `{"raw":{"collectStatus":"partial_success","missingFields":["price","price","skus"],"qualityWarnings":["price_missing"]}}`, want: CollectResultQualityDTO{Status: CollectResultQualityPartial, MissingFields: []string{"price", "skus"}, WarningCount: 1}},
		{name: "provider reported partial without reasons", raw: `{"raw":{"collectStatus":"partial_success"}}`, want: CollectResultQualityDTO{Status: CollectResultQualityPartial}},
		{name: "nested custom report", raw: `{"raw":{"accessReport":{"missingFields":["mainImage"],"warnings":["no_image"]}}}`, want: CollectResultQualityDTO{Status: CollectResultQualityPartial, MissingFields: []string{"mainImage"}, WarningCount: 1}},
		{name: "quality warnings imply partial", raw: `{"raw":{"warnings":["detail_images_missing","detail_images_missing"]}}`, want: CollectResultQualityDTO{Status: CollectResultQualityPartial, WarningCount: 1}},
		{name: "completeness below one implies partial", raw: `{"raw":{"collectStatus":"success","completeness":0.75}}`, want: CollectResultQualityDTO{Status: CollectResultQualityPartial}},
		{name: "invalid JSON remains unknown", raw: `not-json`, want: CollectResultQualityDTO{Status: CollectResultQualityUnknown}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, deriveCollectResultQuality(json.RawMessage(tc.raw)))
		})
	}
}

func TestTaskToDTOReportsQualityWithoutChangingExecutionStatus(t *testing.T) {
	task := &CollectTask{
		Status:    StatusSuccess,
		RawResult: datatypes.JSON(`{"raw":{"collectStatus":"partial_success","missingFields":["price"]}}`),
	}

	dto := taskToDTO(task)
	require.Equal(t, StatusSuccess, dto.Status)
	require.NotNil(t, dto.ResultQuality)
	require.Equal(t, CollectResultQualityPartial, dto.ResultQuality.Status)
	require.Equal(t, []string{"price"}, dto.ResultQuality.MissingFields)

	failed := taskToDTO(&CollectTask{Status: StatusFailed, RawResult: task.RawResult})
	require.Nil(t, failed.ResultQuality)
}

func TestBatchToDetailDTOIncludesPartialResultCount(t *testing.T) {
	batch := &CollectBatch{TotalCount: 4, SuccessCount: 3, Status: BatchStatusSuccess}
	dto := batchToDetailDTO(batch, BatchStatsDTO{PartialResultCount: 2})
	require.Equal(t, 2, dto.PartialResultCount)
	require.Equal(t, BatchStatusSuccess, dto.Status)

	encoded, err := json.Marshal(batchToDetailDTO(batch, BatchStatsDTO{}))
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "partialResultCount")
}

func TestCountPartialCollectorResultsCountsOnlySuccessfulTasks(t *testing.T) {
	tasks := []CollectTask{
		{Status: StatusSuccess, RawResult: datatypes.JSON(`{"raw":{"collectStatus":"partial_success"}}`)},
		{Status: StatusSuccess, RawResult: datatypes.JSON(`{"raw":{"qualityWarnings":["detail_images_missing"]}}`)},
		{Status: StatusSuccess, RawResult: datatypes.JSON(`{"raw":{}}`)},
		{Status: StatusFailed, RawResult: datatypes.JSON(`{"raw":{"collectStatus":"partial_success"}}`)},
	}
	require.Equal(t, 2, countPartialCollectorResults(tasks))
}
