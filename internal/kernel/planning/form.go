// SPDX-License-Identifier: MIT

package planning

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/planning"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// mostMonths is how long a plan can be, and how far from today it can begin.
const mostMonths = 600

func (s service) PlanForm(ctx context.Context, planID string) (PlanForm, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (PlanForm, error) {
		b, err := dues.Read(r, s.k.Now())
		if err != nil {
			return PlanForm{}, err
		}
		out := PlanForm{Currency: b.Rates.Base}
		if out.Starts, err = starts(b); err != nil {
			return PlanForm{}, err
		}
		this := dateutil.MonthStart(b.Today)
		if planID == "" {
			out.StartsWith, out.From, out.To = StartHousehold, dateutil.AddMonths(this, 1), monthEnd(this, yearMonths)
			return out, nil
		}
		plan, err := kernel.Require(r, kernel.Plans, planID)
		if err != nil {
			return PlanForm{}, err
		}
		if out.PlanDraft, err = draftOf(plan, b.Today, b.Rates.Base); err != nil {
			return PlanForm{}, err
		}
		out.Stamp, err = kernel.StampOf(r, kernel.Plans, planID)
		return out, err
	})
}

// starts are the accounts a plan can begin with, by name.
func starts(b dues.Book) ([]Start, error) {
	accounts := b.CashAccounts()
	balances, err := ledger.BalancesThrough(accounts, b.Transactions, b.Today)
	if err != nil {
		return nil, err
	}
	var out []Start
	for _, a := range accounts {
		balance := balances[a.ID]
		balance.Amount = reconcile.Stated(balance.Amount, reconcile.ConventionFor(a))
		out = append(out, Start{AccountID: a.ID, Name: a.Name, Balance: balance})
	}
	slices.SortFunc(out, func(x, y Start) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.AccountID, y.AccountID))
	})
	return out, nil
}

// draftOf is a stored plan as its form shows it.
func draftOf(p domain.Plan, today time.Time, base string) (PlanDraft, error) {
	first := firstMonth(p, today)
	out := PlanDraft{ID: p.ID, Name: p.Name, StartsWith: StartHousehold, From: first, To: monthEnd(first, max(p.HorizonMonths, 1)-1)}
	if !p.Household {
		amount := money.New(p.StartBalance, base)
		out.StartsWith, out.Amount = StartAmount, &amount
	}
	var err error
	growth := 0
	for _, item := range p.Items {
		if item.Kind != domain.PlanItemOneTime {
			if growth == 0 {
				if growth, err = hundredths(item.AnnualGrowthPct); err != nil {
					return out, err
				}
			}
			continue
		}
		amount := money.New(item.Amount, base)
		size, err := amount.AbsChecked()
		if err != nil {
			return out, err
		}
		out.Once = append(out.Once, Once{ID: item.ID, Name: item.Label, Amount: &size, GoesOut: amount.IsNegative(), Day: dayOf(item, first)})
	}
	monthly, err := planning.MonthlyNetChecked(p)
	if err != nil {
		return out, err
	}
	if monthly != 0 {
		amount := money.New(monthly, base)
		size, err := amount.AbsChecked()
		if err != nil {
			return out, err
		}
		out.Monthly, out.Spends = &size, amount.IsNegative()
	}
	if growth != 0 {
		out.Growth = &growth
	}
	yearly, err := hundredths(p.AnnualReturnPct)
	if yearly != 0 {
		out.Return = &yearly
	}
	return out, err
}

func (s service) AddPlan(ctx context.Context, draft PlanDraft) (kernel.Receipt, error) {
	return s.do(ctx, "addPlan", func(tx *kernel.Tx) error {
		// The balance of an account can be another one when the same request comes again, and that is no
		// conflict.
		same := func(p *domain.Plan) {
			if draft.StartsWith != StartAmount {
				p.StartBalance = 0
			}
		}
		plan, err := s.record(tx, draft, domain.Plan{ID: draft.ID})
		if err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Plans, plan, same)
	})
}

func (s service) EditPlan(ctx context.Context, edit PlanEdit) (kernel.Receipt, error) {
	return s.do(ctx, "editPlan", func(tx *kernel.Tx) error {
		before, err := kernel.RequireStamp(tx, kernel.Plans, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		plan, err := s.record(tx, edit.PlanDraft, before)
		if err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Plans, plan)
	})
}

func (s service) RemovePlan(ctx context.Context, planID string) (kernel.Receipt, error) {
	return s.do(ctx, "removePlan", func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.Plans, planID); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Plans, planID)
		return err
	})
}

// record turns a draft into a plan. before is the plan as it is, or only an id.
func (s service) record(tx *kernel.Tx, draft PlanDraft, before domain.Plan) (domain.Plan, error) {
	b, err := dues.Read(tx, tx.Now())
	if err != nil {
		return domain.Plan{}, err
	}
	var problems kernel.Problems
	out := domain.Plan{ID: before.ID, Name: strings.TrimSpace(draft.Name), Household: draft.StartsWith == StartHousehold}
	if out.Name == "" {
		problems.Add("name", ProblemName)
	}
	if out.StartBalance, err = draft.start(b, &problems); err != nil {
		return out, err
	}
	draft.months(&out, b.Today, &problems)
	percent(&problems, "growth", draft.Growth)
	percent(&problems, "return", draft.Return)
	if problems.Err() == nil && draft.Return != nil {
		out.AnnualReturnPct = percentage(*draft.Return, before.AnnualReturnPct)
	}
	draft.monthly(&out, before, b.Rates.Base, &problems)
	if err := draft.once(&out, b.Rates.Base, &problems); err != nil {
		return out, err
	}
	if len(out.Items) == 0 {
		problems.Add("monthly", ProblemEmpty)
	}
	if err := problems.Err(); err != nil {
		return out, err
	}
	// What cannot be worked out later is refused now.
	if _, err := planning.ProjectChecked(out); err != nil {
		if unusable(err) {
			problems.Add("monthly", ProblemTooLarge)
			err = problems.Err()
		}
		return out, err
	}
	return out, nil
}

