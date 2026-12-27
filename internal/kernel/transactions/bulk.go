// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/reconcile"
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
		if c.MoneyBack != nil && !t.IsTransfer() && !t.IsBalanceCheckpoint() && t.Amount.IsPositive() {
			t.MoneyBack = *c.MoneyBack
			if t.MoneyBack && b.category[t.CategoryID].Kind == domain.KindIncome {
				t.CategoryID = ""
			}
		}
		if c.CategoryID != nil {
			t, one.skipped = b.refiled(t, *c.CategoryID)
			one.lostParts = one.before.HasSplits() && !t.HasSplits()
		}
		if c.MemberIDs != nil && !t.IsBalanceCheckpoint() {
			t.SetOwners(c.MemberIDs)
		}
		if len(c.AddTags) > 0 {
			t.Tags = cleanTags(append(slices.Clone(t.Tags), c.AddTags...))
		}
		if c.Cleared != nil {
			t = cleared(t, *c.Cleared, now)
		}
		if c.LeftOut != nil && !t.IsBalanceCheckpoint() {
			t.ExcludeFromReports = *c.LeftOut
		}
		one.after = t
		out = append(out, one)
	}
	return out
}

// refiled gives a transaction another category, or says why it cannot have it.
func (b *books) refiled(t domain.Transaction, categoryID string) (domain.Transaction, string) {
	if t.IsTransfer() || t.IsBalanceCheckpoint() {
		return t, ProblemTransferCategory
	}
	if b.categoryInUse(categoryID) == "" {
		return t, ProblemCategory
	}
	if code := b.wrongBulkCategory(categoryID, t.Amount.IsPositive(), t.IsMoneyBack(), t); code != "" {
		return t, code
	}
	if t.CategoryID == categoryID && !t.HasSplits() {
		return t, ""
	}
	t.CategoryID, t.Splits = categoryID, nil
	return lookedAt(t), ""
}

func (c changed) differs() bool {
	x, y := c.before, c.after
	return x.CategoryID != y.CategoryID || c.lostParts || x.Cleared != y.Cleared || x.ExcludeFromReports != y.ExcludeFromReports ||
		x.MoneyBack != y.MoneyBack || x.Reviewed != y.Reviewed || !slices.Equal(x.Owners(), y.Owners()) || !slices.Equal(x.Tags, y.Tags)
}

func (s service) PreviewChange(ctx context.Context, change Change) (ChangePreview, error) {
	return query(ctx, s, func(b *books) (ChangePreview, error) {
		out := ChangePreview{Categories: b.tree(), Members: b.memberChoices()}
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
		if change.Cleared != nil && !*change.Cleared {
			others := Change{Cleared: change.Cleared}
			all, err := b.withSides(rows)
			if err != nil {
				return ChangePreview{}, err
			}
			for _, one := range b.apply(others, all[len(rows):], b.now) {
				if one.before.Cleared && !one.after.Cleared && b.matched(one.before) {
					out.Matched++
				}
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
		skipped := 0
		for _, one := range b.apply(change, rows, tx.Now()) {
			if one.skipped != "" {
				skipped++
			}
			if err := kernel.Put(tx, kernel.Transactions, one.after); err != nil {
				return err
			}
		}
		others := Change{MemberIDs: change.MemberIDs, Cleared: change.Cleared, LeftOut: change.LeftOut}
		all, err := b.withSides(rows)
		if err != nil {
			return err
		}
		for _, one := range b.apply(others, all[len(rows):], tx.Now()) {
			if err := kernel.Put(tx, kernel.Transactions, one.after); err != nil {
				return err
			}
		}
		if skipped > 0 {
			tx.Notify(NoticeSkipped, skipped)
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
		all, err := b.withSides(rows)
		if err != nil {
			return err
		}
		for _, one := range b.apply(Change{LeftOut: &leftOut}, all, tx.Now()) {
			if err := kernel.Put(tx, kernel.Transactions, one.after); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s service) SetMoneyBack(ctx context.Context, transaction Ref, moneyBack bool) (kernel.Receipt, error) {
	return s.change(ctx, "setMoneyBack", func(tx *kernel.Tx, b *books) error {
		prior, err := kernel.RequireStamp(tx, kernel.Transactions, transaction.ID, transaction.Stamp)
		if err != nil {
			return err
		}
		if prior.IsTransfer() || prior.IsBalanceCheckpoint() || !prior.Amount.IsPositive() {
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
