// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

const (
	mostFindings = 6
	mostEvents   = 2
	leastSteps   = 3  // that something can be the dearest of
	billsPercent = 25 // from which the part of the bills is worth a word
	daysOfWeek   = 7
)

// rhythm says when money is spent.
func (r *report) rhythm(p *Page) error {
	if r.hasRhythm {
		out := r.rhythmOut
		out.Weekdays = slices.Clone(r.rhythmOut.Weekdays)
		p.Rhythm = out
		return nil
	}
	habits, err := r.book.Habits(r.span.period(), r.first)
	if err != nil {
		return err
	}
	preferences, err := kernelread.Preferences(r.r)
	if err != nil {
		return err
	}
	out := Rhythm{Payments: habits.Count, Average: habits.Average, Middle: habits.Middle, FreeDays: habits.Free}
	start := preferences.WeekStartWeekday()
	for i := range daysOfWeek {
		on := (start + time.Weekday(i)) % daysOfWeek
		out.Weekdays = append(out.Weekdays, Weekday{Day: on, Amount: habits.Weekdays[on]})
	}
	out.Busiest = slices.MaxFunc(out.Weekdays, func(a, b Weekday) int { return cmp.Compare(a.Amount.Amount, b.Amount.Amount) }).Day
	r.rhythmOut, r.hasRhythm = out, true
	out.Weekdays = slices.Clone(r.rhythmOut.Weekdays)
	p.Rhythm = out
	return nil
}

// charges tells bank fees and interest from everything else.
func (f *facts) charges() splitter {
	return splitter{
		by: lookback.Whole(func(t domain.Transaction, line counted.Line) string {
			if lookback.ChargeOf(t.Desc, t.Payee, f.category[line.CategoryID].Name) == lookback.NoCharge {
				return ""
			}
			return FeesID
		}),
		line: func(key string) Line { return Line{ID: key} },
	}
}

// spentOn returns what was spent under one key, and the currencies that are not in it.
func (r *report) spentOn(by lookback.By, key string) (kernel.Total, error) {
	rows, err := r.book.Rows(r.span.period(), lookback.Out, func(t domain.Transaction, line counted.Line) []lookback.Part {
		parts := by(t, line)
		for i, part := range parts {
			parts[i].Out = part.Key != key
		}
		return parts
	})
	if err != nil {
		return kernel.Total{}, err
	}
	return r.oneRow(rows), nil
}

// says reports whether a total is worth a finding: something is in it, or is left out of it.
func says(sum kernel.Total) bool { return sum.Amount.IsPositive() || !sum.Complete() }

// findings are the things worth knowing, the most important first.
func (r *report) findings(p *Page) error {
	fees, err := r.spentOn(r.charges().by, FeesID)
	if err != nil {
		return err
	}
	if says(fees) {
		p.Findings = append(p.Findings, Finding{Kind: Fees, Amount: &fees.Amount, Missing: fees.Missing})
	}
	if err := r.biggest(p); err != nil {
		return err
	}
	if p.Finished >= leastSteps && r.dearest != nil {
		p.Findings = append(p.Findings, Finding{Kind: Dearest, Step: *r.dearest, Amount: &r.dearest.Out})
	}
	if err := r.events(p); err != nil {
		return err
	}
	if p.Rhythm.FreeDays > 0 && p.Rhythm.Payments > 0 {
		p.Findings = append(p.Findings, Finding{Kind: FreeDays, Count: p.Rhythm.FreeDays})
	}
	if p.Out.Amount.IsPositive() {
		bills, err := r.spentOn(r.byClass().by, string(domain.ClassFixed))
		if err != nil {
			return err
		}
		part, err := percent(bills.Amount, p.Out.Amount)
		if err != nil {
			return err
		}
		if *part >= billsPercent {
			p.Findings = append(p.Findings, Finding{Kind: BillShare, Percent: *part})
		}
	}
	if len(p.Findings) < mostFindings {
		year := r.span.To.Year()
		_, sum, err := r.deductible(year)
		if err != nil {
			return err
		}
		if says(sum) {
			p.Findings = append(p.Findings, Finding{Kind: Deductible, Amount: &sum.Amount, Missing: sum.Missing, Year: year, Household: len(r.view.MemberIDs) > 0})
		}
	}
	p.Findings = p.Findings[:min(len(p.Findings), mostFindings)]
	return nil
}

