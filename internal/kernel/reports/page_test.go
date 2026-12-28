// SPDX-License-Identifier: MIT

package reports_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
)

func TestMonth(t *testing.T) {
	_, api := household(t)
	p := page(t, api, march)
	if p.Empty || !p.CanEdit || !p.Today.Equal(on(3, 18)) || p.Against != reports.TimeBefore {
		t.Errorf("page: %+v", p)
	}
	if !p.Span.Running || !p.Span.From.Equal(on(3, 1)) || !p.Span.To.Equal(on(3, 18)) || p.Span.Days != 18 {
		t.Errorf("span: %+v", p.Span)
	}
	if p.Before == nil || !p.Before.From.Equal(on(2, 1)) || !p.Before.To.Equal(on(2, 18)) || p.Before.Time.Kind != reports.Month {
		t.Errorf("before: %+v", p.Before)
	}
	if p.In.Amount != usd(300000) || p.Out.Amount != usd(114500) || p.Kept != usd(185500) || *p.KeptPercent != 62 || !p.Out.Complete() {
		t.Errorf("in %v, out %v, kept %v, %d%%", p.In, p.Out, p.Kept, *p.KeptPercent)
	}
	a := p.Answer
	if a.Case != reports.Compared || a.Amount != usd(114500) || a.Change != (reports.Change{Way: reports.More, By: usd(16500)}) ||
		a.Because != reports.Grew || a.Line.ID != "home" {
		t.Errorf("answer: %+v", a)
	}
	b := p.Basis
	if b.Transactions != 8 || b.Accounts != 2 || b.Transfers != 1 || b.LeftOut != 1 || b.LeftOutAmount.Amount != usd(900) ||
		b.Later != 0 || !slices.Equal(b.Converted, []string{"EUR"}) || !b.CheckedThrough.IsZero() {
		t.Errorf("basis: %+v", b)
	}
	if len(p.Steps) != 18 || p.StepKind != reports.Daily || p.Steps[17].ID != "2026-03-18" || !p.Steps[17].Running || p.Steps[16].Running ||
		p.Finished != 17 || p.KeptIn != 1 || p.Steps[1].Out != usd(100000) {
		t.Errorf("steps: %d finished, %d kept, %+v", p.Finished, p.KeptIn, p.Steps)
	}
	sum, err := api.Summary(t.Context(), march)
	if err != nil {
		t.Fatal(err)
	}
	if sum.StepKind != reports.Daily {
		t.Errorf("Summary.StepKind = %q, want %q", sum.StepKind, reports.Daily)
	}
	reasons, err := api.Section(t.Context(), march, sum.Version, reports.SectionReasons)
	if err != nil {
		t.Fatal(err)
	}
	if reasons.StepKind != reports.Daily {
		t.Errorf("SectionReasons.StepKind = %q, want %q", reasons.StepKind, reports.Daily)
	}
}

