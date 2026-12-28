// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A loan without a bill of its own was said to be due itself: "Student Loan of $320 was due Dec 5."
func TestAPaymentOnADebtIsNotTheDebt(t *testing.T) {
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Currency: "USD", OpeningBalance: usd(4_000_00)},
		domain.Account{ID: "loan", Name: "Student Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, OwnerID: domain.GroupOwnerID, Currency: "USD",
			OpeningBalance: usd(-9_000_00), MinPayment: usd(320_00), DueDayOfMonth: 5, BalanceAsOf: time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC)})
	for _, month := range []time.Month{time.September, time.October, time.November} { // paid each month until this one
		id, on := "paid"+month.String(), time.Date(2026, month, 5, 0, 0, 0, 0, time.UTC)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: id, AccountID: "loan", TransferAccountID: "checking", TransferGroupID: id, Date: on, Desc: "Payment", Amount: usd(320_00)},
			domain.Transaction{ID: id + "-out", AccountID: "checking", TransferAccountID: "loan", TransferGroupID: id, Date: on, Desc: "Payment", Amount: usd(-320_00)})
	}
	s := open(t, app, "/recurring")
	s.WaitFor("the late payment", has(s, "$320 on Student Loan was due Dec 5."))
	s = open(t, app, "/recurring?open=loan")
	s.WaitFor("it in the drawer", has(s, "At least $320 on Student Loan was due Dec 5."))
}
