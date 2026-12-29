// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// txnRun drives the commands of the Transactions page. gone are entries that a command deleted.
type txnRun struct {
	*seqRun
	gone map[string]bool
}

func (r *txnRun) txns() []domain.Transaction {
	all, err := r.app.Store().ListTransactions()
	r.ok(err)
	slices.SortFunc(all, func(a, b domain.Transaction) int { return strings.Compare(a.ID, b.ID) })
	return all
}

func (r *txnRun) refs(ids ...string) []transactions.Ref {
	refs, err := r.h.Transactions.Refs(r.ctx, ids)
	r.ok(err)
	return refs
}

func (r *txnRun) pick() (domain.Transaction, transactions.Ref, bool) {
	all := r.txns()
	if len(all) == 0 {
		return domain.Transaction{}, transactions.Ref{}, false
	}
	t := all[r.rng.IntN(len(all))]
	return t, r.refs(t.ID)[0], true
}

func (r *txnRun) some() []transactions.Ref {
	all := r.txns()
	var ids []string
	for _, at := range r.rng.Perm(len(all))[:min(len(all), 1+r.rng.IntN(4))] {
		ids = append(ids, all[at].ID)
	}
	return r.refs(ids...)
}

func pickOne[T any](r *txnRun, from ...T) T { return from[r.rng.IntN(len(from))] }

func (r *txnRun) aCategory() string {
	return pickOne(r, "c-food", "c-food", "c-fun", "c-fun", "c-pay", "", "c-gone")
}

// act runs a command and checks that no amount, account or day changed but of the entries in touches and the
// other sides of their transfers.
func (r *txnRun) act(what string, touches []string, fn func() (kernel.Receipt, error)) {
	r.t.Helper()
	before := map[string]domain.Transaction{}
	may := map[string]bool{}
	for _, id := range touches {
		may[id] = true
	}
	for _, t := range r.txns() {
		before[t.ID] = t
	}
	for _, t := range before {
		if t.TransferGroupID != "" {
			for _, o := range before {
				if o.TransferGroupID == t.TransferGroupID && may[o.ID] {
					may[t.ID] = true
				}
			}
		}
	}
	done, name := r.counts["done"], strings.TrimSuffix(strings.Fields(what)[0], ",")
	r.runCmd(what, kernel.EditRecords, fn)
	if r.counts["done"] > done {
		r.counts[name]++
	}
	after := map[string]domain.Transaction{}
	for _, t := range r.txns() {
		after[t.ID] = t
	}
	for id, t := range before {
		now, there := after[id]
		if !there {
			r.gone[id] = true
		}
		if may[id] {
			continue
		}
		if !there || now.Amount != t.Amount || now.AccountID != t.AccountID || !now.Date.Equal(t.Date) || now.CategoryID != t.CategoryID || len(now.Splits) != len(t.Splits) || now.TransferGroupID != t.TransferGroupID {
			r.fail("%s changed the entry %s, which it is not about:\n %+v\n %+v", what, id, t, now)
		}
	}
	r.whole()
}

