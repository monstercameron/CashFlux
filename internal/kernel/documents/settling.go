// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// A bank lists a payment as pending with one amount and books it with another one: a tip is added, or a filling station
// had asked for more than was bought. The next file no longer has the pending line. It has a payment of the same shop
// with the other amount. Whether that is the same payment, nobody but a person can say, so the review asks. With a yes
// the payment that is there gets the amount, and taking the import back returns the old one.

// settled is what a line did to the payment that was there. The amounts are as its account books them.
type settled struct {
	Was    int64 `json:"was"`
	Became int64 `json:"became"`
	// Parts are the amounts of the lines of its split.
	Parts []int64 `json:"parts,omitempty"`
}

// candidate is a transaction that may be the payment of a line.
type candidate struct {
	v     *verdict
	t     domain.Transaction
	days  int
	named bool
	off   int64 // how far their amounts are apart
	keeps bool  // the transaction keeps its amount, because the file that it is from is the newer one
	at    int
}

// offer asks about the likeliest transaction of each line. Each is offered to one line at a time. What nobody was
// offered is shown as a further possibility.
func offer(doubt Doubt, found []candidate) {
	slices.SortFunc(found, func(a, b candidate) int {
		return cmp.Or(a.days-b.days, compareBool(b.named, a.named),
			compareBool(a.v.doubt == DoubtDeleted, b.v.doubt == DoubtDeleted), cmp.Compare(a.off, b.off), cmp.Compare(a.at, b.at))
	})
	offered := map[string]bool{}
	for _, p := range found {
		if p.v.state == "" && !offered[p.t.ID] {
			p.v.state, p.v.doubt, p.v.others, p.v.keeps = StateNeed, doubt, []domain.Transaction{p.t}, p.keeps
			offered[p.t.ID] = true
		}
	}
	for _, p := range found {
		if !offered[p.t.ID] && len(p.v.others) < 3 {
			p.v.others = append(p.v.others, p.t)
			offered[p.t.ID] = true
		}
	}
}

// settling asks about the lines that may be a payment which was pending. What is another line of the file, or is asked
// about for one with its own amount, cannot be it.
func (c *court) settling() {
	var there []domain.Transaction
	asked := c.asked()
	for _, t := range c.all {
		if !c.claimed[t.ID] && !asked[t.ID] && len(c.saidOf(t)) > 0 {
			there = append(there, t)
		}
	}
	var found []candidate
	for v := range c.open {
		if v.doubt == DoubtDeleted || v.was || c.memory.left[v.key] || v.line.Number == 0 || v.line.FromID != "" {
			continue
		}
		for _, t := range there {
			if v.beside(t) {
				continue
			}
			if days, keeps, ok := c.replaced(v, t); ok {
				off := v.booked - t.Amount.Amount
				found = append(found, candidate{v: v, t: t, days: days, named: true, off: max(off, -off), keeps: keeps, at: len(found)})
			}
		}
	}
	offer(DoubtSettled, found)
}

// asked returns the transactions that a line is asked about.
func (c *court) asked() map[string]bool {
	out := map[string]bool{}
	for _, v := range c.verdicts {
		if v.state == StateNeed {
			for _, t := range v.others {
				out[t.ID] = true
			}
		}
	}
	return out
}

// replaced reports whether a line can be the payment of a transaction that another file has with another amount: the
// same shop a few days around, money that goes the same way, and one of the two files covers the day of the other one
// without having it. That says something when the payment was pending, or when both files are written the same way and
// the one goes on after that day: on its last day more can have come in later.
// The newest file has the last word about the amount, and keeps says that it is not this one.
func (c *court) replaced(v *verdict, t domain.Transaction) (days int, keeps, ok bool) {
	if t.AccountID != c.account.ID || t.Amount.Currency != c.account.Currency || t.IsTransfer() || t.IsBalanceCheckpoint() ||
		(t.Amount.Amount > 0) != (v.booked > 0) || !c.sameShop(v, t) {
		return 0, false, false
	}
	for _, s := range c.saidOf(t) {
		n, alike := daysApart(v.said.Day, s.Day), s.format == c.format
		if s.Amount == v.said.Amount {
			return 0, false, false // It has the amount already, so near has asked about it, or knows better.
		}
		gone := c.covers(s.Day) && (s.Pending || alike && s.Day.Before(c.until))
		early := s.covers(v.said.Day) && (v.said.Pending || alike && v.said.Day.Before(s.to))
		if n > nearDays || !gone && !early {
			continue
		}
		if !ok || n < days {
			days, ok = n, true
		}
		switch {
		case gone != early:
			keeps = keeps || early
		case s.Pending != v.said.Pending:
			keeps = keeps || v.said.Pending
		default:
			keeps = keeps || s.to.After(c.until)
		}
	}
	return days, keeps, ok
}

