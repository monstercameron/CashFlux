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
	withSimilar.Similar = &transactions.Similar{
		ByShop: true,
		Rows: []transactions.Row{{
			Ref: transactions.Ref{ID: "prev"}, Payee: "Market", Category: "Groceries",
			Day: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-7777, "USD"),
		}},
	}
	if detailsKey(a) == detailsKey(withSimilar) {
		t.Fatal("expected different key when Similar changes")
	}
	// Regression test for R7-specialist-10-4: changing an earlier similar payment's amount (e.g.
	// $77.77 back to $50.00 on Undo), category, or day must change detailsKey even without Usual.
	withSimilar.Usual = nil
	afterUndo := withSimilar
	afterUndo.Similar = &transactions.Similar{
		ByShop: true,
		Rows: []transactions.Row{{
			Ref: transactions.Ref{ID: "prev"}, Payee: "Market", Category: "Groceries",
			Day: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-5000, "USD"),
		}},
	}
	if detailsKey(withSimilar) == detailsKey(afterUndo) {
		t.Fatal("expected different key when Similar.Rows amount changes from $77.77 to $50.00")
	}
}

// Every part of Details counts. A new field that detailsKey leaves out would leave the open drawer
// showing stale data after a background edit or Undo.
func TestDetailsKeyKnowsEveryPartOfDetails(t *testing.T) {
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
		case of.Kind() == reflect.Map:
			m := reflect.MakeMap(of)
			m.SetMapIndex(reflect.ValueOf("k"), reflect.ValueOf("v"))
			value.Set(m)
		case of.Kind() == reflect.Slice:
			value.Set(reflect.MakeSlice(of, 1, 1))
			if detailsKey(set(value)) == plain {
				t.Errorf("%s (non-empty slice) is not part of the key", path)
			}
			if elem := of.Elem(); elem.Kind() == reflect.Struct {
				elemBaseline := detailsKey(set(value))
				var tryElem func(sub string, ft reflect.Type, apply func(reflect.Value) reflect.Value)
				tryElem = func(sub string, ft reflect.Type, apply func(reflect.Value) reflect.Value) {
					v := reflect.New(ft).Elem()
					switch {
					case ft == reflect.TypeFor[time.Time]():
						v.Set(reflect.ValueOf(time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)))
					case ft.Kind() == reflect.String:
						v.SetString("x")
					case ft.Kind() == reflect.Bool:
						v.SetBool(true)
					case reflect.Zero(ft).CanInt():
						v.SetInt(7)
					case ft.Kind() == reflect.Slice:
						v.Set(reflect.MakeSlice(ft, 1, 1))
					case ft.Kind() == reflect.Pointer:
						v.Set(reflect.New(ft.Elem()))
					case ft.Kind() == reflect.Struct:
						for i := range ft.NumField() {
							tryElem(sub+"."+ft.Field(i).Name, ft.Field(i).Type, func(part reflect.Value) reflect.Value {
								whole := reflect.New(ft).Elem()
								whole.Field(i).Set(part)
								return apply(whole)
							})
						}
						return
					default:
						t.Fatalf("%s: the test cannot fill %s", sub, ft)
					}
					sl := reflect.MakeSlice(of, 1, 1)
					sl.Index(0).Set(apply(v))
					if detailsKey(set(sl)) == elemBaseline {
						t.Errorf("%s is not part of the key", sub)
					}
				}
				tryElem(path+"[0]", elem, func(v reflect.Value) reflect.Value { return v })
			}
			return
		case of.Kind() == reflect.Pointer:
			ptr := reflect.New(of.Elem())
			if detailsKey(set(ptr)) == plain {
				t.Errorf("%s (non-nil pointer) is not part of the key", path)
			}
			if of.Elem().Kind() == reflect.Struct {
				ptrBaseline := detailsKey(set(ptr))
				try(path, of.Elem(), func(part reflect.Value) transactions.Details {
					p := reflect.New(of.Elem())
					p.Elem().Set(part)
					d := set(p)
					if detailsKey(d) == ptrBaseline {
						return transactions.Details{}
					}
					return d
				})
			}
			return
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
	try("Details", reflect.TypeFor[transactions.Details](), func(d reflect.Value) transactions.Details {
		return d.Interface().(transactions.Details)
	})
}
