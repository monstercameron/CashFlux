// SPDX-License-Identifier: MIT

package txntable

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
	"github.com/monstercameron/CashFlux/internal/txntoolbar"
)

// PresetCountsWithAccounts reports quick-filter preset counts over the same
// transfer-grouped rows the ledger displays (#269). When viewing a single
// account, transfer legs stay uncollapsed (matching VisibleTransfersWithAccounts).
func PresetCountsWithAccounts(rows []domain.Transaction, accounts []domain.Account, f txnfilter.Criteria, labels txnfilter.Labels, rates currency.Rates, base string, now time.Time) txnfilter.PresetCounts {
	baseCounts := txntoolbar.PresetCounts(rows, f, labels, base, now)
	if _, single := (txnfilter.Criteria{Account: strings.TrimSpace(f.Account), Accounts: f.Accounts}).SingleAccount(); single || len(rows) < 2 {
		return baseCounts
	}
	scope := txntoolbar.SummaryScope(f)
	// Uncategorized excludes transfers by definition, so baseCounts.Uncategorized is exact.
	out := txnfilter.PresetCounts{Uncategorized: baseCounts.Uncategorized}

	if baseCounts.NeedsReview > 0 {
		rc := scope.Without(txnfilter.FieldTag)
		rc.Tag = reviewqueue.ReviewTag
		out.NeedsReview = len(VisibleTransfersWithAccounts(txnfilter.ApplyWithLabels(rows, rc, labels), accounts, rc, rates))
	}
	if baseCounts.Large > 0 {
		lc := scope.Without(txnfilter.FieldAmountMin)
		lc.AmountMin = "100"
		out.Large = len(VisibleTransfersWithAccounts(txnfilter.ApplyWithLabels(rows, lc, labels), accounts, lc, rates))
	}
	if baseCounts.ThisMonth > 0 {
		start := dateutil.MonthStart(now)
		end := dateutil.AddMonths(start, 1).AddDate(0, 0, -1)
		mc := scope.Without(txnfilter.FieldFrom).Without(txnfilter.FieldTo)
		mc.From = start.Format("2006-01-02")
		mc.To = end.Format("2006-01-02")
		out.ThisMonth = len(VisibleTransfersWithAccounts(txnfilter.ApplyWithLabels(rows, mc, labels), accounts, mc, rates))
	}
	return out
}
