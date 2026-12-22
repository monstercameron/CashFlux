// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func (s service) Filing(ctx context.Context, transactionID string, view View) (Filing, error) {
	return query(ctx, s, func(b *books) (Filing, error) { return b.filing(transactionID, view, s.canEdit()) })
}

func (b *books) filing(id string, view View, canEdit bool) (Filing, error) {
	t, err := b.one(id)
	if err != nil {
		return Filing{}, err
	}
	out := Filing{CanEdit: canEdit, BankText: b.bankText(t), Categories: b.tree(kindFor(t))}
	if b.isRefund(id) {
		out.Categories = b.tree()
	}
	if out.Row, err = b.rowOf(t); err != nil {
		return Filing{}, err
	}
	filer, err := b.rulesOf()
	if err != nil {
		return Filing{}, err
	}
	rule := filer.Decide(t).By(rules.SetsCategory)
	out.CanRule = b.payee(t) != "" && !t.IsTransfer() && (rule == nil || rule.ID == "")
	var same []domain.Transaction
	for _, other := range b.newest() {
		if other.ID != id && b.shop(other) == b.shop(t) && b.shop(t) != "" && flowOf(other) == flowOf(t) &&
			b.unfiled(other) && !b.later(other) {
			same = append(same, other)
		}
	}
	if out.Same, err = b.refs(same); err != nil {
		return Filing{}, err
	}
	if view.Review != NotWaiting {
		err = b.place(&out, id, view)
	}
	return out, err
}

// place says where in the review a transaction stands and which one is next.
func (b *books) place(out *Filing, id string, view View) error {
	piles, err := b.piles(view)
	if err != nil {
		return err
	}
	var order []string
	for _, tier := range tiers {
		for _, p := range piles[tier] {
			for _, h := range p.hits {
				order = append(order, h.ID)
			}
		}
	}
	out.Of = len(order)
	at := slices.Index(order, id)
	if out.Place = at + 1; at >= 0 && at+1 < len(order) {
		out.NextID = order[at+1]
	}
	return nil
}

func (s service) Categorize(ctx context.Context, choice Categorized) (kernel.Receipt, error) {
	return s.change(ctx, "categorize", func(tx *kernel.Tx, b *books) error { return b.categorize(tx, []Categorized{choice}) })
}

func (s service) CategorizeAll(ctx context.Context, choices []Categorized) (kernel.Receipt, error) {
	return s.change(ctx, "categorizeAll", func(tx *kernel.Tx, b *books) error {
		if len(choices) == 0 {
			return problem("transactions", ProblemNothingChosen)
		}
		return b.categorize(tx, choices)
	})
}

func (b *books) categorize(tx *kernel.Tx, choices []Categorized) error {
	asides, err := readAsides(tx)
	if err != nil {
		return err
	}
	for _, choice := range choices {
		rows, err := choose(tx, choice.Transactions)
		if err != nil {
			return err
		}
		if choice.CategoryID == "" {
			return problem("category", ProblemCategory)
		}
		for _, t := range rows {
			if t.IsTransfer() || t.IsBalanceCheckpoint() {
				return problem("category", ProblemTransferCategory)
			}
			if code := b.wrongCategory(choice.CategoryID, t.Amount.IsPositive(), t); code != "" {
				return problem("category", code)
			}
			t.CategoryID, t.Splits = choice.CategoryID, nil
			if err := kernel.Put(tx, kernel.Transactions, lookedAt(t)); err != nil {
				return err
			}
			asides.Reopen(t.ID)
		}
		if choice.RuleID != "" {
			if err := b.addRule(tx, choice.RuleID, rows[0], choice.CategoryID); err != nil {
				return err
			}
		}
	}
	return saveAsides(tx, asides)
}

// addRule files a payee in a category from now on.
func (b *books) addRule(tx *kernel.Tx, id string, t domain.Transaction, categoryID string) error {
	rule := rules.Rule{ID: id, Match: b.payee(t), SetCategoryID: categoryID}
	if rule.Match == "" {
		return problem("rule", ProblemPayee)
	}
	all, err := kernel.List(tx, kernel.Rules)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(all, func(r rules.Rule) bool { return r.ID == id }) {
		return kernel.Create(tx, kernel.Rules, rule, func(r *rules.Rule) { r.Order = 0 })
	}
	staged, _ := rules.Add(all, rule, b.rates.Base)
	for _, r := range staged {
		if err := kernel.Put(tx, kernel.Rules, r); err != nil {
			return err
		}
	}
	return nil
}

// lookedAt marks a transaction as looked at.
func lookedAt(t domain.Transaction) domain.Transaction {
	t.Reviewed = true
	t.Tags = slices.DeleteFunc(slices.Clone(t.Tags), func(tag string) bool { return tag == reviewqueue.ReviewTag })
	if len(t.Tags) == 0 {
		t.Tags = nil
	}
	return t
}

func (s service) Accept(ctx context.Context, transactions []Ref) (kernel.Receipt, error) {
	return s.change(ctx, "accept", func(tx *kernel.Tx, _ *books) error {
		rows, err := choose(tx, transactions)
		if err != nil {
			return err
		}
		for _, t := range rows {
			if err := kernel.Put(tx, kernel.Transactions, lookedAt(t)); err != nil {
				return err
			}
		}
		// What still waits then has no category, or looks like a transfer or a broken split.
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		asides, err := readAsides(tx)
		if err != nil {
			return err
		}
		for _, t := range rows {
			if waits, err := b.waiting(b.byID[t.ID]); err != nil {
				return err
			} else if waits {
				asides.Dismiss(t.ID)
			}
		}
		return saveAsides(tx, asides)
	})
}

func (s service) Snooze(ctx context.Context, transactions []Ref) (kernel.Receipt, error) {
	return s.change(ctx, "snooze", func(tx *kernel.Tx, _ *books) error {
		rows, err := choose(tx, transactions)
		if err != nil {
			return err
		}
		asides, err := readAsides(tx)
		if err != nil {
			return err
		}
		comesBack := dateutil.DayBegins(tx.Now(), 7)
		for _, t := range rows {
			asides.Snooze(t.ID, comesBack)
		}
		return saveAsides(tx, asides)
	})
}
