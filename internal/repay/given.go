// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Given is what a transfer to a debt did for the bills of the household.
type Given struct {
	// Entry is the id of its other entry, with which it came on the debt.
	Entry string
	// Bills is how much of what Came in paid each bill, by the id of its item, and Itself how much paid what the card asks for
	// itself, beside bills that are extra or without any. The rest is for purchases.
	Bills  map[string]int64
	Itself int64
	Came   int64
	// Beyond is the part of Bills that paid no due date of a bill: on a loan what it asks for itself, and more than was asked for,
	// are in its largest bill.
	Beyond map[string]int64
	// Back is how much paid back what a card had lent for another debt, by the id of that debt, when it is in no Bills here: what that
	// debt asks for itself, and a bill that counted at once. It gets what the bills leave.
	Back map[string]int64
	// Later says that the money came from another debt that has a bill itself. No cash has left yet: what it paid counts
	// when that debt is paid.
	Later bool
}

// CardBills returns how much of each payment that cash made on a card paid what is asked for every month, bills and the payment of
// the card itself, by the id of the entry on the card and in its currency, as cashflow.Cards.Bills. It asks for what the transfers did when somebody asks for it.
func CardBills(given func() (map[string]Given, error)) func() (map[string]int64, error) {
	if given == nil {
		return nil
	}
	return func() (map[string]int64, error) {
		all, err := given()
		if err != nil {
			return nil, err
		}
		out := make(map[string]int64, len(all))
		for _, one := range all {
			if one.Later {
				continue
			}
			out[one.Entry] = one.Itself
			for _, paid := range []map[string]int64{one.Bills, one.Back} {
				for _, amount := range paid {
					out[one.Entry] += amount // together no more than what came
				}
			}
		}
		return out, nil
	}
}

// inflow is a payment on a debt with what it did for bills.
type inflow struct {
	debt  domain.Account
	entry string
	day   time.Time
	came  int64
	bills []billPart
	// back is what paid back a card for other debts, with the id of the debt as the item: see Given.Back.
	back []billPart
	// itself is what it paid of the payment of a card itself, and rest what is left beside all that.
	itself, rest int64
	// byDue says that the bills go by the due dates of the debt.
	byDue bool
	// left is the entry with which it left another account, when that is known.
	left  domain.Transaction
	known bool
}

// billPart is an amount, in the currency of a debt, that paid a bill or is still to pay one.
type billPart struct {
	item   string
	amount int64
	// beyond says that it is for no due date of the bill: see Given.Beyond.
	beyond bool
}

// Given returns what each transfer to a card, or to a loan with several bills, did for bills, by the id of the entry with
// which it left its account, and which transfers to any debt count later. It is what budgets count: every bill once, in the
// period in which it is paid.
//
// It goes by the due dates that the payments were given to (allocate), the oldest open ones first. What is beyond them is
// for what was bought with the card, and on a loan for its largest bill. When a card with a bill of its own pays the bill of another debt, the bill has moved to
// that card, where it is the oldest open one: what is paid there beyond the card's own bills pays it. See
// CashFlux.BillParts in formal/lean.
func (h Household) Given() (map[string]Given, error) {
	var all []inflow
	paying := map[string][]domain.Recurring{}
	for _, debt := range h.Accounts {
		if !debt.IsLiability() {
			continue
		}
		paying[debt.ID] = h.payingBills(debt)
		list, err := h.inflows(debt, paying[debt.ID])
		if err != nil {
			return nil, err
		}
		all = append(all, list...)
	}
	leaving := h.leavingBook()
	for i := range all {
		all[i].left, all[i].known = leaving(all[i])
	}
	inOrder(all)
	owes := map[string]lender{}
	for _, debt := range h.Accounts {
		if debt.IsLiability() {
			owes[debt.ID] = lender{billed: slices.ContainsFunc(paying[debt.ID], func(item domain.Recurring) bool { return item.CategoryID != "" })}
		}
	}
	return givenBy(all, owes)
}

// lender is a debt that can pay another one. billed says that it has a bill itself that is in a budget.
type lender struct{ billed bool }

