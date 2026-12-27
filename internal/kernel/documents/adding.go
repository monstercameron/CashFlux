// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// NoticeNotCompared says that the balances of a statement were not compared, because it is in another
// currency than its account. Its arguments are the codes of both.
const NoticeNotCompared = "documents.notice.notCompared"

// The notices of TakeBack. What Add did is in the counts of the import.
const (
	// NoticeTakenBack says how many were removed.
	NoticeTakenBack = "documents.notice.takenBack"
	// NoticePassed says how many transactions stay because another import has the
	// same lines. They belong to that one now.
	NoticePassed = "documents.notice.passed"
)

func (s service) Add(ctx context.Context, importID string, seen kernel.Stamp) (kernel.Receipt, error) {
	return s.do(ctx, "documents.add", func(tx *kernel.Tx) error {
		in, err := openReview(tx, importID)
		if err != nil {
			return err
		}
		c, err := s.compare(tx, in, tx.Now())
		if err != nil {
			return err
		}
		if kernel.Stamp(stamp(in, c.verdicts)) != seen {
			return fmt.Errorf("%w: review of import %q", kernel.ErrConflict, importID)
		}
		if open := c.open(); open > 0 {
			return refuse("", ProblemOpen, open)
		}
		return in.add(tx, c)
	})
}

// add books what a review says and writes down what became of every line.
func (in *imported) add(tx *kernel.Tx, c compared) error {
	in.Counts, in.Check = c.counts(), c.balances(in)
	in.From, in.To = c.period(in)
	in.Added = tx.Now()
	// Its lines are all there is to keep of a file. Undoing this brings it back with the review.
	if err := kernel.ClearValue(tx, kernel.Values, fileName(in.ID)); err != nil {
		return err
	}
	if in.Kind == Statement {
		if err := in.keepFormat(tx); err != nil {
			return err
		}
	}
	for i := range c.verdicts {
		v := &c.verdicts[i]
		done := &outcome{
			State: v.state, Key: v.key, BankID: v.said.BankID, Day: v.said.Day, Text: v.said.Text, Currency: v.said.Currency, TransactionID: v.id,
		}
		if v.said.HasAmount {
			done.Amount = &v.said.Amount
		}
		if v.said.HasBalance {
			done.Balance = &v.said.Balance
		}
		if done.Waits = v.waits; v.waits {
			in.Waiting++
		}
		if v.state == StateNew {
			if err := v.book(tx, done); err != nil {
				return err
			}
		}
		if err := v.bookPurchase(tx, done); err != nil {
			return err
		}
		if in.Kind == Receipt && in.AccountID == "" {
			in.AccountID = v.paidFrom()
		}
		v.line.Done = done
	}
	return in.save(tx)
}

// paidFrom returns the account a purchase was paid from, or nothing.
func (v *verdict) paidFrom() string {
	switch {
	case v.payer != nil:
		return v.payer.ID
	case len(v.pay) > 0:
		return v.pay[0].AccountID
	}
	return ""
}

// book stores the transaction of a new line, and makes the other side of a transfer.
func (v *verdict) book(tx *kernel.Tx, done *outcome) error {
	if v.plan.Amount.ExceedsMax() {
		return refuse("amount", ProblemAmount)
	}
	rows := []domain.Transaction{v.plan}
	switch {
	case v.with != nil:
		t := *v.with
		done.Joined = &joined{
			ID: t.ID, CategoryID: t.CategoryID, Splits: slices.Clone(t.Splits), MoneyBack: t.MoneyBack,
			BillAccountID: t.BillAccountID, SubscriptionName: t.SubscriptionName,
			OtherID: t.TransferAccountID, GroupID: t.TransferGroupID,
			BecameOtherID: v.plan.AccountID, BecameGroupID: v.plan.TransferGroupID,
		}
		t.JoinTransfer(v.plan.AccountID, v.plan.TransferGroupID)
		if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
			return err
		}
	case v.to != nil:
		other := v.plan
		other.ID, other.AccountID, other.TransferAccountID = v.plan.ID+otherSide, v.to.ID, v.plan.AccountID
		// The other account has its own sign, and the money goes the other way.
		amount, err := money.Neg(v.said.Amount)
		if err != nil {
			return refuse("", ProblemAmount)
		}
		other.Amount = money.New(amount*v.to.InflowSign(), v.to.Currency)
		if other.Amount.ExceedsMax() {
			return refuse("amount", ProblemAmount)
		}
		from, err := kernel.Require(tx, kernel.Accounts, v.plan.AccountID)
		if err != nil {
			return err
		}
		other.Payee = from.Name
		rows = append(rows, other)
	}
	done.TransactionID, done.Print = v.plan.ID, map[string]string{}
	for _, t := range rows {
		if err := kernel.Create(tx, kernel.Transactions, t); err != nil {
			return err
		}
		done.Booked = append(done.Booked, t.ID)
		done.Print[t.ID] = print(t)
	}
	if v.waiting != nil {
		return v.waiting.arrived(tx, v.plan, v.bare)
	}
	return nil
}

