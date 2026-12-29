// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/store"
)

func homeSaysHeld(account string, minor int64, day time.Time) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		return h.Accounts.SetBalance(ctx, account, accounts.BalanceUpdate{EntryID: kernel.NewID(), Target: money.New(minor, "USD"), Day: day, Description: "Balance"})
	}
}

func (r *homeRun) saidHolds(where, account string, minor int64, day time.Time) {
	r.t.Helper()
	for i, d := range r.devs {
		ds := d.data()
		a, _ := domain.AccountByID(ds.Accounts, account)
		if held, err := ledger.BalanceThrough(a, ds.Transactions, day); err != nil || held.Amount != minor {
			r.t.Errorf("%s: %s held %v on device %c, want %d, %v", where, account, held, 'a'+i, minor, err)
		}
	}
}

// Two devices each enter something for days before one of which the balance was said. Both made the correction smaller by
// their own entry only. Nobody is asked, both entries stay, and the balance of the day is still the one that was said, also
// after one of the entries is taken back, and in a household whose account does not know of it.
func TestTwoDevicesKeepABalanceThatWasSaid(t *testing.T) {
	for _, order := range homeOrders {
		for _, old := range []bool{false, true} {
			homeStory(t, fmt.Sprint(order, old), max(2, len(order)), func(r *homeRun) {
				said := r.first
				r.must(0, "says the balance", homeSaysHeld("spare", 300_00, said))
				if old {
					r.must(0, "an earlier version", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
						return h.Kernel.Do(ctx, kernel.Command{Name: "test.forget", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
							a, err := kernel.Require(tx, kernel.Accounts, "spare")
							a.SaidBalances = nil
							if err != nil {
								return err
							}
							return kernel.Put(tx, kernel.Accounts, a)
						}})
					})
				}
				r.meet(order...)
				r.meet(order...)
				r.day = 2
				tea := r.must(0, "tea", homeBuy("tea", "spare", "USD", "c3", 4_00, said.AddDate(0, 0, -2)))
				r.must(1, "cake", homeBuy("cake", "spare", "USD", "c3", 6_00, said.AddDate(0, 0, -1)))
				if r.meet(order...) {
					r.t.Error("somebody was asked")
				}
				r.meet(order...)
				r.saidHolds("both", "spare", 300_00, said)
				r.saidHolds("both", "spare", 496_00, said.AddDate(0, 0, -2))
				r.saidHolds("both", "spare", 490_00, said.AddDate(0, 0, -1))
				r.day = 3
				r.undoOnActivity(0, tea)
				r.meet(order...)
				r.meet(order...)
				r.saidHolds("without tea", "spare", 300_00, said)
				r.saidHolds("without tea", "spare", 494_00, said.AddDate(0, 0, -1))
			})
		}
	}
}

// One person adds an account with what the bank shows. Both devices then get older payments of it, each its own, before
// they meet again. The account still holds what was typed, on both, and nobody is asked.
func TestTwoDevicesKeepWhatANewAccountHeld(t *testing.T) {
	for _, order := range homeOrders {
		homeStory(t, fmt.Sprint(order), max(2, len(order)), func(r *homeRun) {
			added := r.first
			r.must(0, "adds the account", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				return h.Accounts.Add(ctx, accounts.Draft{
					ID: "giro", Details: accountedit.Details{Name: "Giro", Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Currency: "USD"},
					Start: &accounts.Start{Amount: money.New(784_00, "USD"), Now: true, Text: "Balance correction"},
				})
			})
			r.meet(order...)
			r.meet(order...)
			r.day = 2
			r.must(0, "tea", homeBuy("tea", "giro", "USD", "c3", 4_00, added.AddDate(0, 0, -2)))
			r.must(1, "cake", homeBuy("cake", "giro", "USD", "c3", 6_00, added.AddDate(0, 0, -1)))
			if r.meet(order...) {
				r.t.Error("somebody was asked")
			}
			r.meet(order...)
			r.saidHolds("both", "giro", 784_00, added)
		})
	}
}

// A household of an earlier version has two corrections on one day. One device says the balance of another day, and
// takes that back once both know of it. Both devices then have exactly what they had, and after putting it back
// what they had with it.
func TestTwoDevicesUndoWhatWasSaidExactly(t *testing.T) {
	for _, order := range homeOrders {
		homeStory(t, fmt.Sprint(order), max(2, len(order)), func(r *homeRun) {
			old, said := r.first.AddDate(0, 0, -1), r.first
			for i, minor := range []int64{862_30, 447_47} {
				row, _ := provisional.New(fmt.Sprint("old", i), "spare", "", 0, minor, "USD", old, old)
				for _, d := range r.devs {
					if err := d.app.Store().PutTransaction(row); err != nil {
						r.t.Fatal(err)
					}
				}
			}
			r.meet(order...)
			r.meet(order...)
			before := r.devs[0].data()
			set := r.must(0, "says the balance", homeSaysHeld("spare", 300_00, said))
			r.meet(order...)
			r.meet(order...)
			with := r.devs[0].data()
			for _, want := range []store.Dataset{before, with, before} {
				r.day++
				r.undoOnActivity(0, set)
				r.meet(order...)
				r.meet(order...)
				for i, d := range r.devs {
					got := d.data()
					if !reflect.DeepEqual(got.Transactions, want.Transactions) || !reflect.DeepEqual(got.Accounts, want.Accounts) {
						r.t.Errorf("device %c has\n%v\n%v\nwant\n%v\n%v", 'a'+i, got.Transactions, got.Accounts, want.Transactions, want.Accounts)
					}
				}
			}
		})
	}
}
