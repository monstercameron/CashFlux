// SPDX-License-Identifier: MIT

//go:build !js

package activity_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A bill that was marked as paid read "Setting added", and its Undo asked whether "Setting added" should go.
func TestAMarkOnABillIsInWords(t *testing.T) {
	f := kerneltest.New(t)
	due := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", Amount: money.New(-45_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: due})
	bills := recurring.New(f.Kernel)
	for _, mark := range []func() (kernel.Receipt, error){
		func() (kernel.Receipt, error) { return bills.MarkPaid(t.Context(), "recurring:gym", due) },
		func() (kernel.Receipt, error) { return bills.Skip(t.Context(), "gym", due.AddDate(0, 1, 0)) },
	} {
		if _, err := mark(); err != nil {
			t.Fatal(err)
		}
	}
	s := open(t, activity.New(f.Kernel), "/activity")
	s.WaitFor("the mark", has(s, "Marked as paid: Gym"))
	s.WaitFor("the payment that is left out", has(s, "Left out once: Gym"))
}
