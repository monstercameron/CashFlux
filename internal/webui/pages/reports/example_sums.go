// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// monthsBack goes back in the calendar. A day the month does not have is its last.
func monthsBack(day time.Time, months int) time.Time {
	first := day.AddDate(0, -months, 1-day.Day())
	return first.AddDate(0, 0, min(day.Day(), first.AddDate(0, 1, -1).Day())-1)
}

func spanOf(from, to time.Time, of reports.Time, running bool) reports.Span {
	return reports.Span{Time: of, From: from, To: to, Running: running, Days: int(to.Sub(from).Hours()/24) + 1}
}

func (e *example) span(asked reports.Time) reports.Span {
	if asked.Kind == reports.LastUsed {
		asked = e.last
	}
	from, to := asked.From, exampleToday
	switch asked.Kind {
	case reports.Month:
		to = from.AddDate(0, 1, -1)
	case reports.Year:
		to = from.AddDate(1, 0, -1)
	case reports.Months:
		from = monthsBack(exampleToday, asked.Months-1).AddDate(0, 0, 1-exampleToday.Day())
	case reports.AllDays:
		from = exampleFirst
	case reports.Days:
		from, to = asked.From, asked.To
		if to.Before(from) {
			from, to = to, from
		}
	}
	if !to.Before(exampleToday) {
		return spanOf(from, exampleToday, asked, asked.Kind != reports.Days && asked.Kind != reports.AllDays)
	}
	return spanOf(from, to, asked, false)
}

func (e *example) before(now reports.Span, against reports.Against) (*reports.Span, reports.Against) {
	if against == reports.AsUsual {
		against = reports.YearBefore
		if now.Days <= 31 {
			against = reports.TimeBefore
		}
	}
	months := 12
	if against == reports.Nothing {
		return nil, against
	}
	if against == reports.TimeBefore {
		switch kind := now.Time.Kind; {
		case kind == reports.Month, kind == reports.Months && now.Time.Months == 1:
			months = 1
		case kind != reports.Year:
			months = 0
		}
	}
	from, to := monthsBack(now.From, months), monthsBack(now.To, months)
	if months == 0 {
		from, to = now.From.AddDate(0, 0, -now.Days), now.From.AddDate(0, 0, -1)
	} else if !now.Running && now.Time.Kind == reports.Month {
		to = from.AddDate(0, 1, -1)
	}
	if from.Before(exampleFirst) {
		return nil, against
	}
	span := spanOf(from, to, now.Time, now.Running)
	return &span, against
}

// within returns the payments of a time that match the filters.
func (e *example) within(view reports.View, span reports.Span) []payment {
	var out []payment
	for _, p := range e.payments {
		account := accountOf(p)
		if !p.day.Before(span.From) && !p.day.After(span.To) &&
			(len(view.AccountIDs) == 0 || slices.Contains(view.AccountIDs, p.account)) &&
			(len(view.MemberIDs) == 0 || slices.Contains(view.MemberIDs, cmp.Or(p.member, reports.None))) &&
			(view.BankID == "" || view.BankID == account.bank) && (view.Kind == "" || view.Kind == account.kind) {
			out = append(out, p)
		}
	}
	return out
}

func direction(all []payment, in bool) []payment {
	return slices.DeleteFunc(slices.Clone(all), func(p payment) bool { return p.in != in })
}

func sum(all []payment) kernel.Total {
	total := kernel.Total{Amount: usd(0)}
	for _, p := range all {
		total.Amount.Amount += p.cents
		if p.noRate {
			total.Missing = []string{p.paid.Currency}
		}
	}
	return total
}

// lineOf says in which line a payment stands.
func lineOf(p payment, by reports.By) reports.Line {
	record := func(prefix, id, name string) reports.Line {
		if id == "" {
			return reports.Line{ID: cmp.Or(prefix, reports.None), Kind: reports.NoValue}
		}
		return reports.Line{ID: prefix + id, Name: name}
	}
	switch {
	case p.noRate:
		return reports.Line{Kind: reports.NoRate, Amount: *p.paid}
	case p.in:
		return record("in:", p.category, exampleCategories[p.category])
	case by == reports.ByShop:
		return record("shop:", strings.ToLower(p.name), p.name)
	case by == reports.ByMember:
		return record("member:", p.member, map[string]string{"nora": "Nora", "ben": "Ben"}[p.member])
	case by == reports.ByTag:
		return record("tag:", p.tag, p.tag)
	case by == reports.ByClass:
		return reports.Line{ID: "class:" + string(p.class), Kind: p.class}
	case by == reports.ByPayment:
		return reports.Line{Name: p.name, TransactionID: p.id, Day: p.day, Account: accountOf(p).name}
	}
	return record("", p.category, exampleCategories[p.category])
}