// givenBy goes through payments in their order and says what each did in the end, once a card also gets back what it lent. What it paid of
// the bills of its own debt is known already. See CashFlux.BillParts.lentDays.
func givenBy(all []inflow, owes map[string]lender) (map[string]Given, error) {
	out, moved, lent := map[string]Given{}, map[string][]billPart{}, map[string][]billPart{}
	for _, x := range all {
		if x.debt.Type.IsRevolving() {
			x.bills, moved[x.debt.ID] = x.pay(x.bills, moved[x.debt.ID])
			x.back, lent[x.debt.ID] = x.pay(x.back, lent[x.debt.ID])
		}
		if !x.known {
			continue
		}
		left := x.left
		from, isDebt := owes[left.AccountID]
		later := from.billed
		if isDebt {
			size, err := money.MulDiv(sizeOf(left.Amount), x.asked(later), x.came, money.RoundHalfAwayFromZero)
			if err != nil {
				return nil, err
			}
			lent[left.AccountID] = append(lent[left.AccountID], billPart{item: x.debt.ID, amount: size})
		}
		if !later && !x.byDue && len(x.back) == 0 {
			continue // nobody knows the due dates: all that is paid on a loan is for its only bill
		}
		given := Given{Entry: x.entry, Bills: map[string]int64{}, Beyond: map[string]int64{}, Back: map[string]int64{}, Itself: x.itself, Came: x.came, Later: later}
		for _, part := range x.back {
			given.Back[part.item] += part.amount
		}
		for _, part := range x.bills {
			if !later {
				given.Bills[part.item] += part.amount // together no more than what came
				if part.beyond {
					given.Beyond[part.item] += part.amount
				}
				continue
			}
			size, err := money.MulDiv(sizeOf(left.Amount), part.amount, x.came, money.RoundHalfAwayFromZero)
			if err != nil {
				return nil, err
			}
			moved[left.AccountID] = append(moved[left.AccountID], billPart{part.item, size, part.beyond})
		}
		out[left.ID] = given
	}
	return out, nil
}

// inOrder sorts payments by their day. Nobody knows the order of those of one day, so what a card pays for others comes before
// what is paid on it: the money that it lent is there to be paid back.
func inOrder(all []inflow) {
	slices.SortFunc(all, func(a, b inflow) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.entry, b.entry)) })
	for from := 0; from < len(all); {
		until := from + 1
		for until < len(all) && all[until].day.Equal(all[from].day) {
			until++
		}
		lendersFirst(all[from:until])
		from = until
	}
}

// lendersFirst puts the payments of one day in order: one on a card waits for those that come from it, unless they go round in
// a circle.
func lendersFirst(day []inflow) {
	for ; len(day) > 1; day = day[1:] {
		next := slices.IndexFunc(day, func(one inflow) bool {
			return !slices.ContainsFunc(day, func(x inflow) bool { return x.known && x.left.AccountID == one.debt.ID })
		})
		if next > 0 {
			first := day[next]
			copy(day[1:next+1], day[:next])
			day[0] = first
		}
	}
}

// asked is what a payment paid of what its debt asks for, without the bills when they move to the card that it came from.
func (x inflow) asked(moves bool) int64 {
	sum := x.itself
	for _, part := range x.bills {
		if !moves {
			sum += part.amount // together no more than what came
		}
	}
	return sum
}

// pay uses the rest of a payment for what its card paid for others, the oldest first, and returns that added to paid, and what is
// still open.
func (x *inflow) pay(paid, moved []billPart) (all, open []billPart) {
	for _, bill := range moved {
		if part := min(bill.amount, x.rest); part > 0 {
			paid = append(paid, billPart{bill.item, part, bill.beyond})
			bill.amount, x.rest = bill.amount-part, x.rest-part
		}
		if bill.amount > 0 {
			open = append(open, bill)
		}
	}
	return paid, open
}

