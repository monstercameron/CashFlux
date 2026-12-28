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

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// homeWithBills has bills that book themselves: one a day, one of the 10th and one of the 11th of March.
func homeWithBills(t *testing.T) []byte {
	t.Helper()
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = "USD"
	ds.Accounts = append(ds.Accounts, edgeAccount("chk", "Checking", 9_000_00))
	ds.Categories = append(ds.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	bill := func(id string, cents int64, every domain.RecurringCadence, day int) {
		ds.Recurring = append(ds.Recurring, domain.Recurring{ID: id, Label: id, AccountID: "chk", CategoryID: "home", Autopost: true,
			Amount: money.New(-cents, "USD"), Cadence: every, NextDue: time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC)})
	}
	bill("rent", 900_00, domain.CadenceMonthly, 10)
	bill("paper", 2_00, domain.CadenceDaily, 9)
	bill("phone", 30_00, domain.CadenceMonthly, 11)
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// postAt books what is due on the day that it is on this device.
func (d *reviewDevice) postAt(ctx context.Context, now time.Time) {
	d.t.Helper()
	d.app.SetClock(func() time.Time { return now })
	_, err := d.host.Recurring.PostDue(ctx)
	d.must("post", err)
}

// booked returns the payments by bill and day, and the next due dates.
func (d *reviewDevice) booked() []string {
	d.t.Helper()
	ds := d.data()
	var out []string
	for _, x := range ds.Transactions {
		out = append(out, fmt.Sprintf("%s %s %d", x.Desc, x.Date.Format(time.DateOnly), x.Amount.Amount))
	}
	for _, r := range ds.Recurring {
		out = append(out, r.Label+" next "+r.NextDue.Format(time.DateOnly))
	}
	slices.Sort(out)
	return out
}

// postings returns the commands in the history that booked bills, the newest first.
func (d *reviewDevice) postings() []string {
	d.t.Helper()
	entries := slices.DeleteFunc(slices.Clone(d.data().AuditEntries), func(e auditlog.Entry) bool { return e.Command != "recurring.postDue" })
	auditlog.Sort(entries)
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.ID
	}
	return out
}

// takeBackAll undoes commands on a device, first those on which no other one was built. The times do not always say
// which these are, for the devices had different ones. An undo can take others back with it.
func (d *reviewDevice) takeBackAll(ctx context.Context, ids []string) {
	d.t.Helper()
	left := slices.Clone(ids)
	for len(left) > 0 {
		at := slices.IndexFunc(left, func(id string) bool {
			plan, err := d.host.Activity.Plan(ctx, id)
			d.must("plan of the undo", err)
			return plan.Blocked == ""
		})
		if at < 0 {
			d.t.Fatalf("%s can take none of %v back", d.devID, left)
		}
		d.undo(ctx, left[at])
		undone := map[string]bool{}
		for _, e := range d.data().AuditEntries {
			for _, id := range e.Undoes {
				undone[id] = true
			}
		}
		left = slices.DeleteFunc(left, func(id string) bool { return undone[id] })
	}
}