func TestListsAddUp(t *testing.T) {
	_, api := household(t)
	for by, want := range map[reports.By]string{
		reports.ByCategory: "Home 1000.00 87% more 100.00\n<none> 60.00 5% new 60.00\nFood 60.00 5% less 20.00\nOffice 20.00 2% new 20.00\nGifts 5.00 1% new 5.00\n",
		reports.ByShop: "Rent 1000.00 87% new 1000.00\nMega Mart 60.00 5% new 60.00\nShoes 60.00 5% new 60.00\nLunch 20.00 2% new 20.00\nOverdraft Fee 5.00 1% new 5.00\n" +
			"Feb-rent 0.00 0% less 900.00\nFeb-food 0.00 0% less 80.00\n",
		reports.ByMember:  "Ann 550.00 48% more 100.00\nBo 520.00 45% more 70.00\n<none> 75.00 7% less 5.00\n",
		reports.ByTag:     "<none> 1065.00 93% more 85.00\nTrip 60.00 5% new 60.00\n<severalTags> 20.00 2% new 20.00\n",
		reports.ByClass:   "<fixed> 1000.00 87% more 100.00\n<flex> 85.00 8% more 5.00\n<none> 60.00 5% new 60.00\n",
		reports.ByPayment: "Rent 1000.00 87%\nShoes 60.00 5%\nMega Mart 50.00 4%\nLunch 20.00 2%\nMega Mart 10.00 1%\nOverdraft Fee 5.00 1%\n",
		"field:project":   "Garden 1060.00 93% new 1060.00\n<none> 85.00 7% less 895.00\n",
		"field:work":      "<yes> 1000.00 87% new 1000.00\n<none> 85.00 8% less 895.00\n<no> 60.00 5% new 60.00\n",
		"field:other":     "Home 1000.00 87% more 100.00\n<none> 60.00 5% new 60.00\nFood 60.00 5% less 20.00\nOffice 20.00 2% new 20.00\nGifts 5.00 1% new 5.00\n",
	} {
		view := march
		view.By = by
		p := page(t, api, view)
		if got := text(p.Went.Lines); got != want {
			t.Errorf("by %q:\n%s\nwant\n%s", by, got, want)
		}
		sum := int64(0)
		for _, line := range p.Went.Lines {
			sum += line.Amount.Amount
		}
		if sum != p.Out.Amount.Amount || p.Went.Total.Amount != p.Out.Amount {
			t.Errorf("by %q: %d in the lines, %v in the list, %v in all", by, sum, p.Went.Total, p.Out)
		}
	}
	view := march
	view.MostChanged = true
	p := page(t, api, view)
	if got := text(p.Went.Lines); got != "Home 1000.00 87% more 100.00\n<none> 60.00 5% new 60.00\nFood 60.00 5% less 20.00\nOffice 20.00 2% new 20.00\nGifts 5.00 1% new 5.00\n" {
		t.Errorf("most changed:\n%s", got)
	}
	if got := text(p.Came.Lines); got != "Salary 3000.00 100% same 0.00\n" || p.Came.Lines[0].ID != "in:salary" {
		t.Errorf("came: %s", got)
	}
	var ways []string
	for _, way := range p.Ways {
		ways = append(ways, string(way.By)+"/"+way.Name)
	}
	if !slices.Equal(ways, []string{"/", "shop/", "member/", "tag/", "class/", "payment/", "field:project/Project", "field:work/Work"}) {
		t.Errorf("ways: %q", ways)
	}
}

func TestShares(t *testing.T) {
	f, api := household(t)
	hundred := func(view reports.View) (sum int64, last reports.Share) {
		for _, share := range page(t, api, view).Shares {
			sum += share.OfHundred.Amount
			last = share
		}
		return sum, last
	}
	if sum, last := hundred(march); sum != 10000 || last.Line.Kind != reports.KeptMoney || last.OfHundred != usd(6200) {
		t.Errorf("kept: %d, %+v", sum, last)
	}
	kerneltest.Seed(t, f, kernel.Transactions, paid("boat", on(3, 3), -400000, "home"))
	if sum, last := hundred(march); sum != 10000 || last.Line.Kind != reports.FromSavings || !last.OfHundred.IsNegative() {
		t.Errorf("from savings: %d, %+v", sum, last)
	}
	a := page(t, api, march).Answer
	if a.Because != reports.Overspent || a.Difference != usd(214500) {
		t.Errorf("overspent: %+v", a)
	}
	for i := range 11 {
		id := string(rune('a' + i))
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "c" + id, Name: id, Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Transactions, paid("p"+id, on(3, 4), -int64(100+i), "c"+id))
	}
	if shares := page(t, api, march).Shares; len(shares) != 12 || shares[10].Line.Kind != reports.Others {
		t.Errorf("%d shares: %+v", len(shares), shares)
	}
	view := march
	view.Time.From = on(1, 1)
	kerneltest.Seed(t, f, kernel.Transactions, paid("old", on(1, 15), -1000, "home"))
	if p := page(t, api, view); p.Shares != nil || p.KeptPercent != nil || p.Answer.Because != reports.NothingCameIn {
		t.Errorf("without income: %+v", p.Answer)
	}
}

