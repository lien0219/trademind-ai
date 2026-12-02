package opslabels

import "testing"

func TestLocalizeCompatibilityPlaceholderReadinessIssue(t *testing.T) {
	issue := LocalizeReadinessIssue("sku.compatibility_placeholder", "error", "", "", "sku", "product_sku", "sku-1")
	if issue.Title != "商品规格尚未核实" {
		t.Fatalf("title=%q", issue.Title)
	}
	if issue.Message == "" || issue.Suggestion == "" {
		t.Fatalf("expected actionable localized details: %+v", issue)
	}
}
