// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// wholeShare is all of a transaction, in hundredths of a percent.
const wholeShare = 100_00

func (s service) SplitForm(ctx context.Context, transactionID string) (SplitForm, error) {
	return query(ctx, s, func(b *books) (SplitForm, error) { return b.splitForm(transactionID, s.canEdit()) })
}

// uneven reports whether a transaction is a split whose parts do not add up to it.
func uneven(t domain.Transaction) bool { return t.HasSplits() && !t.SplitsReconcile() }

// unevenBy returns what of a split is in none of its parts, or by how much they are more than the
// whole. Both are nil when the parts add up.
func unevenBy(t domain.Transaction) (loose, excess *money.Money, err error) {
	if !uneven(t) {
		return nil, nil, nil
	}
	parts, err := domain.SplitsTotalChecked(t.Splits)
	if err != nil {
		return nil, nil, fmt.Errorf("transactions: add up the parts of %s: %w", t.ID, err)
	}
	rest, err := t.Amount.Sub(money.New(parts.Amount, t.Amount.Currency))
	if err != nil {
		return nil, nil, err
	}
	size, err := rest.AbsChecked()
	if err != nil {
		return nil, nil, err
	}
	if rest.IsNegative() == t.Amount.IsNegative() && !t.Amount.IsZero() {
		return &size, nil, nil
	}
	return nil, &size, nil
}

func (b *books) splitForm(id string, canEdit bool) (SplitForm, error) {
	t, err := b.one(id)
	if err != nil {
		return SplitForm{}, err
	}
	out := SplitForm{CanEdit: canEdit, Payee: b.payee(t), IsSplit: t.HasSplits(), CanSplit: !t.IsTransfer() && !t.IsBalanceCheckpoint() && !t.OnlyCorrects(), Categories: b.tree(b.kindsFor(t)...), Members: b.memberChoices()}
	if out.Ref, err = b.ref(id); err != nil {
		return SplitForm{}, err
	}
	if out.Amount, err = t.Amount.AbsChecked(); err != nil {
		return SplitForm{}, err
	}
	parts := t.Splits
	if len(parts) == 0 {
		if last, ok := b.lastSplit(t); ok {
			parts, out.AsBefore = txnlinks.ScaleSplits(last.Splits, last.Amount.Amount, t.Amount.Amount), true
		}
	}
	for i, part := range parts {
		size := money.New(part.Amount.Amount, t.Amount.Currency)
		if t.Amount.IsNegative() {
			if size, err = size.NegChecked(); err != nil {
				return SplitForm{}, err
			}
		}
		out.Lines = append(out.Lines, SplitLine{ID: lineID(i), CategoryID: b.categoryInUse(part.CategoryID), MemberID: part.MemberID, Amount: &size})
	}
	if loose, _, err := unevenBy(t); err != nil {
		return SplitForm{}, err
	} else if loose != nil {
		out.Lines = append(out.Lines, SplitLine{ID: lineID(len(out.Lines))})
	}
	if len(out.Lines) == 0 {
		out.Lines = []SplitLine{{ID: lineID(0), CategoryID: b.categoryInUse(t.CategoryID)}, {ID: lineID(1)}}
	}
	return out, nil
}

// lastSplit returns the last transaction with the same payee and direction that was split.
func (b *books) lastSplit(t domain.Transaction) (domain.Transaction, bool) {
	if b.shop(t) == "" || t.Amount.IsZero() {
		return domain.Transaction{}, false
	}
	for past := range b.newest() {
		if past.ID != t.ID && len(past.Splits) > 1 && past.SplitsReconcile() && b.shop(past) == b.shop(t) && flowOf(past) == flowOf(t) {
			return past, true
		}
	}
	return domain.Transaction{}, false
}

func (s service) CheckSplit(ctx context.Context, split Split) (SplitCheck, error) {
	return query(ctx, s, func(b *books) (SplitCheck, error) {
		t, err := b.one(split.ID)
		if err != nil {
			return SplitCheck{}, err
		}
		return checkSplit(t.Amount, split)
	})
}

// checkSplit works out what each line gets. All amounts are above zero here.
func checkSplit(booked money.Money, split Split) (SplitCheck, error) {
	whole, err := booked.AbsChecked()
	if err != nil {
		return SplitCheck{}, err
	}
	zero := money.Zero(whole.Currency)
	out := SplitCheck{Rest: zero, Over: zero}
	empty := -1
	if split.ByShare {
		if out.Amounts, empty, err = divide(whole, split.Lines); err != nil {
			return SplitCheck{}, err
		}
	} else {
		for i, line := range split.Lines {
			amount := zero
			if line.Amount != nil {
				if line.Amount.Currency != whole.Currency {
					return SplitCheck{}, problem(fmt.Sprintf("lines.%d.amount", i), ProblemCurrency, whole.Currency)
				}
				amount = *line.Amount
			} else {
				empty = i
			}
			out.Amounts = append(out.Amounts, amount)
		}
	}
	given := zero
	for _, amount := range out.Amounts {
		if given, err = given.Add(amount); err != nil {
			return SplitCheck{}, err
		}
	}
	rest, err := whole.Sub(given)
	if err != nil {
		return SplitCheck{}, err
	}
	if rest.IsNegative() {
		out.Over, err = rest.NegChecked()
		return out, err
	}
	out.Rest = rest
	if empty >= 0 {
		out.Amounts[empty], rest = rest, zero
	}
	out.Balanced = rest.IsZero() && splitProblem(split, out) == nil
	return out, nil
}