func (s service) TakeBack(ctx context.Context, importID string, changed Changed) (kernel.Receipt, error) {
	return s.do(ctx, "documents.take-back", func(tx *kernel.Tx) error {
		if _, ok, err := readHead(tx, importID); err != nil {
			return err
		} else if !ok {
			return takeBackOld(tx, importID, changed)
		}
		in, err := open(tx, importID)
		if err != nil {
			return err
		}
		if !in.finished() {
			return fmt.Errorf("%w: import %q is not finished", kernel.ErrNotFound, importID)
		}
		if !in.live() {
			return nil // sent twice
		}
		since, err := in.since(tx)
		if err != nil {
			return err
		}
		if n := len(since.changed) + since.ticked; changed == ChangedAsk && n > 0 {
			return refuse("", ProblemChanged, n)
		}
		return in.takeBack(tx, since, changed == ChangedKeep)
	})
}

// since is what happened to the transactions of an import after it was added.
type since struct {
	changed map[string]bool // changed by a person, and still there
	deleted int
	ticked  int // part of a match with a statement
}

func (in *imported) since(r kernel.Reader) (since, error) {
	out := since{changed: map[string]bool{}}
	accounts, err := kernel.ByID(r, kernel.Accounts)
	if err != nil {
		return out, err
	}
	for _, l := range in.lines {
		if l.Done == nil {
			continue
		}
		for _, id := range l.Done.Booked {
			t, ok, err := kernel.Get(r, kernel.Transactions, id)
			switch {
			case err != nil:
				return out, err
			case !ok || in.passedOn(t):
				out.deleted++
				continue
			case print(t) != l.Done.Print[id]:
				out.changed[id] = true
			}
			if slices.ContainsFunc(accounts[t.AccountID].Reconciliations, func(m domain.Reconciliation) bool {
				return t.Cleared && reconcile.Covers(m, t)
			}) {
				out.ticked++
			}
		}
	}
	return out, nil
}

// passedOn reports whether another import has booked a transaction of this one again after it was
// deleted. The same line gets the same id, but it is the other import's now.
func (in *imported) passedOn(t domain.Transaction) bool {
	return t.SourceDocID != "" && t.SourceDocID != in.ID
}

// takeBack removes what the import added and nothing else. A transaction that another import has as
// well stays with that one, because its line would otherwise be gone without a word.
func (in *imported) takeBack(tx *kernel.Tx, since since, keepChanged bool) error {
	heirs, err := in.heirs(tx)
	if err != nil {
		return err
	}
	gone, stay := map[string]bool{}, 0
	for i := range in.lines {
		done := in.lines[i].Done
		if done == nil {
			continue
		}
		if err := done.unbook(tx); err != nil {
			return err
		}
		if done.State != StateNew {
			continue
		}
		keep := keepChanged && slices.ContainsFunc(done.Booked, func(id string) bool { return since.changed[id] })
		if heirs[done.TransactionID] != nil {
			continue
		}
		if t, ok, err := kernel.Get(tx, kernel.Transactions, done.TransactionID); err != nil {
			return err
		} else if ok && in.passedOn(t) {
			stay++
			continue
		}
		done.Kept = keep
		for _, id := range done.Booked {
			t, ok, err := kernel.Get(tx, kernel.Transactions, id)
			if err != nil {
				return err
			}
			switch {
			case ok && keep:
				t.SourceDocID = ""
				err = kernel.Put(tx, kernel.Transactions, t)
			case ok:
				gone[id] = true
				_, err = kernel.Delete(tx, kernel.Transactions, id)
			}
			if err != nil {
				return err
			}
		}
		if !keep {
			if err := unjoin(tx, done.Joined); err != nil {
				return err
			}
		}
	}
	if err := waitAgain(tx, in.ID, gone); err != nil {
		return err
	}
	if err := forgetGone(tx, in.ID, gone); err != nil {
		return err
	}
	if err := in.inherit(tx, heirs, stay); err != nil {
		return err
	}
	if err := forget(tx, in.ID); err != nil {
		return err
	}
	in.Taken = tx.Now()
	if len(gone) > 0 {
		tx.Notify(NoticeTakenBack, len(gone))
	}
	return in.save(tx)
}

