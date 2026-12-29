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
)

func homeGroup(id, name string, members ...string) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		return h.Accounts.AddGroup(ctx, accounts.GroupDraft{ID: id, Name: name, AccountIDs: members})
	}
}

// Two devices each make a group with the same account before they meet. It stood in both, so the page listed it twice and
// each device could count it elsewhere. It is in one of them afterwards, the same on every device, and both groups and
// all other accounts in them stay.
func TestAnAccountIsInOneGroupAfterTwoDevicesMadeOne(t *testing.T) {
	for _, asks := range []bool{false, true} {
		for _, order := range [][]int{{0, 1, 2}, {1, 0, 2}, {2, 1, 0}} {
			homeStory(t, fmt.Sprintf("asks %v, %v", asks, order), 3, func(r *homeRun) {
				r.must(0, "a group", homeGroup("ga", "Holidays", "spare", "chk"))
				r.must(1, "a group", homeGroup("gb", "Reserve", "spare", "sav"))
				if asks {
					r.must(0, "renames", homeCategory("Food"))
					r.must(1, "renames", homeCategory("Eating"))
				}
				if asked := r.meet(order...); asked != asks {
					t.Fatalf("somebody was asked: %v", asked)
				}
				for i, d := range r.devs {
					in, all := []string{}, []string{}
					for _, g := range d.data().AccountGroups {
						if g.ID != "ga" && g.ID != "gb" {
							continue
						}
						all = append(all, g.AccountIDs...)
						if g.HasAccount("spare") {
							in = append(in, g.ID)
						}
					}
					slices.Sort(all)
					if !slices.Equal(in, []string{"ga"}) || !slices.Equal(all, []string{"chk", "sav", "spare"}) {
						r.t.Errorf("device %c has the account in %v, and the groups hold %v", 'a'+i, in, all)
					}
				}
				// Whoever wants it in the other group moves it there, and it stays there.
				r.must(1, "moves it", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
					form, err := h.Accounts.GroupForm(ctx, "gb")
					if err != nil {
						return kernel.Receipt{}, err
					}
					form.AccountIDs = append(form.AccountIDs, "spare")
					return h.Accounts.EditGroup(ctx, form.GroupEdit)
				})
				r.meet()
				for i, d := range r.devs {
					if at := slices.IndexFunc(d.data().AccountGroups, func(g domain.AccountGroup) bool { return g.HasAccount("spare") }); at < 0 || d.data().AccountGroups[at].ID != "gb" {
						r.t.Errorf("device %c does not have it in the group it was moved to", 'a'+i)
					}
				}
			})
		}
	}
}
