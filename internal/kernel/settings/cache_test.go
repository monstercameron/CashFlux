// SPDX-License-Identifier: MIT

package settings

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSettingsBalancesCachedDeps(t *testing.T) {
	f := kerneltest.New(t)
	acct := domain.Account{
		ID: "eur-1", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "EUR", OpeningBalance: money.New(10000, "EUR"),
	}
	kerneltest.Seed(t, f, kernel.Accounts, acct)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "t-1", AccountID: "eur-1", Date: f.Now(), Amount: money.New(2500, "EUR"),
	})
	accounts := []domain.Account{acct}

	first, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (money.Money, error) {
		return held(r, "EUR", accounts, f.Now())
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps miss: %v", err)
	}
	if first != money.New(12500, "EUR") {
		t.Fatalf("held = %v, want 12500 EUR", first)
	}
	if len(calls) != 1 || calls[0].Name != "settings.balances" || calls[0].Hit {
		t.Fatalf("expected cache miss on settings.balances, got %+v", calls)
	}

	second, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (money.Money, error) {
		return held(r, "EUR", accounts, f.Now())
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps hit: %v", err)
	}
	if second != first {
		t.Fatalf("cached held = %v, want %v", second, first)
	}
	if len(calls) != 1 || calls[0].Name != "settings.balances" || !calls[0].Hit {
		t.Fatalf("expected cache hit on settings.balances, got %+v", calls)
	}
}

func TestFieldsCountsAllFieldsPerRecordType(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "a", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.Zero("USD"),
	})
	kerneltest.Seed(t, f, kernel.CustomFields,
		customfields.Def{ID: "f1", EntityType: "transaction", Key: "k1", Label: "One", Type: customfields.TypeText, Order: 1},
		customfields.Def{ID: "f2", EntityType: "transaction", Key: "k2", Label: "Two", Type: customfields.TypeText, Order: 2},
		customfields.Def{ID: "f3", EntityType: "transaction", Key: "k3", Label: "Three", Type: customfields.TypeText, Order: 3},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "a", Date: f.Now(), Amount: money.New(100, "USD"), Custom: map[string]any{"k1": "a", "k2": "b"}},
		domain.Transaction{ID: "t2", AccountID: "a", Date: f.Now(), Amount: money.New(200, "USD"), Custom: map[string]any{"k1": "c"}},
	)
	svc := service{k: f.Kernel}
	got, err := svc.Fields(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || got.Groups[0].For != "transaction" || len(got.Groups[0].Fields) != 3 {
		t.Fatalf("Groups = %+v", got.Groups)
	}
	for i, want := range []int{2, 1, 0} {
		if got.Groups[0].Fields[i].Used != want {
			t.Errorf("field %d Used = %d, want %d", i, got.Groups[0].Fields[i].Used, want)
		}
	}
}

func TestNeededRatesCachedDepsAndSharedBetweenPageAndCurrencies(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "eur-1", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "EUR", OpeningBalance: money.New(5000, "EUR"),
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "t-1", AccountID: "eur-1", Date: f.Now(), Amount: money.New(1000, "EUR"),
	})

	first, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) ([]string, error) {
		return neededRates(r, f.Now())
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps miss: %v", err)
	}
	if len(first) != 1 || first[0] != "EUR" {
		t.Fatalf("neededRates = %v, want [EUR]", first)
	}
	foundMiss := false
	for _, c := range calls {
		if c.Name == "settings.neededRates" && !c.Hit {
			foundMiss = true
		}
	}
	if !foundMiss {
		t.Fatalf("expected cache miss on settings.neededRates, got %+v", calls)
	}

	second, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) ([]string, error) {
		return neededRates(r, f.Now())
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps hit: %v", err)
	}
	if len(second) != 1 || second[0] != "EUR" {
		t.Fatalf("cached neededRates = %v, want [EUR]", second)
	}
	foundHit := false
	for _, c := range calls {
		if c.Name == "settings.neededRates" && c.Hit {
			foundHit = true
		}
	}
	if !foundHit {
		t.Fatalf("expected cache hit on settings.neededRates, got %+v", calls)
	}
}
