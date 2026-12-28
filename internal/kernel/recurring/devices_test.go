// SPDX-License-Identifier: MIT

package recurring

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// device is one of two that hold the same household.
type device struct {
	*kerneltest.Fixture
	api      API
	receipts []kernel.Receipt
}

// note keeps what can be undone.
func (d *device) note(receipt kernel.Receipt) {
	if receipt.Changed() {
		d.receipts = append(d.receipts, receipt)
	}
}

// takeOver is the step Sync of the model: d gets every record that from has. The item itself is one record,
// so it is that of either side. The two lists have what is on either (internal/syncengine/lists.go).
func (d *device) takeOver(t *testing.T, from *device, withItem bool) {
	t.Helper()
	mine := d.Store.Dump()
	for table, rows := range from.Store.Dump() {
		if table == kernel.Recurring.Table() && !withItem {
			continue
		}
		for id, raw := range rows {
			switch id {
			case bills.PaidKey:
				raw = both(t, mine[table][id], raw, func(a, b map[string]int64) map[string]int64 {
					out := map[string]int64{}
					maps.Copy(out, a)
					maps.Copy(out, b)
					return out
				})
			case billmatch.RefusedKey:
				raw = both(t, mine[table][id], raw, func(a, b []string) []string {
					for _, pair := range a {
						if !slices.Contains(b, pair) {
							b = append(b, pair)
						}
					}
					return b
				})
			}
			if raw != mine[table][id] {
				d.Store.Write(t, table, id, json.RawMessage(raw))
			}
		}
	}
	kerneltest.Seed(t, d.Fixture, kernel.History, kerneltest.All(t, from.Fixture, kernel.History)...)
}

// both combines two versions of a list that is saved as text.
func both[T any](t *testing.T, a, b string, combine func(a, b T) T) string {
	t.Helper()
	read := func(raw string) T {
		var text string
		var out T
		if raw == "" {
			return out
		}
		if err := json.Unmarshal([]byte(raw), &text); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	text, err := json.Marshal(combine(read(a), read(b)))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(string(text))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// become makes d a copy of from, also of what is gone there.
func (d *device) become(t *testing.T, from *device) {
	t.Helper()
	d.takeOver(t, from, true)
	theirs := from.Store.Dump()
	for table, rows := range d.Store.Dump() {
		for id := range rows {
			if raw, ok := theirs[table][id]; !ok {
				d.Store.Write(t, table, id, nil)
			} else if raw != rows[id] {
				d.Store.Write(t, table, id, json.RawMessage(raw))
			}
		}
	}
}

// Two devices follow the steps of formal/recurring/Occurrence.tla, each for itself, and take over what the
// other one has at any time. As in the model, a match is taken apart and a command is undone while both have
// the same.
func TestTwoDevicesFollowTheModel(t *testing.T) {
	seen, steps := map[string]int{}, []string{"day", "post", "post", "pay", "mark", "bank", "sync", "sync", "alike", "alike", "unmatch", "undo"}
	for run := range uint64(200) {
		pick := rand.New(rand.NewPCG(316, run)).IntN
		start := bill("gym", day(3, 1))
		start.Cadence, start.Autopost = domain.CadenceWeekly, true
		var devices [2]*device
		for i := range devices {
			f, api := setup(t, start)
			f.Clock.Set(day(3, 1))
			devices[i] = &device{Fixture: f, api: api}
		}
		refusals, takenBack := map[string]bool{}, map[time.Time]bool{}
		for step := range 30 {
			n := pick(2)
			d, other := devices[n], devices[1-n]
			nth := pick(5)
			due, name := day(3, 1).AddDate(0, 0, 7*nth), steps[pick(len(steps))]
			alike := reflect.DeepEqual(d.Store.Dump(), other.Store.Dump())
			var err error
			switch name {
			case "day":
				for _, each := range devices {
					each.Clock.Set(each.Kernel.Now().AddDate(0, 0, 3))
				}
			case "post":
				var posted Posted
				posted, err = d.api.PostDue(t.Context())
				d.note(posted.Receipt)
			case "pay":
				var paid Paid
				if paid, err = d.api.Pay(t.Context(), Payment{ID: "gym", Due: due}); paid.Changed() {
					delete(takenBack, due)
				}
				d.note(paid.Receipt)
			case "mark":
				var marked kernel.Receipt
				marked, err = d.api.MarkPaid(t.Context(), bills.RecurringBill("gym"), due)
				d.note(marked)
			case "bank": // both devices get the same payment, each when it asks the bank
				mustDo(t, d.Fixture, func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: fmt.Sprint("bank-", nth), AccountID: "chk", Date: due.AddDate(0, 0, 1),
						Payee: "GYM", Desc: fmt.Sprint("card ", step), Amount: usd(-3010), Source: domain.TxnSourceImported})
				})
			case "sync":
				d.takeOver(t, other, pick(2) == 0)
			case "alike":
				d.takeOver(t, other, pick(2) == 0)
				other.become(t, d)
			case "unmatch":
				links := kerneltest.All(t, d.Fixture, kernel.TxnLinks)
				if len(links) == 0 || !alike {
					continue
				}
				link := links[pick(len(links))]
				refusals[billmatch.Key("gym", link.OccurrenceDate)+link.Primary()] = true
				if _, err = d.api.Unmatch(t.Context(), Match{TransactionID: link.Primary()}); err == nil {
					other.become(t, d)
				}
			case "undo":
				if len(d.receipts) == 0 || !alike {
					continue
				}
				before := bookedDays(t, d.Fixture)
				last := d.receipts[len(d.receipts)-1]
				d.receipts = d.receipts[:len(d.receipts)-1]
				var undone kernel.Receipt
				if undone, err = d.Undo(t.Context(), last); errors.Is(err, kernel.ErrConflict) || err == nil && !undone.Changed() {
					continue
				}
				other.become(t, d)
				after := bookedDays(t, d.Fixture)
				for day := range before {
					if !after[day] {
						takenBack[day] = true
					}
				}
			}
			if err != nil && !errors.Is(err, kernel.ErrInvalid) {
				t.Fatalf("run %d, step %d, %s: %v", run, step, name, err)
			}
			if err == nil {
				seen[name]++
			}
			for _, each := range devices {
				checkCopy(t, each, refusals, takenBack)
			}
			if t.Failed() {
				t.Fatalf("run %d, step %d: %s %s on device %d", run, step, name, due.Format(time.DateOnly), n)
			}
		}
		for _, each := range devices {
			if paidTwice(t, each) {
				each.Broken("one device booked a due date and the other matched the payment of the bank to it before they synced", integrity.CheckPaidTwice)
				seen["paid twice"]++
			}
		}
	}
	if seen["paid twice"] == 0 {
		t.Error("no due date was booked on one device and matched on the other")
	}
	for _, name := range steps {
		if seen[name] < 20 {
			t.Errorf("%s only happened %d times", name, seen[name])
		}
	}
}