func TestAnswers(t *testing.T) {
	f, api := household(t)
	february := reports.View{Time: reports.Time{Kind: reports.Month, From: on(2, 9)}}
	p := page(t, api, february)
	if p.Before != nil || p.Answer.Case != reports.Alone || p.Answer.Because != reports.Largest || p.Answer.Line.ID != "home" {
		t.Errorf("records begin in the middle of January: %+v, %+v", p.Before, p.Answer)
	}
	if p.Went.Lines[0].Change != nil || p.Span.Running || p.Out.Amount != usd(100000) {
		t.Errorf("february: %+v", p)
	}
	yen(t, f, on(3, 13))
	p = page(t, api, march)
	if p.Answer.Because != reports.LeavesOut || !slices.Equal(p.Out.Missing, []string{"JPY"}) || p.Out.Amount != usd(114500) {
		t.Errorf("a payment without a rate: %+v, %v", p.Answer, p.Out)
	}
	if last := p.Went.Lines[len(p.Went.Lines)-1]; last.Kind != reports.NoRate || last.Amount != money.New(700, "JPY") || last.Percent != nil || last.Change != nil {
		t.Errorf("last line: %+v", last)
	}
	only := march
	only.AccountIDs = []string{"yen"}
	if p := page(t, api, only); p.Answer.Case != reports.NoRates || p.Answer.Because != "" {
		t.Errorf("nothing but yen: %+v", p.Answer)
	}
	yen(t, f, on(2, 5))
	kerneltest.Seed(t, f, kernel.Transactions, func() domain.Transaction {
		gone := paid("noodles-0313", on(3, 13), -100, "food")
		return gone
	}())
	if p := page(t, api, march); p.Answer.Because != reports.LeavesOut || !p.Out.Complete() || !slices.Equal(p.BeforeMissing, []string{"JPY"}) {
		t.Errorf("a rate is missing before: %+v, %v", p.Answer, p.BeforeMissing)
	}
	none := march
	none.AccountIDs = []string{"card"}
	if p := page(t, api, none); p.Answer.Case != reports.NothingSpent || p.Answer.Because != reports.NothingCameIn || p.Shares != nil {
		t.Errorf("nothing spent: %+v", p.Answer)
	}
	early := march
	early.Time = reports.Time{Kind: reports.Days, From: on(3, 1), To: on(3, 1)}
	if p := page(t, api, early); p.Answer.Case != reports.NothingSpent || p.Answer.Because != "" {
		t.Errorf("only the pay: %+v", p.Answer)
	}
	fell := march
	fell.Time = reports.Time{Kind: reports.Days, From: on(3, 3), To: on(3, 18)}
	if p := page(t, api, fell); p.Answer.Change.Way != reports.Less || p.Answer.Because != reports.NothingCameIn {
		t.Errorf("days: %+v", p.Answer)
	}
}

func TestFellAndSame(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, paid("rent", on(3, 2), -10000, "home"))
	a := page(t, api, march).Answer
	if a.Change != (reports.Change{Way: reports.Less, By: usd(73500)}) || a.Because != reports.Fell || a.Line.ID != "home" {
		t.Errorf("less: %+v", a)
	}
	kerneltest.Seed(t, f, kernel.Transactions, paid("rent", on(3, 2), -83550, "home"))
	a = page(t, api, march).Answer
	if a.Change != (reports.Change{Way: reports.Same, By: usd(50)}) || a.Because != reports.Largest || a.Line.ID != "home" {
		t.Errorf("same: %+v", a)
	}
}

// Naming the category that came second would be wrong, and Home names what has no category too.
func TestWhatHasNoCategoryCanBeTheReason(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, paid("cash", on(3, 9), -150000, ""))
	a := page(t, api, march).Answer
	if a.Because != reports.Grew || a.Line.Kind != reports.NoValue || a.Line.Change.By != usd(156000) {
		t.Errorf("grew: %+v", a)
	}
	kerneltest.Seed(t, f, kernel.Transactions, paid("feb-cash", on(2, 9), -166500, ""))
	if a = page(t, api, march).Answer; a.Because != reports.Largest || a.Line.Kind != reports.NoValue {
		t.Errorf("largest: %+v", a)
	}
}

