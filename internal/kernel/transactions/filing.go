// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"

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
	out := Filing{CanEdit: canEdit, BankText: b.bankText(t), Categories: b.tree(b.kindsFor(t)...), NoCategories: len(b.categories) == 0}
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
	for other := range b.newest() {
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
	order := b.placeOrder(piles)
	out.Of = len(order)
	at := slices.Index(order, id)
	if at >= 0 {
		out.Place = at + 1
		switch {
		case at+1 < len(order):
			out.NextID = order[at+1]
		case len(order) > 1:
			out.NextID = order[0]
		}
	} else if len(order) > 0 {
		out.NextID = order[0]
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
			if !t.TakesCategory() {
				return problem("category", ProblemTransferCategory)
			}
			if code := b.wrongCategory(choice.CategoryID, t.Amount.IsPositive(), t.IsMoneyBack(), t); code != "" {
				return problem("category", code)
			}
			b.file(&t, choice.CategoryID)
			t = lookedAt(t)
			t.Reviewed = byPerson(tx.Context()) // what the assistant files is not the person's own habit
			if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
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
	if rules.Known(all, rule) {
		return nil // somebody added it since the page was opened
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
	if t.CategoryID != "" {
		t.Filing = ""
	}
	t.Tags = slices.DeleteFunc(slices.Clone(t.Tags), func(tag string) bool { return strings.EqualFold(strings.TrimSpace(tag), reviewqueue.ReviewTag) })
	if len(t.Tags) == 0 {
		t.Tags = nil
	}
	return t
}

func (s service) Accept(ctx context.Context, transactions []Ref) (kernel.Receipt, error) {
	return s.change(ctx, "accept", func(tx *kernel.Tx, b *books) error {
		rows, err := choose(tx, transactions)
		if err != nil {
			return err
		}
		for _, t := range rows {
			// There is nothing right about a payment without a category, but it can be right that it is no transfer.
			if tier, err := b.tier(t); err != nil {
				return err
			} else if b.lacksCategory(t) && tier != TierTransfer {
				return problem("category", ProblemCategory)
			}
			if err := kernel.Put(tx, kernel.Transactions, lookedAt(t)); err != nil {
				return err
			}
		}
		if b, err = readBooks(tx, tx.Now()); err != nil {
			return err
		}
		asides, err := readAsides(tx)
		if err != nil {
			return err
		}
		for _, t := range rows {
			found, _, err := b.txnByID(t.ID)
			if err != nil {
				return err
			}
			if waits, err := b.waiting(found); err != nil {
				return err
			} else if waits && !b.lacksCategory(t) { // a transfer or a split that is meant to be as it is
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
