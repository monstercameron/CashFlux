// SPDX-License-Identifier: MIT

package budgetview

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

var unknownRateCodeRe = regexp.MustCompile(`(?:no exchange rate for currency|invalid exchange rate for currency):\s*"([A-Za-z]{3})"`)

// IncomeErrorKind classifies a ResolveViewIncome failure for the UI.
type IncomeErrorKind string

const (
	IncomeErrOther          IncomeErrorKind = "other"
	IncomeErrCategoriesGone IncomeErrorKind = "categories-gone"
	IncomeErrMissingRates   IncomeErrorKind = "missing-rates"
)

// ResolveIncomeWithDiagnostics resolves budget income and classifies any error
// alongside missing exchange-rate currency codes in the lookback window.
func ResolveIncomeWithDiagnostics(basis budgeting.ViewIncomeBasis, txns []domain.Transaction, categories []domain.Category, period budgeting.ViewPeriod, base string, rates currency.Rates) (int64, IncomeErrorKind, []string, error) {
	income, err := budgeting.ResolveViewIncome(basis, txns, categories, period, base, rates)
	if err == nil {
		return income, IncomeErrOther, nil, nil
	}
	kind, missing := ClassifyIncomeError(err, txns, basis, period, rates)
	return income, kind, missing, err
}

// CombinePlanIssues merges plan, budget-evaluation, and spending issues into a
// deduplicated list and returns the total excluded budget count.
func CombinePlanIssues(planIssues []budgeting.ViewIssue, statuses []budgeting.Status, spendingIssues []budgeting.ViewIssue, planExcluded int) ([]budgeting.ViewIssue, int) {
	issues := append([]budgeting.ViewIssue(nil), planIssues...)
	excluded := planExcluded
	for _, status := range statuses {
		if status.Error != nil {
			excluded++
			issues = append(issues, status.Issues...)
			if len(status.Issues) == 0 {
				issues = append(issues, budgeting.ViewIssue{BudgetID: status.Budget.ID, Operation: "evaluate budget", Err: status.Error})
			}
			continue
		}
		issues = append(issues, status.Issues...)
	}
	issues = append(issues, spendingIssues...)
	return budgeting.DeduplicateViewIssues(issues), excluded
}

// ClassifyIncomeError classifies an error from ResolveViewIncome and returns
// any missing exchange-rate currency codes in the income lookback window.
func ClassifyIncomeError(err error, txns []domain.Transaction, basis budgeting.ViewIncomeBasis, period budgeting.ViewPeriod, rates currency.Rates) (IncomeErrorKind, []string) {
	if errors.Is(err, budgeting.ErrMissingIncomeCategories) {
		return IncomeErrCategoriesGone, nil
	}
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		monthStart, _ := budgeting.PeriodRange(domain.PeriodMonthly, period.Anchor, period.WeekStart)
		months := max(1, basis.AverageMonths)
		missing := UnratedIncomeCurrencies(txns, dateutil.AddMonths(monthStart, -months), monthStart, rates)
		if len(missing) == 0 {
			if code := MissingRateCurrency(err); code != "" {
				missing = []string{code}
			}
		}
		return IncomeErrMissingRates, missing
	}
	return IncomeErrOther, nil
}

// MissingRateCurrency extracts the currency code from an ErrUnknownRate or
// ErrInvalidRate error, or returns "" when the error does not name one.
func MissingRateCurrency(err error) string {
	if err == nil {
		return ""
	}
	if !errors.Is(err, currency.ErrUnknownRate) && !errors.Is(err, currency.ErrInvalidRate) {
		return ""
	}
	if m := unknownRateCodeRe.FindStringSubmatch(err.Error()); len(m) == 2 {
		return strings.ToUpper(m[1])
	}
	return ""
}

// MissingRateCurrencies returns the sorted, unique currency codes named by
// rate errors across issues.
func MissingRateCurrencies(issues []budgeting.ViewIssue) []string {
	var out []string
	for _, issue := range issues {
		if code := MissingRateCurrency(issue.Err); code != "" {
			out = append(out, code)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// JoinMissingRateCodes merges extra codes and issue codes into a stable
// comma-separated list without duplicates.
func JoinMissingRateCodes(extra []string, issues []budgeting.ViewIssue) string {
	seen := make(map[string]bool)
	var codes []string
	add := func(code string) {
		if code != "" && !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	for _, code := range extra {
		add(code)
	}
	for _, code := range MissingRateCurrencies(issues) {
		add(code)
	}
	return strings.Join(codes, ", ")
}

// UnratedIncomeCurrencies returns the sorted, unique currency codes of reported
// income transactions in [start, end) that have no usable exchange rate in rates.
func UnratedIncomeCurrencies(txns []domain.Transaction, start, end time.Time, rates currency.Rates) []string {
	base := strings.ToUpper(strings.TrimSpace(rates.Base))
	var out []string
	for _, t := range txns {
		if !t.IsIncome() || t.IsMoneyBack() || !t.CountsInReports() || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		code := strings.ToUpper(strings.TrimSpace(t.Amount.Currency))
		if code == "" {
			code = base
		}
		if code != "" && !rates.Has(code) {
			out = append(out, code)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
