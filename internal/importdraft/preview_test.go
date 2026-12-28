// SPDX-License-Identifier: MIT

package importdraft

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/staging"
)

func TestBatchPreviewChecksAccountCurrencyAndArithmetic(t *testing.T) {
	account := domain.Account{ID: "a", Currency: "USD", OpeningBalance: money.New(100, "USD")}
	for _, tc := range []struct {
		name       string
		account    domain.Account
		txns       []domain.Transaction
		incoming   []domain.Transaction
		valid      bool
		net, after int64
	}{
		{"zero", account, nil, nil, true, 0, 100},
		{"signed", account, nil, []domain.Transaction{{AccountID: "a", Amount: money.New(-50, "USD")}, {AccountID: "other", Amount: money.New(800, "EUR")}}, true, -50, 50},
		{"currency without FX", account, nil, []domain.Transaction{{AccountID: "a", Amount: money.New(1, "EUR")}}, false, 0, 0},
		{"an entry in another currency is in no balance", account, []domain.Transaction{{AccountID: "a", Amount: money.New(1, "EUR")}}, nil, true, 0, 100},
		{"opening mismatch", domain.Account{ID: "a", Currency: "USD", OpeningBalance: money.New(1, "EUR")}, nil, nil, false, 0, 0},
		{"overflow total", account, nil, []domain.Transaction{{Amount: money.New(math.MaxInt64, "USD")}, {Amount: money.New(1, "USD")}}, false, 0, 0},
		{"overflow balance", account, nil, []domain.Transaction{{Amount: money.New(math.MaxInt64, "USD")}}, false, 0, 0},
		{"jump", account, nil, []domain.Transaction{{Amount: money.New(2000000, "USD")}}, true, 2000000, 2000100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch := staging.Batch{Rows: []staging.Row{{Verdict: staging.Duplicate}, {Verdict: staging.Unusable, Line: 7, Reason: "bad"}}}
			for _, tx := range tc.incoming {
				batch.Rows = append(batch.Rows, staging.Row{Verdict: staging.New, Transaction: tx})
			}
			p := BatchPreview(batch, []domain.Account{tc.account}, tc.txns, "a", nil)
			if p.HasBalance != tc.valid || p.Net != tc.net || p.After != tc.after || len(p.Failures) != 1 || p.Failures[0].Line != 7 || p.Failures[0].Reason != "bad" {
				t.Fatalf("%+v", p)
			}
			if tc.name == "jump" && !p.Jump {
				t.Fatal("jump missing")
			}
		})
	}
	if BatchPreview(staging.Batch{}, nil, nil, "a", nil).HasBalance || ApprovedTransactions(staging.Batch{}) != nil {
		t.Fatal("nil")
	}
}

func TestBatchPreviewLiabilityOwedBothSignConventions(t *testing.T) {
	// Starting with $500 owed, a $25 purchase and a $100 payment must result in
	// $425 owed (net debt change -$75) under both liability sign conventions.
	tests := []struct {
		name    string
		sign    domain.LiabilitySign
		opening int64
		charge  int64
		payment int64
	}{
		{"positive_owed", domain.LiabilityPositiveOwed, 50000, 2500, -10000},
		{"negative_owed", domain.LiabilityNegativeOwed, -50000, -2500, 10000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card := domain.Account{
				ID:             "card",
				Name:           "Visa",
				Class:          domain.ClassLiability,
				Type:           domain.TypeCreditCard,
				LiabilitySign:  tt.sign,
				Currency:       "USD",
				OpeningBalance: money.New(tt.opening, "USD"),
			}
			inflow := card.InflowSign()
			batch := staging.Batch{Rows: []staging.Row{
				{ID: "r1", Verdict: staging.New, AmountMinor: tt.charge, InflowSign: inflow, Transaction: domain.Transaction{AccountID: "card", Amount: money.New(tt.charge, "USD")}},
				{ID: "r2", Verdict: staging.New, AmountMinor: tt.payment, InflowSign: inflow, Transaction: domain.Transaction{AccountID: "card", Amount: money.New(tt.payment, "USD")}},
			}}
			p := BatchPreview(batch, []domain.Account{card}, nil, "card", nil)
			if !p.HasBalance || !p.IsLiability {
				t.Fatalf("expected valid liability preview, got %+v", p)
			}
			if p.OwedBefore != 50000 || p.OwedDelta != -7500 || p.OwedAfter != 42500 {
				t.Fatalf("owed = %d -> %d (delta %d), want 50000 -> 42500 (-7500)", p.OwedBefore, p.OwedAfter, p.OwedDelta)
			}
			sum := Summarize(batch)
			if sum.Expense != 2500 || sum.Income != 10000 {
				t.Fatalf("summary income=%d expense=%d, want income=10000 expense=2500", sum.Income, sum.Expense)
			}
		})
	}
}

