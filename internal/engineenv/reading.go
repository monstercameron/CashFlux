// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"errors"
	"log/slog"
	"maps"
	"sync"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/credithealth"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/idlecash"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/runway"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// Part is a group of the figures that Atoms returns which are worked out together. Whoever needs one
// figure only pays for its part.
type Part int

// The parts. Rest has every figure that is in no other: the counts, the totals, and those of accounts,
// goals, debts, plans, payments, events and the household's own fields.
const (
	Rest       Part = iota
	Cash            // liquid_cash
	Spendable       // what safe_to_spend takes off the cash, and what lies idle
	Runway          // cash_runway_days
	BillPlan        // BillsSmartVarNames
	Reported        // ReportsVarNames
	Worth           // NetWorthVarNames
	Credit          // CreditVarNames
	Assistance      // AssistantVarNames
	parts
)

var partOf = sync.OnceValue(func() map[string]Part {
	out := map[string]Part{}
	for part, names := range map[Part][]string{
		Cash:       {"liquid_cash"},
		Spendable:  {"overdrawn_cash", "bills_due", "goal_needs", "aside_in_cash", "planned_transfers", "kept_back", "idle_cash", "idle_cash_forgone_annual", "idle_cash_benchmark"},
		Runway:     {"cash_runway_days"},
		BillPlan:   BillsSmartVarNames,
		Reported:   ReportsVarNames,
		Worth:      NetWorthVarNames,
		Credit:     CreditVarNames,
		Assistance: AssistantVarNames,
	} {
		for _, name := range names {
			out[name] = part
		}
	}
	return out
})

// PartOf returns the part that a figure is worked out with.
func PartOf(name string) Part { return partOf()[name] }

// Reading works out the figures that are read from the records, part by part. What several parts need,
// such as the balances, is worked out once. The records must not change while it is in use, and it is
// for one goroutine.
type Reading struct {
	data Data
	// rates are those of data with a base currency.
	rates     currency.Rates
	base      string
	balances  func() (map[string]money.Money, error)
	spendable func() spendable
	credit    func() credithealth.CheckedResult
}

// NewReading returns a Reading of d.
func NewReading(d Data) *Reading {
	if d.Ledger == nil {
		d.Ledger = d.budgetLedger()
	}
	r := &Reading{data: d, rates: d.Rates, base: cmp.Or(d.Rates.Base, "USD")}
	r.rates.Base = r.base
	r.balances = sync.OnceValues(d.balances)
	r.spendable = sync.OnceValue(func() spendable {
		_, err := r.balances()
		return spendableOf(r.household(), err)
	})
	r.credit = sync.OnceValue(func() credithealth.CheckedResult {
		balances, _ := r.balances()
		return credithealth.EvaluateWithRates(creditInputs(d, balances), r.rates)
	})
	return r
}

func (r *Reading) major(amount int64) float64 { return r.rates.TwoDecimals.Major(amount, r.base) }

func (r *Reading) household() safespend.Household {
	d := r.data
	balances, _ := r.balances()
	categories := make(map[string]string, len(d.Categories))
	for _, c := range d.Categories {
		categories[c.ID] = c.Name
	}
	return safespend.Household{Categories: categories,
		Accounts: d.Accounts, AllAccounts: d.AllAccounts, Transactions: d.Transactions, Recurring: d.Recurring, Settled: d.Settled, Rest: d.Rest, Behind: d.Behind, Charges: d.Charges, Entered: d.Entered,
		Goals: d.Goals, Earmarks: d.Earmarks, Keep: d.Keep, Rates: r.rates, Today: d.Now, Balances: balances,
	}
}

// liquid is what can be spent today. It needs no bills and no goals.
func (r *Reading) liquid() (int64, error) {
	_, err := r.balances()
	return cashOf(r.household(), err)
}

// CreditProxy returns the estimate of the credit score, and false when too little is known for one.
func (r *Reading) CreditProxy() (score int, known bool) {
	credit := r.credit()
	return credit.ProxyScore, credit.ProxyKnown
}

// All returns the figures of every part.
func (r *Reading) All() map[string]float64 {
	out := r.Atoms(Rest)
	for part := Rest + 1; part < parts; part++ {
		maps.Copy(out, r.Atoms(part))
	}
	return out
}

// Atoms returns the figures of one part. One that cannot be worked out is not in the map.
func (r *Reading) Atoms(part Part) map[string]float64 {
	if part == Rest {
		return r.rest()
	}
	out := map[string]float64{}
	switch part {
	case Cash:
		if cash, err := r.liquid(); err == nil {
			out["liquid_cash"] = r.major(cash)
		}
	case Spendable:
		r.addSpendable(out)
	case Runway:
		if days, known := r.runwayDays(); known {
			out["cash_runway_days"] = days
		}
	case BillPlan:
		d := r.data
		if r.spendable().billsErr != nil {
			d.BillsSmart.Unavailable = true
		}
		cash, err := r.liquid()
		addBillsSmartVars(out, d, r.major, cash, err)
	case Reported:
		cash, err := r.liquid()
		addReportsVars(out, r.data, r.major, cash, err)
	case Worth:
		balances, _ := r.balances()
		addNetWorthVars(out, r.data, r.major, balances)
	case Credit:
		addCreditVars(out, r.credit(), r.major)
	case Assistance:
		addAssistantVars(out, r.data, r.major)
	}
	return out
}

