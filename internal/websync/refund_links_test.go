// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestInvalidRefundLinksAreRemovedOnSync checks that merging two devices removes refund-pair links
// that no longer hold (either side turned round or turned into a transfer), regardless of which
// device syncs first and across repeated syncs, while keeping valid refund links and event links on
// transfers or turned entries.
func TestInvalidRefundLinksAreRemovedOnSync(t *testing.T) {
	addEntry := func(id string, amount int64, in bool, day time.Time) homeDo {
		return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Transactions.Add(ctx, transactions.Draft{
				ID: id, Amount: homeAmount(amount, "USD"), ComesIn: in, MoneyBack: in,
				Payee: "Shop", CategoryID: "c0", AccountID: "spare", Day: day,
			})
		}
	}
	pair := func(id, newID string) homeDo {
		return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			refs, err := h.Transactions.Refs(ctx, []string{id})
			if err != nil || len(refs) == 0 {
				return kernel.Receipt{}, kernel.ErrNotFound
			}
			return h.Transactions.MakeTransfer(ctx, transactions.Pairing{
				Transaction: refs[0], NewID: newID, AccountID: "eur", Received: homeAmount(777, "EUR"),
			})
		}
	}
	turnQ := homeEdit("q", func(d *transactions.Draft) { d.ComesIn, d.MoneyBack = false, false })
	turnP := homeEdit("p", func(d *transactions.Draft) { d.ComesIn, d.MoneyBack = true, true })
	clearAndPair := func(id, newID string) homeDo {
		return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			if _, err := homeEdit(id, func(d *transactions.Draft) { d.MoneyBack = false })(ctx, h); err != nil {
				return kernel.Receipt{}, err
			}
			return pair(id, newID)(ctx, h)
		}
	}

	cases := []struct {
		name      string
		link      bool
		change    homeDo
		tagEvent  bool
		wantRef   bool
		wantEvent bool
	}{
		{"link and turn q", true, turnQ, false, false, false},
		{"link and turn p", true, turnP, false, false, false},
		{"link and q becomes transfer", true, clearAndPair("q", "qq"), false, false, false},
		{"link and p becomes transfer", true, pair("p", "pp"), false, false, false},
		{"valid refund stays", true, homeEdit("p", func(d *transactions.Draft) { d.Note = "kept" }), false, true, false},
		{"event link on transfer stays", false, pair("p", "pp"), true, false, true},
	}
	for _, tc := range cases {
		for _, order := range [][]int{{0, 1}, {1, 0}} {
			orderName := "A-then-B"
			if order[0] == 1 {
				orderName = "B-then-A"
			}
			homeStory(t, tc.name+" "+orderName, 2, func(r *homeRun) {
				day := r.first.AddDate(0, 0, -1)
				if tc.tagEvent {
					r.must(0, "event", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
						done, err := h.Events.Add(ctx, events.Draft{ID: "ev", Name: "Trip", FirstDay: homeToday(h)})
						return done.Receipt, err
					})
				}
				r.must(0, "p", addEntry("p", 50_00, false, day))
				r.must(0, "q", addEntry("q", 20_00, true, day))
				r.meet()
				if tc.link {
					r.on(0, "link q to p", homeLink("p", "q"))
				}
				if tc.tagEvent {
					r.on(0, "tag p", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
						return h.Events.SetTagged(ctx, "ev", "p", true)
					})
				}
				r.on(1, tc.name, tc.change)
				r.meet(order...)
				r.meet(order[1], order[0]) // idempotent second sync

				check := func(dev int) (hasRef, hasEvent bool) {
					for _, l := range r.devs[dev].data().TxnLinks {
						switch l.Kind {
						case domain.TxnLinkRefundPair:
							hasRef = true
						case domain.TxnLinkEventTxn:
							if slices.Contains(l.TxnIDs, "p") {
								hasEvent = true
							}
						}
					}
					return hasRef, hasEvent
				}
				ref0, ev0 := check(0)
				ref1, ev1 := check(1)
				if ref0 != ref1 || ev0 != ev1 {
					r.t.Fatalf("devices differ: dev0=(ref=%v ev=%v) dev1=(ref=%v ev=%v)", ref0, ev0, ref1, ev1)
				}
				if ref0 != tc.wantRef {
					r.t.Fatalf("refund link present = %v, want %v", ref0, tc.wantRef)
				}
				if ev0 != tc.wantEvent {
					r.t.Fatalf("event link present = %v, want %v", ev0, tc.wantEvent)
				}
			})
		}
	}
}
