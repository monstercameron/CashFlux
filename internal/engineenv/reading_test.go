// SPDX-License-Identifier: MIT

package engineenv

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"testing"
	"time"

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

// atomsAtOnce is how the atoms were worked out before they had parts.
func atomsAtOnce(d Data) map[string]float64 {
	base := d.Rates.Base
	if base == "" {
		base = "USD"
	}
	checkedRates := d.Rates
	checkedRates.Base = base
	major := func(amount int64) float64 { return d.Rates.TwoDecimals.Major(amount, base) }

	// Every account's balance (and cleared balance) in ONE pass over the
	// transactions — the shared input for the net-worth, liquid, revolving,
	// per-account, per-debt, pool, health, and credit variables below, each of
	// which used to re-scan the full ledger per account.
	bals, balancesErr := d.balances()
	clearedBals, _ := ledger.ClearedBalances(d.Accounts, d.Transactions)

	// Assets/liabilities: explaining variant excludes missing-FX accounts gracefully.
	nw, netWorthErr := ledger.NetWorthFromBalances(d.Accounts, bals, d.Rates)
	if balancesErr != nil {
		netWorthErr = errors.Join(netWorthErr, balancesErr)
	}

	// Income/expense over the active period (falls back to the calendar month).
	start, end := d.PeriodStart, d.PeriodEnd
	if start.IsZero() || end.IsZero() {
		start, end = dateutil.MonthRange(d.Now)
	}
	counted := d.countedTo(start, end)
	if d.Ledger == nil {
		d.Ledger = d.budgetLedger()
	}
	income, expense, periodTotalsErr := ledger.PeriodTotals(d.Ledger, start, counted, d.Rates)

	// Period transaction counts (by sign), for "N deposits / N transactions" labels.
	incCount, expCount := 0, 0
	for _, t := range d.Ledger {
		if !t.CountsInReports() || !dateutil.InRange(t.Date, start, counted) {
			continue
		}
		switch {
		case t.IsMoneyBack():
			expCount++
		case t.IsIncome():
			incCount++
		case t.IsExpense():
			expCount++
		}
	}

	// Safe-to-spend atoms — fundamental, FX-converted to base. Bills/goals are a
	// this-calendar-month commitment, independent of the dashboard's period.
	// Computed once (from the shared balance map) and threaded into
	// addBillsSmartVars/addReportsVars below.
	household := safespend.Household{
		Accounts: d.Accounts, Transactions: d.Transactions, Recurring: d.Recurring, Settled: d.Settled, Rest: d.Rest, Behind: d.Behind,
		Goals: d.Goals, Earmarks: d.Earmarks, Keep: d.Keep, Rates: checkedRates, Today: d.Now, Balances: bals,
	}
	spendable := spendableOf(household, balancesErr)
	liquid, liquidErr := money.New(spendable.cash, base), spendable.cashErr
	billsDue, billCommitmentErr := spendable.bills, spendable.billsErr
	goalNeeds, goalNeedsErr := spendable.goals, spendable.goalsErr
	if billCommitmentErr != nil {
		d.BillsSmart.Unavailable = true
	}
	// LF-6: how long the liquid balance lasts at the current burn.
	//
	// The burn is a TRAILING three-month average, deliberately NOT the selected
	// period's expense. A period-based burn makes the runway swing wildly with the
	// calendar — on the 2nd of a month, spending so far is tiny and the runway
	// reads as years — which is exactly the number a household would act on and be
	// wrong about. Three months smooths a quarterly bill without burying a real
	// change in habit.
	//
	// Zero when there is no answer (no burn, or an overdrawn balance). The
	// variable surface has no "unknown", so the molecules and widgets that read it
	// must treat 0 as "not applicable" rather than "no runway" — which is why the
	// catalog entry says so in its doc.
	runwayDaysAtBurn := 0.0
	if liquidErr == nil {
		_, burn := cashflow.TrailingMonthly(d.budgetLedger(), d.Rates, base, d.Now, 3)
		if days, ok := runway.DaysAtBurn(liquid.Amount, burn); ok {
			runwayDaysAtBurn = float64(days)
		}
	}

	// idle-cash figure (AC15): liquid cash beyond everything that safe_to_spend takes off, priced at the
	// user's benchmark yield, so the two figures reconcile.
	var idle idlecash.Result
	idleErr := spendable.allErr
	if idleErr == nil {
		idle = idlecash.Evaluate(idlecash.Inputs{
			LiquidMinor:         liquid.Amount,
			CommittedMinor:      spendable.committed,
			BenchmarkAPRPercent: d.IdleBenchmarkAPRPercent,
		})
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
		"assets":                   major(nw.Assets.Amount),
		"liabilities":              major(nw.Liabilities.Amount),
		"liquid_cash":              major(liquid.Amount),
		"income":                   major(income.Amount),
		"expense":                  major(expense.Amount),
		"cash_runway_days":         runwayDaysAtBurn,
		"income_count":             float64(incCount),
		"expense_count":            float64(expCount),
		"bills_due":                major(billsDue),
		"overdrawn_cash":           major(spendable.overdrawn),
		"goal_needs":               major(goalNeeds),
		"aside_in_cash":            major(spendable.aside),
		"planned_transfers":        major(spendable.planned),
		"kept_back":                major(spendable.kept),
		"essential_monthly":        major(0), // filled below only when all required inputs are known
		"earmarked_total":          major(earmarkedTotal),
		"accounts":                 float64(active),
		"asset_accounts":           float64(assetAccts),
		"liability_accounts":       float64(liabAccts),
		"debt_count":               float64(debtCount),
		"revolving_balance":        major(revolvingBal),
		"credit_limit_total":       major(creditLimitTotal),
		"min_payments_total":       major(minPaymentsTotal),
		"interest_drag_monthly":    0, // accumulated per-debt in addDebtVars (AC4)
		"idle_cash":                major(idle.IdleMinor),
		"idle_cash_forgone_annual": major(idle.ForgoneAnnualMinor),
		"idle_cash_benchmark":      idle.BenchmarkAPRPercent,
		"transactions":             float64(len(d.Transactions)),
		"txns_unreviewed":          float64(unreviewedCount(d.Transactions)),
		"txns_review_queue":        float64(reviewqueue.Count(d.Transactions)),
		"members":                  float64(len(d.Members)),
		"budgets":                  float64(len(d.Budgets)),
		"goals":                    float64(len(d.Goals)),
		"tasks":                    float64(len(d.Tasks)),
	}
	// Failed aggregates are unavailable, not real zeroes. Omitting these names
	// keeps formula evaluation from treating corrupt or unconvertible data as a
	// trustworthy total. Per-account variables still expose every clean fold.
	if netWorthErr != nil {
		delete(out, "assets")
		delete(out, "liabilities")
	}
	if liquidErr != nil {
		delete(out, "liquid_cash")
	}
	if spendable.overdrawnErr != nil {
		delete(out, "overdrawn_cash")
	}
	if billCommitmentErr != nil {
		delete(out, "bills_due")
	}
	if goalNeedsErr != nil {
		delete(out, "goal_needs")
	}
	if spendable.asideErr != nil {
		delete(out, "aside_in_cash")
	}
	if spendable.plannedErr != nil {
		delete(out, "planned_transfers")
	}
	if earmarkedErr != nil {
		delete(out, "earmarked_total")
	}
	if idleErr != nil {
		delete(out, "kept_back")
		delete(out, "idle_cash")
		delete(out, "idle_cash_forgone_annual")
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
	addBillsSmartVars(out, d, major, liquid.Amount, liquidErr)
	addReportsVars(out, d, major, liquid.Amount, liquidErr)
	addNetWorthVars(out, d, major, toBaseFunc(d.Rates), bals)
	addCreditVars(out, credithealth.EvaluateWithRates(creditInputs(d, bals), checkedRates), major)
	addAssistantVars(out, d, major)
	addSmartVars(out, d)
	return out
}

// readingData makes up a household with accounts of every kind, some put away, transfers, splits,
// refunds, amounts in several currencies of which some have no rate, and now and then one too large.
func readingData(seed uint64) Data {
	random := rand.New(rand.NewPCG(seed, 7))
	apr := 19.9
	now := time.Date(2026, time.Month(1+random.IntN(12)), 1+random.IntN(28), random.IntN(24), 0, 0, 0, time.UTC)
	codes := []string{"USD", "USD", "USD", "EUR"}
	if random.IntN(3) == 0 {
		codes = append(codes, "XXX")
	}
	code := func() string { return codes[random.IntN(len(codes))] }
	d := Data{
		Now: now, IdleBenchmarkAPRPercent: 4.2, Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.0837})},
		Keep: money.New(int64(random.IntN(50_000)), "USD"), Planning: PlanningData{RunwayDays: 60, ForecastMonths: 12},
		Alloc: AllocData{AmountMinor: 90_000, ReserveMinor: 10_000}, Smart: SmartCounts{FreeOn: 2, AIOn: 1},
	}
	if random.IntN(6) == 0 {
		d.Rates.Base = ""
	}
	if random.IntN(3) > 0 {
		d.PeriodStart, d.PeriodEnd = dateutil.MonthRange(now.AddDate(0, -random.IntN(3), 0))
	}
	kinds := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeInvestment, domain.TypeProperty, domain.TypeCreditCard, domain.TypeCreditCard, domain.TypeLoan}
	for i := range 2 + random.IntN(8) {
		kind, unit := kinds[random.IntN(len(kinds))], code()
		a := domain.Account{
			ID: fmt.Sprint("a", i), Name: fmt.Sprint("Account ", random.IntN(5)), Type: kind, Class: domain.ClassAsset, Currency: unit,
			OpeningBalance: money.New(int64(random.IntN(700_000)-100_000), unit), Archived: random.IntN(7) == 0, ExcludeFromNetWorth: random.IntN(9) == 0, BalanceAsOf: now.AddDate(0, -random.IntN(30), 0),
		}
		if kind == domain.TypeCreditCard || kind == domain.TypeLoan {
			a.Class, a.DueDayOfMonth, a.InterestRateAPR, a.MinPayment, a.CreditLimit = domain.ClassLiability, 1+random.IntN(28), &apr, money.New(4_000, unit), money.New(800_000, unit)
			a.OpeningBalance = a.OpeningBalance.Neg()
		}
		d.Accounts = append(d.Accounts, a)
	}
	for i := range random.IntN(150) {
		a := d.Accounts[random.IntN(len(d.Accounts))]
		amount := int64(random.IntN(90_000) - 60_000)
		t := domain.Transaction{ID: fmt.Sprint("t", i), AccountID: a.ID, Date: dateutil.CalendarDayUTC(now.AddDate(0, 0, 10-random.IntN(300))), Payee: fmt.Sprint("Shop ", random.IntN(9)), CategoryID: fmt.Sprint("c", random.IntN(4)), Amount: money.New(amount, a.Currency), Cleared: random.IntN(2) == 0, ExcludeFromReports: random.IntN(15) == 0}
		switch random.IntN(10) {
		case 0:
			t.TransferAccountID, t.CategoryID = d.Accounts[0].ID, ""
		case 1:
			t.Splits = []domain.CategorySplit{{CategoryID: "c1", Amount: money.New(amount/3, a.Currency)}, {CategoryID: "c2", Amount: money.New(amount-amount/3, a.Currency)}}
		}
		d.Transactions = append(d.Transactions, t)
	}
	if len(d.Transactions) > 3 && random.IntN(12) == 0 {
		d.Transactions[1].Amount.Amount, d.Transactions[2].Amount.Amount = math.MaxInt64-10, math.MaxInt64-10
	}
	for i := range random.IntN(4) {
		unit := code()
		d.Goals = append(d.Goals, domain.Goal{ID: fmt.Sprint("g", i), Name: fmt.Sprint("Goal ", i), TargetAmount: money.New(500_000, unit), CurrentAmount: money.New(int64(random.IntN(500_000)), unit), TargetDate: now.AddDate(0, random.IntN(20), 0),
			Allocations: []domain.GoalAllocation{{AccountID: d.Accounts[0].ID, Amount: money.New(int64(random.IntN(30_000)), unit)}}})
	}
	for i := range random.IntN(5) {
		unit := code()
		d.Recurring = append(d.Recurring, domain.Recurring{ID: fmt.Sprint("r", i), Label: fmt.Sprint("Bill ", i), AccountID: d.Accounts[0].ID, Amount: money.New(int64(random.IntN(90_000)-70_000), unit), Cadence: domain.CadenceMonthly, NextDue: now.AddDate(0, 0, random.IntN(40)-5)})
	}
	d.BillsSmart.Paydays = []time.Time{now.AddDate(0, 0, 3), now.AddDate(0, 0, 17), now.AddDate(0, 0, 31)}
	return d
}