// forgetGone lets imports that were taken back before forget the transactions that go with this one.
// Otherwise their lines would look like ones that a person deleted, and the next file would ask why.
func forgetGone(tx *kernel.Tx, except string, gone map[string]bool) error {
	if len(gone) == 0 {
		return nil
	}
	all, _, err := heads(tx)
	if err != nil {
		return err
	}
	for _, h := range all {
		if h.ID == except || h.Kind != Statement || !h.finished() || h.live() {
			continue
		}
		in, err := open(tx, h.ID)
		if err != nil {
			return err
		}
		found := false
		for _, l := range in.lines {
			if done := l.Done; done != nil && done.State == StateHere && gone[done.TransactionID] {
				done.TransactionID, found = "", true
			}
		}
		if found {
			if err := in.save(tx); err != nil {
				return err
			}
		}
	}
	return nil
}

// unjoin gives a transaction back what it was before it became one side of a transfer. What a person
// changed about it since stays.
func unjoin(tx *kernel.Tx, was *joined) error {
	if was == nil {
		return nil
	}
	t, ok, err := kernel.Get(tx, kernel.Transactions, was.ID)
	if err != nil || !ok || t.TransferAccountID != was.BecameOtherID || t.TransferGroupID != was.BecameGroupID {
		return err
	}
	t.TransferAccountID, t.TransferGroupID = was.OtherID, was.GroupID
	if !t.IsTransfer() {
		if t.CategoryID == "" && !t.HasSplits() {
			if len(was.Splits) > 0 {
				t.SetSplits(slices.Clone(was.Splits))
				if t, err = txnlinks.WithAmount(t, t.Amount); err != nil { // the amount may have changed since
					return err
				}
			} else {
				t.SetCategory(was.CategoryID)
			}
		}
		if was.MoneyBack && t.Amount.IsPositive() && !t.IsBalanceCheckpoint() {
			t.MoneyBack = true
		}
		if t.BillAccountID == "" {
			t.BillAccountID = was.BillAccountID
		}
		if t.SubscriptionName == "" {
			t.SubscriptionName = was.SubscriptionName
		}
	}
	return kernel.Put(tx, kernel.Transactions, t)
}

// documents reports whether a receipt or an order only says what a payment was for.
func (done *outcome) documents() bool { return len(done.Divided) > 0 || done.LinkID != "" }

// heirs returns, by the id of a transaction this import added, the other import that has it too.
func (in *imported) heirs(tx *kernel.Tx) (map[string]*imported, error) {
	own := map[string]bool{}
	for _, l := range in.lines {
		if l.Done == nil || l.Done.State != StateNew {
			continue
		}
		t, ok, err := kernel.Get(tx, kernel.Transactions, l.Done.TransactionID)
		if err != nil {
			return nil, err
		}
		if ok && !in.passedOn(t) {
			own[t.ID] = true
		}
	}
	all, _, err := heads(tx)
	if err != nil {
		return nil, err
	}
	out := map[string]*imported{}
	for _, h := range all {
		if h.ID == in.ID || !h.live() {
			continue
		}
		other, err := open(tx, h.ID)
		if err != nil {
			return nil, err
		}
		for _, l := range other.lines {
			if l.Done != nil && l.Done.State == StateHere && !l.Done.documents() && own[l.Done.TransactionID] && out[l.Done.TransactionID] == nil {
				out[l.Done.TransactionID] = other
			}
		}
	}
	return out, nil
}

// inherit gives transactions, with the other side of a transfer, to the import that has them too. stay
// is how many another import has already.
func (in *imported) inherit(tx *kernel.Tx, heirs map[string]*imported, stay int) error {
	sum := stay
	for i := range in.lines {
		was := in.lines[i].Done
		if was == nil || heirs[was.TransactionID] == nil || was.State != StateNew {
			continue
		}
		heir := heirs[was.TransactionID]
		at := slices.IndexFunc(heir.lines, func(l line) bool {
			return l.Done != nil && l.Done.State == StateHere && l.Done.TransactionID == was.TransactionID
		})
		done := heir.lines[at].Done
		done.State, done.Booked, done.Print, done.Joined = StateNew, was.Booked, was.Print, was.Joined
		heir.Counts.New++
		heir.Counts.Here--
		sum++
		for _, id := range was.Booked {
			t, ok, err := kernel.Get(tx, kernel.Transactions, id)
			if err != nil {
				return err
			}
			if ok {
				t.SourceDocID = heir.ID
				if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
					return err
				}
			}
		}
	}
	if sum > 0 {
		tx.Notify(NoticePassed, sum)
	}
	saved := map[string]bool{}
	for _, id := range sortedKeys(heirs) {
		heir := heirs[id]
		if saved[heir.ID] {
			continue
		}
		saved[heir.ID] = true
		if err := heir.save(tx); err != nil {
			return err
		}
	}
	return nil
}
