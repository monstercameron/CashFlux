// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Given is what a transfer to a card did for the bills of the household.
type Given struct {
	// Bills is how much of what Came in paid each bill, by the id of its item. The rest is for purchases.
	Bills map[string]int64
	Came  int64
}

// inflow is a payment on a card with what it did for bills.
type inflow struct {
	debt  domain.Account
	entry string
	day   time.Time
	came  int64
	bills map[string]int64
}

// Given returns what each transfer to a card did for its bills, by the id of the entry with which it left its account. It is
// what budgets count: every bill once, in the period in which it is paid.
//
// It goes by the due dates that the payments were given to (allocate), the oldest open ones first. What is beyond them is
// for what was bought with the card. See settle in CashFlux.BillParts in formal/lean.
func (h Household) Given() (map[string]Given, error) {
	out := map[string]Given{}
	for _, card := range h.Accounts {
		if !card.Type.IsRevolving() || !hasBill(card) {
			continue // all that is paid on a loan counts for its bills, and nobody knows the due dates of the others
		}
		list, err := h.inflows(card)
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			if left, ok := h.leaving(x); ok {
				out[left.ID] = Given{Bills: x.bills, Came: x.came}
			}
		}
	}
	return out, nil
}

// leaving returns the entry with which a transfer to a card left its account.
func (h Household) leaving(x inflow) (domain.Transaction, bool) {
	rows := h.Rows(x.debt.ID)
	at := slices.IndexFunc(rows, func(row domain.Transaction) bool { return row.ID == x.entry })
	if at < 0 || !rows[at].IsTransfer() {
		return domain.Transaction{}, false
	}
	came := rows[at]
	for _, row := range h.Rows(came.TransferAccountID) {
		if row.AccountID == came.TransferAccountID && row.TransferAccountID == x.debt.ID && row.Amount.IsNegative() && row.TransferGroupID == came.TransferGroupID &&
			(came.TransferGroupID != "" || dateutil.CalendarDayUTC(row.Date).Equal(x.day)) {
			return row, true
		}
	}
	return domain.Transaction{}, false
}

// inflows are the payments on a card.
func (h Household) inflows(card domain.Account) ([]inflow, error) {
	payments, err := h.Payments(card)
	if err != nil {
		return nil, err
	}
	list := map[string]*inflow{}
	for _, m := range payments.moves {
		if m.pay > 0 {
			list[m.id] = &inflow{debt: card, entry: m.id, day: m.day, came: m.pay, bills: map[string]int64{}}
		}
	}
	if err := h.payCard(payments, h.payingBills(card), list); err != nil {
		return nil, err
	}
	out := make([]inflow, 0, len(list))
	for _, x := range list {
		out = append(out, *x)
	}
	return out, nil
}

// cardBill is a due date of a bill of a card, with what it lacks.
type cardBill struct {
	item  string
	lacks money.Money
	// byHand says that somebody marked it as paid without naming a payment.
	byHand bool
}

// payCard says what the payments on a card did for its bills, month by month. What is too much for the bills of a month
// is for one of the month after it that somebody marked as paid by hand: that is how a payment ahead is said to be one.
func (h Household) payCard(p *Payments, paying []domain.Recurring, list map[string]*inflow) error {
	alloc, err := p.allocate()
	if err != nil {
		return err
	}
	months := map[time.Time]bool{}
	for due := range alloc {
		months[due], months[p.next(due)] = true, true
	}
	var ahead []piece
	for _, due := range slices.SortedFunc(maps.Keys(months), time.Time.Compare) {
		m, err := p.month(due)
		if err != nil {
			return err
		}
		open, over, err := h.payMonth(p, m, alloc[due], paying, list)
		if err != nil {
			return err
		}
		for i := range open {
			if open[i].byHand {
				if err := p.fill(&open[i], ahead, list); err != nil {
					return err
				}
			}
			if err := p.fill(&open[i], over, list); err != nil {
				return err
			}
		}
		ahead = over
	}
	return nil
}

// payMonth gives the due dates of a month what the payments gave them. It returns the bills of the month that lack
// something, and what was paid beyond them, or for the payment of the card itself when no bill was there for it yet.
func (h Household) payMonth(p *Payments, m month, got monthShare, paying []domain.Recurring, list map[string]*inflow) (open []cardBill, over []piece, err error) {
	for k, asks := range m.asks {
		item, isBill := bills.RecurringIDFromAccount(asks.bill)
		bill := cardBill{item: item, lacks: asks.amount}
		var pieces, beside []piece
		for _, x := range got.part(k).pieces {
			if isBill && !asks.passedOver(x.day) {
				pieces = append(pieces, x)
			} else {
				beside = append(beside, x)
			}
		}
		if err := p.fill(&bill, pieces, list); err != nil {
			return nil, nil, err
		}
		over = slices.Concat(over, pieces, beside)
		if isBill && !asks.skipped && bill.lacks.IsPositive() {
			bill.byHand = asks.marked && h.ByHand != nil && h.ByHand(asks.bill, asks.named)
			open = append(open, bill)
		}
	}
	for _, item := range paying {
		for _, named := range inMonthOf(item, m.due) {
			if !slices.ContainsFunc(m.asks, func(a ask) bool { return a.bill == bills.RecurringBill(item.ID) && a.named.Equal(named) }) {
				open = append(open, cardBill{item: item.ID, lacks: item.AmountOn(named).Abs()}) // from before it was listed
			}
		}
	}
	return open, over, nil
}

// fill pays what a bill lacks from payments, by their day, and leaves in them what is too much. Those of which nobody knows
// what they are worth in the currency of the bill come last: one of them pays all that the others leave open.
func (p *Payments) fill(bill *cardBill, from []piece, list map[string]*inflow) error {
	slices.SortStableFunc(from, func(a, b piece) int { return a.day.Compare(b.day) })
	for _, known := range []bool{true, false} {
		for i := range from {
			if from[i].own <= 0 || !bill.lacks.IsPositive() {
				continue
			}
			value, err := p.worth(from[i], bill.lacks.Currency)
			if err == nil && value.known == known {
				err = pay(bill, &from[i], value, list)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// pay pays what a bill lacks from one payment of so much worth.
func pay(bill *cardBill, x *piece, value worth, list map[string]*inflow) error {
	paid, err := x.own, error(nil)
	if value.known && value.amount > bill.lacks.Amount {
		if paid, err = money.MulDiv(x.own, bill.lacks.Amount, value.amount, money.RoundHalfAwayFromZero); err != nil {
			return err
		}
	}
	bill.lacks.Amount = max(bill.lacks.Amount-value.amount, 0)
	if !value.known {
		bill.lacks.Amount = 0
	}
	x.own, x.code = x.own-paid, ""
	list[x.id].bills[bill.item] += paid // together no more than what came
	return nil
}
