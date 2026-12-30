// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// alertIDs runs the check that follows every change and returns what Notifications lists after it.
func alertIDs(t *testing.T, n notifications.API) (out []string) {
	t.Helper()
	answered(n.Check(t.Context()))(t)
	for _, group := range answered(n.Alerts(t.Context(), notifications.View{}))(t).Groups {
		for _, entry := range group.Entries {
			for _, a := range entry.Alerts {
				out = append(out, a.ID)
			}
		}
	}
	slices.Sort(out)
	return out
}

// A late payment that is made and taken back is late again on every page, so its alert is there again as well.
func TestUndoBringsTheAlertOfALateBillBack(t *testing.T) {
	marked, moved := 0, 0
	for seed := range uint64(120) {
		f := pressed(t, seed)
		n, bills := notifications.New(f.Kernel), recurring.New(f.Kernel)
		before := alertIDs(t, n)
		settle := func(about string, due recurring.Due, pay func() (kernel.Receipt, error)) {
			t.Helper()
			about = fmt.Sprintf("household %d, %s of %s", seed, about, due.BillID)
			receipt := answered(pay())(t)
			if paid := alertIDs(t, n); slices.Equal(paid, before) {
				t.Errorf("%s: the alerts stay %v", about, before)
			}
			answered(f.Undo(t.Context(), receipt))(t)
			if after := alertIDs(t, n); !slices.Equal(after, before) {
				t.Errorf("%s: after Undo the alerts are %v, before %v", about, after, before)
			}
		}
		for _, due := range lateOnBills(t, f) {
			settle("a mark", due, func() (kernel.Receipt, error) { return bills.MarkPaid(t.Context(), due.BillID, due.Day) })
			marked++
			if debt := paidDebt(due); debt != due.ItemID {
				settle("a transfer", due, func() (kernel.Receipt, error) { return payDebt(t, f, debt, due) })
				moved++
			}
		}
	}
	if marked < 100 || moved < 20 {
		t.Errorf("%d marked and %d paid by a transfer: this tests too little", marked, moved)
	}
}

func payDebt(t *testing.T, f *kerneltest.Fixture, debt string, due recurring.Due) (kernel.Receipt, error) {
	made, err := accounts.New(f.Kernel).Transfer(t.Context(), accounts.Transfer{ID: "paid", FromAccountID: "fund", ToAccountID: debt,
		Amount: answered(due.Amount.AbsChecked())(t), Day: f.Today(), Bill: &accounts.BillDue{ID: due.BillID, Day: due.Day}})
	return made.Receipt, err
}
