// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package reports_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// taxed answers Tax with one year, for the states the examples do not have.
type taxed struct {
	reports.API
	tax reports.Tax
}

func (f taxed) Tax(context.Context, int) (reports.Tax, error) { return f.tax, nil }

func TestTaxes(t *testing.T) {
	app := household(t)
	area := reports.New(app.Kernel)
	sold := func(id, name string, day time.Time, short, long int64) domain.RealizedSale {
		return domain.RealizedSale{ID: id, AccountID: "joint", Name: name, Date: day, GainMinor: short + long, ShortTermGainMinor: short, LongTermGainMinor: long}
	}
	kerneltest.Seed(t, app.Fixture, kernel.RealizedSales, sold("sale-1", "World index fund", on(5, 12), 0, 1_140_00), sold("sale-2", "Halden Robotics", on(8, 3), -5_340_00, 0))
	s := at(t, app, "/reports?view=tax")
	sees(t, s, "You can deduct", "in 2026 so far.", "This is for the whole household.", "Line 27b, other expenses", "No line chosen yet",
		"Held for more than a year", "$3,000 of the loss counts this year.", "$1,200 goes over to next year.", "Do you earn money without tax taken out?", "It is not tax advice.")
	linksTo(t, s, "Choose a line for Courses", "/categories?open=courses")
	linksTo(t, s, "Back to the report", "/reports")

	draft := reports.TaxDraft{Year: 2026, IncomeCategoryIDs: []string{"freelance"}, Rate: new(int), LastTax: &money.Money{Amount: 200000, Currency: "USD"}}
	*draft.Rate = 2200
	before, err := area.Tax(t.Context(), 2026)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := area.EditTax(t.Context(), reports.TaxEdit{TaxDraft: draft, Stamp: before.Stamp}); err != nil {
		t.Fatal(err)
	}
	s = at(t, app, "/reports?view=tax")
	sees(t, s, "by Jan 15, 2027", "Tax for the year at 22%", "100% of last year's tax", "Sent so far")
	s.Press("button", "Edit")
	sees(t, s, "Your taxes in 2026", "Which income has no tax taken out?", "Sent by Apr 15")
	s.Fill("Your tax rate (%)", "0")
	s.Press("button", "Save")
	sees(t, s, "Enter a rate above 0% and below 100%")
	s.Fill("Your tax rate (%)", "24")
	s.Press("button", "Save")
	sees(t, s, "Tax for the year at 24%")
}

// A loss of an earlier year is on the page of the next one, though nothing was sold in it.
func TestALossThatComesOver(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.RealizedSales,
		domain.RealizedSale{ID: "a", AccountID: "joint", Name: "Halden Robotics", Date: time.Date(2025, time.May, 1, 0, 0, 0, 0, time.UTC), GainMinor: -10_000_00, ShortTermGainMinor: -4_000_00, LongTermGainMinor: -6_000_00},
		domain.RealizedSale{ID: "b", AccountID: "joint", Name: "Free shares", Date: time.Date(2025, time.May, 2, 0, 0, 0, 0, time.UTC), SaleDetails: domain.SaleDetails{CostUnknown: true}})
	s := at(t, app, "/reports?view=tax")
	sees(t, s, "Sold investments", "Losses from earlier years", "Held for more than a year", "Held for a year or less", "$6,000", "$1,000",
		"$3,000 of the loss counts this year.", "$4,000 goes over to next year.", "What 1 sale of earlier years brought is not known",
		"Losses from earlier years count here only when their sales are in CashFlux.")
	lacks(t, s, "Halden Robotics")

	missing := reports.Tax{Today: on(12, 22), Draft: reports.TaxDraft{Year: 2026}, Deductible: kernel.Total{Amount: usd(0)}, NoRules: true,
		Sales: &reports.Sales{LongGain: usd(0), ShortGain: usd(0), LossesGoOver: true, Before: &reports.LossBefore{Short: usd(0), Long: usd(0), Missing: []string{"CHF"}}}}
	s = open(t, taxed{tax: missing}, "/reports?view=tax")
	sees(t, s, "Sales of earlier years in CHF are not in the losses")
	lacks(t, s, "goes over to next year")
}

