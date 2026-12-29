// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// DefaultCategoryClass derives the seed classification for a category from the
// recurring cash flows that map to it (BG2's default heuristic). It is used to
// pre-fill the one-time assignment sheet; the stored domain.Category.CategoryClass
// (read via Category.ClassOf) is the source of truth once the user has chosen.
//
//   - A category with a SMOOTHED recurring (annual/quarterly, XC3) seeds as
//     non-monthly — the cost is irregular and set aside over time.
//   - A category with any other recurring seeds as fixed — an expected commitment.
//   - A category with no recurring mapping seeds as flex (day-to-day discretionary).
//
// Income categories always seed as flex (they are not spending to manage).
func DefaultCategoryClass(cat domain.Category, recurrings []domain.Recurring) domain.CategoryClass {
	if cat.Kind == domain.KindIncome {
		return domain.ClassFlex
	}
	fixed := false
	for _, r := range recurrings {
		if r.CategoryID != cat.ID {
			continue
		}
		if r.Smooths() {
			return domain.ClassNonMonthly
		}
		fixed = true
	}
	if fixed {
		return domain.ClassFixed
	}
	return domain.ClassFlex
}

// FixedRow is one fixed-commitment category's expected-vs-actual checkoff for a
// flex-budgeting period. It composes recurring occurrences (the expected charge)
// with posted spending (the actual), so the row can render "paid / unpaid".
type FixedRow struct {
	// CategoryID and CategoryName identify the fixed category.
	CategoryID   string
	CategoryName string
	// Expected is the total of the recurring charges due this period (positive).
	Expected money.Money
	// Actual is the total posted expense in this category this period (positive).
	Actual money.Money
	// Missing are the currencies without an exchange rate among its charges and payments.
	Missing []string
	// Paid reports whether nothing is left to pay of the charges due in the period, also when that was paid
	// before it (or there was nothing expected but money was spent). Drives the checkoff tick.
	Paid bool
}

// NonMonthlyRow is one irregular-cost category's smoothed set-aside for a flex-
// budgeting period. It shows the XC3 monthly accrual the household should reserve
// alongside what has actually been spent so far.
type NonMonthlyRow struct {
	// CategoryID and CategoryName identify the non-monthly category.
	CategoryID   string
	CategoryName string
	// Accrual is the recommended monthly set-aside for this category (positive),
	// summed over every smoothed recurring that maps to it (XC3).
	Accrual money.Money
	// Spent is the total posted expense in this category this period (positive).
	Spent money.Money
	// Missing are the currencies without an exchange rate among its charges and payments.
	Missing []string
}

// EverydayRow is one flex category's part of the pooled spending.
type EverydayRow struct {
	CategoryID   string
	CategoryName string
	Spent        money.Money
	// Missing are the currencies without an exchange rate that keep a part out of Spent.
	Missing []string
}

// FlexView is the fully-evaluated flex-budgeting read model for one period: the
// single pooled flex number the user manages, plus the fixed-commitment checkoffs
// and non-monthly set-asides that sit alongside it. It is pure data — the UI
// renders it directly. Amounts are minor units in the base currency.
type FlexView struct {
	// Target is the household's single flex budget number for the period.
	Target money.Money
	// Spent is the total posted expense across all flex categories this period.
	Spent money.Money
	// Remaining is Target minus Spent (may be negative when overspent).
	Remaining money.Money
	// Missing are the currencies without an exchange rate that keep a part out of Spent and Remaining.
	Missing []string
	// Over reports whether flex spending exceeded the flex target.
	Over bool
	// Everyday lists each flex category with spending, known or not, the most first. The amounts add up to Spent.
	Everyday []EverydayRow
	// Fixed lists each fixed-commitment category's checkoff, name-sorted.
	Fixed []FixedRow
	// NonMonthly lists each irregular-cost category's set-aside, name-sorted.
	NonMonthly []NonMonthlyRow
}

// EvaluateFlex builds the FlexView for [start, end) from the classified categories,
// the period's transactions, and the recurring schedule. Each expense category keeps
// its effective stored class: flex spending pools into
// one number, fixed categories become expected-vs-actual checkoffs composed with
// recurring occurrences, and non-monthly categories show their smoothed accrual.
// flexTarget is the single flex number (minor units) in the base currency.
// It counts all the days it is given: the caller passes CountedUntil as the end. What has no exchange rate is
// left out of an amount and its currency is named with it.
func EvaluateFlex(cats []domain.Category, ledger NettedLedger, recurrings []domain.Recurring, flexTarget int64, rates currency.Rates, start, end time.Time) (FlexView, error) {
	return FlexInput{Categories: cats, Ledger: ledger, Recurring: recurrings, Target: flexTarget, Rates: rates, Start: start, End: end}.Evaluate()
}

