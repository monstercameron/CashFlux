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
