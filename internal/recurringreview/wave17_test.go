// SPDX-License-Identifier: MIT

package recurringreview

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

func TestTransactionsExcludesLinkedRefundWithoutMoneyBack(t *testing.T) {
	h := Household{
		Now:   day(5, 1),
		Payee: strings.TrimSpace,
		Rates: currency.Rates{Base: "USD"},
		Transactions: []domain.Transaction{
			{ID: "buy1", Payee: "Store", Date: day(1, 5), Amount: money.New(-5000, "USD"), AccountID: "chk"},
			{ID: "ref1", Payee: "Store Refund", Date: day(1, 10), Amount: money.New(5000, "USD"), AccountID: "chk"},
			{ID: "buy2", Payee: "Store", Date: day(2, 5), Amount: money.New(-5000, "USD"), AccountID: "chk"},
			{ID: "ref2", Payee: "Store Refund", Date: day(2, 10), Amount: money.New(5000, "USD"), AccountID: "chk"},
			{ID: "buy3", Payee: "Store", Date: day(3, 5), Amount: money.New(-5000, "USD"), AccountID: "chk"},
			{ID: "ref3", Payee: "Store Refund", Date: day(3, 10), Amount: money.New(5000, "USD"), AccountID: "chk"},
			{ID: "pay1", Payee: "Acme Corp", Date: day(1, 1), Amount: money.New(200000, "USD"), AccountID: "chk"},
		},
		Links: []domain.TxnLink{
			domain.RefundLink("buy1", "ref1", day(1, 10)),
			domain.RefundLink("buy2", "ref2", day(2, 10)),
			domain.RefundLink("buy3", "ref3", day(3, 10)),
		},
	}

	got, _, err := Transactions(h)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ref1", "ref2", "ref3"} {
		if slices.ContainsFunc(got, func(x recurdiscover.Txn) bool { return x.ID == id }) {
			t.Errorf("linked refund %s without MoneyBack entered Transactions: %+v", id, got)
		}
	}
	for _, id := range []string{"buy1", "buy2", "buy3", "pay1"} {
		if !slices.ContainsFunc(got, func(x recurdiscover.Txn) bool { return x.ID == id }) {
			t.Errorf("expected non-refund transaction %s to remain in Transactions", id)
		}
	}

	found, err := Discover(h)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(found.Candidates, func(c recurdiscover.Candidate) bool { return c.Payee == "Store Refund" }) {
		t.Errorf("linked refund without MoneyBack was discovered as recurring income: %+v", found.Candidates)
	}
}