// divide shares an amount by hundredths of a percent. What the shares leave of a hundred percent is
// one more part, so that shares of 33.33 each do not get the cents of the missing 0.01.
func divide(whole money.Money, lines []SplitLine) (amounts []money.Money, empty int, err error) {
	empty = -1
	weights, given := make([]int64, 0, len(lines)+1), int64(0)
	for i, line := range lines {
		share := int64(0)
		if line.Share != nil {
			share = int64(max(*line.Share, 0))
		} else {
			empty = i
		}
		weights = append(weights, share)
		given += share
	}
	total := whole.Amount
	if given > wholeShare { // too much: each line gets its share of the whole, so the sum is over it
		scaled, err := whole.MulDiv(given, wholeShare, money.RoundHalfAwayFromZero)
		if err != nil {
			return nil, empty, err
		}
		total = scaled.Amount
	} else {
		weights = append(weights, wholeShare-given)
	}
	parts, err := money.Allocate(total, weights)
	if err != nil {
		return nil, empty, fmt.Errorf("transactions: divide by share: %w", err)
	}
	for i := range lines {
		amounts = append(amounts, money.New(parts[i], whole.Currency))
	}
	return amounts, empty, nil
}

// splitProblem says why a split cannot be saved.
func splitProblem(split Split, check SplitCheck) error {
	if len(split.Lines) < 2 {
		return problem("lines", ProblemSplitLines)
	}
	open, explicitBad := 0, false
	for i, line := range split.Lines {
		hasValue := split.ByShare && line.Share != nil || !split.ByShare && line.Amount != nil
		if !hasValue {
			open++
		} else if i < len(check.Amounts) && !check.Amounts[i].IsPositive() {
			explicitBad = true
		}
	}
	switch {
	case open > 1:
		return problem("lines", ProblemSplitRest)
	case explicitBad:
		return problem("lines", ProblemSplitZero)
	case check.Over.IsPositive():
		return problem("lines", ProblemSplitOver, check.Over)
	case open == 0 && check.Rest.IsPositive():
		return problem("lines", ProblemSplitShort, check.Rest)
	case slices.ContainsFunc(check.Amounts, func(m money.Money) bool { return !m.IsPositive() }):
		return problem("lines", ProblemSplitZero)
	}
	return nil
}

func (s service) Split(ctx context.Context, split Split) (kernel.Receipt, error) {
	return s.change(ctx, "split", func(tx *kernel.Tx, b *books) error {
		t, err := kernel.RequireStamp(tx, kernel.Transactions, split.ID, split.Stamp)
		if err != nil {
			return err
		}
		if t.IsTransfer() || t.IsBalanceCheckpoint() || t.OnlyCorrects() {
			return problem("lines", ProblemSplitBalance)
		}
		if len(split.Lines) == 0 {
			if t.HasSplits() {
				t.SetCategory(b.firstCategory(t.Splits))
			}
			return kernel.Put(tx, kernel.Transactions, t)
		}
		check, err := checkSplit(t.Amount, split)
		if err != nil {
			return err
		}
		if err := splitProblem(split, check); err != nil {
			return err
		}
		if err := b.checkLines(split, t); err != nil {
			return err
		}
		parts := make([]domain.CategorySplit, len(split.Lines))
		for i, line := range split.Lines {
			amount := check.Amounts[i]
			if t.Amount.IsNegative() {
				amount = amount.Neg() // above zero, so there is always a negative
			}
			parts[i] = domain.CategorySplit{CategoryID: line.CategoryID, MemberID: line.MemberID, Amount: amount}
		}
		t.SetSplits(parts)
		return kernel.Put(tx, kernel.Transactions, lookedAt(t))
	})
}

// firstCategory returns the category of the first part that has one.
func (b *books) firstCategory(parts []domain.CategorySplit) string {
	for _, part := range parts {
		if id := b.categoryInUse(part.CategoryID); id != "" {
			return id
		}
	}
	return ""
}

func (b *books) checkLines(split Split, t domain.Transaction) error {
	var problems kernel.Problems
	kept := map[string]bool{}
	for _, part := range t.Splits {
		kept[part.CategoryID] = true
	}
	for i, line := range split.Lines {
		field := fmt.Sprintf("lines.%d.", i)
		if b.categoryInUse(line.CategoryID) == "" {
			problems.Add(field+"category", ProblemCategory)
		} else if !kept[line.CategoryID] {
			if code := b.wrongCategory(line.CategoryID, t.Amount.IsPositive(), t.IsMoneyBack(), domain.Transaction{ID: t.ID}); code != "" {
				problems.Add(field+"category", code)
			}
		}
		if _, ok := b.member[line.MemberID]; !ok && line.MemberID != "" && line.MemberID != domain.GroupOwnerID {
			problems.Add(field+"member", ProblemMember)
		}
	}
	return problems.Err()
}
