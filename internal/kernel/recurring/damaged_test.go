// SPDX-License-Identifier: MIT

package recurring

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/unusable"
)

func TestDamagedRecurringOverflowAndNegativeKeep(t *testing.T) {
	maxItem := called("max", "Max", usd(math.MaxInt64), day(3, 20))
	minItem := called("min", "Min", usd(math.MinInt64), day(3, 20))
	f, api := setup(t, bill("gym", day(3, 15)), maxItem, minItem)
	f.Unreadable("negative keep is unusable")
	f.Store.Write(t, "appkv", bills.KeepKey, `{"Amount":-5000,"Currency":"USD"}`)

	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatalf("Page failed with damaged recurring/keep: %v", err)
	}
	if page.Opening.Keep.IsNegative() {
		t.Errorf("Page.Opening.Keep = %v, want non-negative", page.Opening.Keep)
	}
	if _, err := api.Review(t.Context()); err != nil {
		t.Fatalf("Review failed with damaged recurring: %v", err)
	}
	if _, err := api.Export(t.Context(), View{}); err != nil {
		t.Fatalf("Export failed with damaged recurring: %v", err)
	}
	wrong, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]unusable.Thing, error) {
		return unusable.Of(r, f.Clock.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	foundKeep := false
	for _, th := range wrong {
		if th.Kind == unusable.Saved && th.ID == bills.KeepKey {
			foundKeep = true
		}
	}
	if !foundKeep {
		t.Errorf("unusable.Of did not report negative KeepKey: %+v", wrong)
	}
}