// mayBeSettled reports whether the review asks if a line settles this payment.
func (v *verdict) mayBeSettled(t domain.Transaction) bool {
	return v.doubt == DoubtSettled && slices.ContainsFunc(v.others, func(other domain.Transaction) bool { return other.ID == t.ID })
}

// covers reports whether the file would have a payment of a day.
func (s saying) covers(day time.Time) bool {
	return !s.from.IsZero() && !day.Before(s.from) && !day.After(s.to)
}

// sameShop reports whether a transaction has the name of a line, here or in a file. A bank can write more once the
// payment is booked, such as the town.
func (c *court) sameShop(v *verdict, t domain.Transaction) bool {
	if c.named(v, t) {
		return true
	}
	return slices.ContainsFunc(c.saidOf(t), func(s saying) bool {
		_, contradict := importtrail.Contradict(v.said.Text, s.Text)
		return !contradict && words(s.Text) != "" && words(v.said.Text) != ""
	})
}

// settles makes a line the payment that is there, which gets the amount of the line unless its own is the newer one.
func (c *court) settles(v *verdict, t domain.Transaction, keeps bool) {
	c.here(v, t.ID)
	if !keeps && t.Amount.Amount != v.booked {
		v.amends = &t
	}
}

// unsettled returns the payments that the last file has as pending, while this one covers their day and has nothing
// that may be one of them. The bank may never book them.
func (c *court) unsettled() []domain.Transaction {
	var out []domain.Transaction
	for _, t := range c.all {
		all := c.saidOf(t)
		if t.AccountID != c.account.ID || c.claimed[t.ID] || len(all) == 0 {
			continue
		}
		last := slices.MaxFunc(all, func(a, b saying) int { return a.added.Compare(b.added) })
		if last.Pending && c.covers(last.Day) && !last.to.After(c.until) {
			out = append(out, t)
		}
	}
	return out
}

// settle gives the payment that is there the amount of the line, and notes what it was.
func (v *verdict) settle(tx *kernel.Tx, done *outcome) error {
	if v.amends == nil {
		return nil
	}
	done.Settled = &settled{Was: v.amends.Amount.Amount, Became: v.booked, Parts: partsOf(*v.amends)}
	_, err := amend(tx, *v.amends, v.booked, nil)
	return err
}

func partsOf(t domain.Transaction) []int64 {
	var out []int64
	for _, s := range t.Splits {
		out = append(out, s.Amount.Amount)
	}
	return out
}

// amend gives a payment another amount. A split keeps its proportions, or gets these parts. The import that booked the
// payment does not take that for something that a person changed.
func amend(tx *kernel.Tx, t domain.Transaction, amount int64, parts []int64) (domain.Transaction, error) {
	in, l, err := importOf(tx, t)
	if err != nil {
		return t, err
	}
	next, err := txnlinks.WithAmount(t, money.New(amount, t.Amount.Currency))
	if err != nil {
		return t, err
	}
	for i, part := range parts {
		next.Splits[i].Amount.Amount = part
	}
	if in != nil && l.Done.Print[t.ID] == print(t) {
		l.Done.Print[t.ID] = print(next)
		if err := in.save(tx); err != nil {
			return t, err
		}
	}
	return next, kernel.Put(tx, kernel.Transactions, next)
}

// before returns the parts of a split as they were, unless somebody has divided the payment in another way since.
func (was *settled) before(t domain.Transaction) []int64 {
	if len(was.Parts) != len(t.Splits) {
		return nil
	}
	then := t
	then.Splits = slices.Clone(t.Splits)
	for i, part := range was.Parts {
		then.Splits[i].Amount.Amount = part
	}
	if now, err := txnlinks.WithAmount(then, t.Amount); err != nil || !slices.Equal(partsOf(now), partsOf(t)) {
		return nil
	}
	return was.Parts
}

// word is what a line of another file says about a payment.
type word struct {
	in   *imported
	done *outcome
}

