// SPDX-License-Identifier: MIT

package dashboard

import (
	"github.com/monstercameron/CashFlux/internal/attention"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/recap"
)

// highlight returns the most unusual change in this month's spending, nil when nothing stands out.
func (f *facts) highlight() (*insights.Anomaly, error) {
	start := dateutil.MonthStart(f.today)
	spending, _ := f.between(f.ledger, dateutil.AddMonths(start, -3), dateutil.AddMonths(start, 1))
	names := make(map[string]string, len(f.categories))
	for _, category := range f.categories {
		names[category.ID] = category.Name
	}
	found, err := insights.Monthly(spending, names, f.today, f.rates)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// attention ranks what needs somebody today.
func (f *facts) attention(cfg attention.Config) ([]attention.Item, error) {
	in := attention.Inputs{Now: f.today, Tasks: f.tasks}
	if cfg.Bills {
		unpaid, err := f.unpaidBills()
		if err != nil {
			return nil, err
		}
		in.Bills = unpaid
	}
	if cfg.Budgets {
		in.Budgets, _ = f.budgetStatuses(f.today, f.tomorrow())
	}
	if cfg.Stale {
		unconfirmed, err := f.unconfirmedAccounts()
		if err != nil {
			return nil, err
		}
		in.Stale = unconfirmed
	}
	if cfg.Spending {
		highlight, err := f.highlight()
		if err != nil {
			return nil, err
		}
		in.Anomaly = highlight
	}
	return attention.Rank(in, cfg), nil
}

// unconfirmedAccounts returns the accounts whose balance needs confirming and was not dismissed.
func (f *facts) unconfirmedAccounts() ([]domain.Account, error) {
	dismissed, err := stored[freshness.Dismissals](f.r, keyDismissals)
	if err != nil {
		return nil, err
	}
	return freshness.VisibleStaleAccounts(f.household, f.windows, dismissed, f.now), nil
}

func (f *facts) unconfirmed() (*Unconfirmed, error) {
	accounts, err := f.unconfirmedAccounts()
	if err != nil {
		return nil, err
	}
	out := &Unconfirmed{Coverage: freshness.Measure(f.household, f.windows, f.now)}
	for _, account := range accounts {
		out.Rows = append(out.Rows, UnconfirmedRow{ID: account.ID, Name: account.Name, Days: freshness.DaysSinceUpdate(account, f.now)})
	}
	return out, nil
}

// recap sums up the month of the view: up to today for the current month, all of an earlier one.
func (f *facts) recap() (*Recap, error) {
	day := f.anchor()
	month := dateutil.MonthStart(day)
	next := dateutil.AddMonths(month, 1)
	typical, _ := f.between(f.ledger, dateutil.AddMonths(month, -recap.TypicalLookbackMonths), next)
	_, noRate := f.between(f.ledger, dateutil.AddMonths(month, -1), next)
	accounts, noBalance := ledger.Convertible(f.accounts, f.rates)
	facts, err := recap.Compute(day, typical, f.transactions, accounts, f.rates)
	if err != nil {
		return nil, err
	}
	return &Recap{
		MonthRecap: facts, Day: day,
		TopCategory: f.categoryName(facts.TopCategoryID), Mover: f.categoryName(facts.MoverID),
		Missing: union(noRate, noBalance),
	}, nil
}
