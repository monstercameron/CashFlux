// SPDX-License-Identifier: MIT

package documents

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// A bank lists a payment as pending, and takes it back days later. The next file says so in a line that is called
// off, and the payment that came with the first file is still in the books. The review then names that payment and
// offers to take it out with this import. It never does so unasked. Model: formal/documents/CalledOff.tla.

// tookBack is what a line that was called off says about the books.
type tookBack struct {
	payment *domain.Transaction // nil when several can be it
	// side is the other side when the payment is one side of a transfer. It goes along, unless it stays because a
	// file of its own account has it.
	side  *domain.Transaction
	stays bool
	// matched: a finished match with a statement counts on what would go.
	matched bool
	// answer is what the person said about it: TakeOut, Leave or nothing yet.
	answer DecisionKind
}

// takenBack finds the payments behind the lines that were called off. What is another line of the file, or is asked
// about for one, is not among them. A payment is offered to one line only.
func (c *court) takenBack() error {
	for i := range c.verdicts {
		if v := &c.verdicts[i]; v.state == StateNeed {
			for _, t := range v.others {
				c.claimed[t.ID] = true
			}
		}
	}
	for i := range c.verdicts {
		v := &c.verdicts[i]
		if !v.off() {
			continue
		}
		switch behind := c.behind(v); len(behind) {
		case 0:
		case 1:
			var err error
			if v.back, err = c.takeOut(behind[0]); err != nil {
				return err
			}
			c.claimed[behind[0].ID] = true
		default:
			v.back = &tookBack{}
		}
		v.answered()
	}
	return nil
}

// Files can also be added in the other order: the one that calls a payment off comes first, and an older one still has
// it as pending. Then nothing is in the books yet, and the payment is not booked unasked.

// denied is a line of an earlier import that the bank called off.
type denied struct {
	importtrail.Said
	account, key, format string
	word, file           string
}

// deniedElsewhere returns the lines of other files of the account that the bank called off. One that this file calls off
// as well is not among them: then the file knows of it, and what it has beside it was tried again.
func (c *court) deniedElsewhere() []denied {
	counted := map[string]bool{}
	for i := range c.verdicts {
		counted[c.verdicts[i].key] = c.verdicts[i].said.CalledOff != ""
	}
	var out []denied
	for _, d := range c.memory.denied {
		if d.account == c.account.ID && !counted[d.key] {
			counted[d.key] = true
			out = append(out, d)
		}
	}
	return out
}

// isDenied reports whether another file calls a payment off that this file has, and notes which line of it. Each such
// line is about one payment, so it is taken from the list. A payment that this file says is done went through when it
// was tried again.
func (c *court) isDenied(v *verdict, from *[]denied) bool {
	if v.said.WentThrough {
		return false
	}
	at := slices.IndexFunc(*from, func(d denied) bool {
		days := daysApart(v.said.Day, d.Day)
		return d.Amount == v.said.Amount && (days == 0 ||
			days <= nearDays && words(d.Text) == words(v.said.Text) && (d.format != c.format || c.covers(d.Day)))
	})
	if at < 0 {
		return false
	}
	found := (*from)[at]
	v.denied = &found
	*from = slices.Delete(*from, at, at+1)
	return true
}

// off reports whether a line is left out because the bank called it off.
func (v *verdict) off() bool {
	return v.said.CalledOff != "" && v.state == StateLeft && v.line.Edit == nil && v.said.Flaw == ""
}

// behind returns the payments of the account that a line which was called off may have been: with its amount, and on
// its day or with its name.
func (c *court) behind(v *verdict) []domain.Transaction {
	var out []domain.Transaction
	for _, t := range c.all {
		if t.AccountID != c.account.ID || c.claimed[t.ID] || !c.fits(v, t) || c.triedAgain(v, t) {
			continue
		}
		if days, ok := c.apart(v, t); ok && (days == 0 || c.named(v, t)) {
			out = append(out, t)
		}
	}
	return out
}

// named reports whether a transaction has the name of a line, here or in a file.
func (c *court) named(v *verdict, t domain.Transaction) bool {
	name := words(v.said.Text)
	return slices.Contains(c.names(t), name) ||
		slices.ContainsFunc(c.saidOf(t), func(s saying) bool { return words(s.Text) == name })
}

// triedAgain reports whether a payment is one that went through after this line was called off: a file had the line
// before any file had the payment, or both came with the same one.
func (c *court) triedAgain(v *verdict, t domain.Transaction) bool {
	first, known := c.memory.calledOff[v.key]
	files := c.saidOf(t)
	return known && len(files) > 0 && !slices.ContainsFunc(files, func(s saying) bool { return s.added.Before(first) })
}

// takeOut says what taking a payment out means.
func (c *court) takeOut(t domain.Transaction) (*tookBack, error) {
	out := &tookBack{payment: &t, matched: inMatch(c.world.account[t.AccountID], t)}
	if !t.IsTransfer() {
		return out, nil
	}
	settings, err := kernel.Settings(c.r)
	if err != nil {
		return nil, err
	}
	if side, ok := transferpair.OtherSide(t, c.all, kernelread.Rates(settings), c.accounts...); ok {
		out.side, out.stays = &side, c.fromFile(side)
		out.matched = out.matched || !out.stays && inMatch(c.world.account[side.AccountID], side)
	}
	return out, nil
}

// answered takes over what the person said about the payment. A yes holds for the payment that was named, and only as
// long as no other one can be meant.
func (v *verdict) answered() {
	switch {
	case v.answer == nil:
	case v.back != nil && v.answer.Kind == Leave,
		v.back != nil && v.answer.Kind == TakeOut && v.back.payment != nil && v.back.payment.ID == v.answer.TransactionID:
		v.back.answer = v.answer.Kind
	case v.answer.Kind == TakeOut:
		v.answer = nil
	}
}

// inMatch reports whether an entry is part of a finished match with a statement of its account.
func inMatch(account domain.Account, t domain.Transaction) bool {
	return t.Cleared && slices.ContainsFunc(account.Reconciliations, func(m domain.Reconciliation) bool { return reconcile.Covers(m, t) })
}

// tookBack says how many payments the bank took back that nobody has looked at yet.
func (c compared) tookBack() int {
	n := 0
	for _, v := range c.verdicts {
		if v.back != nil && v.back.answer == "" {
			n++
		}
	}
	return n
}

// show is what the bank took back as a page shows it.
func (b *tookBack) show(w *world) *TookBack {
	if b == nil {
		return nil
	}
	out := &TookBack{SideStays: b.stays, Matched: b.matched, Answer: b.answer}
	if b.payment != nil {
		payment := w.other(*b.payment)
		out.Payment = &payment
	}
	if b.side != nil {
		side := w.other(*b.side)
		out.Side = &side
	}
	return out
}

// stamp names what the review says about it.
func (b *tookBack) stamp() string {
	if b == nil {
		return ""
	}
	parts := []string{string(b.answer), yesNo(b.stays), yesNo(b.matched)}
	for _, t := range []*domain.Transaction{b.payment, b.side} {
		if t != nil {
			parts = append(parts, t.ID, print(*t))
		}
	}
	return hash(parts...)
}

func yesNo(is bool) string {
	if is {
		return Yes
	}
	return No
}