// FlexInput is what the flex method is worked out from, for the days from Start to before End.
type FlexInput struct {
	Categories []domain.Category
	Ledger     NettedLedger
	Recurring  []domain.Recurring
	// Accounts tell which transfers, such as loan payments, pay a bill.
	Accounts   []domain.Account
	Target     int64 // in the base currency
	Rates      currency.Rates
	Start, End time.Time
	// StillDue says what is still to be paid of a bill, so that one that was paid early or late counts for its
	// due date. Without it the bills of a category are paid when enough was spent there in these days.
	StillDue StillDue
	// Given says what every transfer to a debt paid, as Bills has it.
	Given Given
	// Matched says which due date of a bill each payment belongs to.
	Matched bills.Matches
	// Earlier has the entries of other days than those of Ledger, as in Known.
	Earlier Earlier
	// Asks says which payments of a bill are expected. Without it all days of its rhythm are.
	Asks Asks
}

// Evaluate is EvaluateFlex with everything that can be known about the bills.
func (in FlexInput) Evaluate() (FlexView, error) {
	if in.Rates.Base == "" {
		return FlexView{}, fmt.Errorf("evaluate flex: base currency is empty")
	}
	categories := indexFlexCategories(in.Categories)
	noRate := noRates{}
	spent, err := flexPoolSpending(categories, in.Ledger, in.Rates, in.Start, in.End, noRate)
	if err != nil {
		return FlexView{}, err
	}
	recurring, err := in.recurringAmounts(categories, noRate)
	if err != nil {
		return FlexView{}, err
	}
	spentByCat, err := flexCategorySpending(categories, in.Ledger, in.Recurring, in.known(), in.Rates, in.Start, in.End, noRate)
	if err != nil {
		return FlexView{}, err
	}
	open, err := in.openBills(categories)
	if err != nil {
		return FlexView{}, err
	}
	return assembleFlexView(categories, spent, spentByCat, recurring, open, in.Target, noRate)
}

// openBills returns what is still to be paid of the bills that are due in these days, per fixed category, by
// the rule of every budget, see CommittedWithAccounts. It is nil without StillDue.
func (in FlexInput) openBills(categories flexCategoryIndex) (map[string]int64, error) {
	if in.StillDue == nil {
		return nil, nil
	}
	base := in.Rates.Base
	bills := make(map[string][]domain.Recurring)
	for _, r := range in.Recurring {
		owner := categories.ownerByCat[r.CategoryID]
		if _, err := in.Rates.Convert(money.Zero(r.Amount.Currency), base); err != nil || owner.class != domain.ClassFixed {
			continue
		}
		r.SmoothIntoBudgets = false // Its row expects the whole bill on its day.
		bills[owner.id] = append(bills[owner.id], r)
	}
	var posted []domain.Transaction
	for _, t := range WithWorth(in.Ledger, base, in.Rates) {
		if dateutil.InRange(t.Date, in.Start, in.End) {
			posted = append(posted, t)
		}
	}
	out := make(map[string]int64, len(bills))
	for id, due := range bills {
		held, err := CommittedWithAccounts(domain.Budget{CategoryID: id}, due, posted, in.known(), money.Zero(base), in.Start, in.End, in.Rates, in.StillDue)
		if err != nil {
			return nil, fmt.Errorf("evaluate flex category %q bills: %w", id, err)
		}
		out[id] = held.Required.Amount
	}
	return out, nil
}

// everydayPool is the key of the pooled spending in noRates.
const everydayPool = ""

// noRates collects the currencies without an exchange rate, per category and for the pool.
type noRates map[string][]string

// left reports whether err only says that there is no exchange rate, and notes the currency then.
func (n noRates) left(err error, id, code string) bool {
	if !currency.NoRate(err) {
		return false
	}
	if !slices.Contains(n[id], code) {
		n[id] = append(n[id], code)
		slices.Sort(n[id])
	}
	return true
}

type flexCategoryIndex struct {
	classByCat map[string]domain.CategoryClass
	nameByCat  map[string]string
	ownerByCat map[string]flexCategoryOwner
	flexRoots  []string
}

