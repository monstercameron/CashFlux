// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// told is a payment as an answer names it. Money that came in is SayReceived.
func (b *books) told(entry lookback.Entry) (Fact, error) {
	t := entry.Transaction
	out := Fact{Kind: SayReceived, Name: cmp.Or(shop(t), b.names[t.CategoryID]), Amount: entry.Own, Day: dateutil.CalendarDayUTC(t.Date)}
	if !entry.Own.IsNegative() {
		return out, nil
	}
	var err error
	out.Kind = SayPaid
	out.Amount, err = entry.Own.NegChecked()
	return out, err
}

// payment adds the figure of a payment, in the currency it was made in.
func (a *answer) payment(f Fact, id string) {
	a.figure(FigurePayment, f.Name, kernel.Total{Amount: f.Amount}, OfTransactions, id, lookback.Period{From: f.Day, To: f.Day})
	a.figures[len(a.figures)-1].Says.Day = f.Day
}

// sayLargest names the payment that took the most, this month when the question does not say when. Nothing
// dated after today counts, and neither do transfers. What came back of a purchase is taken off it.
func (b *books) sayLargest(q asks) (answer, error) {
	days := q.days
	if !q.timed {
		days = lookback.Month(b.Today)
	}
	if len(q.words) > 0 || days.From.After(b.Today) {
		return cannot(Detail), nil
	}
	days = days.Until(b.Today)
	total, _, err := b.spentOn("", days)
	if err != nil {
		return answer{}, err
	}
	var out answer
	var largest lookback.Entry
	most := money.Zero(b.Rates.Base)
	for _, entry := range b.spent.Entries(days, lookback.Out) {
		if entry.NoRate {
			continue
		}
		amount, err := entry.Amount()
		if err != nil {
			return answer{}, err
		}
		if amount.Amount >= most.Amount {
			largest, most = entry, amount
		}
	}
	if most.IsPositive() {
		fact, err := b.told(largest)
		if err != nil {
			return answer{}, err
		}
		out.payment(fact, largest.Transaction.ID)
		fact.Kind = SayLargest
		out.says = []Fact{fact}
	}
	out.outOf(total, days)
	return out, nil
}

// sayMost names the category that took the most, this month when the question does not say when.
func (b *books) sayMost(q asks) (answer, error) {
	days := q.days
	if !q.timed {
		days = lookback.Month(b.Today)
	}
	if len(q.words) > 0 || days.From.After(b.Today) {
		return cannot(Detail), nil
	}
	days = days.Until(b.Today)
	total, _, err := b.spentOn("", days)
	if err != nil {
		return answer{}, err
	}
	rows, err := b.byRoot(days)
	if err != nil {
		return answer{}, err
	}
	var out answer
	if len(rows) > 0 && rows[0].NoRate == "" && rows[0].Amount.IsPositive() {
		name := b.names[rows[0].Key]
		out.says = []Fact{{Kind: SayMost, Name: name, Amount: rows[0].Amount, Day: days.From, Until: days.To}}
		if name != "" {
			out.figure(FigureSpent, name, kernel.Total{Amount: rows[0].Amount}, OfTransactions, rows[0].Key, days)
		}
	}
	out.outOf(total, days)
	return out, nil
}

// outOf ends an answer about a part of the spending with all of it.
func (a *answer) outOf(total kernel.Total, days lookback.Period) {
	a.figure(FigureSpent, "", total, OfTransactions, "", days)
	if total.Amount.IsZero() && total.Complete() {
		a.says = []Fact{{Kind: SaySpentNothing, Day: days.From, Until: days.To}}
		return
	}
	a.say(Fact{Kind: SayOutOf, Amount: total.Amount, Day: days.From, Until: days.To}, total)
}

// sayLatest names the latest payments up to today, and with all also what came in. A payment that is
// planned for a later day has not happened (#573).
func (b *books) sayLatest(q asks, all bool) (answer, error) {
	if len(q.words) > 0 || q.timed {
		return cannot(Detail), nil
	}
	days := lookback.Period{From: b.Today, To: b.Today}
	if first, any := b.spent.First(); any {
		days.From = first
	}
	entries := b.spent.Entries(days, lookback.Out)
	if all {
		entries = append(entries, b.spent.Entries(days, lookback.In)...)
	}
	slices.SortFunc(entries, func(x, y lookback.Entry) int {
		return cmp.Or(
			dateutil.CalendarDayUTC(y.Transaction.Date).Compare(dateutil.CalendarDayUTC(x.Transaction.Date)),
			cmp.Compare(x.Transaction.ID, y.Transaction.ID),
		)
	})
	var out answer
	for _, entry := range entries[:min(len(entries), longestList)] {
		fact, err := b.told(entry)
		if err != nil {
			return answer{}, err
		}
		out.says = append(out.says, fact)
		out.payment(fact, entry.Transaction.ID)
	}
	if len(out.says) == 0 {
		month := lookback.Month(b.Today).Until(b.Today)
		out.says = []Fact{{Kind: SaySpentNothing, Day: month.From, Until: month.To}}
	}
	return out, nil
}

// sayHealth says what Health does. h is nil when nobody can ask it.
func sayHealth(h *Health) answer {
	if h == nil {
		return cannot(Totals)
	}
	out := answer{says: []Fact{{Kind: SayHealth, Count: h.Points, Other: h.Band}}}
	if h.Band == "" {
		out.says = []Fact{{Kind: SayNoHealth, Day: h.Ready}}
	}
	if len(h.Missing) > 0 {
		out.says = append(out.says, Fact{Kind: SayMissing, Currencies: h.Missing})
	}
	return out
}
