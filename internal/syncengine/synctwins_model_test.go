// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestSyncTwinsFollowsTheSpecification plays every history of formal/workflows/SyncTwins.tla through the
// real merge and holds the result against its rules. Both devices do the same command, undo it, put it
// back and do it anew. The first steps of the phone can be some that another choice dropped. Every run
// plays the shorter histories; SYNC_TWINS_ALL=1 plays all of them.
func TestSyncTwinsFollowsTheSpecification(t *testing.T) {
	phoneSteps, laptopSteps := 5, 3
	if os.Getenv("SYNC_TWINS_ALL") != "" {
		phoneSteps, laptopSteps = 6, 5
	}
	for _, kind := range []string{"payment", "bill"} {
		for _, phone := range twinHistories(phoneSteps) {
			t.Run(fmt.Sprint(kind, phone), func(t *testing.T) {
				t.Parallel()
				for _, laptop := range twinHistories(laptopSteps) {
					for old := range len(phone) {
						for _, laptopFirst := range []bool{false, true} {
							h := twinHistory{phone: phone, laptop: laptop, old: old, laptopFirst: laptopFirst}
							for h.sentAgain = range len(laptop) + 1 {
								for _, state := range [][2]bool{{false, false}, {true, false}, {false, true}} {
									if h.cleared, h.forgotten = state[0], state[1]; h.forgotten && old == 0 {
										continue
									}
									if bad := playTwins(t, kind, h); bad != "" {
										t.Errorf("%+v: %s", h, bad)
									}
								}
							}
						}
					}
				}
			})
		}
	}
}

// twinHistories are all series of up to n steps with at least one. "do" is the command anew, "undo" takes
// back what is there, and "back" is the undo of the undo.
func twinHistories(n int) (out [][]string) {
	var grow func(all []string)
	grow = func(all []string) {
		if len(all) > 0 {
			out = append(out, slices.Clone(all))
		}
		if len(all) == n {
			return
		}
		if len(all) > 0 && all[len(all)-1] != "undo" {
			grow(append(slices.Clone(all), "undo"))
			return
		}
		grow(append(slices.Clone(all), "do"))
		if len(all) > 0 {
			grow(append(slices.Clone(all), "back"))
		}
	}
	grow(nil)
	return out
}

// twinHistory is what both devices did before the phone combines.
type twinHistory struct {
	phone, laptop []string
	old           int  // so many of the phone's steps were sent, and another choice dropped them
	laptopFirst   bool // by the clock
	sentAgain     int  // the waiting list begins with what the server had after so many steps of the laptop
	cleared       bool // the values of what the laptop did were cleared, so the phone gives way
	forgotten     bool // the old steps are from more than a year ago, too long for Activity
}

func playTwins(t *testing.T, kind string, h twinHistory) (problem string) {
	t.Helper()
	phoneDoes, laptopDoes, old, laptopFirst := h.phone, h.laptop, h.old, h.laptopFirst
	phone, laptop := paperPair(t)
	command, do, undo := "recurring.pay", payRent(1200), takeRentBack
	if kind == "payment" {
		command = "transactions.add"
		do = func(ds *store.Dataset) {
			ds.Transactions = append(ds.Transactions, paperPayment("rent-june", "checking", 1200))
		}
		undo = func(ds *store.Dataset) { ds.Transactions = nil }
	}
	var server store.Dataset
	play := func(p *paperDevice, side string, does []string, at time.Time) (changes [][]store.RecordChange) {
		names := []string{}
		for i, s := range does {
			name, undoes, change := command, "", do
			if s != "do" {
				name, undoes = names[i-1]+".undo", fmt.Sprint(side, i-1)
			}
			if s == "undo" {
				change = undo
			}
			names = append(names, name)
			when := at.Add(time.Duration(i) * time.Minute)
			if side == "p" && h.forgotten && i < old {
				when = when.AddDate(-1, -1, 0)
			}
			changes = append(changes, p.do(fmt.Sprint(side, i), name, when, undoes, change))
			if side == "l" && i+1 == h.sentAgain {
				server = p.ds
			}
		}
		return changes
	}
	phoneAt, laptopAt := paperDay, paperDay.Add(time.Hour)
	if laptopFirst {
		phoneAt, laptopAt = laptopAt, phoneAt
	}
	all := play(phone, "p", phoneDoes, phoneAt)
	play(laptop, "l", laptopDoes, laptopAt)
	waits := slices.Concat(all[old:]...)
	if h.sentAgain > 0 {
		waits = slices.DeleteFunc(waits, func(c store.RecordChange) bool { return c.Table != auditLogTable })
		waits = append(waits, changesBetween(t, server, phone.ds)...)
		if was, is := server.KV[bills.PaidKey], phone.ds.KV[bills.PaidKey]; was != is {
			waits = append(waits, store.RecordChange{Table: valueTable, ID: bills.PaidKey, Before: phone.raw(was), After: phone.raw(is)})
		}
	}
	if h.cleared {
		for i, e := range laptop.ds.AuditEntries {
			laptop.ds.AuditEntries[i] = e.WithoutValues()
		}
	}
	var colliding []RecordKey
	if waiting := flatten(waits); slices.ContainsFunc(waiting, func(c store.RecordChange) bool { return c.Table == transactionTable }) {
		colliding = []RecordKey{{Table: transactionTable, ID: "rent-june"}}
	}
	got, dropped := phone.combine(laptop, waits, paperDay.Add(2*time.Hour), colliding...)

	there := len(got.Transactions)
	if kind == "bill" && strings.Contains(got.KV[bills.PaidKey], rentMark) != (there == 1) {
		problem += fmt.Sprintf("the bill has %d payments and the marks %s; ", there, got.KV[bills.PaidKey])
	}
	net := 0
	for _, e := range got.AuditEntries {
		if e.Command == joinCommand {
			continue
		}
		step := phoneDoes
		if e.ID[:1] == "l" {
			step = laptopDoes
		}
		var i int
		if _, err := fmt.Sscan(e.ID[1:], &i); err != nil {
			t.Fatal(err)
		}
		if step[i] == "undo" {
			net--
		} else {
			net++
		}
	}
	// Whether a command without its values marked the same bills is not known, so it does not stand for the
	// one that was dropped here. Then Activity can tell of the payment twice. It is there once.
	twice := h.cleared && old > 0 && net == there+1
	if net != there && !twice && !h.forgotten {
		problem += fmt.Sprintf("Activity %v makes %d of them, there are %d; ", activityOf(got), net, there)
	}
	undone := map[string]bool{}
	for _, e := range got.AuditEntries {
		for _, id := range e.Undoes {
			undone[id] = true
		}
	}
	for _, e := range got.AuditEntries {
		for _, id := range e.Undoes {
			if !h.forgotten && !undone[e.ID] && strings.HasSuffix(e.Command, command+".undo") && !slices.Contains(activityOf(got), id) {
				problem += fmt.Sprintf("Activity %v has %s without the %s that it undid; ", activityOf(got), e.ID, id)
			}
		}
	}
	for _, id := range dropped {
		if slices.Contains(activityOf(got), id) {
			problem += fmt.Sprintf("%s is named as lost and is there; ", id)
		}
	}
	return problem
}