func TestRawPreviewSkipsInvalidAndChecksSums(t *testing.T) {
	for _, tc := range []struct {
		name       string
		opening    int64
		rows       []extract.Row
		valid      bool
		net, after int64
	}{
		{"empty", 100, nil, true, 0, 100},
		{"invalid", 100, []extract.Row{{Amount: "bad"}, {Amount: " -2.00 "}, {Amount: "0"}}, true, -200, -100},
		{"sum overflow", 0, []extract.Row{{Amount: "92233720368547758.07"}, {Amount: "1"}}, false, 0, 0},
		{"balance overflow", 100, []extract.Row{{Amount: "92233720368547758.07"}}, false, math.MaxInt64, 0},
		{"jump", 100, []extract.Row{{Amount: "20000"}}, true, 2000000, 2000100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := domain.Account{ID: "a", Currency: "USD", OpeningBalance: money.New(tc.opening, "USD")}
			p := RawPreview([]domain.Account{account}, nil, "a", tc.rows, nil)
			if p.HasBalance != tc.valid || p.Net != tc.net || p.After != tc.after {
				t.Fatal(p)
			}
		})
	}
	account := domain.Account{ID: "a", Currency: "USD"}
	if RawPreview(nil, nil, "a", nil, nil).HasBalance || RawPreview([]domain.Account{account}, []domain.Transaction{{AccountID: "a", Amount: money.New(math.MaxInt64, "USD")}, {AccountID: "a", Amount: money.New(1, "USD")}}, "a", nil, nil).HasBalance {
		t.Fatal("invalid balance exposed")
	}
}

func TestReceiptCandidates(t *testing.T) {
	date := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{{ID: "a", Date: date, Desc: "Shop", Amount: money.New(-100, "USD")}}
	for _, total := range []string{"bad", "0", "-1"} {
		if got := ReceiptCandidates(nil, "Shop", total, "USD", txns, date, nil); got != nil {
			t.Fatal(got)
		}
	}
	if got := ReceiptCandidates([]extract.Row{{Date: "2026-01-31"}}, "Shop", "1.00", "USD", txns, time.Time{}, nil); len(got) != 1 || got[0].Txn.ID != "a" {
		t.Fatal(got)
	}
	if got := ReceiptCandidates(nil, "Shop", "1.00", "USD", nil, date, nil); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestReceiptMatchDateChangesFallbackCandidatesByCalendarDay(t *testing.T) {
	rows := []extract.Row{{Date: "unreadable"}}
	location := time.FixedZone("test-local", -5*60*60)
	jan31 := ReceiptMatchDate(rows, time.Date(2026, 1, 31, 23, 55, 0, 0, location))
	feb6 := ReceiptMatchDate(rows, time.Date(2026, 2, 6, 0, 5, 0, 0, location))
	if jan31 != time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC) || feb6 != time.Date(2026, 2, 6, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("effective fallback dates = %s and %s", jan31, feb6)
	}
	txn := []domain.Transaction{{ID: "candidate", Date: jan31, Desc: "Shop", Amount: money.New(-100, "USD")}}
	if got := ReceiptCandidates(rows, "Shop", "1.00", "USD", txn, jan31, nil); len(got) != 1 {
		t.Fatalf("same-day fallback candidates = %v", got)
	}
	if got := ReceiptCandidates(rows, "Shop", "1.00", "USD", txn, feb6, nil); len(got) != 0 {
		t.Fatalf("six-day-old transaction remained a candidate after fallback-date change: %v", got)
	}
	parsedRows := []extract.Row{{Date: "2026-01-31"}}
	if got := ReceiptMatchDate(parsedRows, feb6); !got.Equal(jan31) {
		t.Fatalf("parsed receipt date %s changed with fallback %s", got, feb6)
	}
}

func FuzzRawPreviewReconciles(f *testing.F) {
	f.Add(int64(500), int64(-200), int64(300))
	f.Fuzz(func(t *testing.T, opening, a, b int64) {
		net, err := money.Add(a, b)
		if err != nil {
			return
		}
		after, err := money.Add(opening, net)
		if err != nil {
			return
		}
		account := domain.Account{ID: "a", Currency: "USD", OpeningBalance: money.New(opening, "USD")}
		p := RawPreview([]domain.Account{account}, nil, "a", []extract.Row{{Amount: money.FormatMinor(a, 2)}, {Amount: money.FormatMinor(b, 2)}}, nil)
		if !p.HasBalance || p.Net != net || p.After != after {
			t.Fatalf("%d + (%d + %d): %+v", opening, a, b, p)
		}
	})
}
