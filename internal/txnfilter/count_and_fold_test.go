// SPDX-License-Identifier: MIT

package txnfilter

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCountWithLabelsMatchesApplyWithLabels(t *testing.T) {
	base := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "1", Date: base, Payee: "Greenfield Market", Desc: "Groceries", Tags: []string{"Food", "weekly"}, Amount: money.New(-4500, "USD")},
		{ID: "2", Date: base.AddDate(0, 0, 5), Payee: "Café René", Desc: "Morning espresso", Tags: []string{"coffee"}, Amount: money.New(-650, "USD")},
		{ID: "3", Date: base.AddDate(0, 1, 2), Payee: "APLPAY GREENFIELD MKT #204", Desc: "Snacks", Tags: []string{"grocery"}, Amount: money.New(-1200, "USD")},
		{ID: "4", Date: base.AddDate(0, 0, 10), Payee: "Electric Co", Desc: "Utility", Amount: money.New(-12000, "USD")},
	}
	labels := Labels{
		Payee: func(raw string) string {
			if raw == "APLPAY GREENFIELD MKT #204" {
				return "Greenfield Market"
			}
			return raw
		},
	}

	cases := []struct {
		name     string
		criteria Criteria
		want     int
	}{
		{name: "ascii merchant substring", criteria: Criteria{Text: "greenfield"}, want: 2},
		{name: "unicode payee substring", criteria: Criteria{Text: "café"}, want: 1},
		{name: "tag prefix with hash", criteria: Criteria{Text: "#week"}, want: 1},
		{name: "date bounded", criteria: Criteria{Text: "greenfield", From: "2026-11-01", To: "2026-11-30"}, want: 1},
		{name: "no match", criteria: Criteria{Text: "nonexistent"}, want: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotCount := CountWithLabels(txns, tc.criteria, labels)
			gotRows := ApplyWithLabels(txns, tc.criteria, labels)
			if gotCount != tc.want {
				t.Fatalf("CountWithLabels = %d, want %d", gotCount, tc.want)
			}
			if gotCount != len(gotRows) {
				t.Fatalf("CountWithLabels (%d) != len(ApplyWithLabels) (%d)", gotCount, len(gotRows))
			}
		})
	}
}

func TestCompareFoldASCIIHandlesASCIIAndUnicode(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"Apple", "apple", 0},
		{"apple", "Banana", -1},
		{"Zoo", "alpha", 1},
		{"Café", "café", 0},
		{"Éclair", "zebra", 1},
	}
	for _, tc := range cases {
		if got := compareFoldASCII(tc.a, tc.b); got != tc.want {
			t.Errorf("compareFoldASCII(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func BenchmarkCountAndApply3295Txns(b *testing.B) {
	txns := make([]domain.Transaction, 3295)
	start := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range txns {
		payee := fmt.Sprintf("Merchant %d", i%80)
		desc := "Everyday purchase"
		if i%23 == 0 {
			payee = "Greenfield Market"
			desc = "Groceries"
		}
		txns[i] = domain.Transaction{
			ID:     fmt.Sprintf("tx-%04d", i),
			Date:   start.AddDate(0, 0, i%650),
			Payee:  payee,
			Desc:   desc,
			Tags:   []string{"household", "card"},
			Amount: money.New(-int64(500+(i%5000)), "USD"),
		}
	}
	labels := Labels{Payee: func(raw string) string { return raw }}
	c := Criteria{Text: "Greenfield", Sort: "payee", Dir: Asc}

	b.Run("CountWithLabels", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if n := CountWithLabels(txns, c, labels); n == 0 {
				b.Fatal("expected matches")
			}
		}
	})
	b.Run("ApplyWithLabels", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if rows := ApplyWithLabels(txns, c, labels); len(rows) == 0 {
				b.Fatal("expected matches")
			}
		}
	})
}
