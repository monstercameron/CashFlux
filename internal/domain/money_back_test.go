// SPDX-License-Identifier: MIT

package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTransactionIsMoneyBack(t *testing.T) {
	now := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		tx   Transaction
		want bool
	}{
		{"positive marked", Transaction{Amount: money.New(3500, "USD"), MoneyBack: true}, true},
		{"positive unmarked", Transaction{Amount: money.New(3500, "USD"), MoneyBack: false}, false},
		{"negative marked", Transaction{Amount: money.New(-3500, "USD"), MoneyBack: true}, false},
		{"zero marked", Transaction{Amount: money.New(0, "USD"), MoneyBack: true}, false},
		{"transfer marked", Transaction{Amount: money.New(3500, "USD"), TransferAccountID: "a2", MoneyBack: true}, false},
		{"checkpoint marked", Transaction{Amount: money.New(3500, "USD"), BalanceCheckpointAt: now, MoneyBack: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.tx.IsMoneyBack(); got != tc.want {
				t.Fatalf("IsMoneyBack() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTransactionMoneyBackJSONRoundTripAndLegacy(t *testing.T) {
	day := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)

	// MoneyBack=false is omitted so old files stay identical.
	plain := Transaction{ID: "t1", AccountID: "a1", Date: day, Payee: "Shop", Desc: "Shop", Amount: money.New(3500, "USD")}
	rawPlain, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawPlain), "moneyBack") {
		t.Fatalf("false MoneyBack should be omitted from JSON, got %s", rawPlain)
	}

	// Legacy JSON without moneyBack decodes to false via fast path.
	var decodedLegacy Transaction
	if !fastDecodeTransaction(rawPlain, &decodedLegacy) {
		t.Fatalf("fastDecodeTransaction failed on legacy JSON: %s", rawPlain)
	}
	if decodedLegacy.MoneyBack {
		t.Fatalf("legacy MoneyBack = true, want false")
	}

	// MoneyBack=true round-trips through MarshalJSON and fastDecodeTransaction.
	mb := plain
	mb.ID = "t2"
	mb.MoneyBack = true
	rawMB, err := json.Marshal(mb)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawMB), `"moneyBack":true`) {
		t.Fatalf("expected moneyBack:true in JSON, got %s", rawMB)
	}
	var fastGot Transaction
	if !fastDecodeTransaction(rawMB, &fastGot) {
		t.Fatalf("fastDecodeTransaction failed on MoneyBack JSON: %s", rawMB)
	}
	if !fastGot.MoneyBack {
		t.Fatalf("fastDecodeTransaction MoneyBack = false, want true")
	}
	var stdGot Transaction
	if err := json.Unmarshal(rawMB, &stdGot); err != nil {
		t.Fatal(err)
	}
	if !stdGot.MoneyBack {
		t.Fatalf("json.Unmarshal MoneyBack = false, want true")
	}
}
