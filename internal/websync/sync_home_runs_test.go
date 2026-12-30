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
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func homeRunsDue(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
	_, err := h.Workflows.RunDue(ctx)
	return kernel.Receipt{EntryID: "routine"}, err
}

// homeMoved lists what came to an account by the app itself.
func homeMoved(ds store.Dataset, account string) (days []string, sum int64) {
	for _, x := range ds.Transactions {
		if x.AccountID == account && x.Source == domain.TxnSourceRecurring && x.Amount.IsPositive() {
			days, sum = append(days, x.Date.Format("01-02")), sum+x.Amount.Amount
		}
	}
	return days, sum
}

// homeWeekly adds a workflow that moves 50.00 every week, for the first time on 12 September.
func (r *homeRun) homeWeekly() {
	fifty := money.New(50_00, "USD")
	_, err := r.devs[0].host.Workflows.Add(r.ctx, workflows.Draft{ID: "w", Name: "Weekly", On: true,
		Start:   workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Weekly, FirstDay: r.first.AddDate(0, 0, 1)},
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "chk", ToAccountID: "spare", Amount: &fifty}}})
	r.devs[0].must("add", err)
	r.meet()
}

// runsAreExact holds that the history has every transfer of the app once, that Activity can undo each of these runs with
// both sides of the transfers, and that a redo brings back what was there.
func (r *homeRun) runsAreExact() {
	r.t.Helper()
	ds := r.devs[0].data()
	there, made := map[string]bool{}, map[string]int{}
	for _, x := range ds.Transactions {
		there[x.ID] = x.Source == domain.TxnSourceRecurring
	}
	var runs []auditlog.Entry
	for _, e := range ds.AuditEntries {
		if e.Command != "workflows.run-due" && e.Command != "accounts.monthly-sweep" || len(e.Undoes) > 0 {
			continue
		}
		adds := false
		for _, c := range e.Changes {
			if c.Added() && there[c.ID] {
				made[c.ID]++
				adds = true
			}
		}
		if adds {
			runs = append(runs, e)
		}
	}
	for id, n := range made {
		if n != 1 {
			r.t.Errorf("%d commands of the history say that they made %s", n, id)
		}
	}
	auditlog.Sort(runs) // the newest first
	for i, e := range runs {
		dev := i % len(r.devs)
		before := homeBooks(r.devs[dev].data())
		if _, err := homeActivity(e.ID)(r.ctx, r.devs[dev].host); err != nil {
			r.t.Errorf("undo of %s %s on device %c: %v", e.Command, e.At.Format("01-02"), 'a'+dev, err)
			continue
		}
		for _, x := range r.devs[dev].data().Transactions {
			for _, c := range e.Changes {
				if c.Added() && c.ID == x.ID {
					r.t.Errorf("%s is there after the undo", x.ID)
				}
			}
		}
		r.meet()
		if _, err := homeActivity(e.ID)(r.ctx, r.devs[dev].host); err != nil {
			r.t.Errorf("redo on device %c: %v", 'a'+dev, err)
			continue
		}
		r.meet()
		if diff := homeDiff(homeBooks(r.devs[dev].data()), before); len(diff) > 0 {
			r.t.Errorf("after undo and redo of %s %s:\n    %s", e.Command, e.At.Format("01-02"), strings.Join(diff, "\n    "))
		}
	}
}

// A workflow moves 50.00 every week, and the devices were apart. The same week is moved once, with the day of the device that
// came to the server first, whatever the clocks say. Different weeks are different transfers, and nobody is asked. later are
// the days after the first run.
func TestAWeeklyTransferOnDevicesApart(t *testing.T) {
	for _, c := range []struct {
		name  string
		later []int // for each device after the first one
		want  int64
	}{
		{"the same day", []int{0}, 50_00}, {"two days later", []int{2}, 50_00}, {"a week later", []int{8}, 100_00},
		{"three devices", []int{2, 8}, 100_00}, {"three weeks", []int{8, 15}, 150_00},
	} {
		devices := len(c.later) + 1
		for _, order := range homeDevOrders(devices) {
			homeBillStory(t, fmt.Sprint("weekly ", c.name, order), devices, homePaidBill{}, func(r *homeRun) {
				r.homeWeekly()
				r.must(0, "runs", homeRunsDue)
				for i, days := range c.later {
					r.day = 1 + days
					for d := range i + 2 {
						r.must(d, "runs", homeRunsDue)
					}
				}
				firstDay := append([]int{0}, c.later...) // on which each device did the first week
				r.meet(order...)
				if len(r.drops) > 0 {
					r.t.Errorf("something is given up: %v", r.drops)
				}
				told := make([]string, devices)
				for i := range r.devs {
					told[i] = r.paidTwice(i)
					r.must(i, "runs again", homeRunsDue)
				}
				r.meet(order...)
				want := r.first.AddDate(0, 0, 1+firstDay[order[0]])
				for i := range r.devs {
					days, sum := homeMoved(r.devs[i].data(), "spare")
					if sum != c.want {
						r.t.Errorf("device %c moved %d on %v, want %d", 'a'+i, sum, days, c.want)
					}
					row, ok := homeRow(r.devs[i].data(), transfer.RowID("wf:w:2026-W37", "in"))
					if !ok || !row.Date.Equal(want) {
						r.t.Errorf("device %c has the first week on %s, want %s", 'a'+i, row.Date, want)
					}
					own := r.first.AddDate(0, 0, 1+firstDay[i])
					if gone := fmt.Sprintf("Checking %s run", own.Format(time.DateOnly)); strings.Contains(told[i], gone) == own.Equal(want) {
						r.t.Errorf("device %c is told %q", 'a'+i, told[i])
					}
				}
				r.runsAreExact()
			})
		}
	}
}

