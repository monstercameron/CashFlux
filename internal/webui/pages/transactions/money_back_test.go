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
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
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

	t.Run("a category for money back marks it and asks for the purchase", func(t *testing.T) {
		app := household(t)
		s := real(t, app, "/transactions?open=new")
		s.WaitFor("the form", func() bool { return len(s.QueryAll("[role=dialog] input")) > 1 })
		s.Fill("Amount", "12.00")
		s.Press("radio", "Came in")
		s.Fill("From whom", "Corner Shop")
		choose(s, "Category", "Groceries (refund)")
		s.WaitFor("what it counts as", has(s, "Counts as money back on this day"))
		press(t, s, "Add transaction")
		s.WaitFor("the question for the purchase", has(s, "What does it belong to?"))
		if got := byPayee(t, app, "Corner Shop"); !got.MoneyBack || got.CategoryID != "food" {
			t.Fatalf("saved is %+v, want money back for food", got)
		}
	})

	t.Run("switched off it is income, and the form says so", func(t *testing.T) {
		app := household(t)
		s := real(t, app, "/transactions?open=new")
		s.WaitFor("the form", func() bool { return len(s.QueryAll("[role=dialog] input")) > 1 })
		s.Fill("Amount", "12.00")
		s.Press("radio", "Came in")
		s.Fill("From whom", "Corner Shop")
		choose(s, "Category", "Groceries (refund)")
		s.WaitFor("what it counts as", has(s, "Counts as money back on this day"))
		s.Press("switch", "Money back")
		s.WaitFor("that it is income", has(s, "This counts as income."))
		press(t, s, "Add transaction")
		s.WaitFor("the message", has(s, "Transaction added"))
		if got := byPayee(t, app, "Corner Shop"); got.MoneyBack || got.CategoryID != "food" {
			t.Fatalf("saved is %+v, want income under food", got)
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
		if strings.Contains(s.Text(), "Bills, debts and purchases that match this payment appear here.") {
			t.Error("money-back empty view must not also show payment link.none.text")
		}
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

	t.Run("Nothing fits on payment explains what appears in Link drawer", func(t *testing.T) {
		app := household(t)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
			ID: "mystery-out", AccountID: "checking", CategoryID: "food",
			Date:  time.Date(2026, time.December, 18, 0, 0, 0, 0, time.UTC),
			Payee: "Unmatched Shop", Desc: "Unmatched Shop",
			Amount: money.New(-25_00, "USD"), Reviewed: true,
		})
		s := real(t, app, "/transactions?link=mystery-out")
		s.WaitFor("payment nothing fits explanation", has(s, "Nothing fits", "Bills, debts and purchases that match this payment appear here."))
	})

	t.Run("income from a known spending payee can still pick Other income", func(t *testing.T) {
		app := household(t)
		kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "other-in", Name: "Other income", Kind: domain.KindIncome})
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
			ID: "prior-coffee", AccountID: "checking", CategoryID: "food",
			Date:  time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC),
			Payee: "Blue Bottle Coffee", Desc: "Blue Bottle Coffee",
			Amount: money.New(-6_00, "USD"), Reviewed: true,
		})
		s := real(t, app, "/transactions?open=new")
		s.WaitFor("the form", func() bool { return len(s.QueryAll("[role=dialog] input")) > 1 })
		s.Fill("Amount", "111.00")
		s.Press("radio", "Came in")
		s.WaitFor("from whom", has(s, "From whom"))
		typeInto(s, "From whom", "Blue Bottle Coffee")
		s.WaitFor("money back auto-enabled", func() bool {
			sw := s.Find("switch", "Money back")
			if sw == nil {
				return false
			}
			v, _ := sw.Attr("aria-checked")
			return v == "true"
		})
		choose(s, "Category", "Other income")
		s.WaitFor("money back switched off", func() bool {
			sw := s.Find("switch", "Money back")
			if sw == nil {
				return false
			}
			v, _ := sw.Attr("aria-checked")
			return v == "false"
		})
		press(t, s, "Add transaction")
		s.WaitFor("the message", has(s, "Transaction added"))
		got := byPayee(t, app, "Blue Bottle Coffee")
		if got.ID == "prior-coffee" {
			all := kerneltest.All(t, app.Fixture, kernel.Transactions)
			i := slices.IndexFunc(all, func(tx domain.Transaction) bool { return tx.ID != "prior-coffee" && tx.Payee == "Blue Bottle Coffee" })
			if i < 0 {
				t.Fatalf("new Blue Bottle Coffee transaction not found in %+v", all)
			}
			got = all[i]
		}
		if got.MoneyBack || got.CategoryID != "other-in" || got.Amount.Amount != 111_00 {
			t.Fatalf("saved txn = MoneyBack:%v CategoryID:%q Amount:%v, want false / other-in / 11100", got.MoneyBack, got.CategoryID, got.Amount)
		}
	})
}

func byPayee(t *testing.T, app *webuitest.App, payee string) domain.Transaction {
	t.Helper()
	all := kerneltest.All(t, app.Fixture, kernel.Transactions)
	i := slices.IndexFunc(all, func(tx domain.Transaction) bool { return tx.Payee == payee })
	if i < 0 {
		t.Fatalf("nothing from %s in %+v", payee, all)
	}
	return all[i]
}