// Two devices that book the same bills on two days are not asked, every due date is booked once, and it can all be
// taken back on either device.
func TestTwoDevicesBookBillsOnTwoDays(t *testing.T) {
	west, east := time.FixedZone("west", -8*3600), time.FixedZone("east", 9*3600)
	late := time.Date(2026, 3, 10, 23, 50, 0, 0, west)
	days := func(more ...int) (out []time.Time) {
		for _, n := range more {
			out = append(out, late.AddDate(0, 0, n))
		}
		return out
	}
	for _, c := range []struct {
		name string
		a, b []time.Time
	}{
		{"the same day", []time.Time{late.Add(-2 * time.Hour)}, days(0)},
		{"past midnight on the second", days(0), []time.Time{late.Add(20 * time.Minute)}},
		{"past midnight on the first", []time.Time{late.Add(20 * time.Minute)}, days(0)},
		{"two time zones", days(0), []time.Time{late.In(east)}},
		{"two time zones, the other way", []time.Time{late.In(east)}, days(0)},
		{"a clock ahead", days(0), days(4)},
		{"a clock ahead on the first", days(4), days(0)},
		{"a clock behind", days(0), days(-1)},
		{"a clock behind on the first", days(-1), days(0)},
		{"every day and once", days(0, 1, 2), days(1)},
		{"once and every day", days(1), days(0, 1, 2)},
		{"both twice", days(0, 2), days(1, 3)},
		{"both twice, up to the same day", days(-1, 2), days(1, 2)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for undoOn := range 2 {
				r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
					devs := reviewCluster(t, ctx, "midnight", homeWithBills(t))
					before := devs[0].record()
					last := c.a[0]
					for i, times := range [][]time.Time{c.a, c.b} {
						for _, now := range times {
							devs[i].postAt(ctx, now)
							if day := now.Format(time.DateOnly); day > last.Format(time.DateOnly) {
								last = now
							}
						}
					}
					want := devs[0].booked()
					if other := devs[1].booked(); len(other) > len(want) {
						want = other
					}
					meet(ctx, t, devs)
					for _, d := range devs {
						if got := d.booked(); !slices.Equal(got, want) {
							t.Errorf("%s has %v, want %v", d.devID, got, want)
						}
						assertReviewPaidMarksMatchPayments(t, d.data())
						if !slices.Equal(d.postings(), devs[0].postings()) {
							t.Errorf("%s says %v, and the other one %v", d.devID, d.postings(), devs[0].postings())
						}
					}
					// Nothing is booked again, whatever day it is.
					said := devs[0].postings()
					devs[0].postAt(ctx, c.a[len(c.a)-1])
					devs[1].postAt(ctx, c.b[len(c.b)-1])
					meet(ctx, t, devs)
					if got := devs[0].postings(); !slices.Equal(got, said) || !slices.Equal(devs[0].booked(), want) {
						t.Errorf("booked again: %v, %v", got, devs[0].booked())
					}
					devs[undoOn].app.SetClock(func() time.Time { return last.Add(time.Hour) })
					devs[undoOn].takeBackAll(ctx, said)
					meet(ctx, t, devs)
					for _, d := range devs {
						if got := d.record(); got != before {
							t.Errorf("%s after the undo:%s", d.devID, apartAt(before, got))
						}
					}
				})
			}
		})
	}
}

// What people did meanwhile stays, and a question about something else takes no booking away.
func TestBillsOfTwoDaysNextToOtherWork(t *testing.T) {
	late := time.Date(2026, 3, 10, 23, 50, 0, 0, time.UTC)
	early := late.Add(20 * time.Minute)
	rent := transfer.RowID(bills.BookingID("rent", time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)), "transaction")
	all := []string{"paper 2026-03-09 -200", "paper 2026-03-10 -200", "paper 2026-03-11 -200", "paper next 2026-03-12",
		"phone 2026-03-11 -3000", "phone next 2026-04-11", "rent 2026-03-10 -90000", "rent next 2026-04-10"}
	only := func(d *reviewDevice) []string {
		return slices.DeleteFunc(d.booked(), func(s string) bool { return strings.HasPrefix(s, "Tea") })
	}
	for _, c := range []struct {
		name  string
		while func(ctx context.Context, d *reviewDevice, i int)
		asked bool
		check func(t *testing.T, d *reviewDevice)
	}{
		{name: "somebody changes a booked payment on one device", while: func(ctx context.Context, d *reviewDevice, i int) {
			if i == 0 {
				d.editNote(ctx, rent, "with the garage")
			}
		}, check: func(t *testing.T, d *reviewDevice) {
			if got := txnNote(d.data(), rent); got != "with the garage" {
				t.Errorf("%s: the note is %q", d.devID, got)
			}
		}},
		{name: "two people change it", asked: true, while: func(ctx context.Context, d *reviewDevice, i int) {
			d.editNote(ctx, rent, fmt.Sprint("note ", i))
		}},
		{name: "two people change another payment", asked: true, while: func(ctx context.Context, d *reviewDevice, i int) {
			d.editNote(ctx, "tea", fmt.Sprint("note ", i))
		}},
	} {
		for past := range 2 {
			t.Run(fmt.Sprintf("%s, past midnight on %d", c.name, past), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
					ds, err := store.Import(homeWithBills(t))
					if err != nil {
						t.Fatal(err)
					}
					ds.Transactions = append(ds.Transactions, domain.Transaction{ID: "tea", AccountID: "chk", Date: late.AddDate(0, 0, -5), Desc: "Tea", CategoryID: "home", Amount: money.New(-4_00, "USD")})
					raw, err := store.Export(ds)
					if err != nil {
						t.Fatal(err)
					}
					devs := reviewCluster(t, ctx, "work", raw)
					for i, d := range devs {
						now := late
						if i == past {
							now = early
						}
						d.postAt(ctx, now)
						c.while(ctx, d, i)
					}
					devs[0].sync(ctx)
					if st := devs[1].sync(ctx); (st == settings.SyncConflict) != c.asked {
						t.Fatalf("the sync says %s", st)
					}
					if c.asked {
						q, err := devs[1].syncer.Conflict(ctx)
						devs[1].must("the question", err)
						if slices.ContainsFunc(q.CombineDrops, func(d settings.DroppedChange) bool { return d.Kind == "posted-bills" }) {
							t.Errorf("Combine both says that it drops bookings: %+v", q.CombineDrops)
						}
						devs[1].must("combine", devs[1].combine(ctx))
					}
					meet(ctx, t, devs)
					for _, d := range devs {
						if got := only(d); !slices.Equal(got, all) {
							t.Errorf("%s has %v", d.devID, got)
						}
						assertReviewPaidMarksMatchPayments(t, d.data())
						if c.check != nil {
							c.check(t, d)
						}
					}
				})
			})
		}
	}
}