// biggest finds the largest payment, when there are several to choose from.
func (r *report) biggest(p *Page) error {
	var best lookback.Entry
	var bestAmount int64
	count := 0
	err := r.book.Visit(r.span.period(), lookback.Out, func(entry lookback.Entry) error {
		if !entry.IsPayment() {
			return nil
		}
		count++
		if entry.NoRate {
			return nil
		}
		amount, err := entry.Amount()
		if err != nil {
			return err
		}
		if amount.IsPositive() && (bestAmount == 0 || amount.Amount > bestAmount ||
			(amount.Amount == bestAmount && entry.Transaction.ID < best.Transaction.ID)) {
			best, bestAmount = entry, amount.Amount
		}
		return nil
	})
	if err != nil || count < 2 || bestAmount == 0 {
		return err
	}
	t := best.Transaction
	amount := r.zero()
	amount.Amount = bestAmount
	p.Findings = append(p.Findings, Finding{
		Kind: Biggest, Name: r.shop(t), Day: day(t), Amount: &amount, TransactionID: t.ID,
	})
	return nil
}

// events adds the latest things the household noted in this time and spent money on. One without a
// last day belongs to its first one only.
func (r *report) events(p *Page) error {
	noted, err := kernel.List(r.r, kernel.Events)
	if err != nil {
		return err
	}
	noted = slices.DeleteFunc(noted, func(e domain.Event) bool {
		end := e.End
		if end.IsZero() {
			end = e.Start
		}
		return keepDay(e.Start) > keepDay(r.span.To) || keepDay(end) < keepDay(r.span.From)
	})
	noted = byName(noted, func(e domain.Event) (string, string) { return e.Name, e.ID })
	slices.SortStableFunc(noted, func(a, b domain.Event) int { return b.Start.Compare(a.Start) })
	found := 0
	for _, event := range noted {
		if found == mostEvents {
			break
		}
		cost, err := r.spentOn(r.ofEvent(event.ID), event.ID)
		if err != nil {
			return err
		}
		if !says(cost) {
			continue
		}
		p.Findings = append(p.Findings, Finding{Kind: Event, Name: event.Name, Day: event.Start, Amount: &cost.Amount, Missing: cost.Missing, EventID: event.ID})
		found++
	}
	return nil
}

// ofEvent tells the transactions that belong to an event from all others.
func (f *facts) ofEvent(eventID string) lookback.By {
	belongs := map[string]bool{}
	for _, link := range f.links {
		if link.Kind == domain.TxnLinkEventTxn && link.EventID == eventID {
			belongs[link.Primary()] = true
		}
	}
	return lookback.Whole(func(t domain.Transaction, _ counted.Line) string {
		if belongs[t.ID] {
			return eventID
		}
		return ""
	})
}

func (r *report) choices(p *Page) error {
	used := map[string]bool{}
	for _, t := range r.all {
		used[t.AccountID] = true
	}
	kinds, banks := map[AccountKind]bool{}, map[string]bool{}
	for _, account := range r.accounts {
		if account.Archived && !used[account.ID] {
			continue
		}
		p.Choices.Accounts = append(p.Choices.Accounts, Choice{ID: account.ID, Name: account.Name})
		kinds[account.Type], banks[account.InstitutionID] = true, true
	}
	for _, member := range r.members {
		p.Choices.Members = append(p.Choices.Members, Choice{ID: member.ID, Name: member.Name})
	}
	for _, bank := range r.banks {
		if banks[bank.ID] {
			p.Choices.Banks = append(p.Choices.Banks, Choice{ID: bank.ID, Name: bank.Name})
		}
	}
	for _, kind := range domain.AllAccountTypes {
		if kinds[kind] {
			p.Choices.Kinds = append(p.Choices.Kinds, kind)
		}
	}
	p.Choices.Accounts, p.Choices.Members = several(p.Choices.Accounts), several(p.Choices.Members)
	p.Choices.Banks, p.Choices.Kinds = several(p.Choices.Banks), several(p.Choices.Kinds)
	return nil
}

// several returns a list that there is something to choose in.
func several[T any](list []T) []T {
	if len(list) < 2 {
		return nil
	}
	return list
}

// saved adds what the member saved and what earlier versions kept.
func (r *report) saved(p *Page) error {
	kept, err := r.kept()
	if err != nil {
		return err
	}
	if p.Views, err = kept.views(); err != nil {
		return err
	}
	if p.ActiveViewID, err = r.active(p.Views); err != nil {
		return err
	}
	copies, err := r.copies()
	p.Copies = len(copies)
	return err
}
