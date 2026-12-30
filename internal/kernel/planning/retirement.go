// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/inflation"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/montecarlo"
	"github.com/monstercameron/CashFlux/internal/retirement"
)

const (
	// horizon is for how many years after work savings have to last: from 60 to 100.
	horizon = 40
	// neededShare is what can be spent of the savings each year, in hundredths of a percent.
	neededShare = 400
	// farthest is how many years ahead work can end.
	farthest = 100
	// lowerReturn is the yearly growth of Retirement.Lower, in hundredths of a percent.
	lowerReturn = 400
)

// assumed are the assumptions as they are calculated with.
type assumed struct {
	year   int // 0 while nobody has said
	added  int64
	spent  *int64
	growth retirement.Assumptions
	// brief leaves out what Lower does not show.
	brief bool
}

func (s service) Retirement(ctx context.Context, try *Assumptions) (Retirement, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Retirement, error) {
		return s.retirement(r, try)
	})
}

func (s service) retirement(r kernel.Reader, try *Assumptions) (Retirement, error) {
	out := Retirement{Today: s.k.Today(), CanEdit: s.k.Allows(kernel.EditRecords), State: RetirementNoAccount}
	household, err := kernel.Settings(r)
	if err != nil {
		return out, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return out, err
	}
	kept := make([]domain.Account, 0, len(accounts))
	for _, a := range accounts {
		if a.Type == domain.TypeRetirement && accountkind.Counts(a) {
			kept = append(kept, a)
		}
	}
	if len(kept) == 0 {
		return out, nil
	}
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return out, err
	}
	balances, err := ledger.BalancesThrough(kept, transactions, out.Today)
	if err != nil {
		return out, err
	}
	sum, err := kernel.NewSummer(r)
	if err != nil {
		return out, err
	}
	for _, a := range kept {
		if err := sum.Add(balances[a.ID]); err != nil {
			return out, err
		}
	}
	out.Now = sum.Total()
	stored, err := readAssumptions(r)
	if err != nil {
		return out, err
	}
	base := kernelread.Rates(household).Base
	with, err := out.assume(stored, try, base)
	if err != nil {
		return out, err
	}
	if out.KeptYear, err = keptYear(r, transactions, accounts, kernelread.Rates(household), out.Today); err != nil {
		return out, err
	}
	if err := out.work(with, base); err != nil {
		return out, tooLarge("spent", err)
	}
	out.Step = stepFor(out.Now.Amount, household.TwoDecimals)
	if out.Then != nil {
		out.Step = stepFor(out.End, household.TwoDecimals)
		if *out.Used.Return > lowerReturn {
			if err := out.lower(with, base); err != nil {
				return out, tooLarge("spent", err)
			}
		}
	}
	return out, tooLarge("spent", out.round())
}

// lower works the same out with a lower return.
func (o *Retirement) lower(with assumed, base string) error {
	with.growth.ReturnPct, with.brief = percentage(lowerReturn, 0), true
	less := Retirement{Today: o.Today, Now: o.Now}
	err := less.work(with, base)
	o.Lower = &LowerReturn{Return: lowerReturn, End: less.End, LastsYears: less.LastsYears, Years: less.Years}
	return err
}

// keptYear adds up what was kept in the last twelve whole months.
func keptYear(r kernel.Reader, transactions []domain.Transaction, accounts []domain.Account, rates currency.Rates, today time.Time) (*money.Money, error) {
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	onCards, err := kernelread.OnCards(r, kernelread.GivenLater(r, today))
	if err != nil {
		return nil, err
	}
	year, err := cashflow.Typical(budgeting.NewNettedLedgerAsOf(transactions, today, links), accounts, rates, today, yearMonths, onCards)
	if err != nil || year.Months < yearMonths || len(year.Missing) > 0 {
		return nil, err
	}
	kept := money.Zero(year.Income.Currency)
	for _, month := range year.Flows {
		if kept, err = kept.Add(month.Income); err != nil {
			return nil, err
		}
		if kept, err = kept.Sub(month.Cost); err != nil { // spending, and what went to loans
			return nil, err
		}
	}
	if kept, err = kept.Sub(year.PaidOff.Total); err != nil { // and what paid off cards
		return nil, err
	}
	if !kept.IsPositive() {
		return nil, nil
	}
	return &kept, nil
}

