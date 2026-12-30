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
	"github.com/monstercameron/CashFlux/internal/provisional"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/reports"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func total(cents int64, missing ...string) kernel.Total {
	return kernel.Total{Amount: usd(cents), Missing: missing}
}

func open(t *testing.T, area reports.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/reports", address, page.Page(area), page.Copy)
}

// at opens an address on the records of an app, and real on those of the household.
func at(t *testing.T, app *webuitest.App, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/reports", address, page.Page(reports.New(app.Kernel)), page.Copy)
}

func real(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	return at(t, household(t), address)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

// sees waits for each text and says which one does not come.
func sees(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		s.WaitFor(text, has(s, text))
	}
}

func lacks(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if has(s, text)() {
			t.Errorf("the page says %q", text)
		}
	}
}

func linksTo(t *testing.T, s *webuitest.Screen, name, address string) {
	t.Helper()
	if href, _ := s.Find("link", name).Attr("href"); href != address {
		t.Errorf("%s leads to %q, want %q", name, href, address)
	}
}

// fixed answers Page with one report, for the states the examples do not have.
type fixed struct {
	reports.API
	page reports.Page
}

func (f fixed) Page(context.Context, reports.View) (reports.Page, error)    { return f.page, nil }
func (f fixed) Summary(context.Context, reports.View) (reports.Page, error) { return f.page, nil }
func (f fixed) Section(_ context.Context, _ reports.View, _ kernel.Version, _ reports.Section) (reports.Page, error) {
	return f.page, nil
}

// december is a month so far, compared with the one before, in which nothing is out of the ordinary.
func december() reports.Page {
	span := reports.Span{Time: reports.Time{Kind: reports.Month, From: on(12, 1)}, From: on(12, 1), To: on(12, 22), Running: true, Days: 22}
	before := reports.Span{Time: span.Time, From: on(11, 1), To: on(11, 22), Running: true, Days: 22}
	food := reports.Line{ID: "food", Name: "Groceries", Amount: usd(180000)}
	return reports.Page{
		Today: on(12, 22), CanEdit: true, Span: span, Before: &before, Against: reports.TimeBefore, In: total(420000), Out: total(214000), Kept: usd(206000),
		StepKind: reports.Daily, Went: reports.List{Total: total(214000), Lines: []reports.Line{food}},
		Answer: reports.Answer{Case: reports.Compared, Amount: usd(214000), Change: reports.Change{Way: reports.Less, By: usd(18000)}, Because: reports.Largest, Line: food},
	}
}

