// SPDX-License-Identifier: MIT

package categories_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
)

func TestAddCategoryRejectsOverlongName(t *testing.T) {
	_, api := household(t)
	long := strings.Repeat("a", 121)
	_, err := api.Add(t.Context(), categories.Draft{ID: "too-long", Name: long, Kind: categories.Spending})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != "categories.problem.nameTooLong" || !reflect.DeepEqual(invalid.Problems[0].Args, []any{120}) {
		t.Fatalf("got %v, want categories.problem.nameTooLong [120]", err)
	}

	exact := strings.Repeat("a", 120)
	if _, err := api.Add(t.Context(), categories.Draft{ID: "max-ok", Name: exact, Kind: categories.Spending}); err != nil {
		t.Fatalf("120-rune name should succeed: %v", err)
	}
}
