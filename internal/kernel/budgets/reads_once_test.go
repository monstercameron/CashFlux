// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Every visit copied all payments of ten years three times: for the budgets, for their bills, and for what is saved.
func TestThePageCopiesThePaymentsOnce(t *testing.T) {
	f, api := lived(t)
	const many = 4_000
	payments := make([]domain.Transaction, many)
	for i := range payments {
		payments[i] = domain.Transaction{ID: fmt.Sprintf("old-%05d", i), AccountID: "checking", Payee: "Shop", Date: time.Date(2015, 1, 1+i/2, 0, 0, 0, 0, time.UTC), Amount: usd(-1_00)}
	}
	kerneltest.Seed(t, f, kernel.Transactions, payments...)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", AccountID: "checking", Amount: usd(-30_00), Cadence: domain.CadenceMonthly, NextDue: f.Today().AddDate(0, 0, 3)})
	quiet, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}
	api = budgets.New(quiet)
	view := monthView(time.March, "")
	page(t, api, view)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	page(t, api, view)
	runtime.ReadMemStats(&after)
	one := many * uint64(reflect.TypeFor[domain.Transaction]().Size())
	if copied := float64(after.TotalAlloc-before.TotalAlloc) / float64(one); copied > 1.9 {
		t.Errorf("a visit takes %.1f times the room of all payments, want little more than one copy", copied)
	}
}