func TestEveryAnswer(t *testing.T) {
	line := reports.Line{Name: "Dining out", Amount: usd(90000), Change: &reports.Change{Way: reports.More, By: usd(31000)}}
	for name, tt := range map[string]struct {
		change func(*reports.Page)
		want   string
	}{
		"less": {func(*reports.Page) {}, "You spent $2,140 in December so far, $180 less than by this day in November. Most of it went to Groceries: $1,800."},
		"more": {func(p *reports.Page) {
			p.Answer.Change.Way, p.Answer.Because, p.Answer.Line = reports.More, reports.Grew, line
		}, "$180 more than by this day in November. Dining out grew the most: $310 more."},
		"fell":      {func(p *reports.Page) { p.Answer.Because, p.Answer.Line = reports.Fell, line }, "Dining out fell the most: $310 less."},
		"same":      {func(p *reports.Page) { p.Answer.Change.Way = reports.Same }, "You spent $2,140 in December so far, about the same as by this day in November."},
		"new":       {func(p *reports.Page) { p.Answer.Change.Way = reports.Fresh }, "You spent $2,140 in December so far, and nothing by this day in November."},
		"over":      {func(p *reports.Page) { p.Answer.Because, p.Answer.Difference = reports.Overspent, usd(230000) }, "That is $2,300 more than came in."},
		"no income": {func(p *reports.Page) { p.Answer.Because = reports.NothingCameIn }, "Nothing came in."},
		"missing rate": {func(p *reports.Page) { p.Answer.Because, p.Out.Missing = reports.LeavesOut, []string{"CHF"} },
			"That leaves out amounts in CHF, which have no exchange rate."},
		"no rates": {func(p *reports.Page) { p.Answer.Case, p.Out.Missing = reports.NoRates, []string{"CHF", "JPY"} },
			"Add an exchange rate for CHF and JPY to see what you spent."},
		"nothing": {func(p *reports.Page) { p.Answer.Case, p.Answer.Because = reports.NothingSpent, "" }, "You spent nothing in December so far."},
		"alone in a finished month last year": {func(p *reports.Page) {
			p.Answer.Case, p.Before, p.Against = reports.Alone, nil, reports.Nothing
			p.Span = reports.Span{Time: reports.Time{Kind: reports.Month, From: on(3, 1).AddDate(-1, 0, 0)}, From: on(3, 1).AddDate(-1, 0, 0), To: on(3, 31).AddDate(-1, 0, 0), Days: 31}
		}, "You spent $2,140 in March 2025."},
		"a year before": {func(p *reports.Page) {
			p.Span.Time, p.Span.Running = reports.Time{Kind: reports.Months, Months: 12}, false
			p.Before.Time, p.Against = p.Span.Time, reports.YearBefore
		}, "You spent $2,140 in the last 12 months, $180 less than a year before."},
		"some days": {func(p *reports.Page) {
			p.Span = reports.Span{Time: reports.Time{Kind: reports.Days}, From: on(12, 1), To: on(12, 7), Days: 7}
			p.Before = &reports.Span{Time: p.Span.Time, From: on(11, 24), To: on(11, 30), Days: 7}
		}, "You spent $2,140 from Dec 1 to Dec 7, $180 less than in the 7 days before."},
		"the days of this month": {func(p *reports.Page) {
			p.Span = reports.Span{Time: reports.Time{Kind: reports.Days}, From: on(12, 1), To: on(12, 18), Days: 18}
			p.Before = &reports.Span{Time: p.Span.Time, From: on(11, 1), To: on(11, 18), Days: 18}
		}, "You spent $2,140 from Dec 1 to Dec 18, $180 less than in the days from Nov 1 to Nov 18."},
		"all time": {func(p *reports.Page) {
			p.Span.Time, p.Before, p.Answer.Case = reports.Time{Kind: reports.AllDays}, nil, reports.Alone
		}, "You spent $2,140 since Dec 1."},
	} {
		t.Run(name, func(t *testing.T) {
			p := december()
			tt.change(&p)
			sees(t, open(t, fixed{page: p}, "/reports"), tt.want)
		})
	}
}

func TestDoubts(t *testing.T) {
	p := december()
	p.Checks = []reports.Check{{Kind: reports.Transfers, Count: 3, Amount: usd(240000)}, {Kind: reports.Uncategorized, Amount: usd(20600), Percent: 9}}
	s := open(t, fixed{page: p}, "/reports")
	sees(t, s, "3 payments look like transfers between your own accounts. They add $2,400 to what you spent.", "$206 has no category. That is 9% of what you spent.")
	linksTo(t, s, "Check them", "/transactions?from=2026-12-01&review=transfers&to=2026-12-22")
	linksTo(t, s, "Choose categories", "/transactions?category=none&from=2026-12-01&side=spending&to=2026-12-22")
	if href, _ := s.Find("link", "Choose categories").Attr("href"); strings.Contains(href, "flow=out") {
		t.Errorf("Choose categories href still uses flow=out: %q", href)
	}
	s = open(t, fixed{page: p}, "/reports?account=checking&member=alex&bank=bank-a&kind=credit")
	sees(t, s, "Check them", "Choose categories")
	linksTo(t, s, "Check them", "/transactions?account=checking&bank=bank-a&from=2026-12-01&kind=credit&member=alex&review=transfers&to=2026-12-22")
	linksTo(t, s, "Choose categories", "/transactions?account=checking&bank=bank-a&category=none&from=2026-12-01&kind=credit&member=alex&side=spending&to=2026-12-22")
	if href, _ := s.Find("link", "Choose categories").Attr("href"); strings.Contains(href, "flow=out") {
		t.Errorf("Choose categories scoped href still uses flow=out: %q", href)
	}
	p.CanEdit, p.Out.Missing = false, []string{"CHF"}
	s = open(t, fixed{page: p}, "/reports")
	sees(t, s, "Where it went")
	lacks(t, s, "look like transfers", "Add rate for")
}

