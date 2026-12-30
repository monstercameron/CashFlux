// SPDX-License-Identifier: MIT

package transactions

import (
	"bytes"
	"context"
	"encoding/csv"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (e *example) splitOf(id string) transactions.Split {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.splits[id]
}

// sharesOf divides a made-up amount among the parts. The one without an amount gets the rest.
func sharesOf(whole money.Money, split transactions.Split) transactions.SplitCheck {
	out := transactions.SplitCheck{Rest: money.Zero(whole.Currency), Over: money.Zero(whole.Currency)}
	left, open := whole.Amount, -1
	for i, line := range split.Lines {
		part := money.Zero(whole.Currency)
		switch {
		case split.ByShare && line.Share != nil:
			part.Amount = whole.Amount * int64(*line.Share) / 10000
		case !split.ByShare && line.Amount != nil:
			part.Amount = line.Amount.Amount
		default:
			open = i
		}
		left -= part.Amount
		out.Amounts = append(out.Amounts, part)
	}
	switch {
	case left < 0:
		out.Over.Amount = -left
	case open >= 0:
		out.Amounts[open].Amount, out.Rest.Amount = left, left
	default:
		out.Rest.Amount, out.Balanced = left, left == 0
	}
	return out
}

func (e *example) SplitForm(_ context.Context, id string) (transactions.SplitForm, error) {
	r, err := e.find(id)
	out := transactions.SplitForm{Split: e.splitOf(id), CanEdit: true, Amount: r.Amount.Abs(), Payee: r.Payee, IsSplit: r.Parts > 0,
		CanSplit: r.Flow != transactions.Moved && r.Flow != transactions.Correction, Categories: choicesOf(exampleCategories), Members: choicesOf(exampleMembers)}
	out.Ref = r.Ref
	if len(out.Lines) == 0 {
		out.Lines = []transactions.SplitLine{{ID: "a", CategoryID: r.CategoryID}, {ID: "b"}}
	}
	return out, err
}

func (e *example) CheckSplit(_ context.Context, split transactions.Split) (transactions.SplitCheck, error) {
	r, err := e.find(split.ID)
	return sharesOf(r.Amount.Abs(), split), err
}

func (e *example) Split(ctx context.Context, split transactions.Split) (kernel.Receipt, error) {
	if check, err := e.CheckSplit(ctx, split); err != nil {
		return kernel.Receipt{}, err
	} else if len(split.Lines) > 0 && check.Over.IsPositive() {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "lines", Code: transactions.ProblemSplitOver, Args: []any{check.Over}}}}
	}
	e.mu.Lock()
	e.splits[split.ID] = split
	e.mu.Unlock()
	return e.change([]transactions.Ref{split.Ref}, func(r *transactions.Row) {
		r.Parts, r.CategoryID, r.Category, r.Waiting, r.Suggested = len(split.Lines), "", "", len(split.Lines) == 0, nil
	})
}

// Sum adds up the chosen rows. All of the example is in dollars.
func (e *example) Sum(ctx context.Context, view transactions.View, ids []string) (transactions.Answer, error) {
	view.Limit = 0
	page, err := e.Page(ctx, view)
	zero := kernel.Total{Amount: money.Zero("USD")}
	out := transactions.Answer{Spent: zero, In: zero, Moved: zero, Back: zero}
	for _, group := range page.Groups {
		for _, r := range group.Rows {
			if !slices.Contains(ids, r.ID) {
				continue
			}
			out.Count++
			sum := map[transactions.Flow]*kernel.Total{transactions.Out: &out.Spent, transactions.In: &out.In, transactions.Moved: &out.Moved}[r.Flow]
			if sum != nil {
				sum.Amount.Amount += r.Amount.Abs().Amount
			}
		}
	}
	switch {
	case !out.Spent.Amount.IsZero() && !out.In.Amount.IsZero():
		out.Case = transactions.SpentAndIn
	case !out.Spent.Amount.IsZero():
		out.Case = transactions.OnlySpent
	case !out.In.Amount.IsZero():
		out.Case = transactions.OnlyIn
	case !out.Moved.Amount.IsZero():
		out.Case = transactions.OnlyMoved
	case out.Count > 0:
		out.Case = transactions.Uncounted
	default:
		out.Case = transactions.NothingListed
	}
	return out, err
}

func (e *example) Export(ctx context.Context, view transactions.View, ids []string) (transactions.File, error) {
	page, err := e.Page(ctx, view)
	if err != nil {
		return transactions.File{}, err
	}
	chosen := map[string]bool{}
	for _, id := range ids {
		chosen[id] = true
	}
	lines := [][]string{{"day", "payee", "amount", "currency", "category", "account"}}
	for _, group := range page.Groups {
		for _, r := range group.Rows {
			if len(ids) == 0 || chosen[r.ID] {
				lines = append(lines, []string{r.Day.Format(time.DateOnly), r.Payee, money.FormatMinor(r.Amount.Amount, 2), r.Amount.Currency, r.Category, r.Account})
			}
		}
	}
	var out bytes.Buffer
	err = csv.NewWriter(&out).WriteAll(lines)
	return transactions.File{Name: "transactions.csv", MIME: "text/csv", Data: out.Bytes()}, err
}