func TestTaxesOfOtherYears(t *testing.T) {
	year := reports.Span{Time: reports.Time{Kind: reports.Year, From: on(1, 1)}, From: on(1, 1), To: on(12, 31), Days: 365}
	tax := reports.Tax{Today: on(12, 22), CanEdit: true, Span: year, NoRules: true, Deductible: kernel.Total{Amount: usd(0)}, Draft: reports.TaxDraft{Year: 2026}}
	s := open(t, taxed{tax: tax}, "/reports?view=tax")
	sees(t, s, "Nothing is marked as deductible in 2026.", "Mark a category as deductible")
	lacks(t, s, "Tax to send", "Sold investments")
	sees(t, open(t, taxed{tax: tax}, "/reports?view=tax&open=taxes"), "This no longer exists")

	tax.Deductible, tax.CanEdit = total(5000, "CHF"), false
	tax.Sales = &reports.Sales{
		LongGain: usd(0), ShortGain: usd(5000), Unknown: 1,
		Short: []reports.Sale{{ID: "u1", Name: "Unknown lot", Day: on(12, 26), Gain: usd(5000), Undated: true}},
		LeftOut: []reports.LeftOut{
			{ID: "free", Name: "Free shares", Day: on(2, 20), Why: reports.CostUnknown}, {ID: "euros", Name: "Old euro fund", Day: on(1, 9), Why: reports.CurrencyUnclear},
		},
	}
	s = open(t, taxed{tax: tax}, "/reports?view=tax")
	sees(t, s, "You can deduct $50 in 2026.", "amounts in CHF", "Bought on an unknown day", "Not in the sums", "Free shares", "Cost not known", "Old euro fund", "Currency not known")
	lacks(t, s, "·")
	if got, _ := s.Find("link", "Old euro fund").Attr("href"); got != "/investments?open=euros" {
		t.Errorf("the sale leads to %q", got)
	}
}

func TestOlderCopies(t *testing.T) {
	app := household(t)
	seed(t, app, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, "cashflux:report-snapshots", `[{"id":"1","takenAt":"2026-01-03T10:00:00Z","periodLabel":"Year-end 2025","base":"USD","income":6288000,"expense":3641000,
			"categories":[{"label":"Housing","amount":1540560}],"payees":[{"label":"Green Market","amount":784000}]}]`)
	})
	s := at(t, app, "/reports?open=copies")
	sees(t, s, "Older copies", "Year-end 2025", "Kept on", "$26,470", "Green Market")
	s.Press("button", "Delete copy Year-end 2025")
	sees(t, s, "There are no older copies")
}

func TestFilesHaveTheFiguresOfThePage(t *testing.T) {
	s := real(t, "/reports?open=files")
	sees(t, s, "Tables with the figures of this report in the last 12 months", "Month by month", "Every payment", "All that count in the report")
}

func TestFullReport(t *testing.T) {
	s := real(t, "/reports?view=full")
	sees(t, s, "Full report", "in the last 12 months", "Every category over time", "Jan 2026", "By shop", "Maple Street Apartments", "By person", "Everyday spending and bills", "transactions count")
	s.Find("button", "Print or save as PDF")
	s.Press("button", "Back to the report")
	sees(t, s, "Worth knowing")
	sees(t, open(t, fixed{page: reports.Page{Today: on(12, 22), Empty: true}}, "/reports?view=full"), "See where your money goes")
}

// Money that went out and money that came in, both in a currency without an exchange rate, are two rows of the table.
// They had the same key, and one of them was not there.
func TestATableSaysWhatWentOutAndCameInWithoutARate(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, paid("bern", on(10, 1), "Bern AG", "freelance", "francs", 912_00), paid("bahn", on(10, 2), "Bahn", "travel", "francs", -74_00))
	sees(t, at(t, app, "/reports?view=full"), "In CHF, no exchange rate", "Came in as CHF, no exchange rate", "CHF 912", "CHF 74")
}

// The lines of the full report open what is behind them, as on the page, and closing leads back to it.
func TestALineOfTheFullReportOpens(t *testing.T) {
	s := real(t, "/reports?view=full")
	sees(t, s, "By shop")
	s.User.Click(s.Find("link", "Travel"))
	s.WaitFor("the line", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 1 })
	sees(t, s, "Northern Lights Airways", "Dune House")
	s.Press("button", "Close")
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	sees(t, s, "Full report")
}

// TestFullReportMovesFocusOnOpenAndClose pins R7-specialist-6-6: opening Full report from Reports
// moves focus to the Full report heading (not body), and returning moves focus back to Reports h1.
func TestFullReportMovesFocusOnOpenAndClose(t *testing.T) {
	s := real(t, "/reports")
	sees(t, s, "Worth knowing")
	s.Press("button", "More")
	s.Press("menuitem", "Full report")
	sees(t, s, "Full report", "Print or save as PDF")
	s.Flush()
	if id := s.FocusedID(); id == "" || !strings.Contains(s.QueryAll("#" + id)[0].Text(), "Full report") {
		t.Fatalf("after opening Full report, focused %q, want Full report h1", id)
	}
	s.Press("button", "Back to the report")
	sees(t, s, "Worth knowing")
	s.Flush()
	if id := s.FocusedID(); id == "" || !strings.Contains(s.QueryAll("#" + id)[0].Text(), "Reports") {
		t.Fatalf("after closing Full report, focused %q, want Reports h1", id)
	}
}