func TestEmpty(t *testing.T) {
	s := open(t, fixed{page: reports.Page{Today: on(12, 22), Empty: true, CanEdit: true}}, "/reports")
	sees(t, s, "See where your money goes")
	linksTo(t, s, "Add transaction", "/transactions?open=new")
	if len(s.QueryAll("select")) != 0 {
		t.Error("there is a filter without a transaction")
	}
	s = open(t, fixed{page: reports.Page{Today: on(12, 22), Empty: true}}, "/reports")
	sees(t, s, "See where your money goes")
	lacks(t, s, "Add transaction")
}

func TestAYearOfExamples(t *testing.T) {
	s := real(t, "/reports")
	sees(t, s, "in the last 12 months", "more than a year before.", "You kept money in 11 of 11 finished months", "You kept $30,194 in all, with December so far.", "January 2026", "Where it went", "Housing", "Where it came from",
		"Salary", "Worth knowing", "The month you spent most", "Bills take")
	if s.Title() != "Reports" {
		t.Errorf("title %q", s.Title())
	}
	linksTo(t, s, "How this is worked out", "/reports?open=sum")
	linksTo(t, s, "Housing", "/reports?open=housing")
}

func TestListsByEveryWay(t *testing.T) {
	for by, want := range map[string]string{
		"shop": "Maple Street Apartments", "member": "Nobody in particular", "tag": "Without a tag", "class": "Now and then", "payment": "Everything else", "": "Without a category",
	} {
		s := real(t, "/reports?by="+by)
		sees(t, s, "Where it went")
		if by == "payment" || by == "" {
			s.Press("button", s.QueryAll(`#went button[data-control="more"]`)[0].Text())
		}
		sees(t, s, want)
	}
}

// What a person changes is in the address, so that a link to the page shows the same.
func TestChoices(t *testing.T) {
	s := real(t, "/reports")
	sees(t, s, "Where it went")
	s.Press("button", "Changed most")
	s.WaitFor("the order", func() bool {
		link, _ := s.Find("link", "How this is worked out").Attr("href")
		return strings.Contains(link, "sort=change")
	})
	s.Press("button", "Time shown: Last 12 months")
	s.WaitFor("the time in the address", func() bool {
		link, _ := s.Find("link", "How this is worked out").Attr("href")
		return strings.Contains(link, "sort=change")
	})
}

func TestATimeOnlyTheAddressCanAskFor(t *testing.T) {
	s := real(t, "/reports?month=2026-10&member=nora&account=card")
	sees(t, s, "in October", "Person: Nora", "Account: Travel Card")
	s.Find("button", "Time shown: October 2026")
	s = real(t, "/reports?month=soon&months=0&from=2026-12-01")
	sees(t, s, "in the last 12 months")
}

func TestTable(t *testing.T) {
	s := real(t, "/reports?view=table")
	sees(t, s, "Category", "Kept", "Groceries")
}

func TestLineDrawer(t *testing.T) {
	s := real(t, "/reports?open=dining")
	sees(t, s, "Dining out", "on this,", "Month by month", "Shops", "Corner Café", "Payments", "Travel Card")
	linksTo(t, s, "Transactions", "/transactions?category=dining&from=2026-01-01&to=2026-12-22")
	linksTo(t, s, "Open budget", "/budgets?open=eating")
	before := strings.Count(s.Text(), "Travel Card")
	s.Press("button", "Show more payments")
	s.WaitFor("more payments", func() bool { return strings.Count(s.Text(), "Travel Card") > before })

	for address, wants := range map[string][]string{
		"open=clothes":           {"$60 of $180 came back"},
		"open=housing":           {"Subcategories", "Power and water"},
		"open=in:salary":         {"came in from this in the last 12 months."},
		"open=member:nora":       {"Nora", "Categories"},
		"open=books":             {"€"},
		"open=fees":              {"Recorded as fees and interest"},
		"open=courses&year=2025": {"Nothing in the time shown."},
		"open=nobody":            {"This no longer exists"},
		"open=school&from=2026-12-05&to=2026-12-05": {"You spent $140 on this on Dec 5, and nothing the day before."},
	} {
		t.Run(address, func(t *testing.T) { sees(t, real(t, "/reports?"+address), wants...) })
	}
}