// whole checks what integrity does not: links, and that every part of the page opens.
func (r *txnRun) whole() {
	r.t.Helper()
	byID := map[string]domain.Transaction{}
	sides := map[string]int{}
	for _, t := range r.txns() {
		byID[t.ID] = t
		if t.TransferGroupID != "" {
			sides[t.TransferGroupID]++
		}
	}
	for group, n := range sides {
		if n != 2 {
			r.fail("the transfer %s has %d sides", group, n)
		}
	}
	ds, err := r.app.Store().Snapshot()
	r.ok(err)
	refunded := map[string]bool{}
	for _, l := range ds.TxnLinks {
		for _, id := range l.TxnIDs {
			if _, ok := byID[id]; !ok {
				r.fail("the link %+v points to %s, which is gone", l, id)
			}
		}
		switch l.Kind {
		case domain.TxnLinkRefundPair:
			p, back := byID[l.TxnIDs[0]], byID[l.TxnIDs[1]]
			if !p.Amount.IsNegative() || !back.Amount.IsPositive() || p.IsTransfer() || back.IsTransfer() || p.Amount.Currency != back.Amount.Currency {
				r.fail("the money back %+v does not hold:\n %+v\n %+v", l, p, back)
			}
			if refunded[back.ID] {
				r.fail("%s is money back twice", back.ID)
			}
			refunded[back.ID] = true
		case domain.TxnLinkOrderGroup:
			if len(l.TxnIDs) < 2 {
				r.fail("a purchase of one: %+v", l)
			}
		}
	}
	saved := r.saved()
	for id := range r.gone {
		if _, back := byID[id]; back {
			delete(r.gone, id)
			continue
		}
		for key, raw := range saved {
			if strings.Contains(raw, `"`+id+`"`) || strings.Contains(raw, `\"`+id+`\"`) {
				r.fail("%s still names %s, which is gone: %s", key, id, raw)
			}
		}
	}
	page, err := r.h.Transactions.Page(r.ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, Limit: 10_000})
	if err != nil {
		r.fail("Page: %v", err)
	}
	if page.Count != len(byID)-len(sides) { // both sides of a transfer are one row
		r.fail("the page has %d entries of %d", page.Count, len(byID)-len(sides))
	}
	if _, err := r.h.Transactions.Review(r.ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, Review: transactions.AllWaiting}); err != nil {
		r.fail("Review: %v", err)
	}
	if _, err := r.h.Transactions.Calendar(r.ctx, transactions.View{}); err != nil {
		r.fail("Calendar: %v", err)
	}
	if t, _, ok := r.pick(); ok {
		for name, open := range map[string]func() error{
			"Transaction":  func() error { _, err := r.h.Transactions.Transaction(r.ctx, t.ID); return err },
			"Form":         func() error { _, err := r.h.Transactions.Form(r.ctx, t.ID, transactions.Seed{}); return err },
			"SplitForm":    func() error { _, err := r.h.Transactions.SplitForm(r.ctx, t.ID); return err },
			"Filing":       func() error { _, err := r.h.Transactions.Filing(r.ctx, t.ID, transactions.View{}); return err },
			"Counterparts": func() error { _, err := r.h.Transactions.Counterparts(r.ctx, t.ID); return err },
			"LinkOffer":    func() error { _, err := r.h.Transactions.LinkOffer(r.ctx, t.ID, ""); return err },
		} {
			if err := open(); err != nil {
				r.fail("%s(%s): %v", name, t.ID, err)
			}
		}
	}
}

func (r *txnRun) stepAddEntry() {
	a, ok := r.pickAccount()
	if !ok {
		return
	}
	id, in := r.nextID("t"), r.rng.IntN(4) == 0
	amount := money.New(pickOne[int64](r, 0, -5, 1, 1_000, 2_500, 4_000, 4_000, 99_99, 1_234_56), a.Currency)
	d := transactions.Draft{ID: id, AccountID: a.ID, Amount: &amount, ComesIn: in, MoneyBack: in && r.rng.IntN(3) == 0, CategoryID: r.aCategory(),
		Payee: pickOne(r, "Shop", "Cafe", "Employer", ""), Day: r.h.Kernel.Today().AddDate(0, 0, 3-r.rng.IntN(12)), Cleared: r.rng.IntN(3) == 0, LeftOut: r.rng.IntN(6) == 0}
	if r.rng.IntN(6) == 0 {
		d.NewEvent = &transactions.Choice{ID: r.nextID("ev"), Name: pickOne(r, "Trip", "Party")}
	}
	r.act(fmt.Sprintf("add %s %v in=%v cat=%s back=%v day=%s event=%v", id, amount, in, d.CategoryID, d.MoneyBack, d.Day.Format(time.DateOnly), d.NewEvent), []string{id}, func() (kernel.Receipt, error) { return r.h.Transactions.Add(r.ctx, d) })
}