// A bill that pays a loan books the interest of the month as well. Two devices each work it out from the payments
// that they know, and it can be taken back like the rest.
func TestLoanBillsOfTwoDays(t *testing.T) {
	late := time.Date(2026, 3, 10, 23, 50, 0, 0, time.UTC)
	for _, owed := range []int64{20_000_00, 900_00} { // the second one is paid off on the way
		for past := range 2 {
			t.Run(fmt.Sprintf("%d owed, past midnight on %d", owed, past), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
					ds, err := store.Import(homeWithBills(t))
					if err != nil {
						t.Fatal(err)
					}
					apr := 6.0
					ds.Accounts = append(ds.Accounts, domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
						OpeningBalance: money.New(-owed, "USD"), InterestRateAPR: &apr, MinPayment: money.New(400_00, "USD"), TermMonths: 60,
						OriginationDate: late.AddDate(-1, 0, 0), BalanceAsOf: late.AddDate(0, 0, -5)})
					ds.Recurring = append(ds.Recurring, domain.Recurring{ID: "car", Label: "car", AccountID: "chk", CategoryID: "home", PaysAccountID: "loan", Autopost: true,
						Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceDaily, NextDue: time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)})
					raw, err := store.Export(ds)
					if err != nil {
						t.Fatal(err)
					}
					devs := reviewCluster(t, ctx, "loan", raw)
					before := devs[0].record()
					for i, d := range devs {
						now := late
						if i == past {
							now = late.Add(20 * time.Minute)
						}
						d.postAt(ctx, now)
					}
					want := devs[past].booked()
					meet(ctx, t, devs)
					for _, d := range devs {
						if got := d.booked(); !slices.Equal(got, want) {
							t.Errorf("%s has %v, want %v", d.devID, got, want)
						}
					}
					devs[0].app.SetClock(func() time.Time { return late.Add(time.Hour) })
					devs[0].takeBackAll(ctx, devs[0].postings())
					meet(ctx, t, devs)
					for _, d := range devs {
						if got := d.record(); got != before {
							t.Errorf("%s after the undo:%s", d.devID, apartAt(before, got))
						}
					}
				})
			})
		}
	}
}

// Three devices are on three days, and they meet in every order.
func TestThreeDevicesBookBillsOnThreeDays(t *testing.T) {
	late := time.Date(2026, 3, 10, 23, 50, 0, 0, time.UTC)
	for order := range 6 {
		t.Run(fmt.Sprint("order ", order), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				devs := reviewCluster(t, ctx, "three", homeWithBills(t), "c")
				before := devs[0].record()
				var want []string
				for i, d := range devs {
					day := (i + order) % 3
					if order >= 3 {
						day = 2 - day
					}
					d.postAt(ctx, late.AddDate(0, 0, day))
					if day == 2 {
						want = d.booked()
					}
				}
				meet(ctx, t, devs)
				for _, d := range devs {
					if got := d.booked(); !slices.Equal(got, want) {
						t.Errorf("%s has %v, want %v", d.devID, got, want)
					}
					assertReviewPaidMarksMatchPayments(t, d.data())
					d.app.SetClock(func() time.Time { return late.AddDate(0, 0, 3) })
				}
				on := devs[order%3]
				on.takeBackAll(ctx, on.postings())
				meet(ctx, t, devs)
				for _, d := range devs {
					if got := d.record(); got != before {
						t.Errorf("%s after the undo:%s", d.devID, apartAt(before, got))
					}
				}
			})
		})
	}
}

