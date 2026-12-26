// SPDX-License-Identifier: MIT

package reports_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
)

func tax(t *testing.T, api reports.API, year int) reports.Tax {
	t.Helper()
	return must[reports.Tax](t)(api.Tax(t.Context(), year))
}

func some[T any](v T) *T { return &v }

func TestDeductible(t *testing.T) {
	f, api := household(t)
	yen(t, f, on(3, 13))
	kerneltest.Seed(t, f, kernel.Transactions, paid("chair", on(1, 20), -7000, "office"), paid("chair-back", on(3, 20), 1000, ""))
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "chairs", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"chair", "chair-back"}})
	got := tax(t, api, 0)
	if got.Deductible.Amount != usd(8500) || !got.Deductible.Complete() || len(got.Lines) != 2 || !got.CanEdit || !got.Today.Equal(on(3, 18)) {
		t.Fatalf("deductible: %+v", got)
	}
	office, gifts := got.Lines[0], got.Lines[1]
	if office.Key != "18" || office.Code != "18" || office.Total != usd(8000) || office.Categories[0].Name != "Office" ||
		gifts.Key != "" || gifts.Code != "" || gifts.Total != usd(500) {
		t.Errorf("lines: %+v", got.Lines)
	}
	if got.Sales != nil || got.Estimate != nil || got.NoRules || len(got.DueDays) != 4 || !got.DueDays[0].Equal(on(4, 15)) {
		t.Errorf("rest: %+v", got)
	}
	if want := []reports.Choice{{ID: "gigs", Name: "Gigs"}, {ID: "salary", Name: "Salary"}}; !slices.Equal(got.Income, want) {
		t.Errorf("income: %+v", got.Income)
	}
	food := domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense, Deductible: true}
	kerneltest.Seed(t, f, kernel.Categories, food)
	if got := tax(t, api, 2026); !slices.Equal(got.Deductible.Missing, []string{"JPY"}) {
		t.Errorf("without a rate: %+v", got.Deductible)
	}
	if got := file(t, api, march, reports.FileRequest{Kind: reports.DeductionsFile}); got !=
		"line,category,amount,currency,days\n18,Office,80.00,USD,2026-01-01/2026-03-18\n,Food,130.00,USD,2026-01-01/2026-03-18\n,Gifts,5.00,USD,2026-01-01/2026-03-18\n" {
		t.Errorf("file:\n%s", got)
	}
}

func TestEstimate(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, paid("gig", on(3, 9), 1_000_000, "gigs"))
	edit := reports.TaxEdit{TaxDraft: reports.TaxDraft{
		Year: 2026, IncomeCategoryIDs: []string{"gigs"}, Rate: some(2500), LastTax: some(usd(100_000)), LastIncome: some(usd(15_000_001)),
		Sent: [4]*money.Money{some(usd(10_000))},
	}, Stamp: tax(t, api, 0).Stamp}
	must[kernel.Receipt](t)(api.EditTax(t.Context(), edit))
	got := tax(t, api, 0)
	if !reflect.DeepEqual(got.Draft, edit.TaxDraft) || got.Stamp == edit.Stamp {
		t.Errorf("draft: %+v", got.Draft)
	}
	// 10,010 less 25 in 77 of 365 days, at 25%.
	e := got.Estimate
	if e == nil || e.Income != usd(1_001_000) || e.Deductions != usd(2500) || e.YearTax != usd(1_183_287) || *e.Safe != usd(110_000) ||
		e.SafePercent != 110 || e.Sent != usd(10_000) || e.Due != usd(17_500) || !e.DueDay.Equal(on(4, 15)) || e.Missing != nil {
		t.Fatalf("estimate: %+v", e)
	}
	if _, err := api.EditTax(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old form: %v", err)
	}
	edit.Stamp, edit.LastTax, edit.Sent[1] = got.Stamp, nil, some(usd(10_000_000))
	must[kernel.Receipt](t)(api.EditTax(t.Context(), edit))
	if e := tax(t, api, 0).Estimate; e.Safe != nil || e.Due != usd(0) {
		t.Errorf("more was sent: %+v", e)
	}
	if got := tax(t, api, 2025); got.Draft.Rate != nil || got.NoRules || got.Estimate != nil {
		t.Errorf("another year: %+v", got.Draft)
	}
}

func TestTaxAfterTheCurrencyChanged(t *testing.T) {
	f, api := household(t)
	value(t, f, kernel.SettingValues, "cashflux:taxes",
		`{"2026":{"incomeCategoryIds":["gigs"],"rate":2500,"lastTax":{"minor":5000,"currency":"EUR"},"lastIncome":{"minor":5,"currency":"JPY"},"sent":[null,null,null,null]}}`)
	if e := tax(t, api, 0).Estimate; *e.Safe != usd(10_000) || !slices.Equal(e.Missing, []string{"JPY"}) {
		t.Errorf("estimate: %+v", e)
	}
}

