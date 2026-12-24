// SPDX-License-Identifier: MIT

package investments_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The old screen shows the figures of the page, and the sums it adds agree with them.
func TestOldPage(t *testing.T) {
	f, api := held(t)
	left := account("left", domain.TypeInvestment, usd(90000), on(2026, 1, 1))
	left.ExcludeFromNetWorth = true
	kerneltest.Seed(t, f, kernel.Accounts, left)
	kerneltest.Seed(t, f, kernel.Holdings, holding("f", "left", 1, 100, 50000))
	view := investments.View{Months: 12, Adjustment: corrected}
	old := investments.NewOld(f.Kernel)
	got, err := old.OldPage(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if want := page(t, api, view); !reflect.DeepEqual(got.Page, want) {
		t.Errorf("got  %+v\nwant %+v", got.Page, want)
	}
	if got.Invested.Amount != usd(174000) || got.Cash.Amount != usd(76700) || got.Total.Amount != usd(250700) {
		t.Errorf("%v invested and %v beside it", got.Invested, got.Cash)
	}
	if got.Cost.Amount != usd(150000) || got.Percent == nil || *got.Percent != 1333 {
		t.Errorf("cost %v, gain in percent %v", got.Cost, got.Percent)
	}
	tenths := map[string]int64{"a": 575, "d": 287, "b": 115, "e": 23}
	prices, err := api.Prices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, h := range got.Holdings {
		order = append(order, h.ID)
		want, counts := tenths[h.ID]
		if counts != (h.Tenths != nil) || counts && *h.Tenths != want {
			t.Errorf("%s has %v tenths of a percent, want %d", h.ID, h.Tenths, want)
		}
		if !slices.ContainsFunc(prices.Rows, func(q investments.Quote) bool {
			return reflect.DeepEqual(q, h.Quote) && slices.Contains(q.HoldingIDs, h.ID)
		}) {
			t.Errorf("%s has the price %+v, which is not on the list", h.ID, h.Quote)
		}
		if alone := open(t, api, h.ID); !reflect.DeepEqual(alone, h.Holding) {
			t.Errorf("%s: %+v, alone %+v", h.ID, h.Holding, alone)
		}
	}
	if !slices.Equal(order[:4], []string{"a", "d", "b", "e"}) || len(order) != 6 {
		t.Errorf("order %v", order)
	}
	if parts := got.ByType.Parts; len(parts) != 2 || parts[0].Percent != 69 || parts[1].Kind != investments.Uninvested || parts[1].Percent != 31 {
		t.Errorf("by type %+v", got.ByType)
	}
}

func TestOldCharts(t *testing.T) {
	f, api := invested(t)
	view := investments.View{Months: 12, Adjustment: corrected}
	got, err := investments.NewOld(f.Kernel).OldCharts(t.Context(), view, []string{"broker"}, []string{"pension", "broker", "checking"}, []string{"checking"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	all := page(t, api, view)
	view.AccountID = "broker"
	one := page(t, api, view)
	want := []investments.OldChart{{Points: one.Points, Result: one.Result}, {Points: all.Points, Result: all.Result}, {}, {}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestOldWithoutFigures(t *testing.T) {
	f, _ := empty(t)
	old := investments.NewOld(f.Kernel)
	if got, err := old.OldPage(t.Context(), investments.View{}); err != nil || !got.Empty || got.Holdings != nil || got.ByType != nil {
		t.Errorf("%+v, %v", got, err)
	}
	wrong := investments.View{Months: 7}
	_, err := old.OldPage(t.Context(), wrong)
	refuses(t, err, "months view")
	_, err = old.OldCharts(t.Context(), wrong)
	refuses(t, err, "months view")

	f.Broken("a transaction in another currency than its account", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(5000), on(2026, 1, 1)))
	if got, err := old.OldPage(t.Context(), investments.View{}); err != nil || got.ByType != nil || got.Percent != nil || !got.Invested.Amount.IsZero() {
		t.Errorf("%+v, %v", got, err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, entry("odd", "broker", on(2026, 2, 1), eur(5)))
	_, err = old.OldPage(t.Context(), investments.View{})
	refuses(t, err, "accounts balance")
	_, err = old.OldCharts(t.Context(), investments.View{}, []string{"broker"})
	refuses(t, err, "accounts balance")
}
