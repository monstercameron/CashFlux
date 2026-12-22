// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

func answerOf(p reports.Page, then []payment, categories reports.List) reports.Answer {
	spent := p.Out.Amount
	a := reports.Answer{Case: reports.Alone, Amount: spent}
	switch {
	case spent.IsZero() && len(p.Out.Missing) > 0:
		return reports.Answer{Case: reports.NoRates, Amount: spent}
	case spent.IsZero():
		return reports.Answer{Case: reports.NothingSpent, Amount: spent}
	case p.Before != nil:
		a.Case, a.Change = reports.Compared, *changeOf(spent.Amount, sum(direction(then, false)).Amount.Amount)
	}
	switch {
	case len(p.Out.Missing)+len(p.In.Missing) > 0:
		a.Because = reports.LeavesOut
	case p.In.Amount.IsZero():
		a.Because = reports.NothingCameIn
	case p.Kept.IsNegative():
		a.Because, a.Difference = reports.Overspent, usd(-p.Kept.Amount)
	default:
		a.Because, a.Line = reports.Largest, categories.Lines[0]
		for _, line := range categories.Lines {
			if a.Case == reports.Compared && line.Change.Way == a.Change.Way && (a.Because == reports.Largest || line.Change.By.Amount > a.Line.Change.By.Amount) {
				a.Because, a.Line = map[reports.ChangeWay]reports.Because{reports.More: reports.Grew, reports.Less: reports.Fell, reports.Same: reports.Largest}[a.Change.Way], line
			}
		}
	}
	return a
}

// shares divides a hundred dollars that came in.
func shares(categories reports.List, kept, came int64) []reports.Share {
	lines, others := categories.Lines, reports.Line{Kind: reports.Others}
	var cents []int64
	var out []reports.Share
	add := func(line reports.Line, amount int64) {
		cents, out = append(cents, amount), append(out, reports.Share{Line: line})
	}
	rest := int64(0)
	for i, line := range lines {
		if i < 10 {
			add(line, line.Amount.Amount)
		} else {
			rest += line.Amount.Amount
		}
	}
	if rest > 0 {
		add(others, rest)
	}
	if kept < 0 {
		add(reports.Line{Kind: reports.FromSavings}, kept)
	} else {
		add(reports.Line{Kind: reports.KeptMoney}, kept)
	}
	for i, share := range parts(cents, came) {
		out[i].OfHundred = usd(int64(share) * 100)
	}
	return out
}

func checksOf(p reports.Page, out []payment) []reports.Check {
	doubt := reports.Check{Kind: reports.Transfers, Amount: usd(0)}
	for _, payment := range out {
		if payment.transfer {
			doubt.Count++
			doubt.Amount.Amount += payment.cents
		}
	}
	if doubt.Count == 0 {
		return nil
	}
	checks := []reports.Check{doubt}
	if percent := int(doubt.Amount.Amount * 100 / p.Out.Amount.Amount); percent >= 5 {
		checks = append(checks, reports.Check{Kind: reports.Uncategorized, Amount: doubt.Amount, Percent: percent})
	}
	return checks
}

func findingsOf(p reports.Page, out []payment) []reports.Finding {
	if len(out) == 0 {
		return nil
	}
	fees, bills, deductible, biggest := usd(0), int64(0), usd(0), out[0]
	for _, payment := range out {
		if payment.cents > biggest.cents {
			biggest = payment
		}
		if payment.category == reports.FeesID {
			fees.Amount += payment.cents
		}
		if payment.class == reports.Bills {
			bills += payment.cents
		}
		if _, ok := exampleLines[payment.category]; ok && payment.day.Year() == p.Span.To.Year() {
			deductible.Amount += payment.cents
		}
	}
	found := []reports.Finding{{Kind: reports.Biggest, Name: biggest.name, Day: biggest.day, Amount: usdOf(biggest.cents), TransactionID: biggest.id}}
	if fees.IsPositive() {
		found = append([]reports.Finding{{Kind: reports.Fees, Amount: &fees}}, found...)
	}
	if p.Finished >= 3 && p.StepKind != reports.Daily {
		dearest := slices.MaxFunc(p.Steps, func(a, b reports.Step) int { return cmp.Compare(a.Out.Amount, b.Out.Amount) })
		found = append(found, reports.Finding{Kind: reports.Dearest, Step: dearest, Amount: &dearest.Out})
	}
	if percent := int(bills * 100 / max(p.Out.Amount.Amount, 1)); percent >= 25 {
		found = append(found, reports.Finding{Kind: reports.BillShare, Percent: percent})
	}
	if p.Rhythm.FreeDays > 0 {
		found = append(found, reports.Finding{Kind: reports.FreeDays, Count: p.Rhythm.FreeDays})
	}
	if trip := exampleDay(2026, time.July, 18); !trip.Before(p.Span.From) && !trip.After(p.Span.To) {
		found = append(found, reports.Finding{Kind: reports.Event, Name: "Week at the coast", Day: trip, EventID: "coast"})
	}
	if deductible.IsPositive() && len(found) < 6 {
		found = append(found, reports.Finding{Kind: reports.Deductible, Amount: &deductible, Year: p.Span.To.Year()})
	}
	return found
}