func (r *txnRun) stepEditEntry() {
	t, _, ok := r.pick()
	if !ok {
		return
	}
	form, err := r.h.Transactions.Form(r.ctx, t.ID, transactions.Seed{})
	r.ok(err)
	e, what := form.Edit, ""
	for range 1 + r.rng.IntN(2) {
		switch r.rng.IntN(9) {
		case 0, 1:
			amount := money.New(pickOne[int64](r, 1, 7, 1_500, 4_000, 33_33), e.Amount.Currency)
			e.Amount, what = &amount, what+" amount="+amount.String()
			if e.Received != nil && r.rng.IntN(2) == 0 {
				got := money.New(pickOne[int64](r, 5, 900), e.Received.Currency)
				e.Received, what = &got, what+" received="+got.String()
			}
		case 2:
			e.ComesIn, what = !e.ComesIn, what+" turned"
		case 3:
			if a, ok := r.pickAccount(); ok {
				e.AccountID, what = a.ID, what+" account="+a.ID
			}
		case 4:
			e.CategoryID = r.aCategory()
			what += " cat=" + e.CategoryID
		case 5:
			e.Day = r.h.Kernel.Today().AddDate(0, 0, 3-r.rng.IntN(12))
			what += " day=" + e.Day.Format(time.DateOnly)
		case 6:
			e.Cleared, what = !e.Cleared, what+" cleared"
		case 7:
			e.MoneyBack, what = !e.MoneyBack, what+" moneyBack"
		case 8:
			e.NewEvent, what = &transactions.Choice{ID: r.nextID("ev"), Name: pickOne(r, "Trip", "Fair")}, what+" event"
		}
	}
	done := r.counts["done"]
	r.act("edit "+t.ID+what, []string{t.ID}, func() (kernel.Receipt, error) { return r.h.Transactions.Edit(r.ctx, e) })
	if r.counts["done"] > done {
		r.edited(form.Edit, e)
	}
}

// edited checks that a form that was saved has written the amount, the account and the day that it showed, also on
// the other side of a transfer.
func (r *txnRun) edited(was, e transactions.Edit) {
	r.t.Helper()
	var now, other domain.Transaction
	all := r.txns()
	for _, t := range all {
		if t.ID == e.ID {
			now = t
		}
	}
	if now.Amount.Abs() != *e.Amount || now.AccountID != e.AccountID || !dateutil.CalendarDayUTC(now.Date).Equal(e.Day) {
		r.fail("the form said %v in %s on %s, and saved is %+v", *e.Amount, e.AccountID, e.Day.Format(time.DateOnly), now)
	}
	for _, t := range all {
		if now.TransferGroupID != "" && t.TransferGroupID == now.TransferGroupID && t.ID != now.ID {
			other = t
		}
	}
	want := e.Amount
	switch {
	case other.ID == "", e.Received == nil && *was.Amount == *e.Amount: // the two sides may have differed by a fee
		return
	case e.Received != nil:
		want = e.Received
	}
	if other.Amount.Abs() != *want {
		r.fail("the other side should be %v and is %+v", *want, other)
	}
}

func (r *txnRun) stepSplit() {
	t, ref, ok := r.pick()
	if !ok {
		return
	}
	size := max(t.Amount.Amount, -t.Amount.Amount)
	s := transactions.Split{Ref: ref, ByShare: r.rng.IntN(3) == 0}
	parts := pickOne(r, 0, 1, 2, 2, 3, 3, 200)
	left := size
	for i := range parts {
		line := transactions.SplitLine{ID: fmt.Sprint(i), CategoryID: pickOne(r, "c-food", "c-fun", "c-food", "c-fun", "c-food", "c-fun", "c-pay", "")}
		if s.ByShare {
			line.Share = new(100_00 / parts)
		} else {
			amount := money.New(size/int64(parts), t.Amount.Currency)
			if r.rng.IntN(25) == 0 {
				amount.Amount = pickOne(r, 0, -100, size*2)
			}
			left -= amount.Amount
			line.Amount = &amount
		}
		if i == parts-1 && r.rng.IntN(8) != 0 {
			line.Amount, line.Share = nil, nil
		}
		s.Lines = append(s.Lines, line)
	}
	r.act(fmt.Sprintf("split %s in %d share=%v", t.ID, parts, s.ByShare), []string{t.ID}, func() (kernel.Receipt, error) { return r.h.Transactions.Split(r.ctx, s) })
}