// storedAssumptions are the two settings that hold them.
type storedAssumptions struct {
	plan   retirement.Plan
	prices float64 // float: how it is stored
	stamp  kernel.Stamp
}

func readAssumptions(r kernel.Reader) (storedAssumptions, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, retirement.PlanKey)
	if err != nil {
		return storedAssumptions{}, err
	}
	var out storedAssumptions
	if out.plan, err = kernel.SavedBy(r, kernel.SettingValues, retirement.PlanKey, retirement.ParsePlan); err != nil {
		return out, err
	}
	if out.prices, err = readInflation(r); err != nil {
		return out, err
	}
	prices, _, err := kernel.Value(r, kernel.SettingValues, inflationKey)
	sum := sha256.Sum256([]byte(raw + "\n" + prices))
	out.stamp = kernel.Stamp(hex.EncodeToString(sum[:16]))
	return out, err
}

// shown are the saved assumptions as pages have them.
func (s storedAssumptions) shown(today time.Time, base string) (Assumptions, error) {
	amount := func(minor int64) *money.Money { m := money.New(minor, base); return &m }
	out := Assumptions{Stamp: s.stamp, Added: amount(s.plan.ContributionMinor)}
	if s.plan.Year > 0 {
		out.Year = &s.plan.Year
	} else if s.plan.Years > 0 {
		year := today.Year() + s.plan.Years
		out.Year = &year
	}
	if s.plan.SpendMinor > 0 || s.plan.SpendsNothing {
		out.Spent = amount(s.plan.SpendMinor)
	}
	growth, err := hundredths(s.plan.Growth())
	if err != nil {
		return out, err
	}
	prices, err := hundredths(s.prices)
	out.Return, out.Inflation = &growth, &prices
	return out, err
}

// assume says what the answer rests on: the saved assumptions, or those that are tried.
func (o *Retirement) assume(stored storedAssumptions, try *Assumptions, base string) (assumed, error) {
	saved, err := stored.shown(o.Today, base)
	if err != nil {
		return assumed{}, err
	}
	o.Saved, o.Used = saved, saved
	o.CountsFromToday = stored.plan.Year == 0 && stored.plan.Years > 0
	if try != nil {
		if err := try.check(o.Today, base, stored); err != nil {
			return assumed{}, err
		}
		o.Used = *try
		o.Used.Stamp = saved.Stamp
		none, usual, prices := money.Zero(base), int(retirement.DefaultReturnPct*100), int(inflation.DefaultRatePct*100)
		if o.Used.Added == nil {
			o.Used.Added = &none
		}
		if o.Used.Return == nil {
			o.Used.Return = &usual
		}
		if o.Used.Inflation == nil {
			o.Used.Inflation = &prices
		}
		o.Differs = !o.Used.same(saved)
	}
	with := assumed{added: o.Used.Added.Amount, growth: retirement.Assumptions{
		ReturnPct: percentage(*o.Used.Return, stored.plan.Growth()), InflationPct: percentage(*o.Used.Inflation, stored.prices)}}
	if o.Used.Year != nil {
		with.year = *o.Used.Year
	}
	if o.Used.Spent != nil {
		with.spent = &o.Used.Spent.Amount
	}
	return with, nil
}

