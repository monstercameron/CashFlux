// SPDX-License-Identifier: MIT

package dedupe

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestReorderSurvivorAndConflictingFields(t *testing.T) {
	chosen, others := ReorderSurvivor([]string{"a", "b", "c"}, "b")
	if chosen != "b" || !reflect.DeepEqual(others, []string{"a", "c"}) {
		t.Fatalf("ReorderSurvivor = (%q, %v), want (b, [a c])", chosen, others)
	}
	surv := domain.Transaction{ID: "a", CategoryID: "dining", Note: "Lunch"}
	other := domain.Transaction{ID: "b", CategoryID: "groceries", Note: "Dinner"}
	conflicts := ConflictingFields(surv, []domain.Transaction{other})
	if !reflect.DeepEqual(conflicts, []string{"category", "note"}) {
		t.Fatalf("ConflictingFields = %v, want [category note]", conflicts)
	}
}
