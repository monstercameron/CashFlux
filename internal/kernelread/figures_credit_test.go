// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestCreditOnTimeFormulasMatchCreditPage verifies that credit_ontime_score and
// credit_ontime_weight see linked refunds and due dates marked as paid in Bills,
// without mistaking a late payment (which settles the bill) for an on-time one (#735).
func TestCreditOnTimeFormulasMatchCreditPage(t *testing.T) {
	on := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	today := on(2026, time.July, 10)

	f := kerneltest.New(t)
	f.Clock.Set(on(2026, time.July, 10).Add(12 * time.Hour))
	card := domain.Account{
		ID: "card", Name: "Rewards Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", OpeningBalance: usd(-500_00), CreditLimit: usd(5000_00),
		DueDayOfMonth: 15, MinPayment: usd(50_00),
	}
	checking := domain.Account{
		ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: usd(5000_00),
	}
	kerneltest.Seed(t, f, kernel.Accounts, card, checking)
	// April 15: marked paid via its recurring item in Bills.
	// May 15: credit from a different payee string, linked to January purchase as a refund -> missed.
	// June 15: payment booked June 25 (10 days after due, past the 5-day grace) -> missed, though bill is settled.
	item := domain.Recurring{
		ID: "card-pay", Label: "Rewards Card payment", AccountID: "checking",
		Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: on(2026, time.April, 15),
	}
	kerneltest.Seed(t, f, kernel.Recurring, item)
	buy := domain.Transaction{ID: "buy", AccountID: "card", Date: on(2026, time.January, 5), Payee: "AMZN Mktp US*1234", Amount: usd(-100_00)}
	refund := domain.Transaction{ID: "ref", AccountID: "card", Date: on(2026, time.May, 14), Payee: "Refund Dept", Amount: usd(50_00)}
	latePay := domain.Transaction{ID: "late", AccountID: "card", TransferAccountID: "checking", TransferGroupID: "late", Date: on(2026, time.June, 25), Amount: usd(50_00)}
	lateOut := domain.Transaction{ID: "late-out", AccountID: "checking", TransferAccountID: "card", TransferGroupID: "late", Date: on(2026, time.June, 25), Amount: usd(-50_00)}
	kerneltest.Seed(t, f, kernel.Transactions, buy, refund, latePay, lateOut)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink("buy", "ref", on(2026, time.May, 14)))
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:card-pay|2026-04-15":1}`)

	page, err := credit.New(f.Kernel).Page(t.Context(), credit.View{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Payments.Paid != 1 || page.Payments.Judged != 5 || page.Payments.Unsure != 0 {
		t.Fatalf("credit page = %d/%d (unsure %d), want 1/5 (unsure 0)", page.Payments.Paid, page.Payments.Judged, page.Payments.Unsure)
	}

	h := read(t, f, func(r kernel.Reader) (*figures.Household, error) {
		return kernelread.Figures(r, figures.MonthOf(today), "")
	})
	score, err := h.Value("credit_ontime_score")
	if err != nil {
		t.Fatal(err)
	}
	if got := score.String(); got != "33" {
		t.Errorf("credit_ontime_score = %s, want 33 (1 of 3 paid: April marked in Bills, May linked refund, June paid 10 days late)", got)
	}
	weight, err := h.Value("credit_ontime_weight")
	if err != nil {
		t.Fatal(err)
	}
	if weight.String() == "0" {
		t.Errorf("credit_ontime_weight = %s, want non-zero", weight.String())
	}
}