// SetRetirement saves the assumptions and the household's inflation. A percentage that reads as before
// keeps the decimals it was stored with.
func (s service) SetRetirement(ctx context.Context, wanted Assumptions) (kernel.Receipt, error) {
	return s.do(ctx, "setRetirement", func(tx *kernel.Tx) error {
		stored, err := readAssumptions(tx)
		if err != nil {
			return err
		}
		if stored.stamp != wanted.Stamp {
			return fmt.Errorf("planning: the retirement assumptions: %w", kernel.ErrConflict)
		}
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		if err := wanted.check(tx.Today(), household.BaseCurrency, stored); err != nil {
			return err
		}
		if _, err := s.retirement(tx, &wanted); err != nil {
			return err
		}
		plan := retirement.Plan{}
		if wanted.Year != nil {
			plan.Year = *wanted.Year
		}
		if wanted.Added != nil {
			plan.ContributionMinor = wanted.Added.Amount
		}
		if wanted.Spent != nil {
			plan.SpendMinor, plan.SpendsNothing = wanted.Spent.Amount, wanted.Spent.IsZero()
		}
		if wanted.Return != nil {
			growth := percentage(*wanted.Return, stored.plan.Growth())
			plan.ReturnPct = &growth
		}
		raw, err := plan.Encode()
		if err != nil {
			return fmt.Errorf("planning: write the retirement assumptions: %w", err)
		}
		if err := kernel.SetValue(tx, kernel.SettingValues, retirement.PlanKey, raw); err != nil {
			return err
		}
		if wanted.Inflation == nil {
			return kernel.ClearValue(tx, kernel.SettingValues, inflationKey)
		}
		prices := strconv.FormatFloat(percentage(*wanted.Inflation, stored.prices), 'f', -1, 64)
		return kernel.SetValue(tx, kernel.SettingValues, inflationKey, prices)
	})
}

// check refuses assumptions that cannot be worked with. The year that is saved already may have passed.
func (a Assumptions) check(today time.Time, base string, stored storedAssumptions) error {
	var problems kernel.Problems
	if year := a.Year; year != nil && (*year == 0 || *year != stored.plan.Year) && (*year < today.Year() || *year > today.Year()+farthest) {
		problems.Add("year", ProblemYear, today.Year(), today.Year()+farthest)
	}
	for _, amount := range []struct {
		field string
		value *money.Money
	}{{"added", a.Added}, {"spent", a.Spent}} {
		switch {
		case amount.value == nil:
		case amount.value.IsNegative():
			problems.Add(amount.field, ProblemAmount)
		case amount.value.Currency != base:
			problems.Add(amount.field, ProblemCurrency, base)
		case amount.value.ExceedsMax():
			problems.Add(amount.field, ProblemTooLarge)
		}
	}
	percent(&problems, "return", a.Return)
	percent(&problems, "inflation", a.Inflation)
	return problems.Err()
}

func (a Assumptions) same(b Assumptions) bool {
	return equal(a.Year, b.Year) && equal(a.Added, b.Added) && equal(a.Spent, b.Spent) && equal(a.Return, b.Return) && equal(a.Inflation, b.Inflation)
}

