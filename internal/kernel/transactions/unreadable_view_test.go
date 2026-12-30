// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestUnreadableView checks that one corrupted saved view is skipped instead of closing Page or
// SavedAnswers (leaving valid views accessible and stored data untouched).
func TestUnreadableView(t *testing.T) {
	f, api := household(t)
	f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", `{"v":"{\"id\":\"v\",\"name\":\"Bad\",\"view\":{\"accounts\":\"x\"}}","ok":"{\"id\":\"ok\",\"name\":\"Good\",\"view\":{\"search\":\"whole\"}}"}`)
	p, err := api.Page(t.Context(), transactions.View{})
	if err != nil {
		t.Fatalf("Page failed: %v", err)
	}
	if len(p.Views) != 1 || p.Views[0].ID != "ok" {
		t.Errorf("Page.Views = %+v, want only [ok]", p.Views)
	}
	answers, err := api.SavedAnswers(t.Context(), []string{"v", "ok"}, "")
	if err != nil {
		t.Fatalf("SavedAnswers failed: %v", err)
	}
	if _, hasOK := answers["ok"]; !hasOK || len(answers) != 1 {
		t.Errorf("SavedAnswers = %+v, want only [ok]", answers)
	}
}
