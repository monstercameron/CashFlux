// SPDX-License-Identifier: MIT

package assistantview

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/insightsperiod"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/scope"
)

// BriefingInput names every data input to the Assistant Insights display. Transactions come with their
// refunds counted (budgeting.NewNettedLedger), because everything here is about spending.
type BriefingInput struct {
	Accounts      []domain.Account
	Transactions  []domain.Transaction
	Categories    []domain.Category
	Scope         scope.ReportScope
	Period        insightsperiod.Period
	Rates         currency.Rates
	Now           time.Time
	Uncategorized string
}

// Briefing is read-only after derivation and can be retained across UI updates.
// Flag verdicts, translated text and event callbacks remain presentation inputs.
type Briefing struct {
	Transactions          []domain.Transaction
	Window                insightsperiod.Range
	Spent                 int64
	Prior                 int64
	SpentTotal            kernel.Total
	PriorTotal            kernel.Total
	SpendError            error
	Anomalies             []insights.Anomaly
	Merchants             []reports.PayeeSummary
	MerchantsMissing      []string
	MerchantsError        error
	MonthMerchants        []reports.PayeeTotal
	MonthMerchantsMissing []string
	MonthMerchantsError   error
	Trend                 Trend
	TrendError            error
}

// DeriveBriefing reuses the financial rules behind the assistant_* formula
// variables. All calendar calculations share the caller's single clock value.
func DeriveBriefing(in BriefingInput) Briefing {
	ids := scope.ResolveScope(in.Accounts, in.Scope, func(account domain.Account) string { return account.Institution })
	out := Briefing{Transactions: scope.ApplyScopeToTxns(in.Transactions, ids), Window: insightsperiod.Resolve(in.Period, in.Now)}
	w := out.Window
	rated, unrated := splitRated(out.Transactions, in.Rates)
	spentMissing := missingExpenseCurrencies(unrated, w.Start, w.End)
	priorMissing := missingExpenseCurrencies(unrated, w.PriorStart, w.PriorEnd)
	merchantCutoff := in.Now.AddDate(0, 0, -engineenv.AssistantMerchantWindowDays)
	merchantTomorrow := dateutil.CalendarDayUTC(in.Now).AddDate(0, 0, 1)
	merchantsMissing := missingPayeeCurrencies(unrated, merchantCutoff, merchantTomorrow)

	out.Spent, out.Prior, out.SpendError = engineenv.AssistantSpendStoryRange(rated, in.Rates, w.Start, w.End, w.PriorStart, w.PriorEnd)
	out.SpentTotal = kernel.Total{Amount: money.New(out.Spent, in.Rates.Base), Missing: spentMissing}
	out.PriorTotal = kernel.Total{Amount: money.New(out.Prior, in.Rates.Base), Missing: priorMissing}
	out.Anomalies = engineenv.AssistantHighlights(rated, in.Categories, in.Rates, in.Now, in.Uncategorized)
	out.Merchants, out.MerchantsError = reports.TopPayeesTrailing(rated, engineenv.AssistantMerchantWindowDays, in.Now, in.Rates, 7)
	out.MerchantsMissing = merchantsMissing
	out.MonthMerchants, out.MonthMerchantsError = reports.TopPayees(rated, w.Start, w.End, in.Rates, 1)
	out.MonthMerchantsMissing = spentMissing
	out.Trend, out.TrendError = SpendTrend(out.Transactions, in.Rates, in.Now)
	return out
}

func splitRated(txns []domain.Transaction, rates currency.Rates) (rated, unrated []domain.Transaction) {
	base := strings.ToUpper(strings.TrimSpace(rates.Base))
	for _, t := range txns {
		code := strings.ToUpper(strings.TrimSpace(t.Amount.Currency))
		if code == "" {
			code = base
		}
		if rates.Has(code) {
			rated = append(rated, t)
		} else {
			unrated = append(unrated, t)
		}
	}
	return rated, unrated
}

func missingExpenseCurrencies(txns []domain.Transaction, start, end time.Time) []string {
	var missing []string
	for _, t := range txns {
		if !t.IsExpense() || !t.CountsInReports() || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		if code := strings.ToUpper(strings.TrimSpace(t.Amount.Currency)); code != "" {
			missing = append(missing, code)
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing)
}

func missingPayeeCurrencies(txns []domain.Transaction, start, end time.Time) []string {
	var missing []string
	for _, t := range txns {
		if !t.IsExpense() || !t.CountsInReports() || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		if strings.TrimSpace(t.Payee) == "" && strings.TrimSpace(t.Desc) == "" {
			continue
		}
		if code := strings.ToUpper(strings.TrimSpace(t.Amount.Currency)); code != "" {
			missing = append(missing, code)
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing)
}