func equal[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

// savedTooMuch turns an overflow before work ends into a problem with what makes the savings that large: what
// is added each year, or the return when nothing is.
func (a assumed) savedTooMuch(err error) error {
	if a.added == 0 {
		return tooLarge("return", err)
	}
	return tooLarge("added", err)
}

// work estimates what the savings become.
func (o *Retirement) work(with assumed, base string) error {
	switch {
	case !o.Now.Complete():
		o.State = RetirementNoRate
		return nil
	case with.year == 0:
		o.State = RetirementNoYear
		return nil
	}
	amount := func(minor int64) money.Money { return money.New(minor, base) }
	years, now := max(with.year-o.Today.Year(), 0), o.Now.Amount.Amount
	day := func(years int) time.Time { return dateutil.AddMonthsClamped(o.Today, years*yearMonths) }
	o.Years, o.WorkEnds, o.Horizon = []DayAmount{{Day: o.Today, Amount: o.Now.Amount}}, day(years), horizon
	o.End, o.State = o.Now.Amount, RetirementNoSpending
	end, added := now, int64(0)
	if years > 0 {
		until := retirement.Project(now, with.added, years, with.growth)
		if !until.Known {
			return with.savedTooMuch(money.ErrOverflow)
		}
		for _, year := range until.Years[1:] {
			o.Years = append(o.Years, DayAmount{Day: day(year.Index), Amount: amount(year.RealMinor)})
		}
		end, added, o.End = until.FinalNominalMinor, until.ContributedMinor, amount(until.FinalRealMinor)
	}
	growth, err := money.Sub(end, now)
	if err == nil {
		growth, err = money.Sub(growth, added)
	}
	if err != nil {
		return with.savedTooMuch(err)
	}
	o.Then = &Then{Total: amount(end), Now: amount(now), Added: amount(added), Growth: amount(growth)}
	if with.spent == nil {
		return nil
	}
	if err := o.after(with, end, years, day, amount); err != nil || with.brief {
		return err
	}
	return o.needed(with, now, amount)
}

// after spends the savings, year by year.
func (o *Retirement) after(with assumed, end int64, years int, day func(int) time.Time, amount func(int64) money.Money) error {
	o.State = RetirementShort
	spending := retirement.Spending{BalanceMinor: max(end, 0), AnnualMinor: *with.spent, YearsUntil: years, HorizonYears: horizon}
	spent := retirement.RunDrawdown(spending, with.growth)
	first, ok := spending.FirstYearMinor(with.growth)
	if !spent.Known || !ok {
		return money.ErrOverflow
	}
	for _, year := range spent.Years[1:] {
		o.Years = append(o.Years, DayAmount{Day: day(years + year.Index), Amount: amount(year.RealMinor)})
	}
	if o.LastsYears = spent.LastsYears; !spent.Depleted {
		o.State = RetirementLasts
	}
	if with.brief {
		return nil
	}
	chances := montecarlo.Config{MeanReturnPct: with.growth.ReturnPct, InflationPct: with.growth.InflationPct}
	if run, ok := montecarlo.RunWithBands(end, first, horizon, chances); ok {
		of := run.Result.Successes * 100 / run.Result.Iterations
		o.Futures, o.Simulated = &of, run.Result.Iterations
		likely := make([]Range, len(o.Years))
		for i, yr := range o.Years {
			if i <= years {
				likely[i] = Range{From: yr.Amount, To: yr.Amount}
				continue
			}
			y := i - years // 1..horizon
			if y > len(run.YearlyP10Minor) || y > len(run.YearlyP90Minor) {
				likely[i] = Range{From: yr.Amount, To: yr.Amount}
				continue
			}
			if run.YearlyP10Minor[y-1] == math.MaxInt64 || run.YearlyP90Minor[y-1] == math.MaxInt64 {
				likely = nil
				break
			}
			low, okLow := retirement.InToday(run.YearlyP10Minor[y-1], years+y, with.growth)
			high, okHigh := retirement.InToday(run.YearlyP90Minor[y-1], years+y, with.growth)
			if !okLow || !okHigh {
				likely = nil
				break
			}
			likely[i] = Range{From: amount(low), To: amount(high)}
		}
		o.Likely = likely
	}
	return nil
}

// needed says what it takes to stop working, and when that is there.
//
// Needed is the larger of (a) Spent divided by NeededShare and (b) the smallest balance in today's
// money that lasts Horizon years starting today under Used.Return and Used.Inflation. Anchoring (b)
// at today keeps Needed in today's money identical whatever calendar year work ends; Reach and
// ReachYear use YearsToLast so stopping in ReachYear also lasts all Horizon years despite annual
// inflation rounding.
func (o *Retirement) needed(with assumed, now int64, amount func(int64) money.Money) error {
	o.NeededShare, o.NeededBy, o.Reach = neededShare, NeededByShare, ReachNow
	if *with.spent == 0 {
		none := amount(0)
		o.Needed = &none
		return nil
	}
	target, ok := retirement.FIRENumber(*with.spent, retirement.DefaultSWRPct)
	if !ok {
		return money.ErrOverflow
	}
	_, lasts, ok := retirement.BalanceToLast(*with.spent, 0, horizon, with.growth)
	if !ok {
		return money.ErrOverflow
	}
	if lasts > target {
		target, o.NeededBy = lasts, NeededByHorizon
	}
	needed := amount(target)
	o.Needed = &needed
	switch years, reached := retirement.YearsToLast(now, with.added, *with.spent, target, horizon, with.growth); {
	case !reached:
		o.Reach = ReachNever
	case years > 0:
		o.Reach, o.ReachYear = ReachLater, o.Today.Year()+years
	}
	return nil
}
