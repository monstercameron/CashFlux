// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMoneyBackFormSwitchAndNothingFitsOffer(t *testing.T) {
	t.Run("form switch saves MoneyBack with a spending category", func(t *testing.T) {
		app := household(t)
		s := real(t, app, "/transactions?open=new")
		s.WaitFor("the form", func() bool { return len(s.QueryAll("[role=dialog] input")) > 1 })
		s.Fill("Amount", "35.00")
		s.Press("radio", "Came in")
		s.WaitFor("money back switch", has(s, "Money back"))
		s.Press("switch", "Money back")
		s.Fill("From whom", "Corner Shop")
		choose(s, "Category", "Groceries")
		press(t, s, "Add transaction")
		s.WaitFor("the message", has(s, "Transaction added"))

		txns := kerneltest.All(t, app.Fixture, kernel.Transactions)
		i := slices.IndexFunc(txns, func(tx domain.Transaction) bool { return tx.Payee == "Corner Shop" })
		if i < 0 {
			t.Fatalf("Corner Shop transaction not found in %+v", txns)
		}
		got := txns[i]
		if !got.MoneyBack || got.Amount.Amount != 35_00 || got.CategoryID != "food" {
			t.Fatalf("saved txn = MoneyBack:%v Amount:%d Cat:%q, want true / 3500 / food", got.MoneyBack, got.Amount.Amount, got.CategoryID)
		}
	})

	t.Run("Nothing fits in Link drawer offers Mark as money back with Undo", func(t *testing.T) {
		app := household(t)
		// Seed a positive incoming transaction with no matching purchase to link to.
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
			ID: "mystery-refund", AccountID: "checking", CategoryID: "food",
			Date:  time.Date(2026, time.December, 18, 0, 0, 0, 0, time.UTC),
			Payee: "Warranty Rebate", Desc: "Warranty Rebate",
			Amount: money.New(35_00, "USD"), Reviewed: true,
		})
		s := real(t, app, "/transactions?link=mystery-refund")
		s.WaitFor("nothing fits with offer", has(s, "Nothing fits", "Mark as money back"))
		s.Press("button", "Mark as money back")
		s.WaitFor("marked toast and details", has(s, "Marked as money back", "It counts as money back and lowers spending in its category."))

		txns := kerneltest.All(t, app.Fixture, kernel.Transactions)
		i := slices.IndexFunc(txns, func(tx domain.Transaction) bool { return tx.ID == "mystery-refund" })
		if i < 0 || !txns[i].MoneyBack {
			t.Fatalf("expected mystery-refund MoneyBack=true after button click, got %+v", txns[i])
		}

		s.Press("button", "Undo")
		s.WaitFor("undo clears MoneyBack", func() bool {
			all := kerneltest.All(t, app.Fixture, kernel.Transactions)
			j := slices.IndexFunc(all, func(tx domain.Transaction) bool { return tx.ID == "mystery-refund" })
			return j >= 0 && !all[j].MoneyBack && !strings.Contains(s.Text(), "It counts as money back and lowers spending in its category.")
		})
	})
}
