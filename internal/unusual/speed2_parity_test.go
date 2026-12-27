// SPDX-License-Identifier: MIT

package unusual

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeebase"
)

func recentFixture10Years(n int) (Input, time.Time) {
	now := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -30)
	in := Input{
		Now:   now,
		Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.2})},
		Goals: []domain.Goal{{ID: "g1", Name: "Trip"}, {ID: "sf1", Name: "Car", IsSinkingFund: true, CategoryID: "auto"}},
		Recurring: []domain.Recurring{
			{ID: "r1", Label: "Merchant 3", Amount: money.New(-3000, "USD"), Cadence: domain.CadenceMonthly},
		},
		Budgets: []domain.Budget{{ID: "b1", Notes: "made for env-txn"}},
	}
	for i := range n {
		// Spread 3,000 transactions across ~10 years (3,650 days).
		on := now.AddDate(0, 0, -(i*3650)/n)
		amt := money.New(-int64(1000+(i*37)%6500), "USD")
		if i%23 == 0 {
			amt = money.New(-int64(1500+(i*19)%4000), "EUR")
		}
		if i%97 == 0 {
			amt = money.New(-60000, "USD")
		}
		t := domain.Transaction{
			ID:         fmt.Sprintf("tx-%04d", i),
			AccountID:  fmt.Sprintf("acct-%d", i%3),
			Date:       on,
			Payee:      fmt.Sprintf("Merchant %d", i%40),
			Desc:       fmt.Sprintf("Merchant %d purchase", i%40),
			CategoryID: fmt.Sprintf("cat-%d", i%6),
			Amount:     amt,
		}
		if i%31 == 0 {
			t.Amount = money.New(int64(500+(i*11)%2000), "USD") // refund/credit
		}
		if i%41 == 0 {
			t.ExcludeFromReports = true
		}
		if i%53 == 0 {
			t.GoalID = "g1"
		}
		in.Transactions = append(in.Transactions, t)
	}
	return in, since
}

func TestNormalizeMerchantMatchesPayeebaseAndDedupe(t *testing.T) {
	cases := []domain.Transaction{
		{Payee: "Corner Shop", Desc: "desc"},
		{Payee: "  Corner   Shop  ", Desc: "desc"},
		{Payee: "Corner\tShop\nInc", Desc: "desc"},
		{Payee: "   ", Desc: "  Fallback\u00a0Desc  "},
		{Payee: "", Desc: "Café  Mocha"},
		{Payee: "A  B", Desc: ""},
		{Payee: "", Desc: ""},
	}
	cache := map[string]normMerchant{}
	for _, tx := range cases {
		m := normalizeMerchant(rawMerchant(&tx), cache)
		wantBase := payeebase.Key(tx)
		if m.base != wantBase {
			t.Fatalf("base(%+v) = %q, want %q", tx, m.base, wantBase)
		}
		// Extract payee suffix of dedupe.Signature.
		tx.Date = testNow
		tx.Amount = money.New(-100, "USD")
		sig := dedupe.Signature(tx)
		wantDedupe := sig[len("2026-03-10|-100|USD|"):]
		if m.dedupe != wantDedupe {
			t.Fatalf("dedupe(%+v) = %q, want %q", tx, m.dedupe, wantDedupe)
		}
	}
}

