// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ideas are what people save for, and after how many months that usually is. Zero is no day.
var ideas = []struct {
	kind   IdeaKind
	months int
}{{IdeaEmergency, 0}, {IdeaTrip, 6}, {IdeaBill, 12}, {IdeaCar, 24}, {IdeaRepairs, 0}, {IdeaWedding, 18},
	{IdeaBaby, 9}, {IdeaHome, 36}, {IdeaMoving, 6}}

func (s service) Choices(ctx context.Context) (Choices, error) {
	return ask(ctx, s, func(in look) (Choices, error) {
		out := Choices{Today: in.Today, Currency: in.Rates.Base, Currencies: withRate(in.Rates)}
		members, err := kernel.List(in.r, kernel.Members)
		if err != nil {
			return out, err
		}
		for _, m := range members {
			out.Members = append(out.Members, Choice{ID: m.ID, Name: m.Name})
		}
		byName(out.Members)
		for _, a := range in.Holders() {
			out.Accounts = append(out.Accounts, Choice{ID: a.ID, Name: a.Name})
		}
		out.Debts = in.payable()
		categories, err := kernel.List(in.r, kernel.Categories)
		if err != nil {
			return out, err
		}
		for _, c := range categories {
			if c.Kind == domain.KindExpense {
				out.Categories = append(out.Categories, Choice{ID: c.ID, Name: catname.Path(categories, c)})
			}
		}
		byName(out.Categories)
		if out.Fields, err = fieldsOf(in.r); err != nil {
			return out, err
		}
		for _, idea := range ideas {
			next := Idea{Kind: idea.kind}
			if idea.months > 0 {
				next.Day = monthEnd(in.Today.AddDate(0, 0, 1-in.Today.Day()).AddDate(0, idea.months, 0))
			}
			if idea.kind == IdeaRepairs {
				next.CategoryID = forRepairs(out.Categories)
			}
			out.Ideas = append(out.Ideas, next)
		}
		return out, nil
	})
}

// withRate lists the household's currency and those with a rate, that one first.
func withRate(rates currency.Rates) []string {
	out := []string{rates.Base}
	for _, code := range slices.Sorted(maps.Keys(rates.Rates)) {
		if _, err := rates.Convert(money.New(1, code), rates.Base); err == nil && code != rates.Base {
			out = append(out, code)
		}
	}
	return out
}

// forRepairs is the first category that is named after repairs, or empty.
func forRepairs(categories []Choice) string {
	for _, c := range categories {
		if name := strings.ToLower(c.Name); strings.Contains(name, "repair") || strings.Contains(name, "maintenance") {
			return c.ID
		}
	}
	return ""
}

func (s service) PreviewSetAside(ctx context.Context, aside SetAside) ([]AccountAfter, error) {
	if aside.FromID == "" || aside.AccountID == "" || aside.FromID == aside.AccountID || aside.Amount == nil || !aside.Amount.IsPositive() {
		return nil, nil
	}
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]AccountAfter, error) {
		household, err := kernel.Settings(r)
		if err != nil {
			return nil, err
		}
		from, err := kernel.Require(r, kernel.Accounts, aside.FromID)
		if err != nil {
			return nil, err
		}
		to, err := kernel.Require(r, kernel.Accounts, aside.AccountID)
		if err != nil || to.Currency != aside.Amount.Currency {
			return nil, err
		}
		leaves, err := kernelread.Rates(household).Convert(*aside.Amount, from.Currency)
		if err != nil {
			return nil, nil // nobody can say what would leave it
		}
		transactions, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		negLeaves, err := leaves.NegChecked()
		if err != nil {
			return nil, err
		}
		var out []AccountAfter
		for _, side := range []struct {
			account domain.Account
			change  money.Money
		}{{from, negLeaves}, {to, *aside.Amount}} {
			next := AccountAfter{Name: side.account.Name}
			if next.Before, err = balanceOf(side.account, transactions, s.k.Today()); err != nil {
				return nil, err
			}
			if next.After, err = next.Before.Add(side.change); err != nil {
				return nil, err
			}
			out = append(out, next)
		}
		return out, nil
	})
}
