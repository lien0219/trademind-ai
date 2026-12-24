package collect

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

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

func TestTaskQualityFilterMatchesDTOBeforePagination(t *testing.T) {
	db := openCollectRecoveryTestDB(t)
	batch := uuid.New()
	cases := []string{`{}`, `{"raw":{"collectStatus":"success"}}`, `{"raw":{"collectStatus":"success","completeness":0.8}}`,
		`{"raw":{"collectStatus":"complete","warnings":["  "]}}`, `{"raw":{"qualityWarnings":["low"]}}`,
		`{"raw":{"accessReport":{"missingFields":["Sku","skus"]}}}`, `{"raw":{"missingFields":["SKUS"]}}`,
		`{"raw":{"collectStatus":"success","missingFields":"broken"}}`,
		`{"raw":{"missingFields":["skus",7]}}`,
		`{"raw":{"collectStatus":"success","accessReport":{"missingFields":["skus"],"warnings":[true]}}}`, `{"raw":{"collectStatus":"partial_success"}}`}
	expected := map[string]int64{}
	for _, raw := range cases {
		task := CollectTask{TenantID: 41, BatchID: &batch, Status: StatusSuccess, RawResult: datatypes.JSON(raw)}
		require.NoError(t, db.Create(&task).Error)
		expected[taskToDTO(&task).ResultQuality.Status]++
	}
	for _, task := range []CollectTask{{TenantID: 42, BatchID: &batch, Status: StatusSuccess}, {TenantID: 41, BatchID: &batch, Status: StatusFailed}, {TenantID: 41, Status: StatusSuccess}} {
		require.NoError(t, db.Create(&task).Error)
	}
	for quality, want := range expected {
		tx, err := filterResultQuality(db.Model(&CollectTask{}).Where("tenant_id = ? AND batch_id = ?", 41, batch), ListQuery{Quality: quality})
		require.NoError(t, err)
		var count int64
		require.NoError(t, tx.Count(&count).Error)
		require.Equal(t, want, count, quality)
		var rows []CollectTask
		require.NoError(t, tx.Limit(1).Find(&rows).Error)
		require.Len(t, rows, 1)
		require.Equal(t, quality, taskToDTO(&rows[0]).ResultQuality.Status)
	}
	tx, err := filterResultQuality(db.Model(&CollectTask{}), ListQuery{MissingField: "skus"})
	require.NoError(t, err)
	var count int64
	require.NoError(t, tx.Count(&count).Error)
	require.Equal(t, int64(2), count)
	_, err = filterResultQuality(db, ListQuery{Quality: "success"})
	require.ErrorIs(t, err, errQualityFilter)
	_, err = filterResultQuality(db, ListQuery{MissingField: "other"})
	require.ErrorIs(t, err, errQualityFilter)
}