func (r *txnRun) stepTransfer() {
	t, ref, ok := r.pick()
	if !ok {
		return
	}
	if r.rng.IntN(3) == 0 {
		r.act("endTransfer "+t.ID, []string{t.ID}, func() (kernel.Receipt, error) { return r.h.Transactions.EndTransfer(r.ctx, ref) })
		return
	}
	p := transactions.Pairing{Transaction: ref, NewID: r.nextID("side")}
	touched := []string{t.ID, p.NewID}
	from, err := r.h.Transactions.Counterparts(r.ctx, t.ID)
	r.ok(err)
	if len(from.Likely) > 0 && r.rng.IntN(3) != 0 {
		p.Other = &r.refs(from.Likely[r.rng.IntN(len(from.Likely))].ID)[0]
	} else if r.rng.IntN(8) == 0 {
		_, other, _ := r.pick()
		p.Other = &other
	} else if a, ok := r.pickAccount(); ok {
		p.AccountID = a.ID
		if a.Currency != t.Amount.Currency && r.rng.IntN(5) != 0 {
			got := money.New(1_100, a.Currency)
			p.Received = &got
		}
	}
	what := "makeTransfer " + t.ID + " to " + p.AccountID
	if p.Other != nil {
		what, touched = what+p.Other.ID, append(touched, p.Other.ID)
	}
	r.act(what, touched, func() (kernel.Receipt, error) { return r.h.Transactions.MakeTransfer(r.ctx, p) })
}

func (r *txnRun) stepLink() {
	t, ref, ok := r.pick()
	if !ok {
		return
	}
	if r.rng.IntN(3) == 0 {
		d, err := r.h.Transactions.Transaction(r.ctx, t.ID)
		r.ok(err)
		if len(d.Belongs) > 0 {
			b := d.Belongs[r.rng.IntN(len(d.Belongs))]
			if !b.CanUnlink {
				return
			}
			r.act(fmt.Sprintf("unlink %s from %s %s", t.ID, b.Kind, b.RecordID), nil, func() (kernel.Receipt, error) {
				return r.h.Transactions.Unlink(r.ctx, transactions.Link{Transaction: ref, Kind: b.Kind, RecordID: b.RecordID, Due: b.Due})
			})
			if now, err := r.h.Transactions.Transaction(r.ctx, t.ID); r.may(kernel.EditRecords) && (err != nil || slices.ContainsFunc(now.Belongs, func(x transactions.Belongs) bool {
				return x.Kind == b.Kind && x.RecordID == b.RecordID && x.Due.Equal(b.Due)
			})) {
				r.fail("%s still belongs to %+v (%v)", t.ID, b, err)
			}
			return
		}
	}
	groups, err := r.h.Transactions.LinkOffer(r.ctx, t.ID, pickOne(r, "", "", "s", "2"))
	r.ok(err)
	link := transactions.Link{Transaction: ref}
	if len(groups) > 0 && r.rng.IntN(6) != 0 {
		g := groups[r.rng.IntN(len(groups))]
		c := g.Choices[r.rng.IntN(len(g.Choices))]
		link.Kind, link.RecordID, link.Due = g.Kind, c.RecordID, c.Day
	} else {
		other, _, _ := r.pick()
		link.Kind, link.RecordID = transactions.LinkRefund, other.ID
	}
	r.act(fmt.Sprintf("link %s to %s %s %s", t.ID, link.Kind, link.RecordID, link.Due.Format(time.DateOnly)), nil, func() (kernel.Receipt, error) { return r.h.Transactions.Link(r.ctx, link) })
}

func idsOf(refs []transactions.Ref) (out []string) {
	for _, ref := range refs {
		out = append(out, ref.ID)
	}
	return out
}