// Somebody pays the rent by hand on one device, and the app books it on the other one. It is the same payment, and
// the history says who had booked it on the server first.
func TestBillPaidByHandAndBookedByTheApp(t *testing.T) {
	late := time.Date(2026, 3, 10, 23, 50, 0, 0, time.UTC)
	for hand := range 2 {
		for _, days := range [][2]int{{0, 0}, {0, 1}, {1, 0}} {
			t.Run(fmt.Sprintf("by hand on %d, days %v", hand, days), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
					devs := reviewCluster(t, ctx, "hand", homeWithBills(t))
					before, d := devs[0].record(), devs[hand]
					d.app.SetClock(func() time.Time { return late.Add(-2 * time.Hour) })
					paid, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: "rent", Due: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)})
					d.must("pay", err)
					var want []string
					for i, d := range devs {
						d.postAt(ctx, late.AddDate(0, 0, days[i]))
						if got := d.booked(); len(got) > len(want) {
							want = got
						}
					}
					meet(ctx, t, devs)
					for _, d := range devs {
						if got := d.booked(); !slices.Equal(got, want) {
							t.Errorf("%s has %v, want %v", d.devID, got, want)
						}
						assertReviewPaidMarksMatchPayments(t, d.data())
						if says := slices.ContainsFunc(d.data().AuditEntries, func(e auditlog.Entry) bool { return e.ID == paid.EntryID }); says != (hand == 0) {
							t.Errorf("%s says that somebody paid the rent: %v", d.devID, says)
						}
						d.app.SetClock(func() time.Time { return late.AddDate(0, 0, 2) })
					}
					entries := devs[0].postings()
					if hand == 0 {
						entries = append(entries, paid.EntryID)
					}
					devs[0].takeBackAll(ctx, entries)
					meet(ctx, t, devs)
					for _, d := range devs {
						if got := d.record(); got != before {
							t.Errorf("%s after the undo:%s", d.devID, apartAt(before, got))
						}
					}
				})
			})
		}
	}
}

// Somebody paid another amount than the app booked. These are two payments of one due date, so a person decides.
func TestBillPaidByHandWithAnotherAmount(t *testing.T) {
	late := time.Date(2026, 3, 10, 23, 50, 0, 0, time.UTC)
	for hand := range 2 {
		for day := range 2 {
			t.Run(fmt.Sprintf("by hand on %d, day %d", hand, day), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
					devs := reviewCluster(t, ctx, "amount", homeWithBills(t))
					d := devs[hand]
					d.app.SetClock(func() time.Time { return late.Add(-2 * time.Hour) })
					_, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: "rent", Due: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(950_00, "USD")})
					d.must("pay", err)
					devs[1-hand].postAt(ctx, late.AddDate(0, 0, day))
					devs[0].sync(ctx)
					if st := devs[1].sync(ctx); st != settings.SyncConflict {
						t.Fatalf("the sync says %s", st)
					}
					devs[1].must("combine", devs[1].combine(ctx))
					meet(ctx, t, devs)
					for _, d := range devs {
						rents := 0
						for _, x := range d.data().Transactions {
							if x.Desc == "rent" {
								rents++
							}
						}
						if rents != 1 {
							t.Errorf("%s paid the rent %d times: %v", d.devID, rents, d.booked())
						}
						assertReviewPaidMarksMatchPayments(t, d.data())
					}
				})
			})
		}
	}
}

