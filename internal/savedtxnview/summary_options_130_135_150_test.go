// SPDX-License-Identifier: MIT

package savedtxnview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

func TestSummaryWithOptionsAliasesFXRollingPeriodAndExcluded130_135_150(t *testing.T) {
	txns := []domain.Transaction{
		{ID: "t1", Date: time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC), Payee: "SQ *CORNER MKT 123", Amount: money.New(-10000, "EUR")},
		{ID: "t2", Date: time.Date(2026, 8, 5, 0, 0, 0, 0, time.UTC), Payee: "SQ *CORNER MKT 456", Amount: money.New(-10000, "EUR")},
		{ID: "t3", Date: time.Date(2026, 8, 6, 0, 0, 0, 0, time.UTC), Payee: "SQ *CORNER MKT 789", Amount: money.New(-5000, "EUR"), ExcludeFromReports: true},
	}
	convertEURtoUSD := func(tx domain.Transaction) (int64, bool) {
		if tx.Amount.Currency == "EUR" {
			return (tx.Amount.Amount * 120) / 100, true // €1 = $1.20
		}
		return tx.Amount.Amount, true
	}
	labels := txnfilter.Labels{
		BaseCurrency: "USD",
		Payee: func(raw string) string {
			if raw == "SQ *CORNER MKT 123" || raw == "SQ *CORNER MKT 456" || raw == "SQ *CORNER MKT 789" {
				return "Corner Market"
			}
			return raw
		},
		ToBase: func(m money.Money) (money.Money, error) {
			if m.Currency == "EUR" {
				return money.New((m.Amount*120)/100, "USD"), nil
			}
			return m, nil
		},
	}

	// #130: Merchant alias + foreign-currency $100 minimum (€100 = $120 >= $100).
	vAlias := SavedTxnView{
		ID:       "v1",
		Name:     "Corner Market >= $100",
		Criteria: txnfilter.Criteria{Text: "Corner Market", AmountMin: "100"},
	}
	res130 := vAlias.SummaryWithOptions(txns, SummaryOptions{Labels: labels, Convert: convertEURtoUSD})
	if res130.Count != 2 || res130.Total != -24000 {
		t.Fatalf("#130 alias+FX = %+v, want Count=2 Total=-24000", res130)
	}

	// #135 + #150: Saved "This month" view evaluated on Aug 15 resolves to August
	// (2 rows: t2 reportable -$120, t3 excluded -$60 -> ReportableTotal=-$120, ExcludedCount=1).
	vRolling := SavedTxnView{
		ID:       "v2",
		Name:     "This month Corner Market",
		Criteria: txnfilter.Criteria{Text: "Corner Market", PeriodPreset: txnfilter.PeriodThisMonth, From: "2026-07-01", To: "2026-07-31"},
	}
	res135 := vRolling.SummaryWithOptions(txns, SummaryOptions{
		Labels:  labels,
		Convert: convertEURtoUSD,
		Now:     time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC),
	})
	if res135.Count != 2 || res135.ReportableTotal != -12000 || res135.ExcludedCount != 1 || res135.Total != -18000 {
		t.Fatalf("#135/#150 rolling+excluded = %+v, want Count=2 Reportable=-12000 Excluded=1 Total=-18000", res135)
	}
}