func (r *txnRun) stepMany() {
	refs := r.some()
	ids := idsOf(refs)
	switch r.rng.IntN(9) {
	case 0:
		r.act(fmt.Sprint("group ", ids), nil, func() (kernel.Receipt, error) { return r.h.Transactions.Group(r.ctx, r.nextID("group"), refs) })
	case 1:
		choice := transactions.Categorized{Transactions: refs, CategoryID: r.aCategory()}
		if r.rng.IntN(3) == 0 {
			choice.RuleID = r.nextID("rule")
		}
		r.act(fmt.Sprintf("categorize %v %s rule=%s", ids, choice.CategoryID, choice.RuleID), ids, func() (kernel.Receipt, error) { return r.h.Transactions.Categorize(r.ctx, choice) })
	case 2:
		r.act(fmt.Sprint("accept ", ids), nil, func() (kernel.Receipt, error) { return r.h.Transactions.Accept(r.ctx, refs) })
	case 3:
		r.act(fmt.Sprint("unfile ", ids), ids, func() (kernel.Receipt, error) { return r.h.Transactions.Unfile(r.ctx, refs) })
	case 4:
		r.act(fmt.Sprint("snooze ", ids), nil, func() (kernel.Receipt, error) { return r.h.Transactions.Snooze(r.ctx, refs) })
	case 5:
		r.act(fmt.Sprint("remove ", ids), ids, func() (kernel.Receipt, error) { return r.h.Transactions.Remove(r.ctx, refs) })
	default:
		c := transactions.Change{Transactions: refs}
		what := ""
		if r.rng.IntN(2) == 0 {
			id := r.aCategory()
			c.CategoryID, what = &id, what+" cat="+id
		}
		if r.rng.IntN(3) == 0 {
			c.MemberIDs, what = pickOne(r, []string{}, []string{"ben"}, []string{"m1", "ben"}), what+" members"
		}
		if r.rng.IntN(3) == 0 {
			yes := r.rng.IntN(2) == 0
			c.MoneyBack, what = &yes, what+fmt.Sprint(" back=", yes)
		}
		if r.rng.IntN(3) == 0 {
			yes := r.rng.IntN(2) == 0
			c.Cleared, what = &yes, what+fmt.Sprint(" cleared=", yes)
		}
		if r.rng.IntN(3) == 0 {
			yes := r.rng.IntN(2) == 0
			c.LeftOut, what = &yes, what+fmt.Sprint(" leftOut=", yes)
		}
		if r.rng.IntN(3) == 0 {
			c.AddTags, what = []string{pickOne(r, "gifts", "Gifts ", "trip")}, what+" tags"
		}
		r.act(fmt.Sprint("change ", ids, what), ids, func() (kernel.Receipt, error) { return r.h.Transactions.Change(r.ctx, c) })
	}
}

