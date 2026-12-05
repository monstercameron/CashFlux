// SPDX-License-Identifier: MIT

package txnfilter

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestHideAdjustmentsAndHideTransfers(t *testing.T) {
	d := time.Date(2026, 8, 17, 12, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "adj-tag", Date: d, Desc: "Balance adjustment", Tags: []string{"account-adjustment"}, ExcludeFromReports: true, Amount: money.New(3250000, "USD")},
		{ID: "checkpoint", Date: d, Desc: "Balance checkpoint (awaiting statement)", BalanceCheckpointAt: d, Tags: []string{"reconciliation-checkpoint"}, ExcludeFromReports: true, Amount: money.New(233245, "USD")},
		{ID: "linked-xfer", Date: d, Desc: "Move to savings", AccountID: "chk", TransferAccountID: "sav", Amount: money.New(-50000, "USD")},
		{ID: "cat-xfer", Date: d, Desc: "Bank transfer", AccountID: "chk", CategoryID: "cat-transfer", Amount: money.New(-120000, "USD")},
		{ID: "inbound-xfer", Date: d, Desc: "Credit card payment", AccountID: "cc", CategoryID: "cat-transfer-in", ExcludeFromReports: true, Amount: money.New(250000, "USD")},
		{ID: "manual-excl", Date: d, Desc: "Reimbursed work travel", AccountID: "cc", CategoryID: "cat-food", ExcludeFromReports: true, Amount: money.New(-4200, "USD")},
		{ID: "salary", Date: d, Desc: "Direct deposit", AccountID: "chk", CategoryID: "cat-salary", Amount: money.New(351060, "USD")},
		{ID: "groceries", Date: d, Desc: "Greenfield Market", AccountID: "chk", CategoryID: "cat-food", Amount: money.New(-8500, "USD")},
	}
	labels := Labels{
		Category: map[string]string{
			"cat-transfer":    "Transfer",
			"cat-transfer-in": "Transfer Inbound",
			"cat-salary":      "Salary",
			"cat-food":        "Food",
		},
	}

	cases := []struct {
		name     string
		criteria Criteria
		wantIDs  []string
	}{
		{
			name:     "default shows all",
			criteria: Criteria{},
			wantIDs:  []string{"adj-tag", "cat-xfer", "checkpoint", "groceries", "inbound-xfer", "linked-xfer", "manual-excl", "salary"},
		},
		{
			name:     "hide adjustments keeps transfers, excluded, and normal rows",
			criteria: Criteria{HideAdjustments: true},
			wantIDs:  []string{"cat-xfer", "groceries", "inbound-xfer", "linked-xfer", "manual-excl", "salary"},
		},
		{
			name:     "hide transfers catches Transfer Inbound too",
			criteria: Criteria{HideTransfers: true},
			wantIDs:  []string{"adj-tag", "checkpoint", "groceries", "manual-excl", "salary"},
		},
		{
			name:     "hide excluded hides all ExcludeFromReports rows",
			criteria: Criteria{HideExcluded: true},
			wantIDs:  []string{"cat-xfer", "groceries", "linked-xfer", "salary"},
		},
		{
			name:     "hide all three leaves only counting income and spending",
			criteria: Criteria{HideAdjustments: true, HideTransfers: true, HideExcluded: true},
			wantIDs:  []string{"groceries", "salary"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := ApplyWithLabels(txns, tc.criteria, labels)
			if gotCount := CountWithLabels(txns, tc.criteria, labels); gotCount != len(tc.wantIDs) {
				t.Fatalf("CountWithLabels = %d, want %d", gotCount, len(tc.wantIDs))
			}
			if len(rows) != len(tc.wantIDs) {
				t.Fatalf("len(ApplyWithLabels) = %d, want %d", len(rows), len(tc.wantIDs))
			}
			for i, want := range tc.wantIDs {
				if rows[i].ID != want {
					t.Errorf("row[%d].ID = %q, want %q", i, rows[i].ID, want)
				}
			}
		})
	}

	cleared := (Criteria{Text: "food", HideAdjustments: true, HideTransfers: true}).ClearPageFilters()
	if !cleared.HideAdjustments || !cleared.HideTransfers || cleared.Text != "" {
		t.Fatalf("ClearPageFilters should preserve visual hide toggles while clearing search: %+v", cleared)
	}
}