// addSpendable adds what safe_to_spend takes off the cash, in the base currency. Bills and goals are
// those of this calendar month, whatever period is asked about.
func (r *Reading) addSpendable(out map[string]float64) {
	s := r.spendable()
	for _, one := range []struct {
		name   string
		amount int64
		err    error
	}{
		{"overdrawn_cash", s.overdrawn, s.overdrawnErr}, {"bills_due", s.bills, s.billsErr}, {"goal_needs", s.goals, s.goalsErr}, {"aside_in_cash", s.aside, s.asideErr},
		{"planned_transfers", s.planned, s.plannedErr}, {"kept_back", s.kept, s.allErr},
	} {
		// What failed is unknown and not zero, so that no formula takes it for a total.
		if one.err == nil {
			out[one.name] = r.major(one.amount)
		}
	}
	// idle-cash figure (AC15): liquid cash beyond everything that safe_to_spend takes off, priced at the
	// user's benchmark yield, so the two figures reconcile.
	var idle idlecash.Result
	if s.allErr == nil {
		idle = idlecash.Evaluate(idlecash.Inputs{LiquidMinor: s.cash, CommittedMinor: s.committed, BenchmarkAPRPercent: r.data.IdleBenchmarkAPRPercent})
		out["idle_cash"], out["idle_cash_forgone_annual"] = r.major(idle.IdleMinor), r.major(idle.ForgoneAnnualMinor)
	}
	out["idle_cash_benchmark"] = idle.BenchmarkAPRPercent
}

// runwayDays is how long the liquid balance lasts at the current burn (LF-6).
//
// The burn is a TRAILING three-month average, deliberately NOT the selected
// period's expense. A period-based burn makes the runway swing wildly with the
// calendar — on the 2nd of a month, spending so far is tiny and the runway
// reads as years — which is exactly the number a household would act on and be
// wrong about. Three months smooths a quarterly bill without burying a real
// change in habit.
//
// It is not known while the cash or the burn is not, such as without an exchange rate: spending that is
// left out would make the cash last longer. Zero means "not applicable" (no burn, or an overdrawn
// balance), as the catalog entry says.
func (r *Reading) runwayDays() (days float64, known bool) {
	cash, err := r.liquid()
	if err != nil {
		return 0, false
	}
	month, err := cashflow.TrailingMonthly(r.data.Ledger, r.rates, r.data.Now, cashflow.DefaultTrailingMonths)
	if err != nil || !month.Known() {
		return 0, false
	}
	whole, _ := runway.DaysAtBurn(cash, month.Spending)
	return float64(whole), true
}