func rhythm(out []payment, days int) reports.Rhythm {
	r, spent := reports.Rhythm{Payments: len(out), Average: usd(0), Middle: usd(0)}, map[time.Time]bool{}
	for day := range 7 {
		r.Weekdays = append(r.Weekdays, reports.Weekday{Day: time.Weekday(day), Amount: usd(0)})
	}
	for _, p := range out {
		spent[p.day] = true
		r.Weekdays[p.day.Weekday()].Amount.Amount += p.cents
	}
	r.FreeDays = days - len(spent)
	r.Busiest = slices.MaxFunc(r.Weekdays, func(a, b reports.Weekday) int { return cmp.Compare(a.Amount.Amount, b.Amount.Amount) }).Day
	if len(out) > 0 {
		sorted := slices.SortedFunc(slices.Values(out), func(a, b payment) int { return cmp.Compare(a.cents, b.cents) })
		r.Average, r.Middle = usd(sum(out).Amount.Amount/int64(len(out))), usd(sorted[(len(sorted)-1)/2].cents)
	}
	return r
}

// paidFor is a payment in the currency it was paid in.
func paidFor(p payment) reports.Payment {
	out := reports.Payment{TransactionID: p.id, Name: p.name, Account: accountOf(p).name, Day: p.day, Counted: usd(p.cents)}
	if p.paid != nil {
		out.Counted = *p.paid
	}
	if p.returned > 0 {
		out.Whole, out.Returned = usdOf(p.cents+p.returned), usdOf(p.returned)
	}
	return out
}

func (e *example) Tax(_ context.Context, year int) (reports.Tax, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	year = cmp.Or(year, exampleToday.Year())
	t := reports.Tax{Today: exampleToday, CanEdit: true, Span: e.span(reports.Time{Kind: reports.Year, From: exampleDay(year, 1, 1)}), Draft: e.drafts[year]}
	t.Draft.Year = year
	t.Income = []reports.Choice{{ID: "freelance", Name: "Freelance work"}, {ID: "salary", Name: "Salary"}}
	t.DueDays = []time.Time{exampleDay(year, 4, 15), exampleDay(year, 6, 15), exampleDay(year, 9, 15), exampleDay(year+1, 1, 15)}
	now := e.within(reports.View{}, t.Span)
	deducted := slices.DeleteFunc(slices.Clone(now), func(p payment) bool { _, ok := exampleLines[p.category]; return !ok })
	t.Deductible = sum(deducted)
	for _, key := range []string{"22", "24b", "27a", ""} {
		line := list(slices.DeleteFunc(slices.Clone(deducted), func(p payment) bool { return exampleLines[p.category] != key }), nil, false, reports.ByCategory, false)
		if len(line.Lines) > 0 {
			t.Lines = append(t.Lines, reports.TaxLine{Key: key, Code: strings.Replace(key, "27a", "27b", 1), Total: line.Total.Amount, Categories: line.Lines})
		}
	}
	if year == exampleToday.Year() {
		t.Sales = &reports.Sales{
			Long:     []reports.Sale{{ID: "sale-1", Name: "World index fund", Day: exampleDay(year, 5, 12), Gain: usd(1_140_00)}},
			Short:    []reports.Sale{{ID: "sale-2", Name: "Halden Robotics", Day: exampleDay(year, 8, 3), Gain: usd(-5_340_00)}},
			LongGain: usd(1_140_00), ShortGain: usd(-5_340_00), LossNow: usdOf(3_000_00), LossLater: usdOf(1_200_00),
		}
	}
	if len(t.Draft.IncomeCategoryIDs) > 0 && t.Draft.Rate != nil {
		t.Estimate = estimate(t, sum(slices.DeleteFunc(now, func(p payment) bool { return !p.in || !slices.Contains(t.Draft.IncomeCategoryIDs, p.category) })))
	}
	return t, nil
}

func estimate(t reports.Tax, income kernel.Total) *reports.Estimate {
	out := &reports.Estimate{Income: income.Amount, Deductions: t.Deductible.Amount, SafePercent: 100, Safe: t.Draft.LastTax, Sent: usd(0), DueDay: t.DueDays[3]}
	out.YearTax = usd(max(out.Income.Amount-out.Deductions.Amount, 0) * int64(*t.Draft.Rate) / 10_000 * 365 / int64(t.Span.Days))
	for _, sent := range t.Draft.Sent {
		if sent != nil {
			out.Sent.Amount += sent.Amount
		}
	}
	needed := out.YearTax.Amount * 90 / 100
	if out.Safe != nil {
		needed = min(needed, out.Safe.Amount)
	}
	out.Due = usd(max(needed-out.Sent.Amount, 0))
	return out
}

func (e *example) EditTax(ctx context.Context, edit reports.TaxEdit) (kernel.Receipt, error) {
	if edit.Rate != nil && (*edit.Rate <= 0 || *edit.Rate >= 100_00) {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "rate", Code: reports.ProblemRate}}}
	}
	return e.change(ctx, func() { e.drafts[edit.Year] = edit.TaxDraft })
}