// Every part gives what all of them together gave, in whatever order they are asked for.
func TestPartsMatchTheAtomsAtOnce(t *testing.T) {
	seen, missing := map[string]bool{}, 0
	for seed := range uint64(600) {
		d := readingData(seed)
		withLedger := d
		withLedger.Ledger = d.budgetLedger()
		want := atomsAtOnce(withLedger)
		if got := Atoms(d); !maps.Equal(got, want) {
			t.Fatalf("seed %d: all parts\n%v\nwant\n%v", seed, got, want)
		}
		shared := NewReading(d)
		for _, at := range rand.New(rand.NewPCG(seed, 9)).Perm(int(parts)) {
			part := Part(at)
			got := NewReading(d).Atoms(part)
			if again := shared.Atoms(part); !maps.Equal(got, again) {
				t.Fatalf("seed %d: part %d alone\n%v\nand with the others\n%v", seed, part, got, again)
			}
			for name, v := range got {
				if PartOf(name) != part {
					t.Fatalf("%s came with part %d and belongs to %d", name, part, PartOf(name))
				}
				if before, ok := want[name]; !ok || before != v {
					t.Fatalf("seed %d: %s is %v, want %v %v", seed, name, v, before, ok)
				}
				seen[name] = true
				delete(want, name)
			}
		}
		if len(want) > 0 {
			t.Fatalf("seed %d: no part has %v", seed, want)
		}
		for name := range partOf() {
			if _, ok := shared.Atoms(PartOf(name))[name]; !ok {
				missing++
			}
		}
	}
	for name := range partOf() {
		if !seen[name] {
			t.Errorf("no household has %s", name)
		}
	}
	if missing == 0 {
		t.Error("in no household is anything unknown")
	}
}