func TestTimes(t *testing.T) {
	_, api := household(t)
	for name, c := range map[string]struct {
		time     reports.Time
		from, to time.Time
		steps    int
		against  reports.Against
	}{
		"nothing chosen":     {reports.Time{}, time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC), on(3, 18), 12, reports.YearBefore},
		"three months":       {reports.Time{Kind: reports.Months, Months: 3}, on(1, 1), on(3, 18), 3, reports.YearBefore},
		"no months":          {reports.Time{Kind: reports.Months}, on(3, 1), on(3, 18), 18, reports.TimeBefore},
		"this year":          {reports.Time{Kind: reports.Year}, on(1, 1), on(3, 18), 3, reports.YearBefore},
		"everything":         {reports.Time{Kind: reports.AllDays}, on(1, 15), on(3, 18), 3, reports.YearBefore},
		"days the wrong way": {reports.Time{Kind: reports.Days, From: on(3, 9), To: on(3, 3)}, on(3, 3), on(3, 9), 7, reports.TimeBefore},
		"one day":            {reports.Time{Kind: reports.Days, To: on(3, 3)}, on(3, 3), on(3, 3), 1, reports.TimeBefore},
		"five years":         {reports.Time{Kind: reports.Months, Months: 60}, time.Date(2021, 4, 1, 0, 0, 0, 0, time.UTC), on(3, 18), 6, reports.YearBefore},
	} {
		p := page(t, api, reports.View{Time: c.time})
		if !p.Span.From.Equal(c.from) || !p.Span.To.Equal(c.to) || len(p.Steps) != c.steps || p.Against != c.against {
			t.Errorf("%s: %+v, %d steps, against %s", name, p.Span, len(p.Steps), p.Against)
		}
		in, out := int64(0), int64(0)
		for _, step := range p.Steps {
			in, out = in+step.In.Amount, out+step.Out.Amount
		}
		if in != p.In.Amount.Amount || out != p.Out.Amount.Amount {
			t.Errorf("%s: the steps come to %d and %d, not %v and %v", name, in, out, p.In, p.Out)
		}
	}
	none := march
	none.Against = reports.Nothing
	if p := page(t, api, none); p.Before != nil || p.Answer.Case != reports.Alone {
		t.Errorf("without a comparison: %+v", p.Before)
	}
	next := page(t, api, reports.View{Time: reports.Time{Kind: reports.Days, From: on(3, 1), To: on(3, 31)}})
	if next.Span.To.Equal(on(3, 31)) || next.Basis.Later != 0 {
		t.Errorf("days that are not over: %+v", next.Span)
	}
}

// The figures of the household for the times that are not one month. Three months and the year leave out
// the last day of December, four months do not. What comes later in March never counts.
func TestFiguresOfOtherTimes(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, paid("new-year", time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), -5000, "food"))
	for name, c := range map[string]struct {
		time    reports.Time
		in, out int64
		percent int
	}{
		"three months":   {reports.Time{Kind: reports.Months, Months: 3}, 601000, 214500, 64},
		"four months":    {reports.Time{Kind: reports.Months, Months: 4}, 601000, 219500, 63},
		"this year":      {reports.Time{Kind: reports.Year}, 601000, 214500, 64},
		"a whole month":  {reports.Time{Kind: reports.Month, From: on(2, 1)}, 300000, 100000, 67},
		"days of choice": {reports.Time{Kind: reports.Days, From: on(2, 2), To: on(3, 5)}, 300000, 205000, 32},
	} {
		p := page(t, api, reports.View{Time: c.time})
		percent := -1
		if p.KeptPercent != nil {
			percent = *p.KeptPercent
		}
		if p.In.Amount != usd(c.in) || p.Out.Amount != usd(c.out) || p.Kept != usd(c.in-c.out) || percent != c.percent {
			t.Errorf("%s: in %v, out %v, kept %v, %d%%, want %+v", name, p.In, p.Out, p.Kept, percent, c)
		}
	}
}

