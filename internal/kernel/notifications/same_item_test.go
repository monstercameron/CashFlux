// SPDX-License-Identifier: MIT

package notifications

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

// An alert that is the same is not saved again, so every part of it has to be compared: a part that
// sameItem forgets would keep its old value on the page. The test changes each field in turn, also
// those that are added later.
func TestEveryPartOfAnAlertIsCompared(t *testing.T) {
	var walk func(path string, at func(*notifyfeed.Item) reflect.Value)
	walk = func(path string, at func(*notifyfeed.Item) reflect.Value) {
		var a, b notifyfeed.Item
		field := at(&b)
		switch kind := field.Kind(); {
		case field.Type() == reflect.TypeFor[copytext.Text]():
			field.Set(reflect.ValueOf(copytext.Text{Key: "x"}))
		case kind == reflect.Struct:
			for i := range field.NumField() {
				walk(path+"."+field.Type().Field(i).Name, func(item *notifyfeed.Item) reflect.Value { return at(item).Field(i) })
			}
			return
		case kind == reflect.String:
			field.SetString("x")
		case kind == reflect.Bool:
			field.SetBool(true)
		case kind == reflect.Int64 || kind == reflect.Int:
			field.SetInt(1)
		case kind == reflect.Pointer:
			field.Set(reflect.New(field.Type().Elem()))
		default:
			t.Fatalf("%s is a %s: say here how to change it", path, kind)
		}
		if sameItem(a, b) || sameItem(b, a) {
			t.Errorf("a changed %s is not noticed", path)
		}
		if !sameItem(b, b) {
			t.Errorf("an alert with %s differs from itself", path)
		}
	}
	walk("Item", func(item *notifyfeed.Item) reflect.Value { return reflect.ValueOf(item).Elem() })

	ten, eleven := money.New(10, "USD"), money.New(11, "USD")
	if sameItem(notifyfeed.Item{Amount: &ten}, notifyfeed.Item{Amount: &eleven}) {
		t.Error("another amount is not noticed")
	}
}

// Figures in a sentence come back from the store as another kind of number, which is no change.
func TestTheFiguresOfASentenceAreCompared(t *testing.T) {
	text := func(args ...any) copytext.Text { return copytext.Text{Key: "k", Args: args} }
	for _, c := range []struct {
		a, b copytext.Text
		same bool
	}{
		{text("Rent", 3), text("Rent", int64(3)), true},
		{text(int32(3)), text(3), true},
		{text(3), text(4), false},
		{text(3), text("3"), false},
		{text("Rent"), text("Gym"), false},
		{text("Rent"), text("Rent", 1), false},
		{text(1.5), text(1.5), true},
		{text(1.5), text(2.5), false},
	} {
		if sameText(c.a, c.b) != c.same || sameText(c.b, c.a) != c.same {
			t.Errorf("%v and %v: want same = %v", c.a.Args, c.b.Args, c.same)
		}
	}
}
