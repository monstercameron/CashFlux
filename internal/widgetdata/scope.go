// SPDX-License-Identifier: MIT

package widgetdata

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
)

// Reserved widgetcfg.Config keys for universal per-widget data scoping on
// Custom Pages and Dashboard tiles. The leading underscore follows
// widgetcfg.AccentKey so they never collide with schema field keys.
const (
	AccountScopeKey   = "_account"
	PeriodOverrideKey = "_period"
)

// Supported per-widget period override values.
const (
	PeriodFollow    = ""
	PeriodThisMonth = "this-month"
	PeriodLastMonth = "last-month"
	PeriodThisYear  = "this-year"
)

// ResolveAccountScope filters accounts and transactions to a single account
// when accountID is non-empty. An empty accountID returns the supplied slices
// unchanged. An unknown accountID returns empty slices so a tile scoped to a
// deleted account never silently switches to the whole household.
func ResolveAccountScope(accounts []domain.Account, txns []domain.Transaction, accountID string) ([]domain.Account, []domain.Transaction) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return accounts, txns
	}
	var matched []domain.Account
	for _, a := range accounts {
		if a.ID == id {
			matched = append(matched, a)
			break
		}
	}
	if len(matched) == 0 {
		return nil, nil
	}
	filtered := make([]domain.Transaction, 0, len(txns))
	for _, t := range txns {
		if t.AccountID == id {
			filtered = append(filtered, t)
		}
	}
	return matched, filtered
}

// AccountScopeMissing reports whether accountID is set and does not match any
// account in accounts.
func AccountScopeMissing(accounts []domain.Account, accountID string) bool {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return false
	}
	for _, a := range accounts {
		if a.ID == id {
			return false
		}
	}
	return true
}

// ResolvePeriod resolves a widget's period override against the surface's
// global period window. Boundaries are midnight UTC so calendar-dated
// transactions match in every time zone. Unknown or empty overrides follow the
// global window.
func ResolvePeriod(now, globalStart, globalEnd time.Time, globalLabel, override string) (start, end time.Time, label string) {
	y, m, _ := now.Date()
	switch strings.TrimSpace(override) {
	case PeriodThisMonth:
		s := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
		return s, s.AddDate(0, 1, 0), s.Format("Jan 2006")
	case PeriodLastMonth:
		s := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
		return s, s.AddDate(0, 1, 0), s.Format("Jan 2006")
	case PeriodThisYear:
		s := time.Date(y, time.January, 1, 0, 0, 0, 0, time.UTC)
		return s, s.AddDate(1, 0, 0), s.Format("2006")
	default:
		return globalStart, globalEnd, globalLabel
	}
}

// SourceRoute returns the application route that owns the data for a
// widgetspec source constant, so custom page tiles can link directly to their
// backing screen.
func SourceRoute(source string) string {
	switch strings.TrimSpace(source) {
	case widgetspec.SourceTransactions:
		return "/transactions"
	case widgetspec.SourceAccounts:
		return "/accounts"
	case widgetspec.SourceBudgets:
		return "/budgets"
	case widgetspec.SourceGoals:
		return "/goals"
	case widgetspec.SourceTasks:
		return "/todo"
	case widgetspec.SourceBills:
		return "/recurring"
	default:
		return ""
	}
}
