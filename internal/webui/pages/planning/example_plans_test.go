// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package planning

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
)

// play goes through the months of an example plan.
func (e *example) play(d planning.PlanDraft) planning.Plan {
	p := planning.Plan{PlanRow: planning.PlanRow{ID: d.ID, Name: d.Name, State: planning.PlanLasts}, Today: today, CanEdit: true,
		Household: d.StartsWith == planning.StartHousehold, Undated: d.ID == e.undated, Monthly: *usd(0)}
	direction := func(cents int64, out bool) int64 {
		if out {
			return -cents
		}
		return cents
	}
	if d.Monthly != nil {
		p.Monthly = *usd(direction(d.Monthly.Amount, d.Spends))
	}
	if d.Growth != nil && d.Return != nil {
		p.Growth, p.Return = *d.Growth, *d.Return
	}
	for _, once := range d.Once {
		p.Once = append(p.Once, planning.PlanMove{ID: once.ID, Name: once.Name, Day: once.Day, Amount: *usd(direction(once.Amount.Amount, once.GoesOut))})
	}
	months := max(0, (d.To.Year()-d.From.Year())*12+int(d.To.Month()-d.From.Month())) + 1
	cents, monthly := int64(5_920_45), p.Monthly.Amount
	if p.Household {
		cents, monthly = exampleWorth, monthly+exampleKept
		p.Usual = course(d.From, months, cents, exampleKept)
	} else if d.Amount != nil {
		cents = d.Amount.Amount
	}
	p.Start = at(date(d.From.Year(), int(d.From.Month()), 1), cents)
	for i := range months {
		end := date(d.From.Year(), int(d.From.Month())+i+1, 0)
		if i > 0 && i%12 == 0 {
			monthly += monthly * int64(p.Growth) / 10_000
		}
		cents += max(cents, 0)*int64(p.Return)/120_000 + monthly
		for _, once := range p.Once {
			if once.Day.Year() == end.Year() && once.Day.Month() == end.Month() {
				cents += once.Amount.Amount
			}
		}
		p.Days = append(p.Days, at(end, cents))
		if cents < 0 && p.RunsOut.IsZero() {
			p.RunsOut, p.State = end, planning.PlanDips
		}
	}
	p.End = p.Days[months-1]
	if cents < 0 {
		p.State, p.Short = planning.PlanShort, usd(-cents)
	}
	if p.Household {
		p.Compared = &planning.Compared{Way: planning.More, By: *usd(cents - p.Usual[months-1].Amount.Amount)}
		if p.Compared.By.IsNegative() {
			p.Compared.Way, p.Compared.By = planning.Less, p.Compared.By.Neg()
		}
	}
	return p
}

// place is where a plan is among the plans.
func (e *example) place(id string) (int, error) {
	i := slices.IndexFunc(e.plans, func(d planning.PlanDraft) bool { return d.ID == id })
	if i < 0 {
		return 0, kernel.ErrNotFound
	}
	return i, nil
}

func (e *example) Plan(ctx context.Context, id string) (planning.Plan, error) {
	defer e.open(ctx)()
	i, err := e.place(id)
	if err != nil {
		return planning.Plan{}, err
	}
	return e.play(e.plans[i]), nil
}

func (e *example) PlanForm(ctx context.Context, id string) (planning.PlanForm, error) {
	defer e.open(ctx)()
	form := planning.PlanForm{Currency: "USD", Starts: []planning.Start{
		{AccountID: "joint", Name: "Joint checking", Balance: *usd(3_120_45)}, {AccountID: "rainy", Name: "Rainy day savings", Balance: *usd(2_800_00)},
	}}
	form.PlanDraft = planning.PlanDraft{StartsWith: planning.StartHousehold, From: date(2027, 1, 1), To: date(2027, 12, 1)}
	if id == "" {
		return form, nil
	}
	i, err := e.place(id)
	if err == nil {
		form.PlanDraft = e.plans[i]
	}
	return form, err
}

