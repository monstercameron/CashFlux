// SPDX-License-Identifier: MIT

package documents

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/orderimport"
	"github.com/monstercameron/CashFlux/internal/receiptmatch"
)

// waiting is a receipt or an order of a finished import whose payment has not come in.
type waiting struct {
	importID, file, lineID string
	bought                 purchase
}

func (w waiting) id() string { return w.importID + "/" + w.lineID }

// judgePurchases finds the payment of each receipt or order. Nothing is booked for one unless a
// person says from which account it was paid: the bank will send the payment too.
func (w *world) judgePurchases(in *imported, s said) ([]verdict, error) {
	c := &court{world: w, in: in, claimed: map[string]bool{}}
	links, err := kernel.List(w.r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		for _, id := range link.TxnIDs {
			c.claimed[id] = c.claimed[id] || link.Kind == domain.TxnLinkOrderGroup // It is part of another order.
		}
	}
	keys := in.keys(s)
	c.verdicts = make([]verdict, len(in.lines))
	for i := range in.lines {
		l := &in.lines[i]
		v := verdict{line: l, said: s.lines[i], key: keys[i], booked: s.lines[i].Amount, bought: in.bought(*l)}
		if d := l.Decided; d != nil && d.Said == signature(v.said) {
			v.answer = d
		}
		id, _, _, err := c.became(v.key, nil)
		switch {
		case err != nil:
			return nil, err
		case v.answer != nil && v.answer.Kind == Leave:
			v.state = StateLeft
		case id != "":
			c.here(&v, id)
			v.known = true
		case w.memory.waits[v.key], v.said.Flaw == "" && w.memory.left[v.key] && v.answer == nil:
			v.state, v.known = StateLeft, w.memory.waits[v.key]
		}
		c.verdicts[i] = v
	}
	c.unreadable()
	for v := range c.open {
		c.settle(v)
	}
	c.payments()
	return c.verdicts, nil
}

// settle follows what a person answered about a purchase, as long as that is still possible.
func (c *court) settle(v *verdict) {
	switch d := v.answer; {
	case d == nil:
		if id := c.in.PaymentID; id != "" {
			c.pay(v, []string{id})
		}
	case d.Kind == Wait:
		v.state, v.waits = StateLeft, true
	case d.Kind == Paid:
		if a, ok := c.world.account[d.AccountID]; ok && v.canPay(a) {
			v.state, v.payer = StateNew, &a
		}
	case d.Kind == Same:
		c.pay(v, d.IDs)
	}
	if v.state == "" {
		v.answer = nil
	}
}

// canPay reports whether a purchase can be booked as paid from an account.
func (v *verdict) canPay(a domain.Account) bool {
	return !a.Archived && a.Currency == v.bought.Currency
}

// pay takes transactions as the payment of a purchase if they are: spent in its currency, nobody
// else's, and together exactly its total. Only a payment that a person started from may be larger,
// for example by a tip, and split already.
func (c *court) pay(v *verdict, ids []string) bool {
	started := len(ids) == 1 && ids[0] == c.in.PaymentID
	sum, rows := int64(0), []domain.Transaction{}
	for _, id := range ids {
		t, ok := c.byID[id]
		if !ok || !c.payable(t, v.bought.Currency) || t.HasSplits() && !started {
			return false
		}
		spent, _ := c.spent(t)
		var err error
		if sum, err = money.Add(sum, spent); err != nil {
			return false
		}
		rows = append(rows, t)
	}
	if len(rows) == 0 || sum != v.bought.Total && (!started || sum < v.bought.Total) {
		return false
	}
	v.pay = rows
	c.here(v, rows[0].ID)
	for _, t := range rows {
		c.claimed[t.ID] = true
	}
	return true
}

func (c *court) payable(t domain.Transaction, code string) bool {
	_, spent := c.spent(t)
	return spent && !c.claimed[t.ID] && t.Amount.Currency == code && !t.IsTransfer() && !t.IsBalanceCheckpoint()
}