func TestComparedTimes(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, paid("ancient", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 1000, "gigs"))
	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
	}
	for name, c := range map[string]struct {
		time     reports.Time
		against  reports.Against
		from, to time.Time
		kind     reports.TimeKind
	}{
		"a whole month":     {reports.Time{Kind: reports.Month, From: on(2, 1)}, "", on(1, 1), on(1, 31), reports.Month},
		"a month, a year":   {reports.Time{Kind: reports.Month}, reports.YearBefore, day(2025, 3, 1), day(2025, 3, 18), reports.Month},
		"a year":            {reports.Time{Kind: reports.Year}, reports.TimeBefore, day(2025, 1, 1), day(2025, 3, 18), reports.Year},
		"months before":     {reports.Time{Kind: reports.Days, From: on(2, 1), To: on(3, 10)}, reports.TimeBefore, day(2025, 12, 25), on(1, 31), reports.Days},
		"this month's days": {reports.Time{Kind: reports.Days, From: on(3, 1), To: on(3, 18)}, "", on(2, 1), on(2, 18), reports.Days},
		"days of a month":   {reports.Time{Kind: reports.Days, From: on(2, 1), To: on(2, 28)}, "", on(1, 1), on(1, 31), reports.Days},
		"three months":      {reports.Time{Kind: reports.Months, Months: 3}, reports.TimeBefore, day(2025, 10, 1), day(2025, 12, 18), reports.Days},
		"days, year ago":    {reports.Time{Kind: reports.Days, From: on(2, 1), To: on(3, 10)}, "", day(2025, 2, 1), day(2025, 3, 10), reports.Days},
		"months, year ago":  {reports.Time{Kind: reports.Months, Months: 3}, "", day(2025, 1, 1), day(2025, 3, 18), reports.Days},
	} {
		b := page(t, api, reports.View{Time: c.time, Against: c.against}).Before
		if b == nil || !b.From.Equal(c.from) || !b.To.Equal(c.to) || b.Time.Kind != c.kind {
			t.Errorf("%s: %+v", name, b)
		}
	}
}

func TestFilters(t *testing.T) {
	_, api := household(t)
	for name, c := range map[string]struct {
		change func(*reports.View)
		out    int64
	}{
		"one account":         {func(v *reports.View) { v.AccountIDs = []string{"euro"} }, 2000},
		"a bank":              {func(v *reports.View) { v.BankID = "b1" }, 112500},
		"a kind":              {func(v *reports.View) { v.Kind = domain.TypeSavings }, 2000},
		"nothing fits both":   {func(v *reports.View) { v.Kind, v.BankID = domain.TypeSavings, "b1" }, 0},
		"a person":            {func(v *reports.View) { v.MemberIDs = []string{"bo"} }, 102000},
		"nobody":              {func(v *reports.View) { v.MemberIDs = []string{reports.None} }, 7500},
		"a person and nobody": {func(v *reports.View) { v.MemberIDs = []string{"bo", reports.None} }, 109500},
	} {
		view := march
		c.change(&view)
		if p := page(t, api, view); p.Out.Amount != usd(c.out) {
			t.Errorf("%s: %v", name, p.Out)
		}
	}
	p := page(t, api, march)
	want := reports.Choices{
		Members:  []reports.Choice{{ID: "ann", Name: "Ann"}, {ID: "bo", Name: "Bo"}},
		Banks:    []reports.Choice{{ID: "b1", Name: "First"}, {ID: "b2", Name: "Second"}},
		Accounts: []reports.Choice{{ID: "card", Name: "card"}, {ID: "checking", Name: "checking"}, {ID: "euro", Name: "euro"}, {ID: "yen", Name: "yen"}},
		Kinds:    []reports.AccountKind{domain.TypeChecking, domain.TypeSavings, domain.TypeCash, domain.TypeCreditCard},
	}
	if !reflect.DeepEqual(p.Choices, want) {
		t.Errorf("choices: %+v", p.Choices)
	}
}

func TestChecks(t *testing.T) {
	f, api := household(t)
	if p := page(t, api, march); len(p.Checks) != 1 || p.Checks[0] != (reports.Check{Kind: reports.Uncategorized, Count: 1, Amount: usd(6000), Percent: 5}) {
		t.Errorf("checks: %+v", p.Checks)
	}
	out, in := paid("to savings", on(3, 16), -40000, ""), paid("from checking", on(3, 16), 40000, "")
	out.Reviewed, in.Reviewed, in.AccountID = false, false, "card"
	kerneltest.Seed(t, f, kernel.Transactions, out, in)
	if p := page(t, api, march); len(p.Checks) != 2 || p.Checks[0] != (reports.Check{Kind: reports.Transfers, Count: 1, Amount: usd(40000)}) {
		t.Errorf("a likely transfer: %+v", p.Checks)
	}
	value(t, f, kernel.SettingValues, "cashflux:review-resolutions", `{"to savings":{"state":"dismissed"}}`)
	if p := page(t, api, march); slices.ContainsFunc(p.Checks, func(c reports.Check) bool { return c.Kind == reports.Transfers }) {
		t.Errorf("somebody said that it is none: %+v", p.Checks)
	}
}

