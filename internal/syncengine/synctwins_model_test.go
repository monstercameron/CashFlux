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
// plays the shorter histories; SYNC_TWINS_ALL=1 plays all 2,440.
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
							if bad := playTwins(t, kind, phone, laptop, old, laptopFirst); bad != "" {
								t.Errorf("%d are old, laptop %v, laptop first %v: %s", old, laptop, laptopFirst, bad)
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

func playTwins(t *testing.T, kind string, phoneDoes, laptopDoes []string, old int, laptopFirst bool) (problem string) {
	t.Helper()
	phone, laptop := paperPair(t)
	command, do, undo := "recurring.pay", payRent(1200), takeRentBack
	if kind == "payment" {
		command = "transactions.add"
		do = func(ds *store.Dataset) {
			ds.Transactions = append(ds.Transactions, paperPayment("rent-june", "checking", 1200))
		}
		undo = func(ds *store.Dataset) { ds.Transactions = nil }
	}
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
			changes = append(changes, p.do(fmt.Sprint(side, i), name, at.Add(time.Duration(i)*time.Minute), undoes, change))
		}
		return changes
	}
	phoneAt, laptopAt := paperDay, paperDay.Add(time.Hour)
	if laptopFirst {
		phoneAt, laptopAt = laptopAt, phoneAt
	}
	all := play(phone, "p", phoneDoes, phoneAt)
	play(laptop, "l", laptopDoes, laptopAt)
	var colliding []RecordKey
	if waiting := flatten(slices.Concat(all[old:]...)); slices.ContainsFunc(waiting, func(c store.RecordChange) bool { return c.Table == transactionTable }) {
		colliding = []RecordKey{{Table: transactionTable, ID: "rent-june"}}
	}
	got, dropped := phone.combine(laptop, slices.Concat(all[old:]...), paperDay.Add(2*time.Hour), colliding...)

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
	if net != there {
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
			if !undone[e.ID] && strings.HasSuffix(e.Command, command+".undo") && !slices.Contains(activityOf(got), id) {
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