func (r *txnRun) stepOne() {
	t, ref, ok := r.pick()
	if !ok {
		return
	}
	yes := r.rng.IntN(2) == 0
	switch r.rng.IntN(7) {
	case 0:
		r.act(fmt.Sprintf("setMoneyBack %s %v", t.ID, yes), []string{t.ID}, func() (kernel.Receipt, error) { return r.h.Transactions.SetMoneyBack(r.ctx, ref, yes) })
	case 1:
		r.act(fmt.Sprintf("setLeftOut %s %v", t.ID, yes), nil, func() (kernel.Receipt, error) { return r.h.Transactions.SetLeftOut(r.ctx, ref, yes) })
	case 2:
		r.act("saveTemplate "+t.ID, nil, func() (kernel.Receipt, error) { return r.h.Transactions.SaveTemplate(r.ctx, r.nextID("tpl"), t.ID) })
	case 3:
		file := r.nextID("file")
		if a, ok := r.pickAccount(); ok {
			r.runCmd("keep "+file, kernel.EditRecords, func() (kernel.Receipt, error) {
				return r.h.Accounts.AttachDocument(r.ctx, accounts.DocumentDraft{AccountID: a.ID, FileID: file, Name: file + ".pdf", MIME: "application/pdf", Data: []byte("%PDF-1.4\n"), Label: "x"},
					accounts.RenewalTask{Title: func(d string) string { return d }})
			})
			r.act("attach "+file+" to "+t.ID, nil, func() (kernel.Receipt, error) {
				return r.h.Transactions.AttachReceipt(r.ctx, t.ID, transactions.Receipt{FileID: file})
			})
		}
	case 4:
		amount := t.Amount.Abs()
		r.act("share the cost of "+t.ID, nil, func() (kernel.Receipt, error) {
			return r.h.Household.Split(r.ctx, household.CostDraft{ID: r.nextID("cost"), What: "x", Amount: &amount, Currency: amount.Currency, Day: r.h.Kernel.Today(), PayerID: "m1", SharedBy: []string{"m1", "ben"}, How: household.Equally, TransactionID: t.ID})
		})
	case 5:
		a, _ := r.pickAccount()
		r.act(fmt.Sprintf("archive %s=%v", a.ID, !a.Archived), nil, func() (kernel.Receipt, error) { return r.h.Accounts.SetArchived(r.ctx, a.ID, !a.Archived) })
	case 6:
		stale := transactions.Ref{ID: t.ID, Stamp: "old"}
		r.act("remove with an old stamp "+t.ID, nil, func() (kernel.Receipt, error) { return r.h.Transactions.Remove(r.ctx, []transactions.Ref{stale}) })
	}
}

// stepUndoOlder undoes something that was not the last. It may be refused, but never leaves something wrong.
func (r *txnRun) stepUndoOlder() {
	if len(r.undo) < 2 || !r.may(kernel.EditRecords) {
		return
	}
	at := r.rng.IntN(len(r.undo) - 1)
	was := r.saved()
	r.steps = append(r.steps, fmt.Sprintf("%s undo the older %s (%d back)", r.who, r.undo[at].receipt.Command, len(r.undo)-1-at))
	_, err := r.h.Kernel.Undo(r.ctx, r.undo[at].receipt)
	if err != nil {
		var invalid *kernel.InvalidError
		if !errors.Is(err, kernel.ErrConflict) && !errors.As(err, &invalid) && !errors.Is(err, kernel.ErrNotFound) {
			r.fail("undo: %v", err)
		}
		if diff := differs(was, r.saved()); diff != "" {
			r.fail("a refused undo (%v) changed\n  %s", err, diff)
		}
		r.counts["older-refused"]++
		return
	}
	r.counts["older-undone"]++
	r.undo = nil
	r.checkInvariants()
	r.whole()
}

// stepOtherDevice lets another device work on the same household and puts both together.
func (r *txnRun) stepOtherDevice() {
	b := emptyBooks(r.t)
	b.now = r.now.Add(2 * time.Second)
	b.open(r.file())
	_ = b.dev.Choose("m1")
	sub := &txnRun{gone: map[string]bool{}, seqRun: &seqRun{books: b, rng: rand.New(rand.NewPCG(r.rng.Uint64(), r.rng.Uint64())), who: "m1", roles: r.roles, n: r.n + 5000, counts: map[string]int{}}}
	who := r.who
	r.who = "m1"
	r.ok(r.dev.Choose("m1"))
	for range 1 + r.rng.IntN(2) {
		sub.now, r.now = sub.now.Add(time.Second), r.now.Add(time.Second)
		sub.step()
		r.step()
	}
	merged, _, err := syncengine.MergeDatasets(r.file(), b.file(), nil, nil, pickOne(r, syncengine.PreferLocal, syncengine.PreferServer))
	if err != nil {
		r.fail("merge: %v", err)
	}
	r.steps = append(r.steps, "the other device did:")
	r.steps = append(r.steps, sub.steps...)
	r.steps = append(r.steps, "both together")
	r.open(merged)
	r.undo, r.who = nil, who
	r.ok(r.dev.Choose(who))
	r.counts["sync"]++
	r.checkInvariants()
	r.whole()
}

