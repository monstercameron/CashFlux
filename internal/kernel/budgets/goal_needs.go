// SPDX-License-Identifier: MIT

package budgets

import (
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// goalNeeds is what goals ask for besides the plan, in the main currency, and the currencies without which
// that is not known.
type goalNeeds struct {
	// goals is what they still ask for in the month in view. funds is what the sinking funds among them ask
	// for in the whole of it.
	goals, funds               []money.Money
	goalsMissing, fundsMissing []string
	waiting                    unclaimed
}

// goalNeeds works out what the goals in view ask for, with the goals as Home, Goals and Allocate have them.
// Money counts once: what bills pay to the debt of a goal is left out there already, and what the plan holds
// for a goal is left out here. That is the saving that is planned for it and, for a goal that saves for a
// bill, all of it when a budget puts money aside for that bill. What has arrived lowers what a goal needs once
// it is set aside for it; until then it is waiting.
func (p picture) goalNeeds(r kernel.Reader, plans []SavingsAccount) (out goalNeeds, err error) {
	saves, arrived, err := p.stillComes(plans)
	if err != nil {
		return out, err
	}
	book, err := saving.Read(r, p.now)
	if err != nil {
		return out, err
	}
	if out.waiting.amounts, out.waiting.noRate, err = p.waiting(book, arrived); err != nil {
		return out, err
	}
	month := max(dateutil.MonthsBetween(p.now, p.from), 0)
	ahead, err := goalplan.Ahead(book.Goals, p.rates, book.Today, month+1)
	if err != nil {
		return out, err
	}
	budgeted := p.budgetedBills()
	for _, g := range book.Goals {
		if g.Archived || !domain.InViewOf(g.OwnerID, p.member) || budgeted[smoothing.SmoothingRecurringID(g.Goal)] {
			continue
		}
		if !g.Known() {
			out.goalsMissing = append(out.goalsMissing, g.Missing...)
			if g.IsSinkingFund {
				out.fundsMissing = append(out.fundsMissing, g.Missing...)
			}
			continue
		}
		asks, whole, comes := g.Needs, money.Zero(g.Needs.Currency), saves.comes[g.ID]
		if g.Active() && g.Asks() != nil {
			whole = *g.Asks()
		}
		if month > 0 {
			asks.Amount, comes = 0, saves.all[g.ID]
			if months := ahead[g.ID]; months != nil {
				asks.Amount = months[month]
			}
			whole = asks
		}
		if out.goals, err = p.beyond(out.goals, asks, comes); err != nil {
			return out, err
		}
		if !g.IsSinkingFund {
			continue
		}
		if out.funds, err = p.beyond(out.funds, whole, saves.all[g.ID]); err != nil {
			return out, err
		}
	}
	return out, nil
}

// beyond adds what a goal asks for beyond what the plan holds for it to a list.
func (p picture) beyond(list []money.Money, asks money.Money, held int64) ([]money.Money, error) {
	inBase, err := p.rates.Convert(asks, p.base) // The goal is known, so its currency has a rate.
	if err != nil {
		return nil, err
	}
	if inBase.Amount = goalplan.StillAsks(inBase.Amount, max(held, 0)); inBase.IsPositive() {
		list = append(list, inBase)
	}
	return list, nil
}

// budgetedBills are the bills, by id, for which a budget in the plan puts a part aside in every period.
func (p picture) budgetedBills() map[string]bool {
	out := map[string]bool{}
	for _, v := range p.views {
		if !v.Valid || v.Budget.TrackingOnly || v.Budget.IsSaving() {
			continue
		}
		for _, bill := range v.Committed.Items {
			if bill.Smoothed {
				out[bill.RecurringID] = true
			}
		}
	}
	return out
}