// rest works out the atoms that belong to no part of their own.
func (r *Reading) rest() map[string]float64 {
	d, checkedRates, base, major := r.data, r.rates, r.base, r.major

	// Every account's balance (and cleared balance) in ONE pass over the
	// transactions — the shared input for the net-worth, liquid, revolving,
	// per-account, per-debt, pool, health, and credit variables below, each of
	// which used to re-scan the full ledger per account.
	bals, balancesErr := r.balances()
	if balancesErr != nil {
		slog.Warn("engineenv: one or more account balances are unavailable", "err", balancesErr)
	}
	clearedBals, clearedBalancesErr := ledger.ClearedBalances(d.Accounts, d.Transactions)
	if clearedBalancesErr != nil {
		slog.Warn("engineenv: one or more cleared account balances are unavailable", "err", clearedBalancesErr)
	}

	// Assets/liabilities: explaining variant excludes missing-FX accounts gracefully.
	nw, netWorthErr := ledger.NetWorthFromBalances(d.Accounts, bals, d.Rates)
	if balancesErr != nil {
		netWorthErr = errors.Join(netWorthErr, balancesErr)
	}
	if netWorthErr != nil {
		slog.Warn("engineenv: net-worth totals are unavailable", "err", netWorthErr)
	}

	// Income/expense over the active period (falls back to the calendar month).
	start, end := d.PeriodStart, d.PeriodEnd
	if start.IsZero() || end.IsZero() {
		start, end = dateutil.MonthRange(d.Now)
	}
	counted := d.countedTo(start, end)
	income, expense, periodTotalsErr := ledger.PeriodTotals(d.Ledger, start, counted, d.Rates)
	if periodTotalsErr != nil {
		slog.Warn("engineenv: period income and expense are unavailable", "err", periodTotalsErr)
	}

	// How often money came in and was paid. Money back is no payment.
	incCount, expCount := 0, 0
	for _, t := range d.Ledger {
		if !t.CountsInReports() || !dateutil.InRange(t.Date, start, counted) {
			continue
		}
		switch {
		case t.IsMoneyBack():
		case t.IsIncome():
			incCount++
		case t.IsExpense():
			expCount++
		}
	}

	// earmarked_total: Σ virtual allocations across all goals (base minor units). Money
	// reserved-in-place for goals but NOT moved — the pool a decision layer can subtract
	// from liquid cash to see what's genuinely unspoken-for.
	var earmarkedTotal int64
	var earmarkedErr error
	for _, g := range d.Goals {
		goalEarmarked, err := goals.AllocationTotal(g, checkedRates, base)
		if err == nil {
			earmarkedTotal, err = money.Add(earmarkedTotal, goalEarmarked.Amount)
		}
		if err != nil {
			earmarkedErr = err
			break
		}
	}

	active, assetAccts, liabAccts, debtCount := 0, 0, 0, 0
	var revolvingBal, creditLimitTotal, minPaymentsTotal int64
	var revolvingErr, creditLimitErr, minPaymentsErr error
	for _, a := range d.Accounts {
		if a.Archived {
			continue
		}
		active++
		if a.Class == domain.ClassLiability {
			liabAccts++
			debtCount++
			if converted, err := checkedRates.ToBase(a.MinPayment); err != nil {
				minPaymentsErr = err
			} else if minPaymentsErr == nil {
				minPaymentsTotal, minPaymentsErr = money.Add(minPaymentsTotal, converted.Amount)
			}
			if a.Type == domain.TypeCreditCard {
				if converted, err := checkedRates.ToBase(a.CreditLimit); err != nil {
					creditLimitErr = err
				} else if creditLimitErr == nil {
					creditLimitTotal, creditLimitErr = money.Add(creditLimitTotal, converted.Amount)
				}
				if bal, ok := bals[a.ID]; ok {
					owed, err := owedOn(a, bal)
					if err == nil {
						var converted money.Money
						converted, err = checkedRates.ToBase(owed)
						if err == nil && revolvingErr == nil {
							revolvingBal, err = money.Add(revolvingBal, converted.Amount)
						}
					}
					if err != nil {
						revolvingErr = err
					}
				} else {
					revolvingErr = errors.New("credit card balance unavailable")
				}
			}
		} else {
			assetAccts++
		}
	}

	out := map[string]float64{
		"assets":                major(nw.Assets.Amount),
		"liabilities":           major(nw.Liabilities.Amount),
		"income":                major(income.Amount),
		"expense":               major(expense.Amount),
		"income_count":          float64(incCount),
		"expense_count":         float64(expCount),
		"essential_monthly":     major(0), // filled below only when all required inputs are known
		"earmarked_total":       major(earmarkedTotal),
		"accounts":              float64(active),
		"asset_accounts":        float64(assetAccts),
		"liability_accounts":    float64(liabAccts),
		"debt_count":            float64(debtCount),
		"revolving_balance":     major(revolvingBal),
		"credit_limit_total":    major(creditLimitTotal),
		"min_payments_total":    major(minPaymentsTotal),
		"interest_drag_monthly": 0, // accumulated per-debt in addDebtVars (AC4)
		"transactions":          float64(len(d.Transactions)),
		"txns_unreviewed":       float64(unreviewedCount(d.Transactions)),
		"txns_review_queue":     float64(reviewqueue.Count(d.Transactions)),
		"members":               float64(len(d.Members)),
		"budgets":               float64(budgeting.InForce(len(d.Budgets), d.HouseholdMethod, d.Everyday, d.Now)),
		"goals":                 float64(len(d.Goals)),
		"tasks":                 float64(len(d.Tasks)),
	}
	// Failed aggregates are unavailable, not real zeroes. Omitting these names
	// keeps formula evaluation from treating corrupt or unconvertible data as a
	// trustworthy total. Per-account variables still expose every clean fold.
	if netWorthErr != nil {
		delete(out, "assets")
		delete(out, "liabilities")
	}
	if earmarkedErr != nil {
		delete(out, "earmarked_total")
	}
	if periodTotalsErr != nil {
		delete(out, "income")
		delete(out, "expense")
	}
	if revolvingErr != nil {
		delete(out, "revolving_balance")
	}
	if creditLimitErr != nil {
		delete(out, "credit_limit_total")
	}
	if minPaymentsErr != nil {
		delete(out, "min_payments_total")
	}
	addCustomFieldVars(out, d, start, counted)
	// Today is a day where the person is, and a period ends at midnight UTC: count days on the
	// calendar and not hours, or an evening west of Greenwich loses one.
	out["days_left"] = float64(max(dateutil.DaysBetween(d.Now, end), 0))
	addAccountVars(out, d, major, checkedRates, bals, clearedBals)
	addAccountFlowVars(out, d, major, checkedRates, start, counted)
	addGoalVars(out, d, major, checkedRates)
	addDebtVars(out, d, major, checkedRates, bals)
	addPoolVars(out, d, major, checkedRates, bals)
	addGroupVars(out, d, major, checkedRates, bals)
	addEventVars(out, d, major, checkedRates)
	addAllocVars(out, d, major)
	addPlanningVars(out, d, major)
	addRecurringVars(out, d, major, checkedRates)
	if essential, err := essentialMonthlyChecked(d, checkedRates); err == nil {
		out["essential_monthly"] = major(essential)
	} else {
		delete(out, "essential_monthly")
	}
	addSmartVars(out, d)
	return out
}
