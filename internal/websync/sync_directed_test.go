// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The tests in this file are stories of two or three devices, told step by step. The account book of
// sync_books_test.go checks each of them after every sync and every choice, as it does for the random
// runs: totals, records, marks, what was named as lost and what is in a copy.

const (
	devA = iota
	devB
	devC
)

// story tells one of them, and holds the devices against each other at the end.
func story(t *testing.T, name string, devices int, tell func(r *booksRun)) {
	t.Run(name, func(t *testing.T) {
		t.Parallel()
		r2WithTimeout(t, 3*time.Minute, func(ctx context.Context) {
			r := newBooksRun(t, ctx, booksMode{name: "story", devices: devices}, 0)
			tell(r)
			r.finish()
		})
	})
}

// finish syncs all devices until nothing waits any more and expects them to be the same.
func (r *booksRun) finish() {
	r.t.Helper()
	for range 3 {
		for i := range r.devs {
			r.combine(i)
		}
	}
	for i := range r.devs {
		if r.sync(i) {
			r.t.Errorf("%s still has to choose", r.devs[i].devID)
		}
	}
	r.same()
}

// combine syncs one device and chooses Combine both when it is asked. It reports whether it was asked.
func (r *booksRun) combine(i int) (asked bool) {
	r.t.Helper()
	if !r.sync(i) {
		return false
	}
	if !r.take(i, settings.ResolveCombine, -1) {
		r.t.Errorf("Combine both on %s did not end the conflict", r.devs[i].devID)
	}
	return true
}

// do makes one change on a device and fails when that is not possible.
func (r *booksRun) do(i int, what string, change func(d *reviewDevice) error) {
	r.t.Helper()
	r.step++
	d := r.devs[i]
	d.must(what, change(d))
	d.must("save", d.keeper.Save(r.ctx))
	r.trace("%s %s", d.devID, what)
}

func (r *booksRun) note(i int, payment, note string, cents int64) {
	r.t.Helper()
	r.do(i, "edit", func(d *reviewDevice) error {
		f, err := d.host.Transactions.Form(r.ctx, payment, transactions.Seed{})
		if err != nil {
			return err
		}
		f.Note, f.Amount = note, booksUSD(cents)
		_, err = d.host.Transactions.Edit(r.ctx, f.Edit)
		return err
	})
}

func (r *booksRun) post(i int) {
	r.t.Helper()
	r.do(i, "post", func(d *reviewDevice) error { _, err := d.host.Recurring.PostDue(r.ctx); return err })
}

func (r *booksRun) removeSpare(i int) {
	r.t.Helper()
	r.do(i, "remove the account", func(d *reviewDevice) error { _, err := d.host.Accounts.Remove(r.ctx, "spare"); return err })
}

func (r *booksRun) useSpare(i int, id string) {
	r.t.Helper()
	r.do(i, "use the account", func(d *reviewDevice) error {
		_, err := d.host.Transactions.Add(r.ctx, transactions.Draft{ID: id, Amount: booksUSD(555), Payee: "New " + id, CategoryID: "c2", AccountID: "spare", Day: reviewDay(0)})
		return err
	})
}

// days lets time pass. Every device whose changes are all on the server clears old history, as the
// app does once a day.
func (r *booksRun) days(n int) {
	r.t.Helper()
	r.jumped.Add(int64(time.Duration(n) * booksDay))
	for _, d := range r.devs {
		if waits, _ := d.syncer.Unsynced(); !waits {
			_, err := d.host.Kernel.TrimHistory(r.ctx)
			d.must("clear history", err)
		}
	}
}

// expectTagged expects a bulk change on all devices to be there whole or not at all.
func (r *booksRun) expectTagged(tag string, whole bool) {
	r.t.Helper()
	want := 0
	if whole {
		want = 10
	}
	for _, d := range r.devs {
		if n := taggedCount(d.data(), tag); n != want {
			r.t.Errorf("%s has %d payments of the bulk change, want %d", d.devID, n, want)
		}
	}
}

// expectSpare expects the account to be there with these payments, or to be gone when there are none.
func (r *booksRun) expectSpare(payments ...string) {
	r.t.Helper()
	for _, d := range r.devs {
		ds := d.data()
		if has := reviewHasAccount(ds, "spare"); has != (len(payments) > 0) {
			r.t.Errorf("%s has the account: %v", d.devID, has)
		}
		for _, id := range payments {
			if !reviewHasTx(ds, id) {
				r.t.Errorf("%s does not have payment %s", d.devID, id)
			}
		}
	}
}

