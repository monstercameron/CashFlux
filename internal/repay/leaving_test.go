// SPDX-License-Identifier: MIT

package repay

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLeavingBookMatchesFirstAndKeysByGroupOrDay(t *testing.T) {
	d1 := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
	debt := domain.Account{ID: "card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"}
	rows := map[string][]domain.Transaction{
		"card": {
			{ID: "in-group", AccountID: "card", TransferAccountID: "chk", TransferGroupID: "g1", Date: d1, Amount: money.New(100_00, "USD")},
			{ID: "in-group", AccountID: "card", TransferAccountID: "sav", TransferGroupID: "g9", Date: d2, Amount: money.New(100_00, "USD")}, // duplicate ID ignored
			{ID: "in-day", AccountID: "card", TransferAccountID: "chk", Date: d1, Amount: money.New(50_00, "USD")},
			{ID: "in-miss", AccountID: "card", TransferAccountID: "chk", Date: d2, Amount: money.New(25_00, "USD")},
			{ID: "in-plain", AccountID: "card", Date: d1, Amount: money.New(10_00, "USD")},
		},
		"chk": {
			{ID: "out-wrong-sign", AccountID: "chk", TransferAccountID: "card", TransferGroupID: "g1", Date: d1, Amount: money.New(100_00, "USD")},
			{ID: "out-wrong-acct", AccountID: "other", TransferAccountID: "card", TransferGroupID: "g1", Date: d1, Amount: money.New(-100_00, "USD")},
			{ID: "out-group-1", AccountID: "chk", TransferAccountID: "card", TransferGroupID: "g1", Date: d2, Amount: money.New(-100_00, "USD")},
			{ID: "out-group-2", AccountID: "chk", TransferAccountID: "card", TransferGroupID: "g1", Date: d1, Amount: money.New(-100_00, "USD")},
			{ID: "out-day-1", AccountID: "chk", TransferAccountID: "card", Date: d1, Amount: money.New(-50_00, "USD")},
			{ID: "out-day-2", AccountID: "chk", TransferAccountID: "card", Date: d1, Amount: money.New(-50_00, "USD")},
		},
	}
	book := Household{Rows: func(id string) []domain.Transaction { return rows[id] }}.leavingBook()

	for _, tc := range []struct {
		name   string
		x      inflow
		wantOK bool
		wantID string
	}{
		{"grouped matches first valid regardless of day and ignores duplicate incoming ID", inflow{debt: debt, entry: "in-group", day: d1}, true, "out-group-1"},
		{"ungrouped matches first valid on same day", inflow{debt: debt, entry: "in-day", day: d1}, true, "out-day-1"},
		{"ungrouped without matching day returns false", inflow{debt: debt, entry: "in-miss", day: d2}, false, ""},
		{"non-transfer returns false", inflow{debt: debt, entry: "in-plain", day: d1}, false, ""},
		{"missing incoming ID returns false", inflow{debt: debt, entry: "absent", day: d1}, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := book(tc.x)
			if ok != tc.wantOK || got.ID != tc.wantID {
				t.Fatalf("leavingBook(%s) = (%q, %v), want (%q, %v)", tc.x.entry, got.ID, ok, tc.wantID, tc.wantOK)
			}
		})
	}
}
