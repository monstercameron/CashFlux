// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSplitAfterMemberRemovedStaysSavable(t *testing.T) {
	r := newTxnRun(t, 5, 1, map[string]int{})
	api := r.h.Transactions
	fifty := money.New(5_000, "USD")
	_, err := api.Add(r.ctx, transactions.Draft{ID: "past", AccountID: "chk", Amount: &fifty, Payee: "Market", CategoryID: "c-food", MemberIDs: []string{"m1"}, Day: r.h.Kernel.Today()})
	r.ok(err)
	sf, err := api.SplitForm(r.ctx, "past")
	r.ok(err)
	sf.Lines = []transactions.SplitLine{
		{ID: "0", CategoryID: "c-food", Amount: new(money.New(3_000, "USD"))},
		{ID: "1", CategoryID: "c-fun", MemberID: "ben", Amount: new(money.New(2_000, "USD"))},
	}
	_, err = api.Split(r.ctx, sf.Split)
	r.ok(err)
	_, err = api.Add(r.ctx, transactions.Draft{ID: "new", AccountID: "chk", Amount: &fifty, Payee: "Market", CategoryID: "c-food", Day: r.h.Kernel.Today()})
	r.ok(err)
	_, err = r.h.Household.RemovePerson(r.ctx, "ben", "")
	r.ok(err)
	for _, id := range []string{"new", "past"} {
		next, err := api.SplitForm(r.ctx, id)
		r.ok(err)
		_, err = api.Split(r.ctx, next.Split)
		if err != nil {
			t.Errorf("%s, saved as the form came: %v", id, err)
		}
		var found domain.Transaction
		for _, tx := range r.txns() {
			if tx.ID == id {
				found = tx
			}
		}
		if len(found.Splits) < 2 || found.Splits[1].MemberID != domain.GroupOwnerID {
			t.Errorf("%s splits = %+v, want second member %q", id, found.Splits, domain.GroupOwnerID)
		}
	}
}
