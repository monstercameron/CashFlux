// SPDX-License-Identifier: MIT

package apphost_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// changedBefore is a household that counted in one currency when it entered everything, and that an earlier version let
// change to another one without a trace: no record names its currency, and no table of past rates says what it was.
// Everything is in the first currency. unit is one whole of it in its smallest units.
func changedBefore(t *testing.T, from, to string) (e *mcEnv, unit int64) {
	t.Helper()
	e, unit = newMC(t, mcDay(2026, 12, 20), false), mcDec[from]
	bare := func(whole int64) money.Money { return money.Money{Amount: whole * unit} }
	shared := domain.ScopeShared
	account := func(id string, kind domain.AccountType) domain.Account {
		return domain.Account{ID: id, Name: "Acct " + id, OwnerID: domain.GroupOwnerID, Scope: shared, Class: domain.ClassAsset, Type: kind, Currency: from, OpeningBalance: money.New(5000*unit, from)}
	}
	holding := domain.Holding{ID: "h", AccountID: "broker", Name: "Fund", Shares: 10, CostBasisMinor: 1000 * unit, CurrentPriceMinorPerShare: 150 * unit,
		Lots: []domain.Lot{{ID: "a", Date: mcDay(2022, 5, 1), Shares: 4, CostBasisMinor: 300 * unit}, {ID: "b", Date: mcDay(2026, 5, 1), Shares: 6, CostBasisMinor: 700 * unit}}}
	var sales []domain.RealizedSale
	for i, year := range []int{2024, 2025} { // two past tax years
		closed := holding
		closed.ID = fmt.Sprint("gone", i)
		sales = append(sales, domain.RealizedSale{ID: fmt.Sprint("s", i), AccountID: "broker", HoldingID: closed.ID, Name: "Old fund", Shares: 10, Date: mcDay(year, 4, 2), Method: "fifo",
			ProceedsMinor: 1400 * unit, BasisMinor: 1000 * unit, GainMinor: 400 * unit, LongTermGainMinor: 300 * unit, ShortTermGainMinor: 100 * unit,
			SaleDetails: domain.SaleDetails{Closed: &closed, Used: []domain.SoldLot{{LotID: "a", Shares: 400_000_000, BasisMinor: 300 * unit, ProceedsMinor: 560 * unit}, {LotID: "b", Shares: 600_000_000, BasisMinor: 700 * unit, ProceedsMinor: 840 * unit}}}})
	}
	worth, err := money.NewRate(mcWorth[from], mcWorth[to])
	e.must(err)
	ds := store.Dataset{
		Members:    []domain.Member{{ID: "me", Name: "Me", IsDefault: true, Role: domain.RoleOwner}},
		Accounts:   []domain.Account{account("broker", domain.TypeInvestment), account("bank", domain.TypeChecking)},
		Categories: []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}, {ID: "div", Name: "Dividends", Kind: domain.KindIncome}},
		Holdings:   []domain.Holding{holding}, RealizedSales: sales,
		Transactions: []domain.Transaction{{ID: "dividend", AccountID: "broker", HoldingID: "h", Date: mcDay(2025, 6, 1), Desc: "Dividend", CategoryID: "div", Amount: bare(30)}},
		Budgets:      []domain.Budget{{ID: "food", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: shared, Period: domain.PeriodMonthly, Limit: bare(500), LimitHistory: map[string]int64{"2026-01-01": 400 * unit}}},
		Recurring:    []domain.Recurring{{ID: "gym", Label: "Gym", Amount: bare(-40), AccountID: "bank", Cadence: domain.CadenceMonthly, NextDue: mcDay(2027, 1, 5)}},
		Earmarks:     []domain.Earmark{{ID: "move", DestinationID: "bank", DestinationKind: domain.EarmarkKindAccount, Amount: bare(70)}},
		KV:           map[string]string{mainmoney.TemplatesKey: fmt.Sprintf(`{"items":[{"id":"t","name":"Lunch","amountMinor":%d,"new":true}]}`, 12*unit)},
		Settings:     store.Settings{BaseCurrency: to, FXRates: map[string]money.Rate{from: worth}},
	}
	raw, err := store.Export(ds)
	e.must(err)
	e.must(e.app.ImportJSON(raw))
	return e, unit
}