// start is what the plan begins with, in the household's currency.
func (d PlanDraft) start(b dues.Book, problems *kernel.Problems) (int64, error) {
	switch d.StartsWith {
	case StartHousehold:
		return 0, nil
	case StartAmount:
		switch {
		case d.Amount == nil:
			problems.Add("amount", ProblemAmount)
		case d.Amount.Currency != b.Rates.Base:
			problems.Add("amount", ProblemCurrency, b.Rates.Base)
		case d.Amount.ExceedsMax():
			problems.Add("monthly", ProblemTooLarge)
		default:
			return d.Amount.Amount, nil
		}
		return 0, nil
	}
	accounts, err := starts(b)
	if err != nil {
		return 0, err
	}
	at := slices.IndexFunc(accounts, func(a Start) bool { return a.AccountID == d.StartsWith })
	if at < 0 {
		problems.Add("startsWith", ProblemStart)
		return 0, nil
	}
	value, err := b.Rates.Convert(accounts[at].Balance, b.Rates.Base)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		problems.Add("startsWith", ProblemRate, accounts[at].Balance.Currency)
		return 0, nil
	}
	return value.Amount, err
}

// months sets when the plan begins and how long it is.
func (d PlanDraft) months(out *domain.Plan, today time.Time, problems *kernel.Problems) {
	reachable := true
	for _, day := range []struct {
		field string
		day   time.Time
	}{{"from", d.From}, {"to", d.To}} {
		away := dateutil.MonthsBetween(today, day.day)
		if day.day.IsZero() || day.field == "from" && (away < -mostMonths || away > mostMonths) {
			problems.Add(day.field, ProblemMonth)
			reachable = false
		}
	}
	if !reachable {
		return
	}
	out.From = dateutil.MonthStart(d.From)
	switch out.HorizonMonths = dateutil.MonthsBetween(d.From, d.To) + 1; {
	case out.HorizonMonths < 1:
		problems.Add("to", ProblemOrder)
	case out.HorizonMonths > mostMonths:
		problems.Add("to", ProblemLong, mostMonths)
	}
}

// monthly sets what comes back each month. The items stay as they are when the form still says the same,
// because plans of older versions can have several.
func (d PlanDraft) monthly(out *domain.Plan, before domain.Plan, base string, problems *kernel.Problems) {
	switch {
	case d.Monthly == nil || d.Monthly.IsZero():
		return
	case d.Monthly.IsNegative():
		problems.Add("monthly", ProblemAmount)
		return
	case d.Monthly.Currency != base:
		problems.Add("monthly", ProblemCurrency, base)
		return
	case d.Monthly.ExceedsMax():
		problems.Add("monthly", ProblemTooLarge)
		return
	}
	var old []domain.PlanItem
	for _, item := range before.Items {
		if item.Kind != domain.PlanItemOneTime {
			old = append(old, item)
		}
	}
	growth := 0
	if d.Growth != nil {
		growth = *d.Growth
	}
	if was, err := draftOf(before, out.From, base); err == nil && len(old) > 0 && equal(was.Monthly, d.Monthly) && was.Spends == d.Spends &&
		(was.Growth == nil && growth == 0 || was.Growth != nil && *was.Growth == growth) {
		out.Items = append(out.Items, old...)
		return
	}
	item := domain.PlanItem{ID: out.ID + "-monthly", Label: out.Name, Kind: domain.PlanItemRecurring, Amount: d.Monthly.Amount, AnnualGrowthPct: percentage(growth, 0)}
	if len(old) > 0 {
		item.ID, item.Label = old[0].ID, old[0].Label
	}
	if d.Spends {
		item.Amount = -item.Amount
	}
	out.Items = append(out.Items, item)
}

// once sets the single amounts.
func (d PlanDraft) once(out *domain.Plan, base string, problems *kernel.Problems) error {
	seen := map[string]bool{}
	for _, once := range d.Once {
		if once.ID == "" || seen[once.ID] {
			return errors.New("planning: every single amount needs an id of its own")
		}
		seen[once.ID] = true
		field := "once." + once.ID + "."
		name := strings.TrimSpace(once.Name)
		if name == "" {
			problems.Add(field+"name", ProblemName)
		}
		switch {
		case once.Amount == nil || !once.Amount.IsPositive():
			problems.Add(field+"amount", ProblemAmount)
			continue
		case once.Amount.Currency != base:
			problems.Add(field+"amount", ProblemCurrency, base)
			continue
		case once.Amount.ExceedsMax():
			problems.Add(field+"amount", ProblemTooLarge)
			continue
		}
		item := domain.PlanItem{ID: once.ID, Label: name, Kind: domain.PlanItemOneTime, Amount: once.Amount.Amount, Day: dateutil.CalendarDayUTC(once.Day)}
		if once.GoesOut {
			item.Amount = -item.Amount
		}
		item.Month = dateutil.MonthsBetween(out.From, once.Day) + 1
		if !out.From.IsZero() && (once.Day.IsZero() || item.Month < 1 || item.Month > out.HorizonMonths) {
			problems.Add(field+"day", ProblemOutside)
		}
		out.Items = append(out.Items, item)
	}
	return nil
}
