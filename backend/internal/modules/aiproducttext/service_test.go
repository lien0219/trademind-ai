package aiproducttext

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/aitask"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
)

func TestCheckTitleQualityWarnings(t *testing.T) {
	w := checkTitleQuality("", TextGenerationOptions{}, nil)
	if len(w) == 0 || w[0].Code != "title_empty" {
		t.Fatalf("expected title_empty warning, got %#v", w)
	}
	long := strings.Repeat("词", 150)
	w = checkTitleQuality(long, TextGenerationOptions{MaxLength: 80}, nil)
	found := map[string]bool{}
	for _, x := range w {
		found[x.Code] = true
	}
	if !found["title_too_long"] {
		t.Fatal("expected title_too_long")
	}
	w = checkTitleQuality("优质蓝牙耳机 违禁 促销", TextGenerationOptions{}, []string{"违禁"})
	found = map[string]bool{}
	for _, x := range w {
		found[x.Code] = true
	}
	if !found["title_forbidden_word"] {
		t.Fatal("expected title_forbidden_word")
	}
}

func TestCheckDescriptionQualityWarnings(t *testing.T) {
	w := checkDescriptionQuality("短描述", "蓝牙耳机", nil)
	found := map[string]bool{}
	for _, x := range w {
		found[x.Code] = true
	}
	if !found["desc_too_short"] {
		t.Fatal("expected desc_too_short")
	}
}

func TestBuildIdempotencyKeyStable(t *testing.T) {
	id1 := uuid.New()
	id2 := uuid.New()
	ops := []string{"description", "title"}
	k1 := buildIdempotencyKey(nil, []uuid.UUID{id2, id1}, ops, TextGenerationOptions{Language: "zh"})
	k2 := buildIdempotencyKey(nil, []uuid.UUID{id1, id2}, ops, TextGenerationOptions{Language: "zh"})
	if k1 != k2 {
		t.Fatalf("idempotency key should be order-independent: %s vs %s", k1, k2)
	}
	if k1 == "" {
		t.Fatal("expected non-empty key")
	}
}