// newer orders what files say about an amount. A final one comes after one that was pending, and the file that goes on
// for longer after the other one.
func newer(a, b word) int {
	return cmp.Or(compareBool(b.done.Pending, a.done.Pending), a.in.To.Compare(b.in.To), a.in.Added.Compare(b.in.Added))
}

// unsettle gives payments the amount that the files which are left say, when this import had given them theirs and is
// taken back or undone. An amount that a person has changed since stays. reverted says that an Undo has already put
// back what this import had changed. Model: formal/documents/Settled.tla.
func (in *imported) unsettle(tx *kernel.Tx, reverted bool) error {
	gave := map[string]*outcome{}
	for _, l := range in.lines {
		if done := l.Done; done != nil && !done.documents() && done.Amount != nil && done.Foreign == "" && (done.Settled != nil || done.State == StateNew) {
			gave[done.TransactionID] = done
		}
	}
	if in.Kind != Statement || len(gave) == 0 {
		return nil
	}
	now, err := kernelread.StandsFor(tx, sortedKeys(gave)...)
	if err != nil {
		return err
	}
	others, err := in.others(tx, now)
	if err != nil {
		return err
	}
	for _, was := range sortedKeys(gave) {
		id, err := now(was)
		if err != nil {
			return err
		}
		t, there, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if !there {
			continue
		}
		if err := gave[was].giveBack(tx, t, others[id], reverted); err != nil {
			return err
		}
	}
	return nil
}

// others collects what the lines of the other files of the account say about each payment that they have.
func (in *imported) others(tx *kernel.Tx, now func(string) (string, error)) (map[string][]word, error) {
	all, _, err := heads(tx)
	if err != nil {
		return nil, err
	}
	out := map[string][]word{}
	for _, h := range all {
		if h.ID == in.ID || !h.live() || h.Kind != Statement || h.AccountID != in.AccountID {
			continue
		}
		other, err := open(tx, h.ID)
		if err != nil {
			return nil, err
		}
		for _, l := range other.lines {
			has, err := l.Done.has(now)
			if err != nil {
				return nil, err
			}
			if len(has) > 0 && l.Done.Amount != nil && l.Done.Foreign == "" {
				out[has[0]] = append(out[has[0]], word{other, l.Done})
			}
		}
	}
	return out, nil
}

// giveBack gives one payment the amount that the newest of the other files says, or the one that it had when no file
// has it. That file is then the one that gave it, and knows what was there before. A payment that the Undo leaves to
// nobody, because a person had kept it, is as one that was typed in: a file that only has the same amount gave it none.
func (done *outcome) giveBack(tx *kernel.Tx, t domain.Transaction, others []word, reverted bool) error {
	if err := done.bequeath(tx, others); err != nil {
		return err
	}
	is, own := t.Amount.Amount, *done.Amount
	if reverted && done.Settled != nil && is == done.Settled.Was {
		is = done.Settled.Became
	}
	if own == 0 || is != own && is != -own {
		return nil
	}
	want, was := is, done.Settled
	switch {
	case len(others) > 0:
		last := slices.MaxFunc(others, newer)
		want = *last.done.Amount * (is / own)
		kept := reverted && was == nil && want == is && t.SourceDocID == ""
		if kept || last.done.State != StateHere || last.done.Settled != nil || t.IsTransfer() && want != is {
			break
		}
		last.done.Settled = &settled{Was: want, Became: want}
		if was != nil {
			last.done.Settled.Was, last.done.Settled.Parts = was.Was, was.Parts
		}
		if err := last.in.save(tx); err != nil {
			return err
		}
	case done.State == StateHere:
		want = was.Was
	}
	if want == t.Amount.Amount || t.IsTransfer() { // The other side of a transfer would not go along.
		return nil
	}
	var parts []int64
	if was != nil && want == was.Was {
		parts = was.before(t)
	}
	next, err := amend(tx, t, want, parts)
	if err == nil && done.Print[t.ID] == print(t) {
		done.Print[t.ID] = print(next)
	}
	return err
}

// bequeath tells the file that changed the amount after this one what was there before both of them.
func (done *outcome) bequeath(tx *kernel.Tx, others []word) error {
	was := done.Settled
	if was == nil || was.Was == was.Became {
		return nil
	}
	for _, o := range others {
		if later := o.done.Settled; later != nil && later.Was == was.Became {
			later.Was, later.Parts = was.Was, was.Parts
			if err := o.in.save(tx); err != nil {
				return err
			}
		}
	}
	return nil
}
