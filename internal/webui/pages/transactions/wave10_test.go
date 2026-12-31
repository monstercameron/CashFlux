// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestFilterBulkAccounts(t *testing.T) {
	usdAcct := func(id string) transactions.AccountChoice {
		return transactions.AccountChoice{ID: id, Name: id, Currency: "USD"}
	}
	eurAcct := func(id string) transactions.AccountChoice {
		return transactions.AccountChoice{ID: id, Name: id, Currency: "EUR"}
	}
	row := func(acct, cur string) transactions.Row {
		return transactions.Row{AccountID: acct, Amount: money.New(-10_00, cur)}
	}
	all := []transactions.AccountChoice{usdAcct("checking"), usdAcct("savings"), usdAcct("brokerage"), eurAcct("euro")}

	t.Run("excludes sole source account and incompatible currencies", func(t *testing.T) {
		got, mixed := filterBulkAccounts(all, []transactions.Row{row("checking", "USD"), row("checking", "USD")})
		if mixed || len(got) != 2 || got[0].ID != "savings" || got[1].ID != "brokerage" {
			t.Fatalf("got=%+v mixed=%v, want [savings brokerage] false", got, mixed)
		}
	})

	t.Run("mixed currencies returns no accounts and mixed flag", func(t *testing.T) {
		got, mixed := filterBulkAccounts(all, []transactions.Row{row("checking", "USD"), row("euro", "EUR")})
		if !mixed || len(got) != 0 {
			t.Fatalf("got=%+v mixed=%v, want empty true", got, mixed)
		}
	})

	t.Run("same currency across multiple source accounts excludes all source accounts", func(t *testing.T) {
		got, mixed := filterBulkAccounts(all, []transactions.Row{row("checking", "USD"), row("savings", "USD")})
		if mixed || len(got) != 1 || got[0].ID != "brokerage" {
			t.Fatalf("got=%+v mixed=%v, want [brokerage] false", got, mixed)
		}
	})

	t.Run("same currency across all available accounts returns empty", func(t *testing.T) {
		onlyTwo := []transactions.AccountChoice{usdAcct("checking"), usdAcct("savings"), eurAcct("euro")}
		got, mixed := filterBulkAccounts(onlyTwo, []transactions.Row{row("checking", "USD"), row("savings", "USD")})
		if mixed || len(got) != 0 {
			t.Fatalf("got=%+v mixed=%v, want empty false", got, mixed)
		}
	})
}

func TestChangeOfOmitsConflictingAdjustmentFields(t *testing.T) {
	refs := []transactions.Ref{{ID: "one"}}
	c := change{category: "food", reports: yes, moneyBack: yes, adjustment: yes}
	got := c.of(refs)
	if got.Adjustment == nil || !*got.Adjustment {
		t.Fatalf("Adjustment = %v, want true", got.Adjustment)
	}
	if got.CategoryID != nil || got.LeftOut != nil || got.MoneyBack != nil {
		t.Fatalf("conflicting fields not omitted: CategoryID=%v LeftOut=%v MoneyBack=%v", got.CategoryID, got.LeftOut, got.MoneyBack)
	}

	cOff := change{category: "food", reports: no, moneyBack: yes, adjustment: no}
	gotOff := cOff.of(refs)
	if gotOff.Adjustment == nil || *gotOff.Adjustment {
		t.Fatalf("Adjustment = %v, want false", gotOff.Adjustment)
	}
	if gotOff.CategoryID == nil || *gotOff.CategoryID != "food" {
		t.Fatalf("when adjustment is no, expected CategoryID=food, got %v", gotOff.CategoryID)
	}
	if gotOff.LeftOut == nil || !*gotOff.LeftOut || gotOff.MoneyBack == nil || !*gotOff.MoneyBack {
		t.Fatalf("when adjustment is no, expected LeftOut=true MoneyBack=true, got %v/%v", gotOff.LeftOut, gotOff.MoneyBack)
	}
}
