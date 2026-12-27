// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// TestRandomMultiDeviceSync drives three devices through randomized concurrent commands (alerts,
// saved views, notes, transfers, bulk tags, budget covers, bill payments, bill renames, household
// reserve updates, and undos), verifying after settling that:
//   - all devices end byte-for-byte identical,
//   - every transfer has balanced legs summing to zero,
//   - no bill due date is marked paid via Pay without its payment in the books,
//   - no dismissed alert or deleted saved view comes back from the dead, and
//   - every conflict names differences before resolving.
//
// Set SYNC_RANDOM_SEEDS=40 to run 40+ seeds; default is 12 seeds so normal test runs finish well
// under 20 seconds.
func TestRandomMultiDeviceSync(t *testing.T) {
	seeds := 12
	if raw := strings.TrimSpace(os.Getenv("SYNC_RANDOM_SEEDS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			seeds = n
		}
	}
	for seed := range seeds {
		t.Run(fmt.Sprintf("seed-%02d", seed), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				rng := rand.New(rand.NewPCG(uint64(seed), 17))
				devs := reviewCluster(t, ctx, fmt.Sprintf("rnd%d", seed), seedReviewHousehold(t, 60, 0), "c")
				gone := map[string]bool{}
				byEntry := map[string]string{}
				paidBills := map[string]time.Time{} // billID -> due date tried via Recurring.Pay
				n := 0

				settle := func(d *reviewDevice) {
					for range 5 {
						if d.sync(ctx) != settings.SyncConflict {
							return
						}
						c, err := d.syncer.Conflict(ctx)
						d.must("conflict", err)
						if len(c.Differences) == 0 {
							t.Errorf("%s: conflict named no differences", d.devID)
						}
						_ = d.syncer.Resolve(ctx, c.ID, settings.ResolveCombine)
					}
				}

				act := func(d *reviewDevice) {
					n++
					id := fmt.Sprintf("%d", n)
					switch rng.IntN(11) {
					case 0:
						_, err := d.host.Notifications.Post(ctx, notifications.Note{
							ID: "al" + id, Severity: notifications.Info, Title: copytext.Plain("al" + id),
						})
						d.must("post", err)
					case 1:
						if f := alertFeedSummary(d); len(f) > 0 {
							x := strings.Split(f[rng.IntN(len(f))], ":")[0]
							if _, err := d.host.Notifications.Dismiss(ctx, x); err == nil {
								gone["alert "+x] = true
							}
						}
					case 2:
						_, err := d.host.Transactions.SaveView(ctx, "vw"+id, "View "+id, transactions.View{
							Search: id, Time: transactions.Time{Kind: transactions.ThisMonth},
						})
						d.must("view", err)
					case 3:
						for range 4 {
							x := fmt.Sprintf("vw%d", rng.IntN(n+1))
							if strings.Contains(d.data().SettingsKV["cashflux:saved-txn-views"], `"`+x+`"`) {
								if r, err := d.host.Transactions.ForgetView(ctx, x); err == nil {
									gone["view "+x] = true
									byEntry[r.EntryID] = "view " + x
								}
								break
							}
						}
					case 4:
						d.editNote(ctx, fmt.Sprintf("x%05d", rng.IntN(12)), "n"+id)
					case 5:
						_, err := d.host.Accounts.Transfer(ctx, accounts.Transfer{
							ID: "tr" + id, FromAccountID: "chk", ToAccountID: "sav",
							Amount: money.New(int64(100+n), "USD"), Description: "t",
						})
						d.must("transfer", err)
					case 6:
						d.bulkTag(ctx, rng.IntN(40), 10, "tag"+id)
					case 7:
						d.cover(ctx, fmt.Sprintf("bc%d", rng.IntN(3)), fmt.Sprintf("bc%d", 3+rng.IntN(3)), int64(100+n))
					case 8:
						billID := fmt.Sprintf("r%d", rng.IntN(3))
						due := reviewDay(-1 - rng.IntN(2))
						if p, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: billID, Due: due}); err == nil && !p.Already {
							paidBills[billID] = due
						}
					case 9:
						billID := fmt.Sprintf("r%d", rng.IntN(3))
						if f, err := d.host.Recurring.Form(ctx, billID); err == nil {
							f.Name = "Bill " + billID + " " + id
							_, _ = d.host.Recurring.Edit(ctx, f)
						}
					case 10:
						if l := d.rec.list; len(l) > 0 {
							r := l[len(l)-1]
							if r.EntryID != "" && !r.Reverses {
								if _, err := d.host.Kernel.Undo(ctx, r); err == nil {
									delete(gone, byEntry[r.EntryID])
								}
							}
						}
					}
				}

				for range 12 {
					for range 1 + rng.IntN(4) {
						act(devs[rng.IntN(3)])
					}
					if rng.IntN(3) > 0 {
						settle(devs[rng.IntN(3)])
					}
				}
				for range 4 {
					for _, d := range devs {
						settle(d)
					}
				}

				raws := make([]string, len(devs))
				for i, d := range devs {
					raw, err := d.app.ExportJSON()
					d.must("export", err)
					raws[i] = string(raw)
				}
				if raws[0] != raws[1] || raws[1] != raws[2] {
					t.Fatalf("seed %d: devices did not converge identically", seed)
				}

				ds := devs[0].data()
				// Nothing dismissed or deleted came back.
				for g := range gone {
					kind, id, _ := strings.Cut(g, " ")
					if kind == "alert" && slices.ContainsFunc(alertFeedSummary(devs[0]), func(s string) bool { return strings.HasPrefix(s, id+":") }) {
						t.Errorf("seed %d: dismissed alert %s came back", seed, id)
					}
					if kind == "view" && strings.Contains(ds.SettingsKV["cashflux:saved-txn-views"], `"`+id+`"`) {
						t.Errorf("seed %d: deleted view %s came back", seed, id)
					}
				}

				// Every transfer group has balanced legs summing to zero.
				assertBalancedTransfers(t, seed, ds)

				// Every paid bill due date has its payment iff it is marked paid.
				isPaidFn, err := bills.IsPaid(ds.KV[bills.PaidKey])
				if err != nil {
					t.Fatalf("seed %d: parse paid marks: %v", seed, err)
				}
				for billID, due := range paidBills {
					txID := transfer.RowID(bills.BookingID(billID, due), "transaction")
					hasTx := false
					for _, tx := range ds.Transactions {
						if tx.ID == txID {
							hasTx = true
							break
						}
					}
					if isPaidFn(bills.RecurringBill(billID), due) != hasTx {
						t.Errorf("seed %d: bill %s due %s paid mark (%v) disagrees with payment presence (%v); paid=%s",
							seed, billID, due.Format(time.DateOnly), isPaidFn(bills.RecurringBill(billID), due), hasTx, ds.KV[bills.PaidKey])
					}
				}
			})
		})
	}
}

func assertBalancedTransfers(t *testing.T, seed int, ds store.Dataset) {
	t.Helper()
	type groupSum struct {
		count int
		sum   int64
	}
	groups := map[string]groupSum{}
	for _, tx := range ds.Transactions {
		if tx.TransferGroupID == "" {
			continue
		}
		g := groups[tx.TransferGroupID]
		g.count++
		g.sum += tx.Amount.Amount
		groups[tx.TransferGroupID] = g
	}
	for gid, g := range groups {
		if g.count != 2 || g.sum != 0 {
			t.Errorf("seed %d: transfer group %s unbalanced (legs=%d, sum=%d)", seed, gid, g.count, g.sum)
		}
	}
}