// payments asks for each purchase that is left which payment it is.
func (c *court) payments() {
	var there []domain.Transaction // with money spent below zero, whatever the sign of the account
	var charges []orderimport.Charge
	for _, t := range c.all {
		if !c.payable(t, t.Amount.Currency) || t.HasSplits() {
			continue
		}
		spent, _ := c.spent(t)
		neg, err := money.Neg(spent)
		if err != nil {
			continue
		}
		charges = append(charges, orderimport.Charge{TxnID: t.ID, Date: t.Date, AmountMinor: neg, Currency: t.Amount.Currency})
		t.Amount = money.New(neg, t.Amount.Currency)
		there = append(there, t)
	}
	var orders []orderimport.Order
	var asked []*verdict
	for v := range c.open {
		asked = append(asked, v)
		orders = append(orders, orderimport.Order{Date: v.bought.Day, TotalMinor: v.bought.Total, Currency: v.bought.Currency})
	}
	for _, v := range asked {
		v.state, v.doubt = StateNeed, DoubtPayment
	}
	if c.in.Kind == Orders {
		for i, m := range orderimport.MatchOrders(orders, charges) {
			for _, id := range m.TxnIDs {
				asked[i].others = append(asked[i].others, c.byID[id])
			}
		}
		return
	}
	for _, v := range asked {
		total := money.New(v.bought.Total, v.bought.Currency)
		for _, found := range receiptmatch.Match(total, v.bought.Shop, v.bought.Day, there, receiptmatch.DefaultWindowDays) {
			v.others = append(v.others, c.byID[found.Txn.ID])
		}
	}
}

// decidePurchase writes down an answer about a receipt or an order if it fits.
func (c compared) decidePurchase(in *imported, v *verdict, d Decision) error {
	court := c.court(v)
	court.in = in
	answer := &decided{Kind: d.Kind, Said: signature(v.said)}
	ok, usable := false, v.said.Flaw == "" && !v.known
	switch d.Kind {
	case Leave:
		ok = true
	case Again:
		v.line.Decided = nil
		return nil
	case Wait:
		ok = usable
	case Paid:
		a, found := c.world.account[d.AccountID]
		answer.AccountID = d.AccountID
		ok = usable && found && v.canPay(a)
	case Same:
		answer.IDs = v.named(in.Kind, d.TransactionID)
		try := *v
		ok = usable && court.pay(&try, answer.IDs)
	}
	if !ok {
		return refuse("", ProblemDecision)
	}
	v.line.Decided = answer
	return nil
}

// named returns the payments that an answer means. An order can have been charged in parts, which
// are its payment together.
func (v *verdict) named(kind Kind, id string) []string {
	var all []string
	for _, t := range v.others {
		all = append(all, t.ID)
	}
	if kind == Orders && len(all) > 0 && (id == "" || slices.Contains(all, id)) {
		return all
	}
	if id == "" && len(all) > 0 {
		id = all[0]
	}
	return []string{id}
}

// receipts returns the waiting receipts and orders that a new line of a bank may be the payment of.
func (c *court) receipts(v *verdict) []waiting {
	var out []waiting
	for _, w := range c.memory.waiting {
		if !c.claimed[w.id()] && c.isPayment(v, w) {
			out = append(out, w)
		}
	}
	slices.SortStableFunc(out, func(a, b waiting) int {
		return daysApart(v.said.Day, a.bought.Day) - daysApart(v.said.Day, b.bought.Day)
	})
	out = out[:min(len(out), 3)]
	if len(out) > 0 {
		c.claimed[out[0].id()] = true // The next line is asked about another one.
	}
	return out
}

func (c *court) isPayment(v *verdict, w waiting) bool {
	neg, err := money.Neg(v.said.Amount)
	return err == nil && w.bought.Total == neg && w.bought.Currency == c.account.Currency && daysApart(v.said.Day, w.bought.Day) <= nearDays
}

// waitingFor returns the receipt that a person said a line is the payment of, if it still waits.
func (c *court) waitingFor(v *verdict, id string) *waiting {
	for _, w := range c.memory.waiting {
		if w.id() == id && !c.claimed[id] && c.isPayment(v, w) {
			return &w
		}
	}
	return nil
}
