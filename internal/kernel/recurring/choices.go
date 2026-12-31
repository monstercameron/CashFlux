// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// canPayFrom reports whether an account can pay a bill: an active cash account or card.
func canPayFrom(a domain.Account) bool {
	return !a.Archived && (transfer.CanSend(a) || accountkind.OfType(a.Type) == accountkind.Cards)
}

func (s service) Choices(ctx context.Context) (Choices, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Choices, error) {
		household, err := kernel.Settings(r)
		if err != nil {
			return Choices{}, err
		}
		if err := kernel.Each(r, kernel.Transactions, func(domain.Transaction) error { return nil }); err != nil {
			return Choices{}, err
		}
		accounts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return Choices{}, err
		}
		rates := kernelread.Rates(household)
		out := Choices{Base: rates.Base}
		for _, a := range accounts {
			if canPayFrom(a) {
				out.Accounts = append(out.Accounts, Choice{ID: a.ID, Name: a.Name, Currency: a.Currency})
			}
			if txnclassify.CanBePaidBy(a, "") {
				out.Debts = append(out.Debts, Choice{ID: a.ID, Name: a.Name, Currency: a.Currency})
			}
		}
		categories, err := kernel.List(r, kernel.Categories)
		if err != nil {
			return out, err
		}
		out.Categories = categoryChoices(categories)
		budgets, err := kernelread.LiveBudgets(r)
		if err != nil {
			return out, err
		}
		for _, budget := range budgets {
			out.Budgets = append(out.Budgets, Choice{ID: budget.ID, Name: budget.Name, Currency: budget.Limit.Currency})
		}
		items, err := kernelread.Recurring(r)
		if err != nil {
			return out, err
		}
		for _, item := range items {
			if name := strings.TrimSpace(item.Provider); name != "" {
				out.Companies = append(out.Companies, name)
			}
		}
		out.beside = beside{accounts: accounts, items: items, rates: rates, today: s.k.Today()}
		slices.Sort(out.Companies)
		out.Companies = slices.Compact(out.Companies)
		for _, list := range [][]Choice{out.Accounts, out.Debts, out.Categories, out.Budgets} {
			slices.SortStableFunc(list, func(a, b Choice) int {
				return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
			})
		}
		return out, nil
	})
}

func categoryChoices(categories []domain.Category) []Choice {
	byID := make(map[string]domain.Category, len(categories))
	counts := make(map[string]int, len(categories))
	for _, c := range categories {
		byID[c.ID] = c
		counts[strings.ToLower(strings.TrimSpace(c.Name))]++
	}
	out := make([]Choice, 0, len(categories))
	for _, c := range categories {
		name := c.Name
		if counts[strings.ToLower(strings.TrimSpace(c.Name))] > 1 && c.ParentID != "" {
			if parent, ok := byID[c.ParentID]; ok && strings.TrimSpace(parent.Name) != "" {
				name = parent.Name + " › " + c.Name
			}
		}
		out = append(out, Choice{ID: c.ID, Name: name, Income: c.Kind == domain.KindIncome})
	}
	return out
}

func (s service) Export(ctx context.Context, view View) ([]byte, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]byte, error) {
		b, _, err := s.register(r, view)
		if err != nil {
			return nil, err
		}
		var rows []Due
		if view.From.IsZero() && view.To.IsZero() {
			until, err := b.CycleEnd()
			if err != nil {
				return nil, err
			}
			f, err := b.Forecast(until)
			if err != nil {
				return nil, err
			}
			listed, err := b.Listed(until)
			if err != nil {
				return nil, err
			}
			if rows, err = b.rows(listed, f); err != nil {
				return nil, err
			}
		} else {
			agenda, err := b.agenda()
			if err != nil {
				return nil, err
			}
			rows = agenda.Dues
		}
		return table(rows, b.Rates.TwoDecimals)
	})
}

// table writes dues as CSV, each amount in its own currency. A name that a spreadsheet would run as a
// formula is made text.
func table(dues []Due, units currency.Units) ([]byte, error) {
	rows := [][]string{{"day", "name", "amount", "currency"}}
	for _, d := range dues {
		rows = append(rows, []string{d.Day.Format(time.DateOnly), csvsafe.Guard(d.Name), units.Plain(d.Amount), csvsafe.Guard(d.Amount.Currency)})
	}
	data, err := csvsafe.File(rows)
	if err != nil {
		return nil, fmt.Errorf("recurring: write the table: %w", err)
	}
	return data, nil
}
