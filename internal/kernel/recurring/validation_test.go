// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestCannotPayADebtFromItself(t *testing.T) {
	f, api := setup(t)
	card := creditCard("visa", "Visa", "USD", -50000, 5000, 20)
	kerneltest.Seed(t, f, kernel.Accounts, card)
	payVisa := called("payvisa", "Pay Visa", usd(-3000), day(3, 15))
	payVisa.AccountID = "chk"
	payVisa.PaysAccountID = "visa"
	visaBill := called("visabill", "Visa Bill", usd(-3000), day(3, 15))
	visaBill.AccountID = ""
	visaBill.PaysAccountID = "visa"
	kerneltest.Seed(t, f, kernel.Recurring, payVisa, visaBill)

	before := f.Store.Dump()
	_, err := api.Pay(t.Context(), Payment{ID: "payvisa", Due: day(3, 15), AccountID: "visa"})
	wantCode(t, err, ProblemAccount)
	_, err = api.UseCard(t.Context(), "visabill", "visa")
	wantCode(t, err, ProblemAccount)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused self-paying debt bill changed the store")
	}
}

func TestMarkPaidRefusesInvalidTargetsAndDates(t *testing.T) {
	paused := bill("paused", day(3, 15))
	paused.Paused = true
	f, api := setup(t, bill("gym", day(3, 15)), paused)
	arch := creditCard("arch", "Archived Card", "USD", -10000, 2500, 15)
	arch.Archived = true
	noMin := creditCard("nomin", "No Min Card", "USD", -10000, 0, 15)
	kerneltest.Seed(t, f, kernel.Accounts, arch, noMin)

	before := f.Store.Dump()
	cases := []struct {
		name   string
		billID string
		due    time.Time
		code   string
	}{
		{"checking account", "chk", day(3, 15), ProblemAccount},
		{"archived card", "arch", day(3, 15), ProblemAccount},
		{"card without min payment", "nomin", day(3, 15), ProblemAccount},
		{"paused bill", bills.RecurringBill("paused"), day(3, 15), ProblemPaused},
		{"non-due date", bills.RecurringBill("gym"), day(3, 16), ProblemNotDue},
		{"zero time", bills.RecurringBill("gym"), time.Time{}, ProblemNoDate},
		{"year 0001", bills.RecurringBill("gym"), time.Date(1, 1, 2, 0, 0, 0, 0, time.UTC), kernel.ProblemDay},
		{"year 9999", bills.RecurringBill("gym"), time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), kernel.ProblemDay},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := api.MarkPaid(t.Context(), tc.billID, tc.due)
			wantCode(t, err, tc.code)
		})
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused MarkPaid changed the store")
	}
}

func TestAddAndPayRefuseNonSpendableAccountAndConflictingAuto(t *testing.T) {
	f, api := setup(t)
	house := domain.Account{
		ID: "house", Name: "House", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeProperty,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(30000000),
	}
	kerneltest.Seed(t, f, kernel.Accounts, house)
	onHouse := called("onhouse", "On House", usd(-1000), day(3, 15))
	onHouse.AccountID = "house"
	kerneltest.Seed(t, f, kernel.Recurring, onHouse)

	before := f.Store.Dump()
	d := draft("badacct")
	d.AccountID = "house"
	_, err := api.Add(t.Context(), d)
	wantCode(t, err, ProblemAccount)

	dLoan := draft("badloan")
	dLoan.AccountID = "car"
	_, err = api.Add(t.Context(), dLoan)
	wantCode(t, err, ProblemAccount)

	_, err = api.Pay(t.Context(), Payment{ID: "onhouse", Due: day(3, 15), AccountID: "house"})
	wantCode(t, err, ProblemAccount)

	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused non-spendable account changed the store")
	}

	both := draft("both")
	both.PostsItself = true
	both.PaidByBiller = true
	if _, err := api.Add(t.Context(), both); err != nil {
		t.Fatalf("Add with PostsItself && PaidByBiller: %v", err)
	}
	item, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
		return kernel.Require(r, kernel.Recurring, "both")
	})
	if err != nil {
		t.Fatalf("get both: err=%v", err)
	}
	if !item.Autopost || item.Autopay {
		t.Errorf("got Autopost=%v Autopay=%v, want Autopost=true Autopay=false", item.Autopost, item.Autopay)
	}
	inc := draft("incauto")
	inc.Amount = usd(50000)
	inc.PaidByBiller = true
	if _, err := api.Add(t.Context(), inc); err != nil {
		t.Fatalf("Add income with PaidByBiller: %v", err)
	}
	incItem, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
		return kernel.Require(r, kernel.Recurring, "incauto")
	})
	if err != nil {
		t.Fatalf("get incauto: %v", err)
	}
	if incItem.Autopay {
		t.Errorf("income stored Autopay=true, want false")
	}
}

func TestSkipRefusesPaidDebtAndArchivedDebt(t *testing.T) {
	f, api := setup(t)
	mustDo(t, f, func(tx *kernel.Tx) error {
		car, err := kernel.Require(tx, kernel.Accounts, "car")
		if err != nil {
			return err
		}
		car.DueDayOfMonth = 15
		return kernel.Put(tx, kernel.Accounts, car)
	})
	archLoan := domain.Account{
		ID: "archloan", Name: "Old Loan", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeLoan,
		LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Archived: true, OpeningBalance: usd(-50000),
	}
	kerneltest.Seed(t, f, kernel.Accounts, archLoan)
	carBill := called("carbill", "Car Bill", usd(-48000), day(3, 15))
	carBill.AccountID = "chk"
	carBill.PaysAccountID = "car"
	archBill := called("archbill", "Old Loan Bill", usd(-3000), day(3, 15))
	archBill.AccountID = "chk"
	archBill.PaysAccountID = "archloan"
	kerneltest.Seed(t, f, kernel.Recurring, carBill, archBill)
	out := domain.Transaction{ID: "t-out", AccountID: "chk", Date: day(3, 15), Amount: usd(-48000), TransferAccountID: "car", TransferGroupID: "g1"}
	in := domain.Transaction{ID: "t-in", AccountID: "car", Date: day(3, 15), Amount: usd(48000), TransferAccountID: "chk", TransferGroupID: "g1"}
	kerneltest.Seed(t, f, kernel.Transactions, out, in)

	before := f.Store.Dump()
	_, err := api.Skip(t.Context(), "carbill", day(3, 15))
	wantCode(t, err, ProblemNotDue)
	_, err = api.Skip(t.Context(), "archbill", day(3, 15))
	wantCode(t, err, ProblemAccount)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused Skip changed the store")
	}
}