func TestCheckedThrough(t *testing.T) {
	f, api := household(t)
	checked := func(id, currency, bank string, kind domain.AccountType, days ...time.Time) {
		a := account(id, currency, bank, kind)
		for _, day := range days {
			a.Reconciliations = append(a.Reconciliations, domain.Reconciliation{At: day, StatementDate: day, StatementBalance: money.New(900000, currency)})
		}
		kerneltest.Seed(t, f, kernel.Accounts, a)
	}
	checked("checking", "USD", "b1", domain.TypeChecking, on(1, 31), on(2, 28))
	if p := page(t, api, march); !p.Basis.CheckedThrough.IsZero() {
		t.Errorf("one never was: %v", p.Basis.CheckedThrough)
	}
	checked("euro", "EUR", "b2", domain.TypeSavings, on(2, 15))
	if p := page(t, api, march); !p.Basis.CheckedThrough.Equal(on(2, 15)) {
		t.Errorf("checked through %v", p.Basis.CheckedThrough)
	}
}

func TestFindings(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Events,
		domain.Event{ID: "trip", Name: "Trip", Start: on(2, 20), End: on(3, 4)}, domain.Event{ID: "move", Name: "Move", Start: on(3, 7)},
		domain.Event{ID: "party", Name: "Party", Start: on(3, 7)}, domain.Event{ID: "past", Name: "Past", Start: on(2, 1)},
		domain.Event{ID: "next", Name: "Next", Start: on(3, 19)})
	// The party cost nothing. What the trip cost in February belongs to February, and the shoes cost 60
	// after 40 came back.
	for transaction, event := range map[string]string{"shoes": "move", "mart": "move", "lunch": "move", "move-from": "move", "hidden": "party", "tonight": "trip", "feb-late": "trip", "rent": "past"} {
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "in-" + transaction, Kind: domain.TxnLinkEventTxn, EventID: event, TxnIDs: []string{transaction}})
	}
	p := page(t, api, march)
	kinds := []string{}
	for _, finding := range p.Findings {
		kinds = append(kinds, string(finding.Kind)+finding.EventID+finding.TransactionID+finding.Step.ID)
	}
	if !slices.Equal(kinds, []string{"fees", "biggestrent", "dearest2026-03-02", "eventmove", "eventtrip", "freeDays"}) {
		t.Errorf("findings: %q", kinds)
	}
	if *p.Findings[0].Amount != usd(500) || *p.Findings[1].Amount != usd(100000) || p.Findings[5].Count != 12 ||
		*p.Findings[3].Amount != usd(6000+5000+2000) || *p.Findings[4].Amount != usd(1000) {
		t.Errorf("findings: %+v", p.Findings)
	}
	kerneltest.Seed(t, f, kernel.Transactions, paid("Overdraft fee", on(3, 11), -500, "gifts"))
	view := march
	view.Time = reports.Time{Kind: reports.Days, From: on(3, 12), To: on(3, 18)}
	p = page(t, api, view)
	last := p.Findings[len(p.Findings)-1]
	if last.Kind != reports.Deductible || *last.Amount != usd(2500) || last.Year != 2026 {
		t.Errorf("deductible: %+v", p.Findings)
	}
	// Taxes are those of the household, also on a page about Ann, which says so.
	anns := view
	anns.MemberIDs = []string{"ann"}
	hers := page(t, api, anns)
	if of := hers.Findings[len(hers.Findings)-1]; last.Household || of.Kind != reports.Deductible || !of.Household || *of.Amount != *last.Amount {
		t.Errorf("deductible for Ann: %+v", hers.Findings)
	}
	view.Time = reports.Time{Kind: reports.Days, From: on(3, 1), To: on(3, 2)}
	p = page(t, api, view)
	if !slices.ContainsFunc(p.Findings, func(f reports.Finding) bool { return f.Kind == reports.BillShare && f.Percent == 100 }) {
		t.Errorf("bills: %+v", p.Findings)
	}
}