// A device that was away for ten or a hundred days. After ninety days the values of old entries are
// cleared, on the other device before or after this one is back.
func TestADeviceThatWasAwayKeepsWholeBills(t *testing.T) {
	stories := []struct {
		name string
		tell func(r *booksRun)
	}{
		{"B posts all bills and A paid one", func(r *booksRun) {
			r.post(devB)
			r.do(devA, "pay", func(d *reviewDevice) error {
				_, err := d.host.Recurring.Pay(r.ctx, recurring.Payment{ID: "auto0", Due: reviewDay(9)})
				return err
			})
			r.sync(devA)
		}},
		{"A posts all bills and B paid one", func(r *booksRun) {
			r.post(devA)
			r.sync(devA)
			r.do(devB, "pay", func(d *reviewDevice) error {
				_, err := d.host.Recurring.Pay(r.ctx, recurring.Payment{ID: "auto0", Due: reviewDay(9)})
				return err
			})
		}},
		{"both post and both edit a payment", func(r *booksRun) {
			r.post(devA)
			r.post(devB)
			r.note(devA, "x00001", "a", 700)
			r.sync(devA)
			r.note(devB, "x00001", "b", 800)
		}},
		{"both edit a payment", func(r *booksRun) {
			r.note(devA, "x00001", "a", 700)
			r.sync(devA)
			r.note(devB, "x00001", "b", 800)
		}},
	}
	for _, s := range stories {
		for _, days := range []int{10, 100} {
			for _, sends := range []bool{true, false} {
				story(t, fmt.Sprintf("%s, %d days, A syncs first %v", s.name, days, sends), 2, func(r *booksRun) {
					s.tell(r)
					r.days(days)
					if sends {
						r.sync(devA)
					}
					r.combine(devB)
				})
			}
		}
	}
}

// A choice on C dropped a command of A that B had already received. B's own choice, long after, must not
// bring half of it back.
func TestACommandDroppedElsewhereStaysAwayWhole(t *testing.T) {
	for _, days := range []int{0, 100} {
		story(t, fmt.Sprintf("removal of an account, %d days", days), 3, func(r *booksRun) {
			r.removeSpare(devA)
			r.useSpare(devC, "pacc")
			r.sync(devA)
			r.sync(devB)
			if !r.combine(devC) {
				r.t.Error("C was not asked about an account that A removed and C used")
			}
			r.note(devC, "x00001", "c", 700)
			r.sync(devC)
			r.days(days)
			r.note(devB, "x00001", "b", 800)
			r.combine(devB)
			r.finish()
			r.expectSpare("pacc")
		})
		story(t, fmt.Sprintf("bulk change, %d days", days), 3, func(r *booksRun) {
			r.do(devA, "tag", func(d *reviewDevice) error { return r.tag(r.ctx, d, "trip", 0) })
			r.note(devC, "x00003", "c", 900)
			r.sync(devA)
			r.sync(devB)
			r.combine(devC)
			r.note(devC, "x00012", "c", 700)
			r.sync(devC)
			r.days(days)
			r.note(devB, "x00012", "b", 800)
			r.combine(devB)
			r.finish()
			r.expectTagged("trip", false)
		})
	}
}

// A phone lay in a drawer for weeks. The app posts due bills on both devices, and A has a bill that the
// phone has never heard of. The app syncs before it posts; when that takes too long it posts first.
func TestAPhoneFromADrawerPaysNoBillTwice(t *testing.T) {
	for _, weeks := range []int{4, 15} {
		for _, postsFirst := range []bool{false, true} {
			story(t, fmt.Sprintf("%d weeks, posts before it syncs %v", weeks, postsFirst), 2, func(r *booksRun) {
				r.do(devA, "add a bill", func(d *reviewDevice) error {
					_, err := d.host.Recurring.Add(r.ctx, recurring.Draft{ID: "gym", Name: "Gym", AccountID: "chk", CategoryID: "c6", PostsItself: true, Amount: money.New(-2500, "USD"), Cadence: domain.CadenceWeekly, NextDue: reviewDay(0)})
					return err
				})
				for range weeks {
					r.post(devA)
					r.sync(devA)
					r.days(7)
				}
				if postsFirst {
					r.post(devB)
					r.combine(devB)
				} else {
					if r.combine(devB) {
						r.t.Error("the phone was asked although nobody did anything on it")
					}
					r.post(devB)
				}
				r.finish()
				r.post(devA) // nothing is left to post for the weeks that were posted
				r.finish()
				for _, d := range r.devs {
					ds, days := d.data(), map[string]int{}
					for _, x := range ds.Transactions {
						if x.Amount.Amount == -2500 {
							days[x.Date.Format(time.DateOnly)]++
						}
					}
					want := weeks + 1
					if !slices.ContainsFunc(ds.Recurring, func(b domain.Recurring) bool { return b.ID == "gym" }) {
						want = 0 // the choice said that it drops the bill, and then its payments go with it
						if !postsFirst {
							r.t.Errorf("%s lost the gym bill", d.devID)
						}
					}
					if len(days) != want {
						r.t.Errorf("%s has paid the gym on %d days, want %d", d.devID, len(days), want)
					}
					for day, n := range days {
						if n != 1 {
							r.t.Errorf("%s has paid the gym %d times on %s", d.devID, n, day)
						}
					}
				}
			})
		}
	}
}

