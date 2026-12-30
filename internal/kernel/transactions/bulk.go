// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// changed is a chosen transaction as a change leaves it. Skipped says why it did not get the
// category.
type changed struct {
	before, after domain.Transaction
	skipped       string
	lostParts     bool
}

// apply works out what a change does to the chosen transactions.
func (b *books) apply(c Change, rows []domain.Transaction, now time.Time) []changed {
	out := make([]changed, 0, len(rows))
	for _, t := range rows {
		one := changed{before: t}
		if c.MoneyBack != nil && !t.IsTransfer() && !t.IsBalanceCheckpoint() && !t.OnlyCorrects() && t.Amount.IsPositive() {
			t.MoneyBack = *c.MoneyBack
			if t.MoneyBack && b.category[t.CategoryID].Kind == domain.KindIncome {
				t.CategoryID = ""
			}
		}
		if c.CategoryID != nil {
			t, one.skipped = b.refiled(t, *c.CategoryID)
			one.lostParts = one.before.HasSplits() && !t.HasSplits()
		}
		if c.MemberIDs != nil && !t.IsBalanceCheckpoint() && !t.OnlyCorrects() {
			t.SetOwners(c.MemberIDs)
		}
		if len(c.AddTags) > 0 {
			if added, _ := cleanPersonTags(c.AddTags); len(added) > 0 {
				person := domain.PersonTags(t.Tags)
				if merged := cleanTags(append(slices.Clone(person), added...)); !slices.Equal(merged, person) {
					t.Tags = domain.KeepSystemTags(t.Tags, merged)
				}
			}
		}
		if c.Cleared != nil {
			t = cleared(t, *c.Cleared, now)
		}
		if c.LeftOut != nil && !t.IsBalanceCheckpoint() && !t.OnlyCorrects() {
			t.ExcludeFromReports = *c.LeftOut
		}
		if c.Adjustment != nil && canToggleAdjustment(t) {
			t = applyAdjustment(t, *c.Adjustment, now)
		}
		one.after = t
		out = append(out, one)
	}
	return out
}

// refiled gives a transaction another category, or says why it cannot have it.
func (b *books) refiled(t domain.Transaction, categoryID string) (domain.Transaction, string) {
	if !t.TakesCategory() {
		return t, ProblemTransferCategory
	}
	if b.categoryInUse(categoryID) == "" {
		return t, ProblemCategory
	}
	if code := b.notOffered(categoryID, t); code != "" {
		return t, code
	}
	if t.CategoryID == categoryID && !t.HasSplits() {
		return t, ""
	}
	b.file(&t, categoryID)
	return lookedAt(t), ""
}

// followed returns the other sides of changed transfers that were not chosen themselves, as follow leaves them.
func (b *books) followed(rows []domain.Transaction, all []changed, now time.Time) ([]changed, error) {
	chosen := map[string]bool{}
	for _, t := range rows {
		chosen[t.ID] = true
	}
	var out []changed
	for _, one := range all {
		other, ok, err := b.otherSide(one.before.ID)
		if err != nil {
			return nil, err
		}
		if ok && !chosen[other.ID] {
			out = append(out, changed{before: other, after: follow(other, one.before, one.after, now)})
		}
	}
	return out, nil
}

// saveBoth stores changed transactions, and what goes over to the other sides of the transfers among them.
func (b *books) saveBoth(tx *kernel.Tx, rows []domain.Transaction, all []changed) error {
	others, err := b.followed(rows, all, tx.Now())
	if err != nil {
		return err
	}
	for _, one := range slices.Concat(all, others) {
		if err := kernel.Put(tx, kernel.Transactions, one.after); err != nil {
			return err
		}
	}
	return nil
}

func (c changed) differs() bool {
	x, y := c.before, c.after
	return x.CategoryID != y.CategoryID || c.lostParts || x.Cleared != y.Cleared || x.ExcludeFromReports != y.ExcludeFromReports ||
		x.MoneyBack != y.MoneyBack || x.Reviewed != y.Reviewed || !x.BalanceCheckpointAt.Equal(y.BalanceCheckpointAt) ||
		!slices.Equal(x.Owners(), y.Owners()) || !slices.Equal(x.Tags, y.Tags)
}

func (s service) PreviewChange(ctx context.Context, change Change) (ChangePreview, error) {
	return query(ctx, s, func(b *books) (ChangePreview, error) {
		out := ChangePreview{
			Categories: b.tree(),
			Members:    b.memberChoices(),
			Accounts:   b.accountChoices(transfer.CanReceive),
		}
		var rows []domain.Transaction
		for _, ref := range change.Transactions {
			t, ok, err := b.txnByID(ref.ID)
			if err != nil {
				return ChangePreview{}, err
			}
			if ok {
				rows = append(rows, t)
			}
		}
		rows = unique(rows)
		out.Of = len(rows)
		for _, one := range b.apply(change, rows, b.now) {
			if one.differs() {
				out.Changed++
			}
			switch one.skipped {
			case ProblemTransferCategory:
				out.Transfers++
			case ProblemDirection:
				out.Direction++
			}
			if one.lostParts {
				out.Splits++
			}
			if one.before.Cleared && !one.after.Cleared && b.matched(one.before) {
				out.Matched++
			}
		}
		others, err := b.followed(rows, b.apply(change, rows, b.now), b.now)
		if err != nil {
			return ChangePreview{}, err
		}
		for _, one := range others {
			if one.before.Cleared && !one.after.Cleared && b.matched(one.before) {
				out.Matched++
			}
		}
		return out, nil
	})
}