// parts rounds the parts of a whole so that they come to 100.
func parts(values []int64, whole int64) []int {
	out, left := make([]int, len(values)), 100
	rest := func(i int) int64 { return values[i]*100 - int64(out[i])*whole }
	for i, v := range values {
		out[i] = int(v * 100 / whole)
		left -= out[i]
	}
	for ; left > 0; left-- {
		largest := 0
		for i := range values {
			if rest(i) > rest(largest) {
				largest = i
			}
		}
		out[largest]++
	}
	return out
}

func changeOf(now, before int64) *reports.Change {
	by := max(now-before, before-now)
	switch {
	case by < 100:
		return &reports.Change{Way: reports.Same, By: usd(by)}
	case before == 0:
		return &reports.Change{Way: reports.Fresh, By: usd(by)}
	case now < before:
		return &reports.Change{Way: reports.Less, By: usd(by)}
	}
	return &reports.Change{Way: reports.More, By: usd(by)}
}

// list adds payments up by line, with what they were in the time before.
func list(now, before []payment, compared bool, by reports.By, mostChanged bool) reports.List {
	lines, was := map[string]*reports.Line{}, map[string]int64{}
	add := func(p payment, counts int64) string {
		line := lineOf(p, by)
		key := line.ID + line.TransactionID + string(line.Kind)
		if lines[key] == nil {
			line.Amount = cmp.Or(line.Amount, usd(0))
			lines[key] = &line
		}
		lines[key].Amount.Amount += counts
		return key
	}
	for _, p := range now {
		add(p, p.cents)
	}
	for _, p := range before {
		if by != reports.ByPayment && !p.noRate {
			was[add(p, 0)] += p.cents
		}
	}
	out := reports.List{Total: sum(now)}
	var cents []int64
	for _, key := range slices.Sorted(maps.Keys(lines)) {
		line := lines[key]
		if compared && by != reports.ByPayment && line.Kind != reports.NoRate {
			line.Change = changeOf(line.Amount.Amount, was[key])
		}
		out.Lines = append(out.Lines, *line)
	}
	slices.SortStableFunc(out.Lines, func(a, b reports.Line) int {
		if a.Kind == reports.NoRate || b.Kind == reports.NoRate {
			return strings.Compare(b.Amount.Currency, a.Amount.Currency)
		}
		if mostChanged && a.Change != nil && b.Change != nil {
			return cmp.Compare(b.Change.By.Amount, a.Change.By.Amount)
		}
		return cmp.Compare(b.Amount.Amount, a.Amount.Amount)
	})
	if by == reports.ByPayment && len(out.Lines) > 50 {
		others := reports.Line{Kind: reports.Others, Amount: usd(0)}
		for _, line := range out.Lines[50:] {
			others.Amount.Amount += line.Amount.Amount
		}
		out.Lines = append(out.Lines[:50:50], others)
	}
	for _, line := range out.Lines {
		if line.Kind != reports.NoRate {
			cents = append(cents, line.Amount.Amount)
		}
	}
	if whole := out.Total.Amount.Amount; whole > 0 {
		for i, percent := range parts(cents, whole) {
			out.Lines[i].Percent = &percent
		}
	}
	return out
}

// stepsOf divides a time and adds up what falls into each part.
func stepsOf(span reports.Span, all []payment, kind reports.StepKind) []reports.Step {
	var out []reports.Step
	for from := span.From; !from.After(span.To); {
		next, id := from.AddDate(0, 0, 1), from.Format(time.DateOnly)
		switch kind {
		case reports.Monthly:
			next, id = from.AddDate(0, 1, 1-from.Day()), from.Format("2006-01")
		case reports.Yearly:
			next, id = exampleDay(from.Year()+1, 1, 1), from.Format("2006")
		}
		step := reports.Step{ID: id, From: from, To: next.AddDate(0, 0, -1), In: usd(0), Out: usd(0)}
		if step.To.After(span.To) || kind != reports.Daily && !next.Before(exampleToday) {
			step.To, step.Running = span.To, span.To.Equal(exampleToday)
		}
		for _, p := range all {
			if !p.day.Before(step.From) && !p.day.After(step.To) {
				if p.in {
					step.In.Amount += p.cents
				} else {
					step.Out.Amount += p.cents
				}
			}
		}
		step.Kept = usd(step.In.Amount - step.Out.Amount)
		out, from = append(out, step), next
	}
	return out
}

func stepKind(days int) reports.StepKind {
	switch {
	case days <= 31:
		return reports.Daily
	case days <= 731:
		return reports.Monthly
	}
	return reports.Yearly
}
