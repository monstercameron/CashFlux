// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func homeFinish(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
	b, err := h.Accounts.Balance(ctx, "chk")
	if err != nil {
		return kernel.Receipt{}, err
	}
	st := accounts.Statement{Day: h.Kernel.Today(), Balance: &b.Now}
	rec, err := h.Accounts.Reconciliation(ctx, "chk", &st)
	if err != nil {
		return kernel.Receipt{}, err
	}
	f := accounts.Finish{Statement: st}
	if !rec.Difference.IsZero() {
		f.Accepted = &rec.Difference
	}
	out, err := h.Accounts.FinishReconciliation(ctx, "chk", f)
	return out.Receipt, err
}

func homeCategory(name string) homeDo {
	return homeTalk("test.rename", func(tx *kernel.Tx) error {
		c, err := kernel.Require(tx, kernel.Categories, "c1")
		if err != nil {
			return err
		}
		c.Name = name
		return kernel.Put(tx, kernel.Categories, c)
	})
}

// One device matches an account with a statement. Another one, which has not heard of it, changes or removes an entry
// that was ticked. The match is open again on every device, as it is when one device does both, the form has what was
// typed, and every device says which statement it is.
func TestAStatementIsOpenAgainWhenAnotherDeviceChangedItsEntry(t *testing.T) {
	changes := map[string]homeDo{
		"removed": homeRemove("x00003"),
		"changed": homeEdit("x00003", func(d *transactions.Draft) { d.Amount = homeAmount(77_00, "USD") }),
	}
	for what, change := range changes {
		for _, asks := range []bool{false, true} {
			for _, order := range [][]int{{0, 1, 2}, {1, 0, 2}} {
				homeStory(t, fmt.Sprintf("%s, asks %v, %c first", what, asks, 'a'+order[0]), 3, func(r *homeRun) {
					r.must(0, "ticks", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
						return h.Accounts.SetCleared(ctx, "chk", true, "x00000", "x00001", "x00002", "x00003", "x00004", "x00005")
					})
					r.meet()
					r.must(0, "matches the statement", homeFinish)
					r.must(1, what, change)
					if asks {
						r.must(0, "renames", homeCategory("Food"))
						r.must(1, "renames", homeCategory("Eating"))
					}
					day := r.devs[0].host.Kernel.Today()
					if asked := r.meet(order...); asked != asks {
						t.Fatalf("somebody was asked: %v", asked)
					}
					for i, d := range r.devs {
						ds := d.data()
						if a, _ := domain.AccountByID(ds.Accounts, "chk"); len(a.Reconciliations) > 0 {
							r.t.Errorf("device %c still has the match %+v", 'a'+i, a.Reconciliations)
						}
						form, err := d.host.Accounts.Reconciliation(r.ctx, "chk", nil)
						d.must("form", err)
						if !form.Resumed || !form.Statement.Day.Equal(day) || form.Statement.Balance == nil || *form.Statement.Balance == (money.Money{}) {
							r.t.Errorf("device %c does not have the form as it was: %v %+v", 'a'+i, form.Resumed, form.Statement)
						}
						st, err := d.syncer.SyncStatus(r.ctx)
						d.must("status", err)
						if !slices.ContainsFunc(st.PaidTwice, func(told settings.PaidTwice) bool {
							return told.What == settings.TwiceStatement && told.Name == "Checking" && told.Due.Equal(day)
						}) {
							r.t.Errorf("device %c does not say why: %+v", 'a'+i, st.PaidTwice)
						}
					}
				})
			}
		}
	}
}