// A workflow books what is due when somebody adds a payment. Two people each add one, on two days. Both payments
// stay, and they can be taken back with the bookings.
func TestWorkflowsBookBillsOnTwoDays(t *testing.T) {
	late := time.Date(2026, 3, 10, 23, 50, 0, 0, time.UTC)
	for past := range 2 {
		t.Run(fmt.Sprint("past midnight on ", past), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				ds, err := store.Import(homeWithBills(t))
				if err != nil {
					t.Fatal(err)
				}
				ds.Workflows = append(ds.Workflows, workflow.Workflow{ID: "books", Name: "Books", Enabled: true,
					Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Actions: []workflow.Action{{Kind: workflow.ActionPostRecurring}}})
				raw, err := store.Export(ds)
				if err != nil {
					t.Fatal(err)
				}
				devs := reviewCluster(t, ctx, "flow", raw)
				var entries []string
				for i, d := range devs {
					now := late
					if i == past {
						now = late.Add(20 * time.Minute)
					}
					d.app.SetClock(func() time.Time { return now })
					d.pay(ctx, "p"+d.devID, "home", 500)
					for _, e := range d.data().AuditEntries {
						entries = append(entries, e.ID)
					}
				}
				billsOf := func(d *reviewDevice) []string {
					return slices.DeleteFunc(d.booked(), func(s string) bool { return strings.HasPrefix(s, "New ") })
				}
				before, want := []string{"paper next 2026-03-09", "phone next 2026-03-11", "rent next 2026-03-10"}, billsOf(devs[past])
				meet(ctx, t, devs)
				for _, d := range devs {
					if got := billsOf(d); !slices.Equal(got, want) || len(d.booked()) != len(want)+2 {
						t.Errorf("%s has %v, want %v and two payments", d.devID, d.booked(), want)
					}
					assertReviewPaidMarksMatchPayments(t, d.data())
				}
				devs[0].app.SetClock(func() time.Time { return late.Add(time.Hour) })
				devs[0].takeBackAll(ctx, entries)
				meet(ctx, t, devs)
				for _, d := range devs {
					if got := d.booked(); !slices.Equal(got, before) {
						t.Errorf("%s has %v after the undo", d.devID, got)
					}
				}
			})
		})
	}
}

// The devices meet in between, in every order that matters. A step books on a device up to a day, or syncs it.
func TestBillsBookedBetweenMeetings(t *testing.T) {
	late := time.Date(2026, 3, 10, 23, 50, 0, 0, time.UTC)
	for _, steps := range []string{
		"a0 syncA b1 a2 syncB syncA", // a goes on from what b had to give up
		"a0 syncA b1 syncB a2 syncA",
		"a0 syncA b2 a1 syncB syncA",
		"b1 a0 syncA a2 syncB syncA a3",
		"a0 a1 syncA b0 b2 syncB a3 syncA b4",
		"a0 b0 a1 b1 syncB a2 syncA b3",
		"a2 syncA b0 b1 b3 syncB a4 b5",
		"a0 syncA syncB a1 b2 syncA b3 syncB",
		"a0 syncA b1 a2 syncB syncA b2 a3 syncB syncA c1 syncC a5 c4",
	} {
		t.Run(steps, func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				devs := reviewCluster(t, ctx, "between", homeWithBills(t), "c")
				before, last := devs[0].record(), 0
				var want []string
				for _, step := range strings.Fields(steps) {
					if on, sync := strings.CutPrefix(step, "sync"); sync {
						if st := devs[on[0]-'A'].sync(ctx); st != settings.SyncDone {
							t.Fatalf("%s: %s", step, st)
						}
						continue
					}
					d, day := devs[step[0]-'a'], int(step[1]-'0')
					d.postAt(ctx, late.AddDate(0, 0, day))
					if day >= last {
						last, want = day, d.booked()
					}
				}
				meet(ctx, t, devs)
				for _, d := range devs {
					if got := d.booked(); !slices.Equal(got, want) {
						t.Errorf("%s has %v, want %v", d.devID, got, want)
					}
					if !slices.Equal(d.postings(), devs[0].postings()) {
						t.Errorf("%s says %v, and the first one %v", d.devID, d.postings(), devs[0].postings())
					}
					assertReviewPaidMarksMatchPayments(t, d.data())
				}
				devs[1].app.SetClock(func() time.Time { return late.AddDate(0, 0, last+1) })
				devs[1].takeBackAll(ctx, devs[1].postings())
				meet(ctx, t, devs)
				for _, d := range devs {
					if got := d.record(); got != before {
						t.Errorf("%s after the undo:%s", d.devID, apartAt(before, got))
					}
				}
			})
		})
	}
}