func TestWave3AMissingFXMergeAndTaxOpening(t *testing.T) {
	year := reports.Span{Time: reports.Time{Kind: reports.Year, From: on(1, 1)}, From: on(1, 1), To: on(12, 31), Days: 365}
	tax := reports.Tax{
		Today: on(12, 22), CanEdit: false, Span: year, NoRules: true,
		Deductible: kernel.Total{Amount: usd(5000), Missing: []string{"CHF"}},
		Sales:      &reports.Sales{LongGain: usd(0), ShortGain: usd(0), Missing: []string{"EUR"}},
		Estimate:   &reports.Estimate{Due: usd(1000), DueDay: on(1, 15), Missing: []string{"GBP"}},
		Draft:      reports.TaxDraft{Year: 2026},
	}
	s := open(t, taxed{tax: tax}, "/reports?view=tax")
	sees(t, s, "CHF, EUR and GBP")

	p := reports.Page{
		Today: on(12, 22), CanEdit: true, Span: year,
		In:            kernel.Total{Amount: usd(10000), Missing: []string{"EUR"}},
		Out:           kernel.Total{Amount: usd(5000), Missing: []string{"CHF"}},
		BeforeMissing: []string{"GBP"},
		Parts:         &reports.Parts{Missing: []string{"JPY"}},
		Answer:        reports.Answer{Case: reports.Alone, Amount: usd(5000), Because: reports.LeavesOut},
	}
	s = open(t, fixed{page: p}, "/reports")
	sees(t, s, "CHF, EUR, GBP and JPY")
}

func TestTaxEstimateShowsAnnualizationAndNinetyPercent(t *testing.T) {
	app := household(t)
	area := reports.New(app.Kernel)
	before, err := area.Tax(t.Context(), 2026)
	if err != nil {
		t.Fatal(err)
	}
	rate := 2400
	draft := reports.TaxDraft{Year: 2026, IncomeCategoryIDs: []string{"freelance"}, Rate: &rate}
	if _, err := area.EditTax(t.Context(), reports.TaxEdit{TaxDraft: draft, Stamp: before.Stamp}); err != nil {
		t.Fatal(err)
	}
	s := at(t, app, "/reports?view=tax")
	sees(t, s, "scaled from 356 of 365 days", "90% of this year's tax")
}

func TestFullReportTableRegionsHaveUniqueNames(t *testing.T) {
	s := real(t, "/reports?view=full")
	sees(t, s, "Every category over time")
	seen := map[string]int{}
	for _, el := range s.QueryAll(`[role="region"][aria-label]`) {
		name, _ := el.Attr("aria-label")
		seen[name]++
		if seen[name] > 1 {
			t.Errorf("duplicate region aria-label on /reports?view=full: %q", name)
		}
	}
	if seen["Every category over time"] > 0 {
		t.Errorf("table region duplicates enclosing panel heading 'Every category over time'")
	}
}

