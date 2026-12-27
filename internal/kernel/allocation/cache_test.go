// SPDX-License-Identifier: MIT

package allocation

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestAllocationCacheDepsAndInvalidation(t *testing.T) {
	f := kerneltest.New(t)
	now := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	u := func(minor int64) money.Money { return money.New(minor, "USD") }
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(6000_00)},
		domain.Account{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: u(2000_00), APY: 4.5},
		domain.Account{ID: "card", Name: "Visa", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-1200_00), MinPayment: u(50_00), InterestRateAPR: domain.APR(21.0), DueDayOfMonth: 20},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g-trip", Name: "Trip", OwnerID: domain.GroupOwnerID, TargetAmount: u(3000_00), CurrentAmount: u(500_00)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "in-4", AccountID: "chk", Date: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Amount: u(4000_00), Cleared: true},
		domain.Transaction{ID: "out-4", AccountID: "chk", Date: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), Amount: u(-1500_00), Cleared: true},
		domain.Transaction{ID: "in-5", AccountID: "chk", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Amount: u(4000_00), Cleared: true},
		domain.Transaction{ID: "out-5", AccountID: "chk", Date: time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), Amount: u(-1500_00), Cleared: true},
		domain.Transaction{ID: "in-6", AccountID: "chk", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Amount: u(4000_00), Cleared: true},
		domain.Transaction{ID: "out-6", AccountID: "chk", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Amount: u(-1500_00), Cleared: true},
	)

	// 1. CheckCachedDeps verifies every table read inside cachedBook is declared.
	first, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (allocBase, error) {
		b, err := cachedBook(r, now)
		if err != nil {
			return allocBase{}, err
		}
		return *b.cached, nil
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps miss: %v", err)
	}
	if len(calls) != 1 || calls[0].Name != "allocation.base" || calls[0].Hit || len(calls[0].Missing) != 0 {
		t.Fatalf("unexpected miss calls: %+v", calls)
	}

	// 2. Warm hit returns a detached copy.
	second, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (allocBase, error) {
		b, err := cachedBook(r, now)
		if err != nil {
			return allocBase{}, err
		}
		return *b.cached, nil
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps hit: %v", err)
	}
	if len(calls) != 1 || !calls[0].Hit {
		t.Fatalf("expected cache hit, got %+v", calls)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("cached base differs from fresh build")
	}
	second.accounts[0].Name = "mutated"

	api := New(f.Kernel)
	clean, err := api.Plan(t.Context(), Ask{UseAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	if clean.Source == nil || clean.Source.Name == "mutated" {
		t.Fatalf("mutating returned base polluted cache: %+v", clean.Source)
	}

	// 3. Mutation invalidates the cache, and Undo restores the prior answer.
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.spend", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "big-spend", AccountID: "chk", Date: now, Amount: u(-3000_00), Cleared: true,
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	afterSpend, err := api.Plan(t.Context(), Ask{UseAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	if afterSpend.Available == clean.Available {
		t.Fatalf("cache did not notice new transaction: available stayed %+v", clean.Available)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	afterUndo, err := api.Plan(t.Context(), Ask{UseAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterUndo, clean) {
		t.Fatalf("cache did not restore after undo")
	}

	// 4. Changing member/role updates CanEdit without reusing another actor's entry.
	f.Identity.Become(domain.RoleViewer)
	viewerPlan, err := api.Plan(t.Context(), Ask{UseAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	if viewerPlan.CanEdit || viewerPlan.CanShare {
		t.Fatalf("viewer should have CanEdit=false CanShare=false")
	}
	if !clean.CanEdit {
		t.Fatalf("owner should have CanEdit=true")
	}
}
