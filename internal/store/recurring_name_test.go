// SPDX-License-Identifier: MIT

package store

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

var recurringToday = time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)

func recurringItem(id, label string, minor int64) domain.Recurring {
	return domain.Recurring{ID: id, Label: label, Amount: money.New(minor, "USD"), Cadence: domain.CadenceMonthly, NextDue: recurringToday.AddDate(0, 0, 3)}
}

// ingress returns the recurring items of a household after each way of loading it.
func ingress(t *testing.T, items ...domain.Recurring) map[string][]domain.Recurring {
	t.Helper()
	ds := Dataset{SchemaVersion: SchemaVersion, Recurring: items}
	raw, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(imported.AuditEntries) != 0 {
		t.Errorf("the history tells about it: %+v", imported.AuditEntries)
	}
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Load(ds); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.ListRecurring()
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]domain.Recurring{"Import": imported.Recurring, "Load": loaded}
}

// A bill without a name is counted like any other.
func TestABillWithoutANameIsCounted(t *testing.T) {
	items := []domain.Recurring{
		recurringItem("rent", "Rent", -1_400_00), recurringItem("unnamed", "", -50_00), recurringItem("blank", "  ", -7_00), recurringItem("pay", "", 2_000_00),
	}
	for way, items := range ingress(t, items...) {
		names := map[string]string{}
		for _, r := range items {
			names[r.ID] = r.Label
		}
		if names["rent"] != "Rent" || names["unnamed"] != "Payment without a name" || names["blank"] != "Payment without a name" || names["pay"] != "Income without a name" {
			t.Errorf("%s: names %q", way, names)
		}
		var sum int64
		for _, b := range bills.OccurrencesWithin(nil, items, recurringToday, recurringToday.AddDate(0, 0, 7), currency.Rates{}) {
			sum += b.Amount.Amount
		}
		if want := int64(1_400_00 + 50_00 + 7_00); sum != want {
			t.Errorf("%s: the bills of the week are %d, want %d", way, sum, want)
		}
	}
	if items[1].Label != "" {
		t.Error("the caller's dataset was changed")
	}
}

// An item without an ID gets the same one every time, so that two devices that load the same file
// have one bill after a sync and not two.
func TestAnItemWithoutAnIDGetsTheSameOneEveryTime(t *testing.T) {
	load := func() map[string][]domain.Recurring {
		return ingress(t, recurringItem("", "Water", -20_00), recurringItem("", "Water", -20_00), recurringItem("", "", -5_00))
	}
	ids := func(items []domain.Recurring) map[string]string {
		out := map[string]string{}
		for _, r := range items {
			out[r.ID] = r.Label
		}
		return out
	}
	first, second := load(), load()
	want := ids(first["Import"])
	if _, empty := want[""]; empty || len(want) != 3 {
		t.Fatalf("the IDs are not all there and different: %q", want)
	}
	for name, items := range map[string][]domain.Recurring{"Load": first["Load"], "a second Import": second["Import"], "a second Load": second["Load"]} {
		got := ids(items)
		for id, label := range want {
			if got[id] != label {
				t.Errorf("%s gives %q, the first Import %q", name, got, want)
				break
			}
		}
	}
}
