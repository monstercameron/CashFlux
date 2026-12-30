// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Law 1 (devices): Two devices making disjoint edits and syncing in opposite orders arrive at
// identical Accounts.Page figures on both devices.
func TestTwoDevicesOrderChangesNoAccountsFigure(t *testing.T) {
	run := func(order []int) accounts.Page {
		var out accounts.Page
		homeStory(t, "order", 2, func(r *homeRun) {
			r.meet(0, 1)
			r.day = 2
			r.must(0, "dev0 adds account", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Accounts.Add(ctx, accounts.Draft{
					ID: "sav-a", Details: accountedit.Details{Name: "Sav A", Type: domain.TypeSavings, OwnerID: domain.GroupOwnerID, Currency: "USD"},
					Start: &accounts.Start{Amount: money.New(400_00, "USD"), Now: true},
				})
			})
			r.must(1, "dev1 adds account", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Accounts.Add(ctx, accounts.Draft{
					ID: "sav-b", Details: accountedit.Details{Name: "Sav B", Type: domain.TypeSavings, OwnerID: domain.GroupOwnerID, Currency: "USD"},
					Start: &accounts.Start{Amount: money.New(600_00, "USD"), Now: true},
				})
			})
			r.must(0, "dev0 buys", homeBuy("b0", "spare", "USD", "c3", 12_34, r.first))
			r.must(1, "dev1 buys", homeBuy("b1", "spare", "USD", "c3", 56_78, r.first))
			r.meet(order...)
			r.meet(order...)
			p0, err := r.devs[0].host.Accounts.Page(t.Context(), accounts.View{By: accounts.ByKind})
			if err != nil {
				t.Fatal(err)
			}
			p1, err := r.devs[1].host.Accounts.Page(t.Context(), accounts.View{By: accounts.ByKind})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p0, p1) {
				t.Fatalf("devices disagree after sync %v:\ndev0=%+v\ndev1=%+v", order, p0.Opening, p1.Opening)
			}
			out = p0
		})
		return out
	}
	ab := run([]int{0, 1})
	ba := run([]int{1, 0})
	if !reflect.DeepEqual(ab.Opening, ba.Opening) || !reflect.DeepEqual(ab.Own, ba.Own) || !reflect.DeepEqual(ab.Owe, ba.Owe) {
		t.Fatalf("sync order changed Accounts.Page:\n0->1=%+v\n1->0=%+v", ab.Opening, ba.Opening)
	}
}