func indexFlexCategories(cats []domain.Category) flexCategoryIndex {
	// Index each expense category by its effective class.
	classByCat := map[string]domain.CategoryClass{}
	nameByCat := map[string]string{}
	ownerByCat := flexCategoryOwners(cats)
	var flexRoots []string
	for _, c := range cats {
		if c.Kind == domain.KindIncome {
			continue
		}
		owner := ownerByCat[c.ID]
		classByCat[c.ID] = owner.class
		nameByCat[c.ID] = c.Name
		if owner.class == domain.ClassFlex && owner.id == c.ID {
			flexRoots = append(flexRoots, c.ID)
		}
	}

	return flexCategoryIndex{classByCat: classByCat, nameByCat: nameByCat, ownerByCat: ownerByCat, flexRoots: flexRoots}
}

// flexPoolSpending applies the common contribution rules to the entire flex pool.
func flexPoolSpending(categories flexCategoryIndex, ledger NettedLedger, rates currency.Rates, start, end time.Time, noRate noRates) (money.Money, error) {
	base := rates.Base
	// Net refunds once, then ask the common contribution predicate to select flex
	// lines. This preserves report exclusions, signed split netting, and category
	// descendants before converting each contribution into the display currency.
	flexBudget := domain.Budget{CategoryIDs: categories.flexRoots}
	flexCovers := make(map[string]bool, len(categories.ownerByCat))
	for id, owner := range categories.ownerByCat {
		if owner.class == domain.ClassFlex {
			flexCovers[id] = true
		}
	}
	flexSpent := money.Zero(base)
	for _, t := range ledger {
		if !dateutil.InRange(t.Date, start, end) {
			continue
		}
		t = WholeIn(t, rates, base)
		contribution, ok, err := ContributionChecked(flexBudget, t, func(id string) bool { return flexCovers[id] })
		if err != nil {
			return money.Money{}, fmt.Errorf("evaluate flex transaction %q: %w", t.ID, err)
		}
		if !ok {
			continue
		}
		converted, err := rates.Convert(contribution, base)
		if noRate.left(err, everydayPool, contribution.Currency) {
			continue
		}
		if err != nil {
			return money.Money{}, fmt.Errorf("convert flex transaction %q: %w", t.ID, err)
		}
		flexSpent, err = flexSpent.Add(converted)
		if err != nil {
			return money.Money{}, fmt.Errorf("sum flex spending: %w", err)
		}
	}

	return flexSpent, nil
}

// flexCategorySpending keeps the checkoff ledgers separate from the pooled total.
func flexCategorySpending(categories flexCategoryIndex, ledger NettedLedger, recurrings []domain.Recurring, known Known, rates currency.Rates, start, end time.Time, noRate noRates) (map[string]int64, error) {
	base := rates.Base
	// Posted expense per category over the window for the checkoff ledgers.
	spentByCat := map[string]int64{}
	var periodTxns []domain.Transaction
	for _, t := range ledger {
		if dateutil.InRange(t.Date, start, end) {
			periodTxns = append(periodTxns, t)
		}
	}
	for catID := range categories.classByCat {
		if categories.ownerByCat[catID].id != catID {
			continue
		}
		budget := domain.Budget{CategoryID: catID}
		covers := make(map[string]bool)
		var ownedIDs []string
		for id, owner := range categories.ownerByCat {
			if owner.id == catID {
				covers[id] = true
				ownedIDs = append(ownedIDs, id)
			}
		}
		for _, t := range periodTxns {
			t = WholeIn(t, rates, base)
			contribution, ok, err := ContributionChecked(budget, t, func(id string) bool { return covers[id] })
			if err != nil {
				return nil, fmt.Errorf("evaluate flex category %q transaction %q: %w", catID, t.ID, err)
			}
			if !ok {
				continue
			}
			converted, err := rates.Convert(contribution, base)
			if noRate.left(err, catID, contribution.Currency) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("convert flex category %q transaction %q: %w", catID, t.ID, err)
			}
			spentByCat[catID], err = money.Add(spentByCat[catID], converted.Amount)
			if err != nil {
				return nil, fmt.Errorf("sum flex category %q spending: %w", catID, err)
			}
		}
		if categories.classByCat[catID] == domain.ClassFixed && len(recurrings) > 0 {
			commitBudget := domain.Budget{CategoryIDs: ownedIDs}
			paid, err := flexPaidByTransfer(commitBudget, recurrings, periodTxns, known, start, end, base, rates, catID, noRate)
			if err != nil {
				return nil, fmt.Errorf("evaluate flex category %q transfer bills: %w", catID, err)
			}
			if paid.IsPositive() {
				spentByCat[catID], err = money.Add(spentByCat[catID], paid.Amount)
				if err != nil {
					return nil, fmt.Errorf("sum flex category %q transfer bills: %w", catID, err)
				}
			}
		}
	}

	return spentByCat, nil
}

