// SPDX-License-Identifier: MIT

package syncengine

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// loanBill is a household with a loan that nothing was booked on, and a bill that may pay it.
func loanBill(hasLoan bool, pays string) store.Dataset {
	ds := household()
	if hasLoan {
		loan := accountOf("car")
		loan.Class, loan.Type = domain.ClassLiability, domain.TypeLoan
		ds.Accounts = append(ds.Accounts, loan)
	}
	ds.Recurring = []domain.Recurring{{ID: "bill", Label: "Car payment", Amount: money.New(-70000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), AccountID: "checking", PaysAccountID: pays}}
	return ds
}

// One device deleted a loan while another one linked a bill to it. Whichever way they are put together, no
// bill points to a loan that is not there, and the bill itself stays.
func TestABillNeverPaysALoanThatIsGone(t *testing.T) {
	base, linked, deleted := loanBill(true, ""), loanBill(true, "car"), loanBill(false, "")
	for _, side := range []struct {
		name          string
		local, server store.Dataset
		waiting       []store.RecordChange
	}{
		{"the link is on this device", linked, deleted, changesBetween(t, base, linked)},
		{"the deletion is on this device", deleted, linked, changesBetween(t, base, deleted)},
	} {
		for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
			t.Run(side.name+", prefer "+string(prefer), func(t *testing.T) {
				merged, _, err := MergeDatasets(raw2JSON(t, side.local), raw2JSON(t, side.server), side.waiting, nil, prefer)
				if err != nil {
					t.Fatal(err)
				}
				ds, err := store.Import(merged)
				if err != nil {
					t.Fatal(err)
				}
				if len(ds.Recurring) != 1 {
					t.Fatalf("%d bills", len(ds.Recurring))
				}
				_, there := domain.AccountByID(ds.Accounts, "car")
				if bill := ds.Recurring[0]; bill.PaysAccountID != "" && !there {
					t.Errorf("the bill pays %q, which is gone", bill.PaysAccountID)
				}
			})
		}
	}
}

func TestRepairingABillIsInTheHistoryOnce(t *testing.T) {
	ds := loanBill(false, "car")
	changes, err := repairBillDebts(&ds)
	if err != nil || len(changes) != 2 || ds.Recurring[0].PaysAccountID != "" || ds.Recurring[0].Amount.Amount != -70000 {
		t.Fatalf("%d changes, %+v, %v", len(changes), ds.Recurring, err)
	}
	if !slices.ContainsFunc(ds.AuditEntries, func(e auditlog.Entry) bool { return e.Command == repairCommand && e.EntityID == "bill" }) {
		t.Errorf("no entry: %+v", ds.AuditEntries)
	}
	if again, err := repairBillDebts(&ds); err != nil || len(again) != 0 {
		t.Errorf("repaired again: %d, %v", len(again), err)
	}
	fine := loanBill(true, "car")
	if changes, err := repairBillDebts(&fine); err != nil || len(changes) != 0 || fine.Recurring[0].PaysAccountID != "car" {
		t.Errorf("a good link was changed: %+v, %v", fine.Recurring, err)
	}
	if back, err := store.Import(raw2JSON(t, fine)); err != nil || back.Recurring[0].PaysAccountID != "car" {
		t.Errorf("a file keeps %+v, %v", back.Recurring, err)
	}
	if !changesTouchBillDebts([]store.RecordChange{{Table: accountTable, ID: "car"}}) || changesTouchBillDebts([]store.RecordChange{{Table: transactionTable, ID: "t"}}) {
		t.Error("a deleted account has to be looked at, and a payment has not")
	}
}