// The person sees what each answer makes of the amounts, finds the right one, and everything is as it was entered: also
// the sales of past tax years. Each answer can be undone and put back exactly.
func TestBooksThatChangedTheirCurrencyWithoutATrace(t *testing.T) {
	for _, way := range [][2]string{{"USD", "JPY"}, {"JPY", "KWD"}, {"USD", "KWD"}, {"KWD", "JPY"}, {"JPY", "USD"}, {"USD", "EUR"}} {
		from, to := way[0], way[1]
		t.Run(from+" to "+to, func(t *testing.T) {
			e, unit := changedBefore(t, from, to)
			page, err := e.host.Investments.Page(e.ctx, investments.View{})
			e.must(err)
			if len(page.Unclear) != 1 {
				t.Fatalf("it asks %+v", page.Unclear)
			}
			of := func(whole int64) *money.Money { m := money.New(whole*unit, from); return &m }
			same := func(got, want *money.Money) bool { return got != nil && *got == *want }
			right := slices.IndexFunc(page.Unclear[0].Readings, func(r investments.Reading) bool {
				return r.Currency == from && r.Likely && same(r.Cost, of(1000)) && same(r.Value, of(1500)) && same(r.Received, of(2800)) && same(r.Gain, of(800))
			})
			if right < 0 {
				t.Fatalf("the right answer is not among %+v", page.Unclear[0].Readings[:4])
			}
			offered := map[string]bool{}
			for _, r := range page.Unclear[0].Readings {
				offered[r.Currency] = true
			}
			if len(offered) != len(currency.Codes()) {
				t.Errorf("%d currencies can be chosen, want all %d", len(offered), len(currency.Codes()))
			}
			e.exact("say it", func() (kernel.Receipt, error) {
				return e.host.Investments.SetCurrency(e.ctx, "broker", page.Unclear[0].Readings[right].Answer)
			})
			h, err := e.host.Investments.Holding(e.ctx, "h")
			e.must(err)
			if h.Unclear || !same(h.Cost, of(1000)) || !same(h.Value, of(1500)) || h.Purchases[1].Paid != *of(300) || h.Paid.Year.Currency != from {
				t.Errorf("the holding is %+v, purchases %+v", h.Row, h.Purchases)
			}
			long, _ := mcConv(300*unit, from, to)
			gain, _ := mcConv(400*unit, from, to)
			for _, year := range []int{2024, 2025} {
				tax, err := e.host.Reports.Tax(e.ctx, year)
				e.must(err)
				if tax.Sales == nil || tax.Sales.LongGain != money.New(long, to) || tax.Sales.ShortGain != money.New(gain-long, to) || len(tax.Sales.LeftOut) != 0 {
					t.Errorf("taxes of %d: %+v, want %d and %d %s", year, tax.Sales, long, gain-long, to)
				}
			}
			e.exact("take a sale back", func() (kernel.Receipt, error) { return e.host.Investments.TakeBack(e.ctx, "s0") })
			if h, err = e.host.Investments.Holding(e.ctx, "gone0"); err != nil || !same(h.Cost, of(1000)) {
				t.Errorf("it came back as %+v, %v", h.Row, err)
			}
			e.otherAmounts(from, unit)
			e.integrity("answered")
		})
	}
}

// otherAmounts answers the question about the budget, the bill, the transfer and the template.
func (e *mcEnv) otherAmounts(from string, unit int64) {
	e.Helper()
	all, err := e.host.Settings.Assumed(e.ctx)
	e.must(err)
	want := []money.Money{money.New(500*unit, from), money.New(-40*unit, from), money.New(70*unit, from), money.New(12*unit, from)}
	right := slices.IndexFunc(all.Readings, func(r settings.AssumedReading) bool { return r.Likely && slices.Equal(r.Amounts, want) })
	if len(all.Amounts) != 4 || right < 0 {
		e.Fatalf("it asks about %+v; the right answer is not there", all.Amounts)
	}
	alerts, err := e.host.Settings.Page(e.ctx)
	e.must(err)
	if !slices.ContainsFunc(alerts.Alerts, func(a settings.Alert) bool { return a.Kind == settings.AboutAssumed && a.Count == 4 }) {
		e.Errorf("Settings does not say so: %+v", alerts.Alerts)
	}
	e.exact("say it for the others", func() (kernel.Receipt, error) {
		return e.host.Settings.NameAssumed(e.ctx, all.Readings[right].Answer, all.Stamp)
	})
	ds, err := e.app.Store().Snapshot()
	e.must(err)
	var saved struct {
		Items []domain.TxnTemplate `json:"items"`
	}
	e.must(json.Unmarshal([]byte(ds.KV[mainmoney.TemplatesKey]), &saved))
	got := []money.Money{ds.Budgets[0].Limit, ds.Recurring[0].Amount, ds.Earmarks[0].Amount, money.New(saved.Items[0].AmountMinor, saved.Items[0].Currency)}
	if !slices.Equal(got, want) || ds.Budgets[0].LimitHistory["2026-01-01"] != 400*unit {
		e.Errorf("the amounts are %v, want %v; the budget had %v", got, want, ds.Budgets[0].LimitHistory)
	}
	if again, err := e.host.Settings.Assumed(e.ctx); err != nil || len(again.Amounts) != 0 {
		e.Errorf("it asks again: %+v, %v", again.Amounts, err)
	}
}
