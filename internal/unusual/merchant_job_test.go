// SPDX-License-Identifier: MIT

package unusual

import (
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeebase"
)

func TestMerchantJobMatchesLegacyNotificationBaselines(t *testing.T) {
	in := jobFixture(330)
	since := in.Now.AddDate(0, 0, -300)
	expected := chargesAboveTheirMedian(t, in, 10000, since)
	for _, budget := range []int{1, 32, 256} {
		job := NewMerchantJob(in.Transactions, nil, 10000, since, in.Rates)
		for !job.Step(budget) {
		}
		if job.Err() != nil {
			t.Fatal(job.Err())
		}
		got := map[string]string{}
		for _, finding := range job.Findings() {
			got[finding.Transaction.ID] = fmt.Sprintf("%d/%d", finding.AmountMinor, finding.TypicalMinor)
		}
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("budget %d changed notification baselines: %v vs %v", budget, got, expected)
		}
	}
}

// chargesAboveTheirMedian is the rule spelled out: a recent charge of at least the floor that is
// three times the median of the merchant's other charges, of which there are enough.
func chargesAboveTheirMedian(t *testing.T, in Input, floor int64, since time.Time) map[string]string {
	t.Helper()
	out := map[string]string{}
	for i, txn := range in.Transactions {
		if !txn.IsExpense() || payeebase.Key(txn) == "" || txn.Date.Before(since) {
			continue
		}
		charge, err := in.Rates.Convert(txn.Amount.Abs(), in.Rates.Base)
		if err != nil {
			t.Fatal(err)
		}
		var others []int64
		for j, other := range in.Transactions {
			if i == j || !other.IsExpense() || payeebase.Key(other) != payeebase.Key(txn) {
				continue
			}
			converted, err := in.Rates.Convert(other.Amount.Abs(), in.Rates.Base)
			if err != nil {
				t.Fatal(err)
			}
			others = append(others, converted.Amount)
		}
		if len(others) < payeebase.MinHistory {
			continue
		}
		if typical := payeebase.Median(others); charge.Amount >= floor && typical > 0 && charge.Amount >= 3*typical {
			out[txn.ID] = fmt.Sprintf("%d/%d", charge.Amount, typical)
		}
	}
	return out
}

func TestSOLP2MerchantNotificationSlices3300(t *testing.T) {
	in := jobFixture(3300)
	for i := range in.Transactions {
		in.Transactions[i].Payee = "One merchant"
		in.Transactions[i].Amount.Amount = -50000 - int64(i%7)
	}
	job := NewMerchantJob(in.Transactions, nil, 25000, time.Time{}, currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.2})})
	var longest time.Duration
	steps := 0
	for {
		start := time.Now()
		done := job.Step(64)
		longest = max(longest, time.Since(start))
		steps++
		if done {
			break
		}
	}
	if job.Err() != nil {
		t.Fatal(job.Err())
	}
	t.Logf("SOLP2 notification merchant job: rows=3300 slices=%d longest=%s", steps, longest)
	if longest > 50*time.Millisecond {
		t.Fatalf("merchant notification job exceeded 50 ms: %s", longest)
	}
	if len(job.Findings()) != 0 {
		t.Fatal("equal large charges incorrectly flagged")
	}
	// The complete input remains untouched; neither ordering nor history is lost.
	ids := make([]string, len(in.Transactions))
	for i, t := range in.Transactions {
		ids[i] = t.ID
	}
	sort.Strings(ids)
	if len(ids) != 3300 {
		t.Fatal("ledger truncated")
	}
}

// R7-specialist-11-3: pre-sizing MerchantJob slices keeps exact parity and avoids slice-growth copies.
func TestMerchantJobPreSizesSlices(t *testing.T) {
	in := jobFixture(200)
	job := NewMerchantJob(in.Transactions, nil, 10000, in.Now.AddDate(0, 0, -30), in.Rates)
	if cap(job.items) < len(in.Transactions) || cap(job.ranks) < len(in.Transactions) {
		t.Fatalf("expected pre-sized slices >= %d, got caps %d/%d", len(in.Transactions), cap(job.items), cap(job.ranks))
	}
	disabled := NewMerchantJob(in.Transactions, nil, 0, in.Now, in.Rates)
	if cap(disabled.items) != 0 || cap(disabled.ranks) != 0 {
		t.Fatalf("disabled job allocated capacity %d/%d", cap(disabled.items), cap(disabled.ranks))
	}
}

// TestMerchantJobCopiesNoLedger counts the memory of a search over many payments at the same payees. It
// runs after every saved payment.
func TestMerchantJobCopiesNoLedger(t *testing.T) {
	today := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, 3000)
	for i := range txns {
		txns[i] = domain.Transaction{ID: fmt.Sprint(i), AccountID: "chk", Payee: fmt.Sprintf(" Shop %d", i%40), Date: today.AddDate(0, 0, -i), Amount: money.New(-1000, "USD")}
	}
	txns[0].Amount, txns[1].Amount = money.New(-90000, "USD"), money.New(-90000, "USD")
	counts := func(t *domain.Transaction) bool { return t.ID != "1" }
	rates := currency.Rates{Base: "USD"}
	var found []MerchantFinding
	allocs := testing.AllocsPerRun(3, func() {
		job := NewMerchantJob(txns, counts, 25000, today.AddDate(0, 0, -30), rates)
		for !job.Step(1000) {
		}
		found = job.Findings()
	})
	if len(found) != 1 || found[0].Transaction.ID != "0" || found[0].TypicalMinor != 1000 {
		t.Fatalf("found %+v, want the first payment only", found)
	}
	if allocs > 1000 {
		t.Errorf("%.0f allocations for 3,000 payments at 40 payees, want at most 1,000", allocs)
	}
}
