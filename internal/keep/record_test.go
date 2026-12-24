// SPDX-License-Identifier: MIT

package keep_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
)

// change is one that can be taken back, as in formal/saved/Record.tla.
type change struct {
	was, is int    // the values whose name the record showed before it and after it
	name    string // the one before it
	receipt kernel.Receipt
}

// value is a state of the record: its number, the value whose name it shows, that name, and the values
// that it was made on.
type value struct {
	number, shows int
	name          string
	made          map[int]bool
}

func (v value) next(number, shows int, name string) value {
	made := maps.Clone(v.made)
	made[number] = true
	return value{number, shows, name, made}
}

// record runs the app beside the model of formal/saved/Record.tla.
type record struct {
	t         *testing.T
	disk      *disk
	window    *window
	area      *apphost.Host
	memory    value
	stored    value
	log, kept []change // in memory and on the disk
	confirmed map[int]bool
	number    int
}

func (r *record) start() {
	r.t.Helper()
	r.window = open(r.t, r.disk)
	host, err := apphost.New(r.window.app, apphost.Options{Observers: []kernel.Observer{r.window.Keeper}})
	ok(r.t, err)
	r.area = host
}

func (r *record) row(area *apphost.Host) events.Row {
	r.t.Helper()
	page, err := area.Events.Page(r.t.Context())
	ok(r.t, err)
	if len(page.Events) != 1 {
		r.t.Fatalf("%d events", len(page.Events))
	}
	return page.Events[0]
}

func (r *record) rename(area *apphost.Host, name string) kernel.Receipt {
	r.t.Helper()
	row := r.row(area)
	row.Name = name
	saved, err := area.Events.Edit(r.t.Context(), events.Edit{Draft: row.Draft, Stamp: row.Stamp})
	ok(r.t, err)
	return saved.Receipt
}

func (r *record) edit() {
	r.number++
	name := fmt.Sprintf("name %d", r.number)
	receipt := r.rename(r.area, name)
	r.log = append(slices.Clone(r.log), change{r.memory.shows, r.number, r.memory.name, receipt})
	r.memory = r.memory.next(r.number, r.number, name)
}

func (r *record) undo(at int) {
	r.t.Helper()
	each := r.log[at]
	receipt, err := r.area.Kernel.Undo(r.t.Context(), each.receipt)
	if fits := each.is == r.memory.shows; fits != (err == nil) {
		r.t.Fatalf("taking %d back from %d: %v", each.is, r.memory.shows, err)
	} else if !fits {
		return
	}
	r.number++
	r.log = append(slices.Delete(slices.Clone(r.log), at, at+1), change{r.memory.shows, each.was, r.memory.name, receipt})
	r.memory = r.memory.next(r.number, each.was, each.name)
}

func (r *record) save(fails bool) {
	r.t.Helper()
	if fails {
		r.disk.fails = keep.ErrFull
	}
	err := r.window.Save(r.t.Context())
	r.disk.fails = nil
	if err == nil {
		r.stored, r.kept = r.memory, r.log
		r.confirmed[r.memory.number] = true
	} else if !fails {
		r.t.Fatal(err)
	}
}

// crash closes the window without a word, and starts another one.
func (r *record) crash() {
	r.t.Helper()
	r.start()
	r.memory, r.log = r.stored, r.kept
}

// other changes the record in a second window, which stands for another device.
func (r *record) other() {
	r.t.Helper()
	if r.memory.number != r.stored.number {
		return // this window would stop and ask: TestAWindowWithChangesStops
	}
	second := open(r.t, r.disk)
	host, err := apphost.New(second.app, apphost.Options{Observers: []kernel.Observer{second.Keeper}})
	ok(r.t, err)
	r.number++
	name := fmt.Sprintf("other %d", r.number)
	r.rename(host, name)
	ok(r.t, second.Save(r.t.Context()))
	ok(r.t, r.window.Elsewhere(r.t.Context()))
	r.memory = r.memory.next(r.number, r.number, name)
	r.stored, r.kept = r.memory, r.log
	r.confirmed[r.number] = true
}

func (r *record) check(step string) {
	r.t.Helper()
	if got := r.row(r.area).Name; got != r.memory.name {
		r.t.Fatalf("after %s the window shows %q, want %q", step, got, r.memory.name)
	}
	r.disk.holds(r.t, r.stored.name)
	for number := range r.confirmed {
		if !r.stored.made[number] {
			r.t.Fatalf("after %s the saved value %d is lost", step, number)
		}
	}
}

// Random ways of editing, saving, failing, crashing, starting again, taking back and changing the record
// elsewhere go as the model says. A change that was called saved is never lost, and taking a change back
// never replaces a newer one.
func TestOneRecordGoesAsTheModelSays(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			random := rand.New(rand.NewPCG(seed, 304))
			first := value{made: map[int]bool{0: true}, name: "name 0"}
			r := &record{t: t, disk: newDisk(), memory: first, stored: first, confirmed: map[int]bool{0: true}}
			r.start()
			_, err := r.area.Events.Add(t.Context(), events.Draft{ID: "trip", Name: first.name, FirstDay: time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)})
			ok(t, err)
			ok(t, r.window.Save(t.Context()))
			for range 40 {
				step := []string{"edit", "edit", "undo", "undo", "save", "failed save", "crash", "other"}[random.IntN(8)]
				switch step {
				case "edit":
					r.edit()
				case "undo":
					if len(r.log) > 0 {
						// Mostly the newest one, which can be taken back.
						r.undo(max(len(r.log)-1-random.IntN(3), 0))
					}
				case "save", "failed save":
					r.save(step == "failed save")
				case "crash":
					r.crash()
				case "other":
					r.other()
				}
				r.check(step)
			}
		})
	}
}