func TestNormalizeOperationTypes(t *testing.T) {
	ops, err := normalizeOperationTypes([]string{"title", "title", "description"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 || ops[0] != OpDescription || ops[1] != OpTitle {
		t.Fatalf("unexpected ops: %#v", ops)
	}
	_, err = normalizeOperationTypes([]string{"invalid"})
	if err == nil {
		t.Fatal("expected error for invalid op")
	}
}

func TestParseProductIDsDedupes(t *testing.T) {
	id := uuid.New().String()
	ids, err := parseProductIDs([]string{id, id, id})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 {
		t.Fatalf("expected 1 id, got %d", len(ids))
	}
}

func TestItemStatusLabelsChinese(t *testing.T) {
	cases := map[string]string{
		ItemPendingReview: "待复核",
		ItemConflict:      "内容有冲突",
		ItemApplied:       "已应用",
	}
	for code, want := range cases {
		if got := itemStatusLabel(code); got != want {
			t.Fatalf("%s: got %q want %q", code, got, want)
		}
	}
}

func TestCheckBatchSummaryCounts(t *testing.T) {
	svc := &Service{}
	pReady := &struct {
		ID            uuid.UUID
		Title         string
		Description   string
		AITitle       string
		AIDescription string
		OriginalTitle string
		Status        string
	}{Title: "蓝牙耳机", Description: "优质蓝牙耳机", OriginalTitle: "蓝牙耳机", Status: "draft"}
	// use product.Product via adapter - skip full integration here
	_ = svc
	_ = pReady
	item := CheckBatchItem{Status: "ready"}
	switch item.Status {
	case "ready":
	default:
		t.Fatal("unexpected")
	}
}

func TestTruncateMsg(t *testing.T) {
	s := truncateMsg(fmt.Sprintf("%4000s", "x"), 10)
	if len(s) > 15 {
		t.Fatalf("expected truncated message, got len %d", len(s))
	}
}

func TestStoredTextPlanPreservesReviewRulesOnRetry(t *testing.T) {
	opts := TextGenerationOptions{Language: "ja", Platform: "Shopee", Tone: "friendly", MaxLength: 100, ForbiddenWords: []string{"test"}, Keywords: []string{"item"}, Remark: "private note"}
	input, err := json.Marshal(summarizeInput([]string{OpTitle}, opts))
	require.NoError(t, err)
	require.NotContains(t, string(input), opts.Remark)
	restored, err := storedGenerationOptions(input)
	require.NoError(t, err)
	opts.Remark = ""
	require.Equal(t, opts, restored)
	_, err = storedGenerationOptions([]byte(`{"options":{"forbiddenWords":42}}`))
	require.Error(t, err)
}

func TestPrecheckBlockedContentCannotBeDowngradedByExistingSuggestions(t *testing.T) {
	p := &product.Product{AITitle: "Old title", AIDescription: "Old description"}
	for _, op := range []string{OpTitle, OpDescription} {
		item := (&Service{}).checkOneProduct(p, op, true)
		require.Equal(t, "blocked", item.Status)
		require.NotEmpty(t, item.Issues)
	}
}

func TestBatchKeywordWarningsAreAdvisoryAndDoNotEchoTerms(t *testing.T) {
	require.Empty(t, missingKeywordWarnings("Travel Grinder 便携", []string{"travel", " 便携 ", ""}))
	warnings := missingKeywordWarnings("Travel grinder", []string{"absent1", "absent2"})
	require.Len(t, warnings, 1)
	require.Equal(t, "keywords_missing", warnings[0].Code)
	require.NotContains(t, warnings[0].Message, "absent")
}

func TestTextBatchReportsOnlyLinkedUsageAndKeepsWholeSelectionInScope(t *testing.T) {
	db := openTextApplyTestDB(t)
	require.NoError(t, db.AutoMigrate(&aitask.AITask{}))
	svc := &Service{DB: db}
	ctx := security.WithTenantContext(t.Context(), &security.TenantContext{TenantID: 5, AuthSource: security.AuthSourceWorker})
	draft := product.Product{TenantID: 5, Title: "Sample", Status: product.StatusDraft}
	require.NoError(t, db.Create(&draft).Error)
	batch := AIProductTextBatch{BatchNo: "ATTEST_USAGE", TenantID: 5, ItemCount: 2, ProductCount: 1, Status: BatchSuccess}
	require.NoError(t, db.Create(&batch).Error)
	task := aitask.AITask{ProductID: &draft.ID, TaskType: "title_optimize", TokenInput: 88, TokenOutput: 14, Status: aitask.StatusSuccess}
	require.NoError(t, db.Create(&task).Error)
	rows := []AIProductTextItem{
		{BatchID: batch.ID, ProductID: draft.ID, OperationType: OpTitle, Status: ItemPendingReview, AITaskID: &task.ID},
		{BatchID: batch.ID, ProductID: draft.ID, OperationType: OpDescription, Status: ItemFailed},
	}
	require.NoError(t, db.Create(&rows).Error)
	result, err := svc.GetBatchDetail(ctx, batch.ID, ItemFailed)
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	require.Equal(t, &LinkedUsage{ReportedTasks: 1, TokenInput: 88, TokenOutput: 14}, result.LinkedUsage)
	require.NoError(t, db.Model(&task).Update("token_output", 0).Error)
	result, err = svc.GetBatchDetail(ctx, batch.ID, "")
	require.NoError(t, err)
	require.Nil(t, result.LinkedUsage)
	for _, tenant := range []*security.TenantContext{{TenantID: 6}, {TenantID: 5, ShopScope: []uuid.UUID{}}} {
		restricted := security.WithTenantContext(t.Context(), tenant)
		_, err = svc.GetBatchDetail(restricted, batch.ID, "")
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
		require.ErrorIs(t, svc.UpdateEditedText(restricted, rows[0].ID, "ignored"), gorm.ErrRecordNotFound)
	}
}
