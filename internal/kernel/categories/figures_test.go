// SPDX-License-Identifier: MIT

package categories

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// That totals add up as proved is tested in apphost, which may read the numbers of the proof.
func TestATotalThatIsTooLargeIsAnError(t *testing.T) {
	f := &figures{books: &books{}, own: map[string]*sum{"a": {amount: math.MaxInt64}, "b": {amount: 1}}}
	f.nest([]domain.Category{{ID: "a", Name: "A"}, {ID: "b", Name: "B", ParentID: "a"}})
	if _, err := f.total("a"); err == nil {
		t.Error("it wrapped around")
	}
	s := &sum{amount: 1}
	if err := s.add(math.MaxInt64, nil); err == nil || s.amount != 1 {
		t.Errorf("got %d, %v", s.amount, err)
	}
	if err := (&viewed{figures: f}).read(&Category{}, &sum{amount: math.MinInt64, count: 1}, nil); err == nil {
		t.Error("an amount without a positive counterpart was accepted")
	}
}