// leavingBook returns the question with which entry a transfer to a debt left its account. It goes
// through the rows of each account once.
func (h Household) leavingBook() func(inflow) (domain.Transaction, bool) {
	type key struct {
		from, to, group string
		day             time.Time // only without a group
	}
	came, left := map[string]map[string]*domain.Transaction{}, map[string]map[key]*domain.Transaction{}
	keyOf := func(from, to, group string, day time.Time) key {
		if group != "" {
			day = time.Time{}
		}
		return key{from, to, group, day}
	}
	return func(x inflow) (domain.Transaction, bool) {
		byID := came[x.debt.ID]
		if byID == nil {
			rows := h.Rows(x.debt.ID)
			byID = make(map[string]*domain.Transaction, len(rows))
			for i := range rows {
				if byID[rows[i].ID] == nil {
					byID[rows[i].ID] = &rows[i]
				}
			}
			came[x.debt.ID] = byID
		}
		in := byID[x.entry]
		if in == nil || !in.IsTransfer() {
			return domain.Transaction{}, false
		}
		out := left[in.TransferAccountID]
		if out == nil {
			rows := h.Rows(in.TransferAccountID)
			out = map[key]*domain.Transaction{}
			for i := range rows {
				row := &rows[i]
				if row.AccountID != in.TransferAccountID || row.TransferAccountID == "" || !row.Amount.IsNegative() {
					continue
				}
				if k := keyOf(row.AccountID, row.TransferAccountID, row.TransferGroupID, dateutil.CalendarDayUTC(row.Date)); out[k] == nil {
					out[k] = row
				}
			}
			left[in.TransferAccountID] = out
		}
		if row := out[keyOf(in.TransferAccountID, x.debt.ID, in.TransferGroupID, x.day)]; row != nil {
			return *row, true
		}
		return domain.Transaction{}, false
	}
}

// inflows are the payments on a debt. All that is paid on a loan is for its bills: what is beyond their due dates is more
// for the largest one.
func (h Household) inflows(debt domain.Account, paying []domain.Recurring) ([]inflow, error) {
	payments, err := h.Payments(debt)
	if err != nil {
		return nil, err
	}
	card, list := debt.Type.IsRevolving(), map[string]*inflow{}
	byDue := hasBill(debt) && (card || len(paying) > 0) || !card && len(paying) > 1
	for _, m := range payments.moves {
		if m.pay <= 0 {
			continue
		}
		list[m.id] = &inflow{debt: debt, entry: m.id, day: m.day, came: m.pay, rest: m.pay, byDue: byDue}
	}
	switch {
	case byDue && hasBill(debt):
		err = h.payCard(payments, paying, list)
	case byDue:
		err = h.payLoan(payments, paying, list)
	}
	if err != nil {
		return nil, err
	}
	out := make([]inflow, 0, len(list))
	for _, x := range list {
		if over := x.rest + x.itself; !card && over > 0 && len(paying) > 0 {
			x.bills, x.itself, x.rest = append(x.bills, billPart{largest(paying, x.day), over, true}), 0, 0
		}
		out = append(out, *x)
	}
	return out, nil
}

// largest returns the bill that asks for the most on a day.
func largest(paying []domain.Recurring, day time.Time) string {
	return slices.MinFunc(paying, func(a, b domain.Recurring) int { // the amounts are below zero
		return cmp.Or(cmp.Compare(a.AmountOn(day).Amount, b.AmountOn(day).Amount), cmp.Compare(a.ID, b.ID))
	}).ID
}

// cardBill is a due date of a bill of a debt, with what it lacks. Without an item it is the payment of the debt itself, which is
// in no budget.
type cardBill struct {
	item  string
	lacks money.Money
	// byHand says that somebody marked it as paid without naming a payment.
	byHand bool
}

// payCard says what the payments on a card, or on a loan with several bills, did for its bills, month by month. What is too much for the bills of a month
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
		got, err := h.payMonth(p, m, alloc[due], paying, list)
		if err != nil {
			return err
		}
		if ahead, err = p.payRest(got, ahead, list); err != nil {
			return err
		}
	}
	return nil
}

