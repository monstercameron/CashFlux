// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Choices is what the form for a budget offers.
type Choices struct {
	Categories []CategoryChoice
	// Tags are those of transactions and budgets.
	Tags    []string
	Members []Choice
	// Goals are those a target can save for.
	Goals []Choice
	// Currencies are the household's, which comes first, and those with an exchange rate.
	Currencies []string
	// Fields are the household's own fields for budgets.
	Fields []customfields.Def
}

// CategoryChoice is a category a budget can count.
type CategoryChoice struct {
	ID, Name string
	// Parent is the name of the category above it, if any.
	Parent string
	// SavingOnly marks a category of income, which only a budget that saves up can count.
	SavingOnly bool
}

// UsualAsk says what the usual amount is asked for.
type UsualAsk struct {
	CategoryIDs []string
	Tags        []string
	Period      Period
	// Currency is the household's when it is empty.
	Currency string
	// OwnerID is a member's id or Shared, which is also meant when it is empty.
	OwnerID string
	// Day is in the period the amount is for: only complete periods before it are looked at.
	Day time.Time
}

func (s service) Choices(ctx context.Context) (Choices, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Choices, error) {
		in, err := s.saved(r, time.Time{})
		if err != nil {
			return Choices{}, err
		}
		var p picture
		out := Choices{Currencies: []string{in.base}, Fields: in.fields}
		if out.Members, err = p.people(r); err != nil {
			return Choices{}, err
		}
		names := make(map[string]string, len(in.categories))
		for _, c := range in.categories {
			names[c.ID] = c.Name
		}
		for _, c := range in.categories {
			out.Categories = append(out.Categories, CategoryChoice{ID: c.ID, Name: c.Name, Parent: names[c.ParentID], SavingOnly: c.Kind != domain.KindExpense})
		}
		slices.SortFunc(out.Categories, func(a, b CategoryChoice) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Parent, b.Parent), cmp.Compare(a.ID, b.ID))
		})
		goals, err := kernel.List(r, kernel.Goals)
		if err != nil {
			return Choices{}, err
		}
		for _, goal := range goals {
			if goal.IsFinancial() && !goal.Archived {
				out.Goals = append(out.Goals, Choice{ID: goal.ID, Name: goal.Name})
			}
		}
		slices.SortFunc(out.Goals, byName)
		for _, code := range slices.Sorted(maps.Keys(in.rates.Rates)) {
			if code != in.base && in.rated(code) {
				out.Currencies = append(out.Currencies, code)
			}
		}
		transactions, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return Choices{}, err
		}
		for _, t := range transactions {
			out.Tags = append(out.Tags, t.Tags...)
		}
		for _, b := range in.budgets {
			out.Tags = append(out.Tags, b.TrackedTags...)
		}
		out.Tags = cleanTags(out.Tags)
		slices.Sort(out.Tags)
		return out, nil
	})
}

func (s service) Usual(ctx context.Context, ask UsualAsk) (*money.Money, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (*money.Money, error) {
		in, err := s.view(r, ask.Day)
		if err != nil {
			return nil, err
		}
		figures, err := in.figures(r)
		if err != nil {
			return nil, err
		}
		if !domain.Period(ask.Period).Valid() {
			var problems kernel.Problems
			problems.Add("period", ProblemPeriod)
			return nil, problems.Err()
		}
		b := domain.Budget{
			CategoryIDs: ask.CategoryIDs, TrackedTags: ask.Tags, Period: domain.Period(ask.Period),
			Limit: money.Zero(cmp.Or(ask.Currency, in.base)), Scope: domain.ScopeShared, OwnerID: Shared,
		}
		if ask.OwnerID != "" && ask.OwnerID != Shared {
			b.Scope, b.OwnerID = domain.ScopeIndividual, ask.OwnerID
		}
		return in.usual(b, figures)
	})
}

// usual returns what a budget usually needs, and nil when that is not known: nothing was spent, or
// an exchange rate is missing.
func (c calendar) usual(b domain.Budget, figures budgeting.ViewInput) (*money.Money, error) {
	complete := c.day
	if c.now.Before(complete) {
		complete = c.now
	}
	amount, err := budgeting.UsualSpend(b, *figures.Ledger, budgeting.QuickFillInput{
		Now: complete, WeekStart: c.weekStart, PayAnchor: c.payday, Rates: c.rates,
		Covers:    categorytree.DescendantsOfAll(figures.Categories, b.TrackedCategoryIDs()),
		Recurring: figures.Recurring, Accounts: figures.Accounts, Categories: figures.Categories,
	})
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) || err == nil && !amount.IsPositive() {
		return nil, nil
	}
	return &amount, err
}
