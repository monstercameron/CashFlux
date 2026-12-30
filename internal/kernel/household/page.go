// SPDX-License-Identifier: MIT

package household

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settle"
)

const defaultHistory = 20

func (f *facts) page(view View) (Page, error) {
	out := Page{Today: f.today, Unclear: f.unclear()}
	s, err := f.settle()
	if err != nil {
		return Page{}, err
	}
	out.Payments, out.Balances = s.debts, s.balances
	if out.Opening, err = f.opening(s); err != nil {
		return Page{}, err
	}
	w, err := f.worths()
	if err != nil {
		return Page{}, err
	}
	out.Shared, out.Worth = w.shared, w.all
	month := lookback.Month(f.today).Until(f.today)
	flows, err := f.flows(month)
	if err != nil {
		return Page{}, err
	}
	for _, m := range f.people {
		out.People = append(out.People, f.person(m, w, flows[0]))
	}
	if none, ok := flows[0].of[""]; ok {
		out.Unassigned = &Unassigned{Count: none.count, From: month.From, To: month.To, Flow: none.Flow}
	}
	if out.Course, err = f.course(month); err != nil {
		return Page{}, err
	}
	out.History, out.Older = f.history(view.History)
	return out, nil
}

func (f *facts) person(m domain.Member, w worths, month flows) Person {
	return Person{ID: m.ID, Name: m.Name, Role: f.roles[m.ID], Default: m.ID == f.defaultID, Worth: w.of(m.ID), Month: month.of[m.ID].Flow}
}

// history returns the newest entries by month, and how many there are beyond them.
func (f *facts) history(most int) ([]Month, int) {
	if most <= 0 {
		most = defaultHistory
	}
	shown := f.deals[:min(most, len(f.deals))]
	var out []Month
	for _, d := range shown {
		first := time.Time{}
		if !d.Day.IsZero() {
			first = dateutil.MonthStart(d.Day)
		}
		if len(out) == 0 || !out[len(out)-1].First.Equal(first) {
			out = append(out, Month{First: first})
		}
		last := &out[len(out)-1]
		last.Entries = append(last.Entries, d.Entry)
	}
	return out, len(f.deals) - len(shown)
}

func (f *facts) open(id string) (Details, error) {
	if i, ok := f.place[id]; ok {
		out, err := f.details(f.people[i])
		return Details{Person: &out}, err
	}
	for _, d := range f.deals {
		switch {
		case d.ID != id:
		case d.Kind == Payment:
			return Details{Payment: &d.Entry}, nil
		default:
			return Details{Cost: &CostDetails{Entry: d.Entry, TransactionID: d.transactionID, Unclear: d.unclear, Parts: f.everyones(d)}}, nil
		}
	}
	return Details{}, kernel.ErrNotFound
}

// everyones returns the parts of a cost in the order of its form.
func (f *facts) everyones(d deal) []Part {
	parts := slices.Clone(d.parts)
	slices.SortStableFunc(parts, func(a, b settle.Part) int { return f.byPlace(a.Person, b.Person) })
	var out []Part
	for _, p := range parts {
		out = append(out, Part{Who: f.who(p.Person), Amount: money.New(p.Amount, d.Amount.Currency)})
	}
	return out
}

// details describes one person. PINs are not in the records and are added by the service.
func (f *facts) details(m domain.Member) (PersonDetails, error) {
	w, err := f.worths()
	if err != nil {
		return PersonDetails{}, err
	}
	now := lookback.Month(f.today).Until(f.today)
	last := lookback.Month(now.From.AddDate(0, 0, -1))
	flows, err := f.flows(now, last)
	if err != nil {
		return PersonDetails{}, err
	}
	transactions, err := f.transactions()
	if err != nil {
		return PersonDetails{}, err
	}
	out := PersonDetails{Person: f.person(m, w, flows[0]), LastMonth: flows[1].of[m.ID].Flow, Custom: m.Custom}
	if first, ok := cashflow.FirstDay(transactions); ok && first.After(last.From) && first.Before(now.From) {
		out.LastFrom = first
	}
	s, err := f.settle()
	if err != nil {
		return PersonDetails{}, err
	}
	out.Debts = debtsOf(s.debts, m.ID)
	if out.Standing, out.Open, err = f.standing(out.Debts, m.ID); err != nil {
		return PersonDetails{}, err
	}
	theirs, err := f.theirsFor(m.ID, false)
	if err != nil {
		return PersonDetails{}, err
	}
	out.Accounts, out.Budgets, out.Goals, out.Tasks = theirs.inUse()
	if out.SharedAccounts, out.SharedBudgets, err = f.sharedInUse(m.ID); err != nil {
		return PersonDetails{}, err
	}
	out.Fields, err = ownFields(f.r)
	return out, err
}

// debtsOf returns the payments to or from one person.
func debtsOf(debts []Debt, personID string) []Debt {
	var out []Debt
	for _, d := range debts {
		if d.From.ID == personID || d.To.ID == personID {
			out = append(out, d)
		}
	}
	return out
}
