// SPDX-License-Identifier: MIT

package screens

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestTxnEditHeading(t *testing.T) {
	tests := []struct {
		name     string
		txn      domain.Transaction
		wantHead string
		wantSub  string
	}{
		{name: "description with distinct payee", txn: domain.Transaction{Desc: "Groceries", Payee: "Greenfield Market"}, wantHead: "Groceries", wantSub: "Greenfield Market"},
		{name: "same description and payee", txn: domain.Transaction{Desc: "Coffee", Payee: "Coffee"}, wantHead: "Coffee"},
		{name: "description only", txn: domain.Transaction{Desc: "Rent"}, wantHead: "Rent"},
		{name: "payee fallback", txn: domain.Transaction{Payee: "Market"}, wantHead: "Market"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotHead, gotSub := TxnEditHeading(tt.txn)
			if gotHead != tt.wantHead || gotSub != tt.wantSub {
				t.Fatalf("TxnEditHeading() = (%q, %q), want (%q, %q)", gotHead, gotSub, tt.wantHead, tt.wantSub)
			}
		})
	}
}