func (e *example) AddPlan(_ context.Context, draft planning.PlanDraft) (kernel.Receipt, error) {
	return e.change(func() { e.plans = append(e.plans, draft) })
}

func (e *example) EditPlan(_ context.Context, edit planning.PlanEdit) (kernel.Receipt, error) {
	return e.change(func() {
		if i, err := e.place(edit.ID); err == nil {
			e.plans[i] = edit.PlanDraft
		}
		if e.undated == edit.ID {
			e.undated = ""
		}
	})
}

func (e *example) RemovePlan(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(func() {
		e.plans = slices.DeleteFunc(e.plans, func(d planning.PlanDraft) bool { return d.ID == id })
	})
}

func (e *example) SetRetirement(_ context.Context, a planning.Assumptions) (kernel.Receipt, error) {
	return e.change(func() { e.saved = a })
}

// Retirement goes year by year, in today's money. Its simulated futures are a made-up number.
func (e *example) Retirement(ctx context.Context, try *planning.Assumptions) (planning.Retirement, error) {
	defer e.open(ctx)()
	v := planning.Retirement{Today: today, CanEdit: true, State: planning.RetirementNoYear, Now: total(exampleSaved), Used: e.saved, Saved: e.saved, Horizon: 30, NeededShare: 400, Simulated: 1000, KeptYear: usd(6_200_00), Step: *usd(1_000_00)}
	if try != nil {
		v.Used, v.Differs = *try, true
	}
	used := v.Used
	if used.Year == nil || used.Added == nil || used.Return == nil || used.Inflation == nil || *used.Year < today.Year() || *used.Year > today.Year()+100 {
		return v, nil
	}
	real, then, prices := int64(exampleSaved), int64(exampleSaved), int64(1_000_000)
	v.Years = []planning.DayAmount{at(today, real)}
	for year := today.Year() + 1; year <= *used.Year; year++ {
		then += then*int64(*used.Return)/10_000 + used.Added.Amount
		prices += prices * int64(*used.Inflation) / 10_000
		real = then * 1000 / (prices / 1000)
		v.Years = append(v.Years, at(date(year, 12, 31), real))
	}
	v.Lower = &planning.LowerReturn{Return: 400, End: *usd(real / 2), Years: v.Years}
	added := used.Added.Amount * int64(*used.Year-today.Year())
	v.End, v.WorkEnds, v.State = *usd(real), date(*used.Year, 12, 31), planning.RetirementNoSpending
	v.Then = &planning.Then{Total: *usd(then), Now: *usd(exampleSaved), Added: *usd(added), Growth: *usd(then - exampleSaved - added)}
	if used.Spent == nil {
		return v, nil
	}
	v.Needed, v.NeededBy, v.Reach, v.Futures, v.State = usd(used.Spent.Amount*25), planning.NeededByShare, planning.ReachNever, pointer(41), planning.RetirementShort
	for _, year := range slices.Backward(v.Years) {
		if year.Amount.Amount >= v.Needed.Amount {
			v.Reach, v.ReachYear = planning.ReachLater, year.Day.Year()
		}
	}
	for i := 1; i <= v.Horizon && real >= used.Spent.Amount; i++ {
		real = (real - used.Spent.Amount) * int64(10_000+*used.Return) / int64(10_000+*used.Inflation)
		v.LastsYears = i
		v.Years = append(v.Years, at(date(*used.Year+i, 12, 31), real))
	}
	v.Likely = make([]planning.Range, len(v.Years))
	work := *used.Year - today.Year()
	for i, yr := range v.Years {
		if i <= work {
			v.Likely[i] = planning.Range{From: yr.Amount, To: yr.Amount}
			continue
		}
		spread := yr.Amount.Amount * int64(i-work) / 20
		v.Likely[i] = planning.Range{From: *usd(max(yr.Amount.Amount-spread, 0)), To: *usd(yr.Amount.Amount + spread)}
	}
	v.Lower.LastsYears = max(v.LastsYears-5, 0)
	if v.LastsYears == v.Horizon {
		v.State = planning.RetirementLasts
	}
	return v, nil
}