// A line that is opened says what is not in its sum, in its sentence, its parts and its payments.
func TestLineDrawerWithoutAnExchangeRate(t *testing.T) {
	const add, leaves = "Add rate for CHF", "That leaves out amounts in CHF, which have no exchange rate."
	const not = "Not in the total, because CHF has no exchange rate"
	app := household(t)
	split := paid("lodge", on(8, 3), "Alpine Lodge", "", "francs", -900_00)
	split.Splits = []domain.CategorySplit{{CategoryID: "travel", Amount: money.New(-700_00, "CHF")}, {CategoryID: "toys", Amount: money.New(-200_00, "CHF")}}
	kerneltest.Seed(t, app.Fixture, kernel.Categories, category("toys", "Toys", domain.ClassFlex))
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, split, paid("lesson", on(8, 4), "Ski School", "freelance", "francs", 300_00))

	s := at(t, app, "/reports?open=travel")
	sees(t, s, "on this", leaves, "Month by month", "Shops", "In CHF, no exchange rate", "Alpine Lodge", "Part of CHF", not, add)
	linksTo(t, s, add, "/settings?view=currencies")
	if n := strings.Count(s.Text(), leaves); n != 2 {
		t.Errorf("the page and the line say %d times what they leave out", n)
	}

	s = at(t, app, "/reports?open=toys")
	sees(t, s, "Add an exchange rate for CHF to see what this comes to.", "Payments", "Alpine Lodge", not, add)
	lacks(t, s, "You spent $0", "Month by month")

	sees(t, at(t, app, "/reports?open=in:freelance"), "came in from this", leaves, "Ski School", not)

	// Only what it is compared with has such an amount.
	s = at(t, app, "/reports?month=2026-09&open=travel")
	sees(t, s, "Nothing in the time shown.")
	s = at(t, app, "/reports?year=2025&open=travel")
	lacks(t, s, not)

	s = at(t, app, "/reports?into=travel")
	sees(t, s, "for Travel went to. Without CHF, which has no exchange rate")
	s = at(t, app, "/reports?into=toys")
	sees(t, s, "that came in")
}

func TestStepDrawer(t *testing.T) {
	s := real(t, "/reports?open=2026-11")
	sees(t, s, "November", "You kept", "Came in", "Largest categories")
	linksTo(t, s, "Transactions", "/transactions?from=2026-11-01&to=2026-11-30")
	s.Press("button", "Show only this month")
	sees(t, s, "in November,")
	sees(t, real(t, "/reports?months=24&open=2025"), "2025", "Show only this year")
	sees(t, real(t, "/reports?open=2019-01"), "This no longer exists")
}

func TestHowItIsWorkedOut(t *testing.T) {
	s := real(t, "/reports?open=sum")
	sees(t, s, "transactions count in the last 12 months.", "Kept, ", "transfers between accounts", "The figures are from Jan 1, 2026 to Dec 22, 2026. They are compared with Jan 1, 2025 to Dec 22, 2025.",
		"Amounts in EUR are converted", "Not every account was checked")
	p := december()
	p.Before, p.Basis.Transactions = nil, 1
	s = open(t, fixed{page: p}, "/reports?open=sum")
	sees(t, s, "One transaction counts", "Not every account was checked")
	lacks(t, s, "Not counted", "compared with")
}