func TestNewRecentJobMatchesReferenceAcrossSeasonsTimezonesAndEdges(t *testing.T) {
	in, since := recentFixture10Years(600)
	// Add seasonal spike in March 2026 that also happened in March 2021 and March 2022 (older than 24m!).
	in.Transactions = append(in.Transactions,
		domain.Transaction{ID: "seas-1", AccountID: "acct-0", Date: time.Date(2021, 3, 5, 0, 0, 0, 0, time.UTC), Payee: "Tax Prep", CategoryID: "cat-0", Amount: money.New(-45000, "USD")},
		domain.Transaction{ID: "seas-2", AccountID: "acct-0", Date: time.Date(2022, 3, 6, 0, 0, 0, 0, time.UTC), Payee: "Tax Prep", CategoryID: "cat-0", Amount: money.New(-46000, "USD")},
		domain.Transaction{ID: "seas-now", AccountID: "acct-0", Date: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Payee: "Tax Prep", CategoryID: "cat-0", Amount: money.New(-48000, "USD")},
		// Add timezone-edge transactions near since and near since - 24 months.
		domain.Transaction{ID: "tz-recent", AccountID: "acct-0", Date: time.Date(2026, 2, 16, 1, 0, 0, 0, time.FixedZone("UTC+14", 14*3600)), Payee: "Brand New Big", CategoryID: "cat-0", Amount: money.New(-50000, "USD")},
		domain.Transaction{ID: "tz-old-dup1", AccountID: "acct-0", Date: time.Date(2024, 2, 16, 2, 0, 0, 0, time.FixedZone("UTC+14", 14*3600)), Payee: "Merchant 0", CategoryID: "cat-0", Amount: money.New(-1500, "USD")},
		domain.Transaction{ID: "tz-old-dup2", AccountID: "acct-0", Date: time.Date(2024, 2, 16, 2, 0, 0, 0, time.FixedZone("UTC+14", 14*3600)), Payee: "Merchant 0", CategoryID: "cat-0", Amount: money.New(-1500, "USD")},
		// Missing-rate foreign currency (CHF) should be ignored cleanly.
		domain.Transaction{ID: "no-rate", AccountID: "acct-0", Date: time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), Payee: "Zurich Shop", CategoryID: "cat-0", Amount: money.New(-90000, "CHF")},
		// Duplicate recent big charge (must suppress both).
		domain.Transaction{ID: "dup-rec-1", AccountID: "acct-0", Date: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), Payee: "Dup  Store", CategoryID: "cat-0", Amount: money.New(-75000, "USD")},
		domain.Transaction{ID: "dup-rec-2", AccountID: "acct-0", Date: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), Payee: "dup store", CategoryID: "cat-0", Amount: money.New(-75000, "USD")},
	)

	// Reference: run full referenceDetect and filter to Spike/FirstTimeMerchantLarge on or after since.
	byID := make(map[string]domain.Transaction, len(in.Transactions))
	for _, tx := range in.Transactions {
		byID[tx.ID] = tx
	}
	sinceDay := dateutil.CalendarDayUTC(since)
	var want []Finding
	for _, f := range referenceDetect(in) {
		if f.Signal != Spike && f.Signal != FirstTimeMerchantLarge {
			continue
		}
		if dateutil.CalendarDayUTC(byID[f.TxnID].Date).Before(sinceDay) {
			continue
		}
		want = append(want, f)
	}

	for _, budget := range []int{1, 17, 256} {
		t.Run(fmt.Sprintf("NewRecentJob/work%d", budget), func(t *testing.T) {
			job := NewRecentJob(in, since)
			for !job.Step(budget) {
			}
			if got := job.Findings(); !reflect.DeepEqual(got, want) {
				t.Fatalf("NewRecentJob mismatch:\ngot:  %+v\nwant: %+v", got, want)
			}
		})
	}
	t.Run("SetRecentOnly", func(t *testing.T) {
		job := NewJob(in)
		job.SetRecentOnly(since)
		for !job.Step(64) {
		}
		if got := job.Findings(); !reflect.DeepEqual(got, want) {
			t.Fatalf("SetRecentOnly mismatch:\ngot:  %+v\nwant: %+v", got, want)
		}
	})
}

func BenchmarkRecentJob3000(b *testing.B) {
	in, since := recentFixture10Years(3000)
	b.ReportAllocs()
	for b.Loop() {
		job := NewRecentJob(in, since)
		for !job.Step(256) {
		}
		_ = job.Findings()
	}
}

func TestAPayeeOfBlanksFallsBackToTheDescription(t *testing.T) {
	for _, blank := range []string{"", " ", "\t", "\u00a0", "\u2003\u00a0"} {
		row := domain.Transaction{Payee: blank, Desc: "Corner Shop"}
		if got := normalizeMerchant(rawMerchant(&row), map[string]normMerchant{}); got.base != payeebase.Key(row) {
			t.Errorf("payee %q: got %q, want %q", blank, got.base, payeebase.Key(row))
		}
	}
}