func (r *txnRun) step() {
	switch op := r.rng.IntN(20); {
	case op < 5:
		r.stepAddEntry()
	case op < 8:
		r.stepEditEntry()
	case op < 10:
		r.stepSplit()
	case op < 12:
		r.stepTransfer()
	case op < 14:
		r.stepLink()
	case op < 18:
		r.stepMany()
	default:
		r.stepOne()
	}
}

func newTxnRun(t *testing.T, seed, salt uint64, counts map[string]int) *txnRun {
	b := newBooks(t)
	b.now = time.Date(2026, time.January, 10+int(seed%20), 14, 0, 0, 0, time.FixedZone("EST", -5*3600))
	r := &txnRun{gone: map[string]bool{}, seqRun: &seqRun{books: b, rng: rand.New(rand.NewPCG(seed+1, salt)), who: "m1", counts: counts,
		roles: map[string]domain.MemberRole{"m1": domain.RoleOwner, "ben": domain.RoleAdmin, "cleo": domain.RoleViewer}}}
	r.rate("EUR", "1.0837")
	r.rate("JPY", "0.0067")
	b.category("c-fun", "Fun", categories.Spending)
	for id, role := range map[string]domain.MemberRole{"ben": domain.RoleAdmin, "cleo": domain.RoleViewer} {
		_, err := r.h.Household.AddPerson(r.ctx, household.PersonDraft{ID: id, Name: id, Role: role})
		r.ok(err)
	}
	b.account("chk", "Checking", domain.TypeChecking, "USD", 500_000)
	b.account("sav", "Savings", domain.TypeSavings, "USD", 100_000)
	b.account("card", "Card", domain.TypeCreditCard, "USD", 0)
	b.account("eur", "Euro", domain.TypeChecking, "EUR", 90_000)
	b.account("yen", "Yen", domain.TypeChecking, "JPY", 90_000)
	b.account("chf", "Franc", domain.TypeChecking, "CHF", 90_000) // without a rate
	_, err := b.h.Recurring.Add(b.ctx, recurring.Draft{ID: "bill", Name: "Shop", Amount: dollars(-40_00), Cadence: domain.CadenceWeekly, NextDue: dateutil.CalendarDayUTC(b.now).AddDate(0, 0, 2), AccountID: "chk", CategoryID: "c-food", PaysNoDebt: true})
	b.ok(err)
	return r
}

func envInt(name string, usual int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return usual
}

// Long random sequences of the commands of the Transactions page, by an owner, somebody who may edit and somebody
// who may only look, with undo, redo, reload and a second device. After each step the books balance, transfers and
// splits are whole, no link leads to something that is gone, and the page opens.
// TXN_SEQ_SEEDS, TXN_SEQ_STEPS and TXN_SEQ_FROM make it longer or repeat one seed; TXN_SEQ_ALONE leaves the other device out.
func TestTransactionsRandomSequences(t *testing.T) {
	counts := map[string]int{}
	from := envInt("TXN_SEQ_FROM", 0)
	for seed := from; seed < from+envInt("TXN_SEQ_SEEDS", 10); seed++ {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			r := newTxnRun(t, uint64(seed), 0x7A45, counts)
			for range envInt("TXN_SEQ_STEPS", 60) {
				r.now = r.now.Add(time.Second)
				if r.rng.IntN(8) == 0 {
					r.now = r.now.AddDate(0, 0, 1+r.rng.IntN(3))
				}
				r.who = pickOne(r, "m1", "m1", "m1", "m1", "m1", "ben", "ben", "cleo")
				r.ok(r.dev.Choose(r.who))
				switch op := r.rng.IntN(30); {
				case op < 4:
					r.stepUndoRedo()
					r.whole()
				case op == 4:
					r.stepUndoOlder()
				case op == 5:
					r.stepReload()
				case op == 6 && os.Getenv("TXN_SEQ_ALONE") == "":
					r.stepOtherDevice()
				default:
					r.step()
				}
			}
		})
	}
	t.Logf("%v", counts)
}