// The estimate of the credit score is the one that was worked out from the same records on its own.
func TestCreditProxyMatchesItsOwnCalculation(t *testing.T) {
	known := 0
	for seed := range uint64(300) {
		d := readingData(seed)
		rates := d.Rates
		if rates.Base == "" {
			rates.Base = "USD"
		}
		want := credithealth.EvaluateWithRates(CreditInputs(d), rates)
		score, ok := NewReading(d).CreditProxy()
		if ok != want.ProxyKnown || ok && score != want.ProxyScore {
			t.Fatalf("seed %d: %d %v, want %d %v", seed, score, ok, want.ProxyScore, want.ProxyKnown)
		}
		if ok {
			known++
		}
	}
	if known == 0 {
		t.Error("no household has a score")
	}
}

// The average month is the one that comes with all the figures of the health score.
func TestTypicalAtomsMatchHealthAtoms(t *testing.T) {
	known := 0
	for seed := range uint64(400) {
		d := readingData(seed)
		all, _ := HealthAtoms(d)
		got, typical := TypicalAtoms(d)
		for _, name := range TypicalVarNames {
			want, ok := all[name]
			if v, has := got[name]; has != ok || v != want {
				t.Fatalf("seed %d: %s is %v %v, want %v %v", seed, name, v, has, want, ok)
			}
			if ok && want != 0 {
				known++
			}
		}
		if len(got) > len(TypicalVarNames) {
			t.Fatalf("seed %d: more than an average month: %v", seed, got)
		}
		if _, measured := HealthAtoms(d); measured.Typical.Known() != typical.Known() {
			t.Fatalf("seed %d: known is %v", seed, typical.Known())
		}
	}
	if known == 0 {
		t.Error("no household has an average month")
	}
}
