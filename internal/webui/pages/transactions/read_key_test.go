// SPDX-License-Identifier: MIT

package transactions

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestDetailsKeyIgnoresPointerAddresses(t *testing.T) {
	makeDetails := func(sugCat string, backMinor int64, usualCount int) transactions.Details {
		of := money.New(-5000, "USD")
		back := money.New(backMinor, "USD")
		loose := money.New(100, "USD")
		excess := money.New(200, "USD")
		bal := money.New(90000, "USD")
		belAmt := money.New(1500, "USD")
		return transactions.Details{
			Row: transactions.Row{
				Payee:     "Market",
				Amount:    money.New(-4000, "USD"),
				Of:        &of,
				Back:      &back,
				Loose:     &loose,
				Excess:    &excess,
				Balance:   &bal,
				Suggested: &transactions.Suggestion{CategoryID: sugCat, Category: "Groceries", Why: transactions.WhyBefore, Count: 4},
			},
			Belongs: []transactions.Belongs{{Kind: transactions.LinkBill, RecordID: "b1", Name: "Rent", Amount: &belAmt}},
			Usual:   &transactions.Usual{Low: money.New(2000, "USD"), High: money.New(6000, "USD"), Count: usualCount, Total: money.New(12000, "USD")},
		}
	}
	a := makeDetails("food", 500, 3)
	b := makeDetails("food", 500, 3)
	if a.Suggested == b.Suggested || a.Back == b.Back || a.Usual == b.Usual || a.Belongs[0].Amount == b.Belongs[0].Amount {
		t.Fatal("test setup: expected distinct pointers")
	}
	if detailsKey(a) != detailsKey(b) {
		t.Fatalf("equal details with freshly allocated pointers produced different keys")
	}
	if detailsKey(a) == detailsKey(makeDetails("dining", 500, 3)) {
		t.Fatal("expected different key when Suggested changes")
	}
	if detailsKey(a) == detailsKey(makeDetails("food", 600, 3)) {
		t.Fatal("expected different key when Back changes")
	}
	if detailsKey(a) == detailsKey(makeDetails("food", 500, 4)) {
		t.Fatal("expected different key when Usual changes")
	}
	noSug := a
	noSug.Suggested = nil
	if detailsKey(a) == detailsKey(noSug) {
		t.Fatal("expected different key when Suggested changes between nil and non-nil")
	}
	withNote := a
	withNote.Note = "memo"
	if detailsKey(a) == detailsKey(withNote) {
		t.Fatal("expected different key when Note changes")
	}
	withTags := a
	withTags.Tags = []string{"tax"}
	if detailsKey(a) == detailsKey(withTags) {
		t.Fatal("expected different key when Tags change")
	}
	withReceipt := a
	withReceipt.Receipts = []transactions.Receipt{{FileID: "f1", Name: "r.pdf", MIME: "application/pdf"}}
	if detailsKey(a) == detailsKey(withReceipt) {
		t.Fatal("expected different key when Receipts change")
	}
	withSimilar := a
	withSimilar.Similar = &transactions.Similar{ByShop: true}
	if detailsKey(a) == detailsKey(withSimilar) {
		t.Fatal("expected different key when Similar.ByShop changes")
	}
}

// Every part of a row counts. A new field that detailsKey leaves out would leave the drawer as it was.
func TestDetailsKeyKnowsEveryPartOfARow(t *testing.T) {
	plain := detailsKey(transactions.Details{})
	var try func(path string, of reflect.Type, set func(reflect.Value) transactions.Details)
	try = func(path string, of reflect.Type, set func(reflect.Value) transactions.Details) {
		value := reflect.New(of).Elem()
		switch {
		case of == reflect.TypeFor[time.Time]():
			value.Set(reflect.ValueOf(time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)))
		case of.Kind() == reflect.String:
			value.SetString("x")
		case of.Kind() == reflect.Bool:
			value.SetBool(true)
		case reflect.Zero(of).CanInt():
			value.SetInt(7)
		case of.Kind() == reflect.Slice:
			value.Set(reflect.MakeSlice(of, 1, 1))
		case of.Kind() == reflect.Pointer:
			value.Set(reflect.New(of.Elem()))
		case of.Kind() == reflect.Struct:
			for i := range of.NumField() {
				try(path+"."+of.Field(i).Name, of.Field(i).Type, func(part reflect.Value) transactions.Details {
					whole := reflect.New(of).Elem()
					whole.Field(i).Set(part)
					return set(whole)
				})
			}
			return
		default:
			t.Fatalf("%s: the test cannot fill %s", path, of)
		}
		if detailsKey(set(value)) == plain {
			t.Errorf("%s is not part of the key", path)
		}
	}
	try("Row", reflect.TypeFor[transactions.Row](), func(row reflect.Value) transactions.Details {
		return transactions.Details{Row: row.Interface().(transactions.Row)}
	})
}
