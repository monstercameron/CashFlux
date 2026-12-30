// SPDX-License-Identifier: MIT

package budgeting

import (
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// WithoutCoveredDebtCharges takes out of rest the unbudgeted interest, fees, taxes and insurance
// of a debt that a bill payment counted by budgets covers in [start, end). What no budgeted
// payment covers stays in rest. Reports and the budgets themselves do not change.
func WithoutCoveredDebtCharges(rest Unbudgeted, memberID string, budgets []domain.Budget, cats []domain.Category, recurrings []domain.Recurring, all NettedLedger, known Known, start, end time.Time, rates currency.Rates) (Unbudgeted, error) {
	return WithoutCoveredDebtChargesWithOpen(rest, memberID, budgets, cats, recurrings, nil, all, known, start, end, rates)
}

// OpenDebtBill is an open bill currently held back by a spending budget in the running period.
type OpenDebtBill struct {
	RecurringID string
	Due         time.Time
	Amount      money.Money
}

// WithoutCoveredDebtChargesWithOpen is WithoutCoveredDebtCharges for the running period, also
// counting open bills that budgets currently hold back (each bill at most once).
func WithoutCoveredDebtChargesWithOpen(rest Unbudgeted, memberID string, budgets []domain.Budget, cats []domain.Category, recurrings []domain.Recurring, open []OpenDebtBill, all NettedLedger, known Known, start, end time.Time, rates currency.Rates) (Unbudgeted, error) {
	if len(rest.Categories) == 0 || len(recurrings) == 0 || len(known.Accounts) == 0 {
		return rest, nil
	}
	spending := make([]domain.Budget, 0, len(budgets))
	for _, b := range budgets {
		if !b.IsSaving() {
			spending = append(spending, b)
		}
	}
	if len(spending) == 0 {
		return rest, nil
	}
	byID := make(map[string]domain.Account, len(known.Accounts))
	for _, account := range known.Accounts {
		byID[account.ID] = account
	}
	nameByID := make(map[string]string, len(cats))
	for _, c := range cats {
		nameByID[c.ID] = c.Name
	}
	byDebtCat, err := unbudgetedDebtCharges(memberID, spending, cats, byID, nameByID, all, start, end, rates)
	if err != nil || len(byDebtCat) == 0 {
		return rest, err
	}
	paidByDebt, err := debtPaymentsInBudgets(spending, cats, recurrings, open, byID, all, known, start, end, rates.Base, rates)
	if err != nil || len(paidByDebt) == 0 {
		return rest, err
	}
	return trimCoveredDebtCharges(rest, byDebtCat, paidByDebt, rates.Base)
}

type debtCatCharge struct {
	nonGoal int64
	fromGo  int64
}

func unbudgetedDebtCharges(memberID string, spending []domain.Budget, cats []domain.Category, byID map[string]domain.Account, nameByID map[string]string, all NettedLedger, start, end time.Time, rates currency.Rates) (map[string]map[string]debtCatCharge, error) {
	counts := CoverageOf(spending, cats).Counts
	covered := func(t domain.Transaction, part *domain.CategorySplit) bool {
		return !BelongsTo(memberID, t, part) || counts(t, part)
	}
	out := make(map[string]map[string]debtCatCharge)
	add := func(debtID string, t domain.Transaction, categoryID string, amt money.Money) error {
		contribution, err := expenseContribution(amt)
		if err != nil {
			return err
		}
		conv, err := rates.Convert(contribution, rates.Base)
		if err != nil {
			return err
		}
		if out[debtID] == nil {
			out[debtID] = make(map[string]debtCatCharge)
		}
		cur := out[debtID][categoryID]
		if strings.TrimSpace(t.GoalID) != "" {
			cur.fromGo, err = money.Add(cur.fromGo, conv.Amount)
		} else {
			cur.nonGoal, err = money.Add(cur.nonGoal, conv.Amount)
		}
		if err != nil {
			return err
		}
		out[debtID][categoryID] = cur
		return nil
	}
	for _, t := range all {
		if !t.CountsInReports() || (!t.IsExpense() && !t.IsMoneyBack()) || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		debt, ok := byID[t.AccountID]
		if !ok || !lookback.PaidWithDebt(debt, t, nameByID[t.CategoryID]) {
			continue
		}
		t = WholeIn(t, rates, rates.Base)
		if t.HasSplits() {
			linesByCat := make(map[string][]money.Money)
			for _, s := range t.Splits {
				if covered(t, &s) {
					continue
				}
				linesByCat[s.CategoryID] = append(linesByCat[s.CategoryID], s.Amount)
			}
			for catID, lines := range linesByCat {
				net, err := signedLineTotal(lines)
				if err != nil {
					return nil, err
				}
				if err := add(debt.ID, t, catID, net); err != nil {
					return nil, err
				}
			}
			continue
		}
		if covered(t, nil) {
			continue
		}
		if err := add(debt.ID, t, t.CategoryID, t.Amount); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func debtPaymentsInBudgets(spending []domain.Budget, cats []domain.Category, recurrings []domain.Recurring, open []OpenDebtBill, byID map[string]domain.Account, all NettedLedger, known Known, start, end time.Time, base string, rates currency.Rates) (map[string]int64, error) {
	paidByDebt := make(map[string]int64)
	spreadByBill := make(map[string]bool)
	for _, one := range asOneFrom(spending, recurrings, known.Accounts, start, end) {
		bills, _, err := one.pay(recurrings, all, known, one.first, end, base, rates)
		if err != nil {
			return nil, err
		}
		for _, bill := range bills {
			if bill.paid.debt.id != "" && bill.paid.byTransfer > 0 {
				paidByDebt[bill.paid.debt.id], err = money.Add(paidByDebt[bill.paid.debt.id], bill.paid.byTransfer)
				if err != nil {
					return nil, err
				}
			}
		}
		// one.pay drops spread bills fully paid from what was set aside, so track them directly.
		for _, r := range recurrings {
			if r.EverSpread() && r.PaysAccountID != "" && one.countsEver(r) {
				spreadByBill[r.ID] = true
			}
		}
	}
	if len(spreadByBill) > 0 {
		matchedTxnIDs, err := addSpreadDebtPayments(paidByDebt, spreadByBill, recurrings, byID, all, known, start, end, base, rates)
		if err != nil {
			return nil, err
		}
		if err := addExpenseDebtPayments(paidByDebt, spending, cats, byID, matchedTxnIDs, all, start, end, base, rates); err != nil {
			return nil, err
		}
	} else if err := addExpenseDebtPayments(paidByDebt, spending, cats, byID, nil, all, start, end, base, rates); err != nil {
		return nil, err
	}
	if len(open) > 0 {
		billByID := make(map[string]domain.Recurring, len(recurrings))
		for _, r := range recurrings {
			billByID[r.ID] = r
		}
		type openKey struct {
			id  string
			due string
		}
		seen := make(map[openKey]bool, len(open))
		for _, item := range open {
			k := openKey{id: item.RecurringID, due: item.Due.Format(time.DateOnly)}
			if seen[k] || !item.Amount.IsPositive() {
				continue
			}
			seen[k] = true
			r, ok := billByID[item.RecurringID]
			if !ok {
				continue
			}
			debtID := r.PaysAccountID
			if debtID == "" {
				continue
			}
			if _, isAcct := byID[debtID]; !isAcct {
				continue
			}
			conv, err := rates.Convert(item.Amount, base)
			if currency.NoRate(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if paidByDebt[debtID], err = money.Add(paidByDebt[debtID], conv.Amount); err != nil {
				return nil, err
			}
		}
	}
	return paidByDebt, nil
}

func addDebtPayment(dst map[string]int64, debtID string, raw money.Money, base string, rates currency.Rates) error {
	amt, err := raw.AbsChecked()
	if err != nil {
		return err
	}
	conv, err := rates.Convert(amt, base)
	if currency.NoRate(err) {
		return nil
	}
	if err != nil {
		return err
	}
	dst[debtID], err = money.Add(dst[debtID], conv.Amount)
	return err
}

// addSpreadDebtPayments counts each matched spread-bill payment once and, for any debt that has
// a spread bill without its own matched payment, counts each remaining unmatched outgoing transfer
// to that debt at most once beyond what non-spread bills already counted.
func addSpreadDebtPayments(paidByDebt map[string]int64, spreadByBill map[string]bool, recurrings []domain.Recurring, byID map[string]domain.Account, all NettedLedger, known Known, start, end time.Time, base string, rates currency.Rates) (map[string]bool, error) {
	payments := spreadPayments(all, known, start, end)
	matchedTxnIDs, matchedByDebt, needsUnmatched := make(map[string]bool), make(map[string]int64), make(map[string]bool)
	for _, r := range recurrings {
		debtID := r.PaysAccountID
		if !spreadByBill[r.ID] || byID[debtID].ID == "" {
			continue
		}
		if len(payments[r.ID]) == 0 {
			needsUnmatched[debtID] = true
			continue
		}
		for _, pay := range payments[r.ID] {
			if matchedTxnIDs[pay.ID] {
				continue
			}
			matchedTxnIDs[pay.ID] = true
			if err := addDebtPayment(matchedByDebt, debtID, pay.Amount, base, rates); err != nil {
				return nil, err
			}
		}
	}
	unmatchedByDebt := make(map[string]int64, len(needsUnmatched))
	if len(needsUnmatched) > 0 {
		seenTransfer := make(map[string]bool)
		for _, t := range all {
			if !t.IsTransfer() || !t.Amount.IsNegative() || !needsUnmatched[t.TransferAccountID] || !dateutil.InRange(t.Date, start, end) {
				continue
			}
			if matchedTxnIDs[t.ID] || seenTransfer[t.ID] {
				continue
			}
			seenTransfer[t.ID] = true
			if err := addDebtPayment(unmatchedByDebt, t.TransferAccountID, t.Amount, base, rates); err != nil {
				return nil, err
			}
		}
	}
	for debtID, extra := range unmatchedByDebt {
		if already := paidByDebt[debtID]; extra > already {
			var err error
			if paidByDebt[debtID], err = money.Add(already, extra-already); err != nil {
				return nil, err
			}
		}
	}
	for debtID, matched := range matchedByDebt {
		var err error
		if paidByDebt[debtID], err = money.Add(paidByDebt[debtID], matched); err != nil {
			return nil, err
		}
	}
	return matchedTxnIDs, nil
}

// addExpenseDebtPayments counts ordinary budgeted expenses that name a debt via BillAccountID.
func addExpenseDebtPayments(paidByDebt map[string]int64, spending []domain.Budget, cats []domain.Category, byID map[string]domain.Account, skip map[string]bool, all NettedLedger, start, end time.Time, base string, rates currency.Rates) error {
	counts := CoverageOf(spending, cats).Counts
	for _, t := range all {
		if t.IsTransfer() || !t.IsExpense() || !t.CountsInReports() || t.BillAccountID == "" || !dateutil.InRange(t.Date, start, end) || skip[t.ID] {
			continue
		}
		if _, isAcct := byID[t.BillAccountID]; !isAcct || !counts(t, nil) {
			continue
		}
		if err := addDebtPayment(paidByDebt, t.BillAccountID, t.Amount, base, rates); err != nil {
			return err
		}
	}
	return nil
}

func trimCoveredDebtCharges(rest Unbudgeted, byDebtCat map[string]map[string]debtCatCharge, paidByDebt map[string]int64, base string) (Unbudgeted, error) {
	catIdx := make(map[string]int, len(rest.Categories))
	for i, c := range rest.Categories {
		catIdx[c.CategoryID] = i
	}
	cats := append([]UnbudgetedCategory(nil), rest.Categories...)
	total := rest.Total
	debtIDs := make([]string, 0, len(byDebtCat))
	for id := range byDebtCat {
		if paidByDebt[id] > 0 {
			debtIDs = append(debtIDs, id)
		}
	}
	sort.Strings(debtIDs)
	for _, debtID := range debtIDs {
		left := paidByDebt[debtID]
		charges := byDebtCat[debtID]
		catIDs := make([]string, 0, len(charges))
		for id := range charges {
			catIDs = append(catIDs, id)
		}
		sort.Strings(catIDs)
		for _, catID := range catIDs {
			if left <= 0 {
				break
			}
			i, ok := catIdx[catID]
			if !ok || cats[i].Amount.Amount <= 0 {
				continue
			}
			c := charges[catID]
			takeNonGoal := min(left, max(c.nonGoal, 0), cats[i].Amount.Amount)
			left -= takeNonGoal
			cats[i].Amount.Amount -= takeNonGoal
			total.Amount -= takeNonGoal
			if left > 0 && c.fromGo > 0 && cats[i].FromGoals.Amount > 0 && cats[i].Amount.Amount > 0 {
				takeGoal := min(left, c.fromGo, cats[i].FromGoals.Amount, cats[i].Amount.Amount)
				left -= takeGoal
				cats[i].Amount.Amount -= takeGoal
				cats[i].FromGoals.Amount -= takeGoal
				total.Amount -= takeGoal
			}
		}
	}
	kept := make([]UnbudgetedCategory, 0, len(cats))
	for _, c := range cats {
		if c.Amount.Amount != 0 {
			kept = append(kept, c)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].Amount.Amount != kept[j].Amount.Amount {
			return kept[i].Amount.Amount > kept[j].Amount.Amount
		}
		return kept[i].CategoryID < kept[j].CategoryID
	})
	return Unbudgeted{Total: money.New(total.Amount, base), Categories: kept}, nil
}