// matched reports whether this very entry was part of a finished match with a statement.
func (b *books) matched(t domain.Transaction) bool {
	return slices.ContainsFunc(b.account[t.AccountID].Reconciliations, func(match domain.Reconciliation) bool {
		return reconcile.Covers(match, t) && !t.ClearedAt.After(match.At)
	})
}

func (s service) Change(ctx context.Context, change Change) (kernel.Receipt, error) {
	return s.change(ctx, "change", func(tx *kernel.Tx, b *books) error {
		rows, err := choose(tx, change.Transactions)
		if err != nil {
			return err
		}
		if err := b.checkChange(change); err != nil {
			return err
		}
		skipped, all := 0, b.apply(change, rows, tx.Now())
		for _, one := range all {
			if one.skipped != "" {
				skipped++
			}
		}
		if err := b.saveBoth(tx, rows, all); err != nil {
			return err
		}
		if err := b.clearLinksForAdjustments(tx, all); err != nil {
			return err
		}
		if skipped > 0 {
			tx.Notify(NoticeSkipped, skipped)
		}
		if _, dropped := cleanPersonTags(change.AddTags); dropped {
			tx.Notify(NoticeSystemTag)
		}
		return nil
	})
}

func (b *books) checkChange(c Change) error {
	var problems kernel.Problems
	if c.CategoryID != nil && b.categoryInUse(*c.CategoryID) == "" {
		problems.Add("category", ProblemCategory)
	}
	for _, id := range c.MemberIDs {
		if _, ok := b.member[strings.TrimSpace(id)]; !ok {
			problems.Add("members", ProblemMember)
			break
		}
	}
	return problems.Err()
}

func (s service) SetLeftOut(ctx context.Context, transaction Ref, leftOut bool) (kernel.Receipt, error) {
	return s.change(ctx, "setLeftOut", func(tx *kernel.Tx, b *books) error {
		rows, err := choose(tx, []Ref{transaction})
		if err != nil {
			return err
		}
		return b.saveBoth(tx, rows, b.apply(Change{LeftOut: &leftOut}, rows, tx.Now()))
	})
}

func (s service) SetMoneyBack(ctx context.Context, transaction Ref, moneyBack bool) (kernel.Receipt, error) {
	return s.change(ctx, "setMoneyBack", func(tx *kernel.Tx, b *books) error {
		prior, err := kernel.RequireStamp(tx, kernel.Transactions, transaction.ID, transaction.Stamp)
		if err != nil {
			return err
		}
		if prior.IsTransfer() || prior.IsBalanceCheckpoint() || prior.OnlyCorrects() || !prior.Amount.IsPositive() {
			return problem("moneyBack", ProblemLinkWay)
		}
		next := prior
		next.MoneyBack = moneyBack
		if moneyBack && b.category[next.CategoryID].Kind == domain.KindIncome {
			next.CategoryID = ""
		}
		return kernel.Put(tx, kernel.Transactions, next)
	})
}

func (s service) SetAdjustment(ctx context.Context, transaction Ref, adjustment bool) (kernel.Receipt, error) {
	return s.change(ctx, "setAdjustment", func(tx *kernel.Tx, b *books) error {
		prior, err := kernel.RequireStamp(tx, kernel.Transactions, transaction.ID, transaction.Stamp)
		if err != nil {
			return err
		}
		if prior.Amount.IsZero() {
			return problem("adjustment", ProblemAmount)
		}
		if !canToggleAdjustment(prior) {
			return problem("adjustment", ProblemLinkWay)
		}
		next := applyAdjustment(prior, adjustment, tx.Now())
		if err := kernel.Put(tx, kernel.Transactions, next); err != nil {
			return err
		}
		return b.clearLinksForAdjustments(tx, []changed{{before: prior, after: next}})
	})
}

func canToggleAdjustment(t domain.Transaction) bool {
	return !t.IsTransfer() && !t.HasSplits() && !t.Amount.IsZero() && !strings.HasPrefix(t.ID, domain.AdjustmentPrefix)
}

func applyAdjustment(t domain.Transaction, adjustment bool, now time.Time) domain.Transaction {
	if adjustment {
		if t.IsBalanceCheckpoint() {
			return t
		}
		at := dateutil.CalendarDayUTC(t.Date)
		if at.IsZero() {
			at = dateutil.CalendarDayUTC(now)
		}
		t.BalanceCheckpointAt = at
		t.ExcludeFromReports = true
		t.CategoryID = ""
		t.MoneyBack = false
		t.Reviewed = true
		if !slices.Contains(t.Tags, domain.BalanceCheckpointTag) {
			t.Tags = append(slices.Clone(t.Tags), domain.BalanceCheckpointTag)
		}
		return t
	}
	if !t.OnlyCorrects() {
		return t
	}
	t.BalanceCheckpointAt = time.Time{}
	t.ExcludeFromReports = false
	t.Tags = domain.StripAdjustmentTags(t.Tags)
	return t
}

func (b *books) clearLinksForAdjustments(tx *kernel.Tx, all []changed) error {
	turnedOn := map[string]bool{}
	for _, one := range all {
		if !one.before.IsBalanceCheckpoint() && one.after.IsBalanceCheckpoint() {
			turnedOn[one.after.ID] = true
		}
	}
	if len(turnedOn) == 0 {
		return nil
	}
	asides, err := readAsides(tx)
	if err != nil {
		return err
	}
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	out := func(id string) bool { return turnedOn[id] }
	for _, link := range links {
		if slices.ContainsFunc(link.TxnIDs, out) {
			if err := leave(tx, link, out); err != nil {
				return err
			}
		}
	}
	for id := range turnedOn {
		asides.Reopen(id)
	}
	return saveAsides(tx, asides)
}
