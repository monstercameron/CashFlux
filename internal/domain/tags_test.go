// SPDX-License-Identifier: MIT

package domain_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestSystemTagsAndHelpers(t *testing.T) {
	want := []string{"needs-review", "reconciliation-checkpoint", "card-payment"}
	if got := domain.SystemTags(); !slices.Equal(got, want) {
		t.Fatalf("SystemTags() = %v, want %v", got, want)
	}
	for _, tag := range []string{"needs-review", " NEEDS-REVIEW ", "Reconciliation-Checkpoint", "card-payment"} {
		if !domain.IsSystemTag(tag) {
			t.Errorf("IsSystemTag(%q) = false, want true", tag)
		}
	}
	if domain.IsSystemTag("coffee") || domain.IsSystemTag("") {
		t.Error("ordinary or empty tag reported as system tag")
	}
	if got := domain.PersonTags([]string{"coffee", "needs-review", "reconciliation-checkpoint", "card-payment", "work"}); !slices.Equal(got, []string{"coffee", "work"}) {
		t.Errorf("PersonTags = %v, want [coffee work]", got)
	}
	if got := domain.PersonTags([]string{"needs-review"}); got != nil {
		t.Errorf("PersonTags(only system) = %v, want nil", got)
	}
	if got := domain.KeepSystemTags([]string{"needs-review", "old-tag"}, []string{"coffee", "card-payment"}); !slices.Equal(got, []string{"needs-review", "coffee"}) {
		t.Errorf("KeepSystemTags = %v, want [needs-review coffee]", got)
	}
}