// flexPaidByTransfer returns what transfers paid of the bills of a fixed category. A transfer without an
// exchange rate that pays one is named, unless what arrived says what it is worth.
func flexPaidByTransfer(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, base string, rates currency.Rates, catID string, noRate noRates) (money.Money, error) {
	rated := make([]domain.Transaction, 0, len(posted))
	for _, t := range posted {
		if _, err := transferWorth(t, posted, base, rates); !t.IsTransfer() || err == nil {
			rated = append(rated, t)
			continue
		}
		if _, err := PaidByTransferWithAccounts(budget, recurrings, []domain.Transaction{t}, known, start, end, base, rates); err != nil && !noRate.left(err, catID, t.Amount.Currency) {
			return money.Money{}, err
		}
	}
	bills := make([]domain.Recurring, 0, len(recurrings))
	for _, r := range recurrings {
		if _, err := rates.Convert(money.Zero(r.Amount.Currency), base); err == nil {
			bills = append(bills, r) // The others are named with what is expected.
		}
	}
	return PaidByTransferWithAccounts(budget, bills, rated, known, start, end, base, rates)
}

type flexRecurringTotals struct {
	expectedByCat map[string]int64
	accrualByCat  map[string]int64
}

// expected returns what the payments of a bill come to that are due in these days, each with the amount of its
// time.
func (in FlexInput) expected(r domain.Recurring) (total int64, err error) {
	if !in.End.After(in.Start) {
		return 0, nil
	}
	for _, payment := range r.Payments(in.Start, in.End.Add(-1)) {
		if !r.Active() && (r.CancelledOn.IsZero() || !payment.Day.Before(dateutil.CalendarDayUTC(r.CancelledOn))) {
			continue
		}
		if in.Asks != nil {
			if asks, err := in.Asks(r, payment); err != nil {
				return 0, err
			} else if !asks {
				continue
			}
		}
		amount, err := r.AmountOn(payment.Scheduled).AbsChecked()
		if err == nil {
			amount, err = in.Rates.Convert(amount, in.Rates.Base)
		}
		if err == nil {
			total, err = money.Add(total, amount.Amount)
		}
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

// recurringAmounts reserves fixed occurrences and smoothed monthly accruals.
func (in FlexInput) recurringAmounts(categories flexCategoryIndex, noRate noRates) (flexRecurringTotals, error) {
	base := in.Rates.Base
	// Expected recurring charges per fixed category, and accruals per non-monthly.
	expectedByCat := map[string]int64{}
	accrualByCat := map[string]int64{}
	for _, r := range in.Recurring {
		if r.CategoryID == "" || !r.Amount.IsNegative() || txnclassify.PaysArchived(r, in.Accounts) {
			continue
		}
		if _, ok := categories.classByCat[r.CategoryID]; !ok {
			continue
		}
		owner := categories.ownerByCat[r.CategoryID]
		class := owner.class
		if !r.Active() && (class != domain.ClassFixed || r.CancelledOn.IsZero()) {
			continue
		}
		magnitude, err := r.Amount.AbsChecked()
		if err != nil {
			return flexRecurringTotals{}, fmt.Errorf("recurring %q amount: %w", r.ID, err)
		}
		if class == domain.ClassFlex || class == domain.ClassFixed && len(smoothing.OccurrencesIn(r, in.Start, in.End)) == 0 || class == domain.ClassNonMonthly && !r.Smooths() || magnitude.IsZero() {
			continue // It is no part of these days, or its payments count as spending like any other.
		}
		_, err = in.Rates.Convert(magnitude, base)
		if noRate.left(err, owner.id, magnitude.Currency) {
			continue
		}
		if err != nil {
			return flexRecurringTotals{}, fmt.Errorf("convert recurring %q: %w", r.ID, err)
		}
		switch class {
		case domain.ClassFixed:
			amount, err := in.expected(r)
			if err != nil {
				return flexRecurringTotals{}, fmt.Errorf("calculate recurring %q occurrences: %w", r.ID, err)
			}
			expectedByCat[owner.id], err = money.Add(expectedByCat[owner.id], amount)
			if err != nil {
				return flexRecurringTotals{}, fmt.Errorf("sum expected recurring for %q: %w", owner.id, err)
			}
		case domain.ClassNonMonthly:
			accrual, err := setAsideForPeriod(r, in.Start, in.End, base, in.Rates)
			if noRate.left(err, owner.id, magnitude.Currency) {
				continue
			}
			if err != nil {
				return flexRecurringTotals{}, fmt.Errorf("recurring %q set-aside: %w", r.ID, err)
			}
			accrualByCat[owner.id], err = money.Add(accrualByCat[owner.id], accrual.Amount)
			if err != nil {
				return flexRecurringTotals{}, fmt.Errorf("sum recurring accrual for %q: %w", owner.id, err)
			}
		}
	}

	return flexRecurringTotals{expectedByCat: expectedByCat, accrualByCat: accrualByCat}, nil
}

// assembleFlexView derives the remaining pool and name-sorted checkoff rows.
func assembleFlexView(categories flexCategoryIndex, flexSpent money.Money, spentByCat map[string]int64, recurring flexRecurringTotals, open map[string]int64, flexTarget int64, noRate noRates) (FlexView, error) {
	base := flexSpent.Currency
	view := FlexView{
		Target:    money.New(flexTarget, base),
		Spent:     flexSpent,
		Remaining: money.New(0, base),
		Missing:   noRate[everydayPool],
	}
	remaining, err := money.Sub(flexTarget, flexSpent.Amount)
	if err != nil {
		return FlexView{}, fmt.Errorf("calculate flex remaining: %w", err)
	}
	view.Remaining = money.New(remaining, base)
	view.Over = flexSpent.Amount > flexTarget

	// Build fixed + non-monthly rows for each class owner, even with no recurring
	// or spending yet, so the checklist is complete and stable without duplicates.
	for catID, class := range categories.classByCat {
		if categories.ownerByCat[catID].id != catID {
			continue
		}
		switch class {
		case domain.ClassFlex:
			if spent := spentByCat[catID]; spent != 0 || len(noRate[catID]) > 0 {
				view.Everyday = append(view.Everyday, EverydayRow{CategoryID: catID, CategoryName: categories.nameByCat[catID], Spent: money.New(spent, base), Missing: noRate[catID]})
			}
		case domain.ClassFixed:
			exp := recurring.expectedByCat[catID]
			act := spentByCat[catID]
			paid := fixedPaid(exp, act)
			if open != nil && exp > 0 {
				paid = open[catID] <= amountTolerance(exp)
			}
			view.Fixed = append(view.Fixed, FixedRow{
				CategoryID:   catID,
				CategoryName: categories.nameByCat[catID],
				Expected:     money.New(exp, base),
				Actual:       money.New(act, base),
				Missing:      noRate[catID],
				Paid:         len(noRate[catID]) == 0 && paid,
			})
		case domain.ClassNonMonthly:
			view.NonMonthly = append(view.NonMonthly, NonMonthlyRow{
				CategoryID:   catID,
				CategoryName: categories.nameByCat[catID],
				Accrual:      money.New(recurring.accrualByCat[catID], base),
				Spent:        money.New(spentByCat[catID], base),
				Missing:      noRate[catID],
			})
		}
	}

	sort.Slice(view.Everyday, func(i, j int) bool {
		a, b := view.Everyday[i], view.Everyday[j]
		if a.Spent.Amount != b.Spent.Amount {
			return a.Spent.Amount > b.Spent.Amount
		}
		return a.CategoryID < b.CategoryID
	})
	sort.Slice(view.Fixed, func(i, j int) bool { return view.Fixed[i].CategoryName < view.Fixed[j].CategoryName })
	sort.Slice(view.NonMonthly, func(i, j int) bool { return view.NonMonthly[i].CategoryName < view.NonMonthly[j].CategoryName })
	return view, nil
}

type flexCategoryOwner struct {
	id    string
	class domain.CategoryClass
}

// flexCategoryOwners records each expense category's effective stored class.
// ClassOf's legacy default keeps categories without a stored class in the flex pool.
func flexCategoryOwners(cats []domain.Category) map[string]flexCategoryOwner {
	owners := make(map[string]flexCategoryOwner, len(cats))
	for _, c := range cats {
		if c.Kind != domain.KindExpense {
			continue
		}
		owners[c.ID] = flexCategoryOwner{id: c.ID, class: c.ClassOf()}
	}
	return owners
}

// fixedPaid reports whether a fixed commitment reads as settled: actual spending
// reaches the expected charge within tolerance, or (when nothing was expected)
// any money was spent in the category.
func fixedPaid(expected, actual int64) bool {
	if expected <= 0 {
		return actual > 0
	}
	return actual >= expected-amountTolerance(expected)
}