func TestTaxRefusals(t *testing.T) {
	f, api := household(t)
	stamp := tax(t, api, 0).Stamp
	_, err := api.EditTax(t.Context(), reports.TaxEdit{Stamp: stamp, TaxDraft: reports.TaxDraft{
		Year: 2026, IncomeCategoryIDs: []string{"food", "gone"}, Rate: some(10_000), LastTax: some(usd(-1)), Sent: [4]*money.Money{nil, some(money.New(5, "EUR"))},
	}})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatal(err)
	}
	var problems []string
	for _, p := range invalid.Problems {
		problems = append(problems, p.Field+" "+p.Code)
	}
	if want := []string{"rate " + reports.ProblemRate, "lastTax " + reports.ProblemAmount, "sent.1 " + reports.ProblemAmount, "incomeCategoryIds " + reports.ProblemCategory}; !slices.Equal(problems, want) {
		t.Errorf("problems: %q", problems)
	}
	for _, year := range []int{1999, 2027} {
		if got := tax(t, api, year); !got.NoRules || got.DueDays != nil || got.Estimate != nil {
			t.Errorf("%d: %+v", year, got)
		}
		if _, err := api.EditTax(t.Context(), reports.TaxEdit{TaxDraft: reports.TaxDraft{Year: year}}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("%d: %v", year, err)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.EditTax(t.Context(), reports.TaxEdit{Stamp: stamp, TaxDraft: reports.TaxDraft{Year: 2026}}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	if tax(t, api, 0).CanEdit {
		t.Error("a viewer can edit")
	}
	_, euros := empty(t, "EUR")
	if !tax(t, euros, 0).NoRules {
		t.Error("the rules are in dollars")
	}
}

func TestEarlierTaxPlan(t *testing.T) {
	f, api := household(t)
	value(t, f, kernel.SettingValues, "cashflux:tax-plan", `{"effectiveRatePct":22.5,"priorYearTaxMinor":800,"priorYearIncomeMinor":0,"paidToDateMinor":50}`)
	want := reports.TaxDraft{Year: 2026, Rate: some(2250), LastTax: some(usd(800)), Sent: [4]*money.Money{some(usd(50))}}
	if got := tax(t, api, 0).Draft; !reflect.DeepEqual(got, want) {
		t.Errorf("draft: %+v", got)
	}
	if got := tax(t, api, 2025).Draft; !reflect.DeepEqual(got, reports.TaxDraft{Year: 2025}) {
		t.Errorf("the year before: %+v", got)
	}
	value(t, f, kernel.SettingValues, "cashflux:tax-plan", `{"effectiveRatePct":100}`)
	if got := tax(t, api, 0).Draft; got.Rate != nil {
		t.Errorf("100%% is no rate: %+v", got)
	}
}

func TestSales(t *testing.T) {
	f, api := household(t)
	sale := func(id, account string, date time.Time, short, long int64) domain.RealizedSale {
		return domain.RealizedSale{ID: id, AccountID: account, Name: id, Date: date, GainMinor: short + long, ShortTermGainMinor: short, LongTermGainMinor: long}
	}
	in := func(s domain.RealizedSale, code string) domain.RealizedSale { s.Currency = code; return s }
	free := sale("free", "checking", on(2, 20), 0, 0)
	free.ProceedsMinor, free.CostUnknown = 90_000, true
	undated := sale("both", "checking", on(2, 1), 0, -500_000) // Of the shares without a day of purchase only the whole gain is known.
	undated.GainMinor = -499_000
	kerneltest.Seed(t, f, kernel.RealizedSales,
		undated, in(sale("euros", "checking", on(3, 1), -500, 0), "EUR"), in(sale("yen", "yen", on(3, 2), 0, 7), "JPY"),
		free, sale("old euros", "euro", on(1, 9), 800, 0),
		sale("even", "checking", on(1, 5), 0, 0), sale("last year", "checking", time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), 5, 5))
	s := tax(t, api, 0).Sales
	if s == nil || s.LongGain != usd(-500_000) || s.ShortGain != usd(0) || !slices.Equal(s.Missing, []string{"JPY"}) ||
		*s.LossNow != usd(300_000) || *s.LossLater != usd(200_000) {
		t.Fatalf("sales: %+v", s)
	}
	if want := []reports.LeftOut{{ID: "free", Name: "free", Day: on(2, 20), Why: reports.CostUnknown}, {ID: "old euros", Name: "old euros", Day: on(1, 9), Why: reports.CurrencyUnclear}}; s.Unknown != 1 || !slices.Equal(s.LeftOut, want) {
		t.Errorf("left out: %d, %+v", s.Unknown, s.LeftOut)
	}
	names := func(sales []reports.Sale) (out []string) {
		for _, sale := range sales {
			out = append(out, sale.Name+" "+sale.Gain.String())
		}
		return out
	}
	if long, short := names(s.Long), names(s.Short); !slices.Equal(long, []string{"yen " + money.New(7, "JPY").String(), "both " + usd(-500_000).String()}) ||
		!slices.Equal(short, []string{"euros " + usd(-1000).String(), "both " + usd(1000).String(), "even " + usd(0).String()}) {
		t.Errorf("long %q, short %q", long, short)
	}
	const days = "2026-01-01/2026-03-18"
	if got, want := file(t, api, march, reports.FileRequest{Kind: reports.SalesFile, Year: 2026}), "day,name,held,gain,currency,days\n"+
		"2026-03-02,yen,long,7,JPY,"+days+"\n2026-02-01,both,long,-5000.00,USD,"+days+"\n2026-03-01,euros,short,-10.00,USD,"+days+
		"\n2026-02-01,both,short,10.00,USD,"+days+"\n2026-01-05,even,short,0.00,USD,"+days+
		"\n2026-02-20,free,,,,"+days+"\n2026-01-09,old euros,,,,"+days+"\n"; got != want {
		t.Errorf("file:\n%s", got)
	}
	undatedFlag := sale("undated", "checking", on(2, 10), 5000, 0)
	undatedFlag.UndatedGainMinor = 5000
	kerneltest.Seed(t, f, kernel.RealizedSales, undatedFlag)
	var sawUndated bool
	for _, one := range tax(t, api, 0).Sales.Short {
		if one.ID == "undated" {
			sawUndated = one.Undated
		}
	}
	if !sawUndated {
		t.Errorf("expected undated sale to set Undated=true")
	}
	_, none := household(t)
	if got := file(t, none, march, reports.FileRequest{Kind: reports.SalesFile}); got != "day,name,held,gain,currency,days\n" {
		t.Errorf("no sales:\n%s", got)
	}
}
