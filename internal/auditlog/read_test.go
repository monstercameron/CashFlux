// SPDX-License-Identifier: MIT

package auditlog_test

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An amount is recorded with its exact value, so it can be shown as money instead of as data (#593).
func TestRecordedAmountsReadBackExactly(t *testing.T) {
	for _, amount := range []money.Money{
		money.New(-4000, "USD"), money.New(0, "JPY"), money.New(math.MinInt64, "KWD"), money.New(math.MaxInt64, "USD"),
	} {
		before := []byte(`{"amount":{"Amount":1,"Currency":"EUR"}}`)
		after := []byte(`{"amount":{"Amount":` + money.FormatMinor(amount.Amount, 0) + `,"Currency":"` + amount.Currency + `"}}`)
		changes := auditlog.DiffJSON(before, after, nil, nil)
		if len(changes) != 1 {
			t.Fatalf("%v: got %+v", amount, changes)
		}
		if got, ok := auditlog.ReadAmount(changes[0].After); !ok || got != amount {
			t.Errorf("recorded %v, read back %v (%v)", amount, got, ok)
		}
	}
	for _, text := range []string{"", "—", "4000", "{}", `{"Amount":1}`, `{"Amount":1.5,"Currency":"USD"}`, `{"Amount":1,"Currency":""}`,
		`{"Amount":1,"Currency":"USD","More":2}`, `{"Amount":99999999999999999999,"Currency":"USD"}`, `{"Amount":-40…`} {
		if got, ok := auditlog.ReadAmount(text); ok {
			t.Errorf("%q was read as %v", text, got)
		}
	}
}

func TestDataIsNotReadable(t *testing.T) {
	for text, want := range map[string]bool{
		`{"Amount":-4000,"Currency":"USD"}`: false, "Groceries": false, "[draft] note": false, "{x}": false, "": false,
		`[{"categoryId":"c1","amount":{"Amo…`: true, `{"a":1}`: true, `["a"]`: true,
	} {
		for _, change := range []auditlog.FieldChange{{Before: text}, {After: text}} {
			if _, _, readable := change.Values(); readable == want {
				t.Errorf("%+v: readable is %v", change, readable)
			}
		}
	}
}

func TestValuesAreAmountsOrText(t *testing.T) {
	before, after, readable := auditlog.FieldChange{Before: "Groceries", After: `{"Amount":-4000,"Currency":"USD"}`}.Values()
	if !readable || before.Amount != nil || before.Text != "Groceries" || after.Amount == nil || *after.Amount != money.New(-4000, "USD") {
		t.Errorf("got %+v and %+v (%v)", before, after, readable)
	}
}

func TestListsAndLongTexts(t *testing.T) {
	long := strings.Repeat("é", 40)
	changes := auditlog.DiffJSON([]byte(`{"tags":["a"],"n":1,"note":"","splits":[{"a":1}]}`),
		[]byte(`{"tags":["a","b"],"n":2.50,"note":"`+long+`","splits":[]}`), nil, nil)
	want := []auditlog.FieldChange{
		{Field: "n", Before: "1", After: "2.50"},
		{Field: "note", Before: "—", After: strings.Repeat("é", 29) + "…"},
		{Field: "splits", Before: `[{"a":1}]`, After: "—"},
		{Field: "tags", Before: "a", After: "a, b"},
	}
	if !reflect.DeepEqual(changes, want) {
		t.Errorf("got %+v", changes)
	}
}

// Ids are not in the order of time: "ae-10" comes before "ae-2" as text (#595).
func TestSortGoesByTimeAndNotById(t *testing.T) {
	entries := []auditlog.Entry{
		{ID: "undated"}, {ID: "ae-2", At: t0}, {ID: "ae-10", At: t0.Add(time.Hour)}, {ID: "ae-9", At: t0.Add(-time.Hour)}, {ID: "ae-3", At: t0},
	}
	auditlog.Sort(entries)
	var ids []string
	for _, e := range entries {
		ids = append(ids, e.ID)
	}
	if want := []string{"ae-10", "ae-3", "ae-2", "ae-9", "undated"}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
}

func TestUndoneFollowsTheLatestWord(t *testing.T) {
	entries := []auditlog.Entry{
		{ID: "redo", At: t0.Add(2 * time.Minute), Action: auditlog.ActionRedone, Undoes: []string{"undo-b"}},
		{ID: "undo-a", At: t0.Add(time.Minute), Action: auditlog.ActionUndone, Undoes: []string{"a"}},
		{ID: "undo-b", At: t0.Add(time.Minute), Action: auditlog.ActionUndone, Undoes: []string{"b"}},
		{ID: "a", At: t0, Action: "added"}, {ID: "b", At: t0, Action: "added", Undoes: []string{"x"}},
	}
	undone := auditlog.Undone(entries)
	if len(undone) != 1 || undone["a"].ID != "undo-a" {
		t.Errorf("got %+v", undone)
	}
}