// A balance that somebody corrected is not among what they marked to leave out (#680).
func TestHowCorrectedBalancesAreCounted(t *testing.T) {
	app := household(t)
	down, _ := provisional.New("down", "checking", "", 90_00, 50_00, "USD", on(12, 9), today)
	up, _ := provisional.New("up", "joint", "", 0, 10_00, "USD", on(12, 10), today)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, down)
	s := at(t, app, "/reports?open=sum")
	sees(t, s, "Not counted", "1 corrected balance", "−$40.00")
	lacks(t, s, "you marked to leave out")

	marked := paid("marked", on(12, 11), "Kiosk", "food", "checking", -7_00)
	marked.ExcludeFromReports = true
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, up, marked)
	sees(t, at(t, app, "/reports?open=sum"), "1 you marked to leave out", "$7.00", "2 corrected balances", "−$30.00")
	lacks(t, real(t, "/reports?open=sum"), "corrected balance")
}

func TestWhenOneSpends(t *testing.T) {
	sees(t, real(t, "/reports?open=days"), "is the day you spend most.", "Through the week", "Average payment")
	sees(t, open(t, fixed{page: december()}, "/reports?open=days"), "Nothing in the time shown.")
}

func TestSavedReports(t *testing.T) {
	app := household(t)
	s := at(t, app, "/reports?months=6&member=ben")
	sees(t, s, "Person: Ben")
	s.Press("button", "Filters, 1 filter on")
	s.Press("button", "Save this view")
	s.Fill("Name", "What Ben spends")
	s.Press("button", "Save")
	s.WaitFor("the saved report", func() bool {
		p, err := reports.New(app.Kernel).Page(t.Context(), reports.View{Time: reports.Time{Kind: reports.Months, Months: 6}, MemberIDs: []string{"ben"}})
		return err == nil && p.ActiveViewID != "" && len(p.Views) == 1
	})
	s.Field("Person").Change("nora")
	s.WaitFor("save button returns", func() bool { return strings.Contains(s.Text(), "Save this view") })
	s.Press("button", "Save this view")
	s.Fill("Name", "what ben spends")
	s.Press("button", "Save")
	s.WaitFor("replaced toast", func() bool { return strings.Contains(s.Text(), "View what ben spends replaced") })
}

func TestReportsFeesLineNoUnfilteredLinkAndUnknownMemberNoEmptyChip(t *testing.T) {
	// S3-07: Fees drawer has no category/member/shop/tag filter, so it must not link to unfiltered Transactions.
	s := real(t, "/reports?open=fees")
	sees(t, s, "Recorded as fees and interest")
	for _, a := range s.QueryAll(`[role="dialog"] a`) {
		if strings.TrimSpace(a.Text()) == "Transactions" {
			t.Errorf("Fees drawer should not show an unfiltered Transactions link")
		}
	}

	// S3-21: Unknown member ID must not emit an empty "Person" chip.
	s = real(t, "/reports?member=nope")
	sees(t, s, "You spent nothing in the last 12 months.")
	for _, btn := range s.QueryAll("button") {
		if strings.Contains(btn.Text(), "Remove Person") {
			t.Errorf("unexpected empty Person filter chip button: %q", btn.Text())
		}
	}

	// S3-04 & S3-05: No raw i18n keys on the page.
	if strings.Contains(s.Text(), "web.reports.") {
		t.Errorf("raw i18n key rendered on page: %s", s.Text())
	}
}

func TestLineDrawerUncategorizedPreservesSide(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		paid("unsorted-in", on(11, 2), "Found Check", "", "checking", 250_00),
	)

	s := at(t, app, "/reports?open=none")
	sees(t, s, "Without a category", "Kiosk")
	linksTo(t, s, "Transactions", "/transactions?category=none&from=2026-01-01&side=spending&to=2026-12-22")

	s = at(t, app, "/reports?open=in:none")
	sees(t, s, "Without a category", "Found Check")
	linksTo(t, s, "Transactions", "/transactions?category=none&from=2026-01-01&side=income&to=2026-12-22")

	s = at(t, app, "/reports?open=dining")
	sees(t, s, "Dining out")
	href, _ := s.Find("link", "Transactions").Attr("href")
	if strings.Contains(href, "side=") {
		t.Errorf("named category drawer unexpectedly added side= to Transactions href: %q", href)
	}
	linksTo(t, s, "Transactions", "/transactions?category=dining&from=2026-01-01&to=2026-12-22")
}