// Nobody does anything: the app posts the due bills on both devices. A is opened every day and B once in
// a while, and B is never asked anything.
func TestBillsThatPostThemselvesNeverAskAQuestion(t *testing.T) {
	for _, away := range []int{1, 3, 8} {
		story(t, fmt.Sprintf("B opened every %d days", away), 2, func(r *booksRun) {
			r.post(devA)
			r.sync(devA)
			r.post(devB)
			asked := r.combine(devB)
			for range 3 {
				for range away {
					r.days(1)
					r.post(devA)
					asked = r.combine(devA) || asked
				}
				r.post(devB)
				asked = r.combine(devB) || asked
			}
			if asked {
				r.t.Error("a person was asked about bills that the app posted itself")
			}
		})
	}
}

// A choice on B drops an import that A made. A device is not stuck when it hears that many payments go.
func TestADeviceIsNotStuckWhenAnImportIsDropped(t *testing.T) {
	dropped := func(r *booksRun) {
		r.note(devB, "x00001", "b", 800)
		r.note(devA, "x00001", "a", 700)
		importReviewCSV(r.t, r.ctx, r.devs[devA], "bank", "bank.csv", 40)
		r.sync(devA)
		r.sync(devB)
		if !r.take(devB, settings.ResolveHere, -1) {
			r.t.Error("Keep this device's did not end the conflict")
		}
		r.sync(devA)
	}
	expect := func(r *booksRun) {
		r.finish()
		for _, d := range r.devs {
			for _, x := range d.data().Transactions {
				if strings.Contains(strings.ToUpper(x.Payee), "SHOP BANK") {
					r.t.Fatalf("%s still has %s from the dropped import", d.devID, x.Payee)
				}
			}
		}
	}
	story(t, "goes on and takes the server's", 2, func(r *booksRun) {
		dropped(r)
		r.note(devA, "x00005", "a goes on", 999)
		if r.sync(devA) && !r.take(devA, settings.ResolveServer, -1) {
			r.t.Error("Take the server's did not end the conflict")
		}
		expect(r)
	})
	story(t, "stops and starts", 2, func(r *booksRun) {
		dropped(r)
		d := r.devs[devA]
		workspace := r2ServerWorkspaceID(r.t, r.ctx, d.r2Device)
		d.must("stop", d.syncer.StopSync(r.ctx))
		d.must("start", d.syncer.StartSync(r.ctx, workspace))
		if r.sync(devA) && !r.take(devA, settings.ResolveServer, -1) {
			r.t.Error("Take the server's did not end the conflict")
		}
		expect(r)
	})
}

// The server cleared its log while B had something that was not sent yet.
func TestAClearedServerLogLosesNothingThatWaits(t *testing.T) {
	cleared := func(r *booksRun) {
		for k := range 135 { // until A puts a new full copy on the server
			r.note(devA, "x00055", fmt.Sprint("n", k), int64(400+k%50))
			r.sync(devA)
		}
		r.clearServerLog()
	}
	story(t, "different payments", 2, func(r *booksRun) {
		r.note(devB, "x00001", "b", 800)
		cleared(r)
		if r.sync(devB) { // without the log it cannot tell who changed what, so it may ask
			c, err := r.devs[devB].syncer.Conflict(r.ctx)
			r.devs[devB].must("conflict", err)
			if len(c.CombineDrops) > 0 || c.CombineBlocked {
				r.t.Errorf("Combine both does not keep everything: %+v", c)
			}
		}
		r.finish()
		for _, d := range r.devs {
			for _, x := range d.data().Transactions {
				if x.ID == "x00001" && x.Note != "b" {
					r.t.Errorf("%s lost what B wrote", d.devID)
				}
				if x.ID == "x00055" && x.Note != "n134" {
					r.t.Errorf("%s lost what A wrote", d.devID)
				}
			}
		}
	})
	story(t, "account", 2, func(r *booksRun) {
		r.removeSpare(devA)
		r.sync(devA)
		r.useSpare(devB, "pacc")
		cleared(r)
		if !r.combine(devB) {
			r.t.Error("B was not asked about an account that A removed and B used")
		}
		r.finish()
		r.expectSpare("pacc")
	})
	story(t, "bulk change", 3, func(r *booksRun) {
		r.do(devA, "tag", func(d *reviewDevice) error { return r.tag(r.ctx, d, "trip", 0) })
		r.note(devC, "x00003", "c", 900)
		r.sync(devA)
		r.sync(devB)
		r.combine(devC)
		r.sync(devA)
		r.note(devB, "x00004", "b", 801)
		cleared(r)
		r.combine(devB)
		r.finish()
		// B still has the change and nobody can tell it that C dropped it: it comes back, but whole.
		r.expectTagged("trip", true)
	})
}