// paidMonth is what is left once the due dates of a month have what the payments gave them.
type paidMonth struct {
	// open are the bills that nobody asks for any more and that lack something. One that is still asked for has what its due
	// date got and no more, or a budget would count the rest as paid and as still to pay.
	open []cardBill
	// itself is what the payment of the card itself asks for, beside bills that are extra, and own what was paid for it.
	itself cardBill
	own    []piece
	// over is what was paid beyond all that.
	over []piece
}

// payRest gives the open bills of a month what was paid beyond the others, and returns what is still left. A bill that somebody
// marked as paid by hand also gets something from the month before, or else a part of the payment of the card itself: money
// was paid for it, and there is no other.
func (p *Payments) payRest(m paidMonth, ahead []piece, list map[string]*inflow) ([]piece, error) {
	for i := range m.open {
		if !m.open[i].byHand {
			continue
		}
		for _, from := range [][]piece{ahead, m.over, m.own} {
			if err := p.fill(&m.open[i], from, list); err != nil {
				return nil, err
			}
		}
	}
	if err := p.fill(&m.itself, m.own, list); err != nil {
		return nil, err
	}
	over := slices.Concat(m.over, m.own)
	for i := range m.open {
		if err := p.fill(&m.open[i], over, list); err != nil {
			return nil, err
		}
	}
	return over, nil
}

// payMonth gives the due dates of a month what the payments gave them, and first the one that the app booked for them: one by hand
// before it was something else (allocate), and stays that once the app has booked. When the bills that stand for the payment of the card
// begin later, what was paid for it was for them.
func (h Household) payMonth(p *Payments, m month, got monthShare, paying []domain.Recurring, list map[string]*inflow) (out paidMonth, err error) {
	standing, extra := beforeListed(m, paying)
	for k, asks := range m.asks {
		var booked, pieces []piece
		for _, x := range got.part(k).pieces {
			switch name, isBooked := p.names[x.id]; {
			case isBooked && name.bill == asks.bill && name.named.Equal(asks.named):
				booked = append(booked, x)
			case asks.itself || asks.passedOver(x.day): // the app is still going to book it, or nobody pays it
				out.over = append(out.over, x)
			default:
				pieces = append(pieces, x)
			}
		}
		item, isBill := bills.RecurringIDFromAccount(asks.bill)
		switch {
		case !isBill && !m.before:
			out.itself, out.own = cardBill{lacks: asks.amount}, pieces
			continue
		case !isBill:
			for i := range standing {
				if err := p.fill(&standing[i], pieces, list); err != nil {
					return out, err
				}
			}
		default:
			bill := cardBill{item: item, lacks: asks.amount}
			for _, from := range [][]piece{booked, pieces} {
				if err := p.fill(&bill, from, list); err != nil {
					return out, err
				}
			}
			if asks.marked && !asks.skipped && bill.lacks.IsPositive() {
				bill.byHand = h.ByHand != nil && h.ByHand(asks.bill, asks.named)
				out.open = append(out.open, bill)
			}
		}
		out.over = slices.Concat(out.over, booked, pieces)
	}
	out.open = slices.Concat(out.open, standing, extra)
	return out, nil
}

// beforeListed are the payments of a month that bills ask for from before they were listed: of those that stand for the payment
// of the card, and of the others.
func beforeListed(m month, paying []domain.Recurring) (standing, extra []cardBill) {
	for _, item := range paying {
		for _, named := range inMonthOf(item, m.due) {
			if slices.ContainsFunc(m.asks, func(a ask) bool { return a.bill == bills.RecurringBill(item.ID) && a.named.Equal(named) }) {
				continue
			}
			bill := cardBill{item: item.ID, lacks: absMoney(item.AmountOn(named))}
			if slices.Contains(m.stand, item.ID) {
				standing = append(standing, bill)
			} else {
				extra = append(extra, bill)
			}
		}
	}
	return standing, extra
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
	if bill.item != "" {
		list[x.id].bills = append(list[x.id].bills, billPart{item: bill.item, amount: paid})
	} else {
		list[x.id].itself += paid
	}
	list[x.id].rest -= paid
	return nil
}