func TestTaxesYearAroundJanuaryDueDate(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	setup := func(t *testing.T, now time.Time) *webuitest.App {
		t.Helper()
		app := webuitest.New(t)
		app.Clock.Set(day(2026, time.December, 22).Add(15 * time.Hour))
		seed(t, app, func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
		})
		kerneltest.Seed(t, app.Fixture, kernel.Accounts, account("checking", "Checking", "", "USD", domain.TypeChecking))
		kerneltest.Seed(t, app.Fixture, kernel.Categories,
			category("office", "Office", domain.ClassFlex, "18"),
			domain.Category{ID: "gigs", Name: "Gigs", Kind: domain.KindIncome},
		)
		// Household from R7-specialist-15-6: $10,010 income less $25 deductible = $9,985 net at 25%
		// -> $2,496.25 tax, 90% = $2,246.63 due on Jan 15, 2027.
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			paid("gig-1", on(1, 15), "Client", "gigs", "checking", 1_000),
			paid("gig-2", on(3, 9), "Client", "gigs", "checking", 1_000_000),
			paid("ded-1", on(3, 10), "Paper", "office", "checking", -2_500),
		)
		area := reports.New(app.Kernel)
		before, err := area.Tax(t.Context(), 2026)
		if err != nil {
			t.Fatal(err)
		}
		rate := 2500
		if _, err := area.EditTax(t.Context(), reports.TaxEdit{
			Stamp:    before.Stamp,
			TaxDraft: reports.TaxDraft{Year: 2026, IncomeCategoryIDs: []string{"gigs"}, Rate: &rate},
		}); err != nil {
			t.Fatal(err)
		}
		app.Clock.Set(now.Add(15 * time.Hour))
		return app
	}

	pickerText := func(t *testing.T, s *webuitest.Screen) string {
		t.Helper()
		return s.Find("group", "Year").Text()
	}

	t.Run("2026-12-31 opens 2026", func(t *testing.T) {
		s := at(t, setup(t, day(2026, time.December, 31)), "/reports?view=tax")
		sees(t, s, "You can deduct $25 in 2026 so far.", "Send $2,247 by Jan 15, 2027.",
			"Tax to send for 2026", "The last payment for 2026 is due Jan 15, 2027.", "$2,246.63")
		if got := pickerText(t, s); got != "2026" {
			t.Errorf("year picker = %q, want 2026", got)
		}
	})

	t.Run("2027-01-05 opens 2026 and lets user step to 2027 or 2025", func(t *testing.T) {
		app := setup(t, day(2027, time.January, 5))
		s := at(t, app, "/reports?view=tax")
		sees(t, s, "You can deduct $25 in 2026.", "Send $2,247 by Jan 15.",
			"Tax to send for 2026", "The last payment for 2026 is due Jan 15.", "$2,246.63")
		if got := pickerText(t, s); got != "2026" {
			t.Errorf("year picker = %q, want 2026", got)
		}
		// Stepping forward from 2026 moves to 2027 and stays there.
		s.Press("button", "Next year")
		sees(t, s, "Nothing is marked as deductible in 2027 so far.")
		lacks(t, s, "Tax to send")
		if got := pickerText(t, s); got != "2027" {
			t.Errorf("year picker after Next year = %q, want 2027", got)
		}
		// Stepping back returns to 2026 with the estimate.
		s.Press("button", "Previous year")
		sees(t, s, "Tax to send for 2026", "$2,246.63")
		if got := pickerText(t, s); got != "2026" {
			t.Errorf("year picker after returning = %q, want 2026", got)
		}
		// Direct URL for a chosen year stays on that year.
		chosen := at(t, app, "/reports?view=tax&year=2027")
		sees(t, chosen, "Nothing is marked as deductible in 2027 so far.")
		if got := pickerText(t, chosen); got != "2027" {
			t.Errorf("chosen year picker = %q, want 2027", got)
		}
	})

	t.Run("2027-01-15 last payment day still opens 2026", func(t *testing.T) {
		s := at(t, setup(t, day(2027, time.January, 15)), "/reports?view=tax")
		sees(t, s, "You can deduct $25 in 2026.", "Tax to send for 2026",
			"The last payment for 2026 is due today.", "$2,246.63")
		if got := pickerText(t, s); got != "2026" {
			t.Errorf("year picker = %q, want 2026", got)
		}
	})

	t.Run("2027-01-16 day after opens 2027 while chosen 2026 stays 2026", func(t *testing.T) {
		app := setup(t, day(2027, time.January, 16))
		s := at(t, app, "/reports?view=tax")
		sees(t, s, "Nothing is marked as deductible in 2027 so far.")
		lacks(t, s, "Tax to send")
		if got := pickerText(t, s); got != "2027" {
			t.Errorf("year picker = %q, want 2027", got)
		}
		chosen := at(t, app, "/reports?view=tax&year=2026")
		sees(t, chosen, "You can deduct $25 in 2026.", "Tax to send for 2026",
			"The last payment for 2026 was due yesterday.", "$2,246.63")
		if got := pickerText(t, chosen); got != "2026" {
			t.Errorf("chosen 2026 year picker = %q, want 2026", got)
		}
	})
}

func TestTaxSentFieldShowsInlineValidationError(t *testing.T) {
	app := household(t)
	s := at(t, app, "/reports?view=tax&open=taxes")
	sees(t, s, "Your taxes in 2026", "Sent by Apr 15")
	const label = "Sent by Apr\u00a015"
	s.Fill(label, "-50")
	s.Press("button", "Save")
	sees(t, s, "Enter an amount of zero or more.")
	field := s.Field(label)
	if invalid, _ := field.Attr("aria-invalid"); invalid != "true" {
		t.Errorf("Sent by Apr 15 aria-invalid = %q, want true", invalid)
	}
}

// A loss inside a retirement account cannot be deducted, so the page names the sale and offers no loss.
func TestASaleInARetirementAccountIsOnlyNamed(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "ira", Name: "IRA", Class: domain.ClassAsset, Type: domain.TypeRetirement, Currency: "USD"})
	kerneltest.Seed(t, app.Fixture, kernel.RealizedSales, domain.RealizedSale{ID: "ira-1", AccountID: "ira", Name: "Halden Robotics", Date: on(8, 3), GainMinor: -5_340_00, ShortTermGainMinor: -5_340_00})
	s := at(t, app, "/reports?view=tax")
	sees(t, s, "Sold investments", "In a retirement account", "Gains and losses inside it do not count for this tax.", "Halden Robotics")
	if text := s.Text(); strings.Contains(text, "5,340") || strings.Contains(text, "counts this year") || strings.Contains(text, "Held for a year or less") {
		t.Errorf("the page counts it: %s", text)
	}
}