// paidTwice reports whether a due date is booked and has a payment of the bank as well. The model leaves that
// out: each device was right about what it knew. The check of the books names it, so that a person can decide.
func paidTwice(t *testing.T, d *device) bool {
	t.Helper()
	paid := bookedDays(t, d.Fixture)
	return slices.ContainsFunc(kerneltest.All(t, d.Fixture, kernel.TxnLinks), func(link domain.TxnLink) bool { return paid[link.OccurrenceDate] })
}

// checkCopy checks the invariants BookedOnce, NothingForgotten, PersonDecides and StaysBack of the model.
func checkCopy(t *testing.T, d *device, refusals map[string]bool, takenBack map[time.Time]bool) {
	t.Helper()
	paid, rows := bookedDays(t, d.Fixture), 0
	for _, row := range booked(t, d.Fixture) {
		if row.Source == domain.TxnSourceRecurring {
			rows++
		}
	}
	if rows != len(paid) {
		t.Errorf("%d payments were booked for %d due dates", rows, len(paid))
	}
	for day := range paid {
		if takenBack[day] {
			t.Errorf("%s was booked again", day.Format(time.DateOnly))
		}
	}
	for _, link := range kerneltest.All(t, d.Fixture, kernel.TxnLinks) {
		if key := billmatch.Key("gym", link.OccurrenceDate); refusals[key+link.Primary()] {
			t.Errorf("%s was matched to %s again", key, link.Primary())
		}
	}
	next := item(t, d.Fixture, "gym").NextDue
	_, err := kernel.Query(t.Context(), d.Kernel, func(r kernel.Reader) (struct{}, error) {
		known, err := readDates(r)
		for due := day(3, 1); err == nil && due.Before(next); due = due.AddDate(0, 0, 7) {
			var done bool
			if done, err = known.dealtWith("gym", due); err == nil && !done {
				t.Errorf("%s is open but %s is next", due.Format(time.DateOnly), next.Format(time.DateOnly))
			}
		}
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}
}
