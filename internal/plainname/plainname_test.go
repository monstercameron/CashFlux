// SPDX-License-Identifier: MIT

package plainname

import (
	"reflect"
	"testing"
)

func TestClean(t *testing.T) {
	for name, want := range map[string]string{
		"Food": "Food", " Eating  out ": " Eating  out ", "": "", "עדן": "עדן", "👨‍👩‍👧": "👨‍👩‍👧", // as they are
		"Food\x00": "Food", "F\x00o\x00o\x00d\x00": "Food", "Food\n": "Food", "Eating\r\nout": "Eating out", "Eating \n\t out": "Eating out",
		"Eating\u2028out": "Eating out", "a\u0085b": "a b", "\x1b[1mFood": "[1mFood", "\x00\n": "",
		"Fo\u200bod": "Food", "Fo\u200cod": "Food", "\ufeffFood": "Food", "\u202eDOOF": "DOOF", "\u2066Food\u2069": "Food",
		"Fo\u200eod": "Food", "Fo\u200fod": "Food", "Fo\u061cod": "Food", "Fo\u2060od": "Food", "Fo\u00adod": "Food",
	} {
		if got := Clean(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
		if again := Clean(Clean(name)); again != want {
			t.Errorf("%q: cleaned twice it is %q", name, again)
		}
	}
}

func TestInChangesOnlyItsOwnLists(t *testing.T) {
	type person struct{ ID, Name, Notes string }
	type entry struct{ Payee, Desc string }
	type dataset struct {
		People  []person
		Entries []entry
		Tags    []string
		Version int
	}
	people, entries := []person{{"a", "Ana", "x\ny"}, {"b", "B\no", "x\ny"}}, []entry{{"Baker", "bread"}}
	ds := dataset{People: people, Entries: entries, Tags: []string{"a\nb"}, Version: 3}
	In(&ds)
	if want := []person{{"a", "Ana", "x\ny"}, {"b", "B o", "x\ny"}}; !reflect.DeepEqual(ds.People, want) || people[1].Name != "B\no" {
		t.Errorf("got %q, and what was handed in is %q", ds.People, people)
	}
	if &ds.Entries[0] != &entries[0] || ds.Tags[0] != "a\nb" {
		t.Error("a list without such a name is another one")
	}
}
