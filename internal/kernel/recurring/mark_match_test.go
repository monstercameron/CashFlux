// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMatchMarkedSpreadRejectsUncategorizedWrongCategoryAndCardCharges(t *testing.T) {
	t.Run("uncategorized spread bill ignores unrelated uncategorized expense", func(t *testing.T) {
		tax := domain.Recurring{
			ID: "tax", Label: "Property Tax", Amount: usd(-600_00),
			Cadence: domain.CadenceYearly, NextDue: day(3, 28),
			AccountID: "chk", SmoothIntoBudgets: true, CreatedAt: day(1, 2),
		}
		f, api := setup(t, tax)
		arrive(t, f, "bike", day(3, 5), "Local Bike Shop", -600_00)
		if _, err := api.MarkPaid(t.Context(), "recurring:tax", day(3, 28)); err != nil {
			t.Fatal(err)
		}
		if got := links(t, f); got["tax|2026-03-28"] != "" {
			t.Fatalf("uncategorized bike shop matched tax: %v", got)
		}
	})

	t.Run("different category never matches marked spread bill", func(t *testing.T) {
		f, api := setup(t, domain.Recurring{
			ID: "ins", Label: "Home Insurance", Amount: usd(-600_00),
			Cadence: domain.CadenceYearly, NextDue: day(3, 28),
			AccountID: "chk", CategoryID: "home", SmoothIntoBudgets: true, CreatedAt: day(1, 2),
		})
		mustDo(t, f, func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense})
		})
		mustDo(t, f, func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "flight", AccountID: "chk", Date: day(3, 5), Payee: "Allied Mutual",
				CategoryID: "travel", Amount: usd(-600_00),
			})
		})
		if _, err := api.MarkPaid(t.Context(), "recurring:ins", day(3, 28)); err != nil {
			t.Fatal(err)
		}
		if got := links(t, f); got["ins|2026-03-28"] != "" {
			t.Fatalf("different-category expense matched insurance: %v", got)
		}
	})

	t.Run("charge on debt account never matches marked spread debt bill", func(t *testing.T) {
		f, api := setup(t, domain.Recurring{
			ID: "annual-debt", Label: "Annual Card Payment", Amount: usd(-600_00),
			Cadence: domain.CadenceYearly, NextDue: day(3, 28),
			AccountID: "chk", CategoryID: "debt", PaysAccountID: "card",
			SmoothIntoBudgets: true, CreatedAt: day(1, 2),
		})
		mustDo(t, f, func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "debt", Name: "Debt", Kind: domain.KindExpense}); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Accounts, domain.Account{
				ID: "card", Name: "Sapphire", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
				LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Currency: "USD", OpeningBalance: money.New(-1000_00, "USD"), BalanceAsOf: day(1, 1),
			})
		})
		mustDo(t, f, func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "card-charge", AccountID: "card", Date: day(3, 10), Payee: "Interest Charge",
				CategoryID: "debt", Amount: usd(-600_00),
			})
		})
		if _, err := api.MarkPaid(t.Context(), "recurring:annual-debt", day(3, 28)); err != nil {
			t.Fatal(err)
		}
		if got := links(t, f); got["annual-debt|2026-03-28"] != "" {
			t.Fatalf("charge on debt card matched spread debt bill: %v", got)
		}
	})

	t.Run("interest charge on another card never matches marked spread debt bill", func(t *testing.T) {
		f, api := setup(t, domain.Recurring{
			ID: "annual-debt", Label: "Annual Card Payment", Amount: usd(-600_00),
			Cadence: domain.CadenceYearly, NextDue: day(3, 28),
			AccountID: "chk", CategoryID: "debt", PaysAccountID: "card",
			SmoothIntoBudgets: true, CreatedAt: day(1, 2),
		})
		mustDo(t, f, func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "debt", Name: "Debt", Kind: domain.KindExpense}); err != nil {
				return err
			}
			for _, id := range []string{"card", "other-card"} {
				if err := kernel.Put(tx, kernel.Accounts, domain.Account{
					ID: id, Name: id, Type: domain.TypeCreditCard, Class: domain.ClassLiability,
					LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Currency: "USD", OpeningBalance: money.New(-1000_00, "USD"), BalanceAsOf: day(1, 1),
				}); err != nil {
					return err
				}
			}
			return nil
		})
		mustDo(t, f, func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "other-fee", AccountID: "other-card", Date: day(3, 10), Payee: "Late fee",
				CategoryID: "debt", Amount: usd(-600_00),
			})
		})
		if _, err := api.MarkPaid(t.Context(), "recurring:annual-debt", day(3, 28)); err != nil {
			t.Fatal(err)
		}
		if got := links(t, f); got["annual-debt|2026-03-28"] != "" {
			t.Fatalf("fee on other card matched spread debt bill: %v", got)
		}
	})

	t.Run("same category spread bill matches within window of moved date", func(t *testing.T) {
		ins := domain.Recurring{
			ID: "ins", Label: "Home Insurance", Amount: usd(-600_00),
			Cadence: domain.CadenceYearly, NextDue: day(3, 28),
			AccountID: "chk", CategoryID: "home", SmoothIntoBudgets: true, CreatedAt: day(1, 2),
		}
		f, api := setup(t, ins)
		mustDo(t, f, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
		})
		if _, err := api.Move(t.Context(), "ins", day(3, 28), day(4, 20)); err != nil {
			t.Fatal(err)
		}
		// May 25 is 35 days after moved date Apr 20 (within ±45), 58 days after scheduled Mar 28 (outside ±45).
		mustDo(t, f, func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "allied", AccountID: "chk", Date: day(5, 25), Payee: "Allied Mutual",
				CategoryID: "home", Amount: usd(-600_00),
			})
		})
		if _, err := api.MarkPaid(t.Context(), "recurring:ins", day(3, 28)); err != nil {
			t.Fatal(err)
		}
		if got := links(t, f); got["ins|2026-03-28"] != "allied" {
			t.Fatalf("same-category expense within moved window did not match: %v", got)
		}
	})
}