func homeRow(ds store.Dataset, id string) (domain.Transaction, bool) {
	at := slices.IndexFunc(ds.Transactions, func(x domain.Transaction) bool { return x.ID == id })
	if at < 0 {
		return domain.Transaction{}, false
	}
	return ds.Transactions[at], true
}

// Devices move spare money for different months while they are apart. All of it stays, the mark is that of the last
// month, and every device names the transfers.
func TestSpareMoneyOfDevicesApart(t *testing.T) {
	for _, months := range [][]int{{0, 1}, {0, 5}, {0, 1, 2}, {0, 0, 1}} {
		for _, order := range homeDevOrders(len(months)) {
			homeBillStory(t, fmt.Sprint("spare ", months, order), len(months), homePaidBill{}, func(r *homeRun) {
				var ids []string
				last := ""
				for i, m := range months {
					r.day = 1 + 31*m
					r.must(i, "opens the app", homeRoutine)
					last = r.first.AddDate(0, 0, r.day).Format("2006-01")
					ids = append(ids, transfer.RowID(transfer.MonthlySweep+"|"+last, "out"))
				}
				r.meet(order...)
				for i := range r.devs {
					ds := r.devs[i].data()
					for _, id := range ids {
						if !slices.ContainsFunc(ds.Transactions, func(x domain.Transaction) bool { return x.ID == id }) {
							r.t.Errorf("device %c has no transfer %s", 'a'+i, id)
						}
					}
					if prefs := ds.SettingsKV["cashflux:prefs"]; !strings.Contains(prefs, `"sweepLastPeriod":"`+last+`"`) {
						r.t.Errorf("device %c forgot that %s is done", 'a'+i, last)
					}
					if told := r.paidTwice(i); strings.Count(told, string(settings.TwiceSpare)) < 2 {
						r.t.Errorf("device %c is told only %q", 'a'+i, told)
					}
				}
			})
		}
	}
}

// Every device moves the spare money of one month, each another amount, for each had bought something. The transfer that came to
// the server first stays with both its sides, or the one that somebody changed by hand. The others are named.
func TestTheSpareMoneyOfOneMonthOnDevicesApart(t *testing.T) {
	out := transfer.RowID(transfer.MonthlySweep+"|2026-09", "out")
	for _, devices := range []int{2, 3} {
		for _, order := range homeDevOrders(devices) {
			for changes := -1; changes < devices; changes++ { // the device on which somebody changes the transfer
				homeBillStory(t, fmt.Sprint("one month ", order, " changed ", changes), devices, homePaidBill{}, func(r *homeRun) {
					var moved []int64
					for i := range r.devs {
						r.must(i, "buy", homeBuy(fmt.Sprint("b", i), "bill", "USD", "c7", int64(1+i)*100_00, homeDue))
						r.must(i, "opens the app", homeRoutine)
						if i == changes {
							r.must(i, "changes the transfer", homeEdit(out, func(d *transactions.Draft) { d.Amount = homeAmount(33_33, "USD") }))
						}
						row, _ := homeRow(r.devs[i].data(), out)
						moved = append(moved, -row.Amount.Amount)
					}
					stays := order[0]
					if changes >= 0 {
						stays = changes
					}
					if r.meet(order...) {
						r.t.Error("somebody is asked")
					}
					for i := range r.devs {
						ds := r.devs[i].data()
						left, _ := homeRow(ds, out)
						came, _ := homeRow(ds, transfer.RowID(transfer.MonthlySweep+"|2026-09", "in"))
						if left.Amount.Amount != -moved[stays] || came.Amount.Amount != moved[stays] {
							r.t.Errorf("device %c has %d and %d, want %d", 'a'+i, left.Amount.Amount, came.Amount.Amount, moved[stays])
						}
						gone := fmt.Sprintf(" run %d", moved[i])
						if told := r.paidTwice(i); strings.Contains(told, gone) == (i == stays) {
							r.t.Errorf("device %c moved %v, %c stays, and it is told %q", 'a'+i, moved, 'a'+stays, told)
						}
					}
					if changes < 0 {
						r.runsAreExact()
					}
				})
			}
		}
	}
}