func TestRhythm(t *testing.T) {
	f, api := household(t)
	r := page(t, api, march).Rhythm
	// 1000, 60, 50, 20, 10 and 5 dollars on six days.
	if r.Payments != 6 || r.Average != usd(19083) || r.Middle != usd(2000) || r.FreeDays != 12 || r.Busiest != time.Monday {
		t.Errorf("rhythm: %+v", r)
	}
	if len(r.Weekdays) != 7 || r.Weekdays[0].Day != time.Sunday || r.Weekdays[1].Amount != usd(100000) {
		t.Errorf("weekdays: %+v", r.Weekdays)
	}
	value(t, f, kernel.SettingValues, "cashflux:prefs", `{"weekStart":"monday"}`)
	if r := page(t, api, march).Rhythm; r.Weekdays[0].Day != time.Monday || r.Weekdays[6].Day != time.Sunday {
		t.Errorf("a week from Monday: %+v", r.Weekdays)
	}
}

// Nobody marked a corrected balance to be left out, so it is not among those that somebody did (#680).
func TestCorrectedBalances(t *testing.T) {
	f, api := household(t)
	before := page(t, api, march)
	down, _ := provisional.New("down", "checking", "", 10000, 6000, "USD", on(3, 9), f.Now())
	up, _ := provisional.New("up", "euro", "", 0, 500, "EUR", on(3, 10), f.Now())
	early, _ := provisional.New("early", "checking", "", 0, 700, "USD", on(2, 9), f.Now())
	kerneltest.Seed(t, f, kernel.Transactions, down, up, early)
	after := page(t, api, march)
	if b := after.Basis; b.Corrected != 2 || b.CorrectedAmount.Amount != usd(-3000) || !b.CorrectedAmount.Complete() {
		t.Errorf("corrections: %+v", b)
	}
	after.Basis.Corrected, after.Basis.CorrectedAmount = 0, before.Basis.CorrectedAmount
	if !reflect.DeepEqual(after.Basis, before.Basis) || !reflect.DeepEqual(after.In, before.In) || !reflect.DeepEqual(after.Out, before.Out) {
		t.Errorf("something else changed: %+v, before %+v", after.Basis, before.Basis)
	}
}

func TestEmpty(t *testing.T) {
	f, api := empty(t, "USD")
	f.Identity.Become(domain.RoleViewer)
	if p := page(t, api, march); !p.Empty || p.CanEdit || !p.Today.Equal(on(3, 18)) || p.Steps != nil {
		t.Errorf("nothing yet: %+v", p)
	}
}

func TestAmountsTooLarge(t *testing.T) {
	f, api := household(t)
	f.Broken("these amounts do not fit", integrity.CheckBalance)
	const huge = -9_000_000_000_000_000_000
	kerneltest.Seed(t, f, kernel.Transactions, paid("a", on(3, 3), huge, "home"), paid("b", on(3, 3), huge, "home"))
	ctx := t.Context()
	_, page := api.Page(ctx, march)
	_, line := api.Line(ctx, march, "home", 1)
	_, table := api.Table(ctx, march)
	_, full := api.Full(ctx, march)
	_, file := api.File(ctx, march, reports.FileRequest{Kind: reports.CategoriesFile})
	for i, err := range []error{page, line, table, full, file} {
		if !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%d: %v", i, err)
		}
	}
}

func TestOnlyATimeThatThereIsIsRemembered(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	for name, view := range map[string]reports.View{
		"another kind of time":       {Time: reports.Time{Kind: "century"}},
		"months without end":         {Time: reports.Time{Kind: reports.Months, Months: 1 << 40}},
		"months below zero":          {Time: reports.Time{Kind: reports.Months, Months: -3}},
		"compared with nobody knows": {Time: reports.Time{Kind: reports.Month}, Against: "tomorrow"},
	} {
		if _, err := api.Choose(t.Context(), view.Time, view.Against); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("choosing %s: %v", name, err)
		}
		if _, err := api.SaveView(t.Context(), "v", "Mine", view); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("saving %s: %v", name, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused time was remembered")
	}
}
