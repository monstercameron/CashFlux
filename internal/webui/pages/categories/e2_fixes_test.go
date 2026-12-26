// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
)

func TestCategoryUsedByWorkflowLinksToStudio(t *testing.T) {
	f := examples()
	f.record = func(d *categories.Details) {
		d.Uses = append(d.Uses, categories.Use{Kind: categories.UsedByWorkflow, ID: "wf-review", Name: "Monthly review"})
	}
	s := open(t, f, "/categories?open=groceries")
	s.WaitFor("workflow link", func() bool {
		return s.Find("link", "Monthly review") != nil
	})
	href, _ := s.Find("link", "Monthly review").Attr("href")
	if href != "/studio?open=wf-review&view=workflows" && href != "/studio?view=workflows&open=wf-review" {
		t.Fatalf("workflow href = %q, want /studio?view=workflows&open=wf-review", href)
	}
}
