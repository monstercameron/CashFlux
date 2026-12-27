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
	// Unrated deductible spending (JPY) must appear in the CSV as a noRate row so the export never hides missing rates.
	if got := file(t, api, march, reports.FileRequest{Kind: reports.DeductionsFile}); got !=
		"line,category,amount,currency,days\n18,Office,80.00,USD,2026-01-01/2026-03-18\n,Food,130.00,USD,2026-01-01/2026-03-18\n,Gifts,5.00,USD,2026-01-01/2026-03-18\n,noRate,700,JPY,2026-01-01/2026-03-18\n" {
		t.Errorf("file:\n%s", got)
	}
}

// What is paid inside a retirement account, such as its fees, lowers no tax. The list, the estimate and the
// file all leave it out, as they do with sales and dividends there.
func TestDeductibleLeavesRetirementAccountsOut(t *testing.T) {
	f, api := household(t)
	before, csv := tax(t, api, 0), file(t, api, march, reports.FileRequest{Kind: reports.DeductionsFile})
	kerneltest.Seed(t, f, kernel.Accounts, account("pension", "USD", "", domain.TypeRetirement))
	fee := paid("fee", on(3, 3), -9000, "office")
	fee.AccountID = "pension"
	parts := paid("parts", on(3, 4), -3000, "")
	parts.AccountID, parts.Splits = "pension", []domain.CategorySplit{{CategoryID: "gifts", Amount: usd(-1000)}, {CategoryID: "food", Amount: usd(-2000)}}
	kerneltest.Seed(t, f, kernel.Transactions, fee, parts)
	if got := tax(t, api, 0); got.Deductible.Amount != before.Deductible.Amount || !reflect.DeepEqual(got.Lines, before.Lines) {
		t.Errorf("deductible: %+v, want %+v", got.Lines, before.Lines)
	}
	if got := file(t, api, march, reports.FileRequest{Kind: reports.DeductionsFile}); got != csv {
		t.Errorf("file:\n%s\nwant\n%s", got, csv)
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

func TestTaxRefusesAmountsAboveMaxMinor(t *testing.T) {
	_, api := household(t)
	stamp := tax(t, api, 0).Stamp
	over := usd(money.MaxMinor + 1)
	_, err := api.EditTax(t.Context(), reports.TaxEdit{Stamp: stamp, TaxDraft: reports.TaxDraft{
		Year:       2026,
		LastTax:    some(over),
		LastIncome: some(over),
		Sent:       [4]*money.Money{some(over), nil, nil, nil},
	}})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("EditTax with >MaxMinor = %v, want InvalidError", err)
	}
	var problems []string
	for _, p := range invalid.Problems {
		problems = append(problems, p.Field+" "+p.Code)
	}
	want := []string{
		"lastTax " + reports.ProblemTooLarge,
		"lastIncome " + reports.ProblemTooLarge,
		"sent.0 " + reports.ProblemTooLarge,
	}
	if !slices.Equal(problems, want) {
		t.Errorf("problems = %q, want %q", problems, want)
	}
	// Boundary: MaxMinor itself is accepted.
	atMax := usd(money.MaxMinor)
	if _, err := api.EditTax(t.Context(), reports.TaxEdit{Stamp: stamp, TaxDraft: reports.TaxDraft{
		Year: 2026, LastTax: some(atMax),
	}}); err != nil {
		t.Errorf("EditTax at MaxMinor: %v", err)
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

// TestTaxYearAroundJanuaryDueDate covers R7-specialist-15-6: until 2026's fourth payment day
// (2027-01-15) has passed, Tax(0) opens on 2026 with its $2,246.63 estimate; the day after it
// moves to 2027, and an explicitly chosen year always stays chosen.
func TestTaxYearAroundJanuaryDueDate(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	setup := func(t *testing.T, now time.Time) (*kerneltest.Fixture, reports.API) {
		t.Helper()
		f, api := household(t)
		// Household from R7-specialist-15-6: $10,010 gigs income less $25 deductible = $9,985 net at 25%,
		// giving $2,496.25 annual tax and 90% = $2,246.63 due on Jan 15, 2027.
		kerneltest.Seed(t, f, kernel.Transactions, paid("gig", on(3, 9), 1_000_000, "gigs"))
		must[kernel.Receipt](t)(api.EditTax(t.Context(), reports.TaxEdit{
			Stamp: tax(t, api, 2026).Stamp,
			TaxDraft: reports.TaxDraft{
				Year: 2026, IncomeCategoryIDs: []string{"gigs"}, Rate: some(2500),
			},
		}))
		f.Clock.Set(now.Add(15 * time.Hour))
		return f, api
	}

	due2026 := day(2027, time.January, 15)
	for _, tc := range []struct {
		name              string
		now               time.Time
		asked             int
		wantYear          int
		wantDefaultYear   int
		wantNoRules       bool
		wantLastDuePassed bool
		wantEstimate      bool
		wantDue           int64
	}{
		{"Dec 31 default opens 2026", day(2026, time.December, 31), 0, 2026, 2026, false, false, true, 224_663},
		{"Jan 5 default opens 2026", day(2027, time.January, 5), 0, 2026, 2026, false, false, true, 224_663},
		{"Jan 15 last payment day opens 2026", day(2027, time.January, 15), 0, 2026, 2026, false, false, true, 224_663},
		{"Jan 16 day after opens 2027", day(2027, time.January, 16), 0, 2027, 2027, true, false, false, 0},
		{"Jan 5 chosen 2027 stays 2027", day(2027, time.January, 5), 2027, 2027, 2026, true, false, false, 0},
		{"Jan 5 chosen 2025 stays 2025", day(2027, time.January, 5), 2025, 2025, 2026, false, true, false, 0},
		{"Jan 16 chosen 2026 stays 2026", day(2027, time.January, 16), 2026, 2026, 2027, false, true, true, 224_663},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, api := setup(t, tc.now)
			got := tax(t, api, tc.asked)
			if got.Span.From.Year() != tc.wantYear || got.Draft.Year != tc.wantYear {
				t.Fatalf("year = span %d / draft %d, want %d", got.Span.From.Year(), got.Draft.Year, tc.wantYear)
			}
			if got.DefaultYear != tc.wantDefaultYear {
				t.Errorf("DefaultYear = %d, want %d", got.DefaultYear, tc.wantDefaultYear)
			}
			if got.NoRules != tc.wantNoRules {
				t.Fatalf("NoRules = %v, want %v", got.NoRules, tc.wantNoRules)
			}
			if got.LastDuePassed != tc.wantLastDuePassed {
				t.Errorf("LastDuePassed = %v, want %v", got.LastDuePassed, tc.wantLastDuePassed)
			}
			if tc.wantEstimate {
				if got.Estimate == nil {
					t.Fatalf("expected estimate for %d on %s, got nil", tc.wantYear, tc.now.Format(time.DateOnly))
				}
				if got.Estimate.Due != usd(tc.wantDue) || !got.Estimate.DueDay.Equal(due2026) || got.Estimate.Payment != 4 {
					t.Errorf("estimate = %+v, want Due=%v DueDay=%s Payment=4", got.Estimate, usd(tc.wantDue), due2026.Format(time.DateOnly))
				}
			} else if got.Estimate != nil {
				t.Errorf("unexpected estimate: %+v", got.Estimate)
			}
		})
	}

	// Default tax CSV download on Jan 5 also uses 2026, matching Tax(0).
	_, api := setup(t, day(2027, time.January, 5))
	gotCSV := file(t, api, march, reports.FileRequest{Kind: reports.DeductionsFile})
	if want := "line,category,amount,currency,days\n18,Office,20.00,USD,2026-01-01/2026-12-31\n,Gifts,5.00,USD,2026-01-01/2026-12-31\n"; gotCSV != want {
		t.Errorf("default deductions file on 2027-01-05:\ngot:\n%s\nwant:\n%s", gotCSV, want)
	}

	// Legacy tax-plan fallback applies to 2026 when opened in early January 2027.
	fOld, apiOld := household(t)
	value(t, fOld, kernel.SettingValues, "cashflux:tax-plan", `{"effectiveRatePct":25,"priorYearTaxMinor":800}`)
	fOld.Clock.Set(day(2027, time.January, 5).Add(15 * time.Hour))
	gotOld := tax(t, apiOld, 0)
	if gotOld.Draft.Year != 2026 || gotOld.Draft.Rate == nil || *gotOld.Draft.Rate != 2500 {
		t.Errorf("legacy tax plan on 2027-01-05: %+v", gotOld.Draft)
	}
}
