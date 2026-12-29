// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// spoil is a record with one value that nobody can have entered.
type spoil struct {
	table  string // the field of store.Dataset
	where  string
	record reflect.Value
}

const farAmount = 100 * money.MaxMinor // the largest that Dataset.Sound lets pass

// spoiledValues are what stands in place of a value of a type.
func spoiledValues(name string, was reflect.Value) []any {
	switch was.Interface().(type) {
	case money.Money:
		cur := was.Interface().(money.Money).Currency
		if cur == "" {
			cur = "USD"
		}
		return []any{money.New(farAmount, cur), money.New(-farAmount, cur), money.New(500, "ZZZ"), money.New(500, ""), money.Money{}}
	case time.Time:
		return []any{time.Time{}, time.Date(1, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)}
	case money.Rate:
		return []any{money.Rate{}, livedRate("-1"), livedRate("1000000000000000"), livedRate("0.000000000000001")}
	}
	switch was.Kind() {
	case reflect.String:
		return []any{"", "gone", "9999-99-99"}
	case reflect.Int64:
		return []any{int64(0), int64(-1), int64(farAmount), int64(-farAmount)}
	case reflect.Int, reflect.Int32, reflect.Int16, reflect.Int8:
		return []any{0, -1, 1 << 40}
	case reflect.Float64:
		return []any{0.0, -1.0, 1e15, -1e15, 1e300, 1e-300}
	case reflect.Bool:
		return []any{!was.Bool()}
	}
	return nil
}

// eachSpoil yields copies of a value in each of which one thing is spoiled, however deep it is.
func eachSpoil(name, path string, v reflect.Value, depth int, yield func(where string, v reflect.Value)) {
	T := v.Type()
	if depth > 6 || !v.CanInterface() {
		return
	}
	if values := spoiledValues(name, v); values != nil {
		for _, x := range values {
			y := reflect.ValueOf(x)
			if !y.CanConvert(T) || y.CanInt() && reflect.Zero(T).CanInt() && reflect.Zero(T).OverflowInt(y.Int()) {
				continue
			}
			label := fmt.Sprint(x)
			if m, ok := x.(money.Money); ok {
				label = fmt.Sprint(m.Amount, m.Currency)
			}
			yield(path+"="+label, y.Convert(T))
		}
		return
	}
	switch T.Kind() {
	case reflect.Struct:
		for f := range T.Fields() {
			if !f.IsExported() || depth == 0 && f.Name == "ID" {
				continue
			}
			eachSpoil(f.Name, path+"."+f.Name, v.FieldByIndex(f.Index), depth+1, func(where string, x reflect.Value) {
				c := reflect.New(T).Elem()
				c.Set(v)
				c.FieldByIndex(f.Index).Set(x)
				yield(where, c)
			})
		}
	case reflect.Pointer:
		held := reflect.Zero(T.Elem())
		if !v.IsNil() {
			held = v.Elem()
			yield(path+"=nil", reflect.Zero(T))
		}
		eachSpoil(name, path, held, depth+1, func(where string, x reflect.Value) {
			c := reflect.New(T.Elem())
			c.Elem().Set(x)
			yield(where, c)
		})
	case reflect.Slice:
		if T.Elem().Kind() == reflect.Uint8 {
			return
		}
		held := reflect.Zero(T.Elem())
		if v.Len() > 0 {
			held = v.Index(0)
			yield(path+"=nil", reflect.Zero(T))
			yield(path+"=twice", reflect.Append(reflect.AppendSlice(reflect.MakeSlice(T, 0, 0), v), held))
		}
		eachSpoil(name, path+"[0]", held, depth+1, func(where string, x reflect.Value) {
			c := reflect.Append(reflect.MakeSlice(T, 0, 0), x)
			if v.Len() > 1 {
				c = reflect.AppendSlice(c, v.Slice(1, v.Len()))
			}
			yield(where, c)
		})
	case reflect.Map:
		held, key := reflect.Zero(T.Elem()), reflect.Zero(T.Key())
		for _, k := range v.MapKeys() {
			held, key = v.MapIndex(k), k
		}
		put := func(where string, k, x reflect.Value) {
			c := reflect.MakeMap(T)
			c.SetMapIndex(k, x)
			yield(where, c)
		}
		eachSpoil(name, path+"key", key, depth+1, func(where string, k reflect.Value) { put(where, k, held) })
		eachSpoil(name, path+"{}", held, depth+1, func(where string, x reflect.Value) { put(where, key, x) })
	}
}

// spoils are the spoiled copies of the last record of every table that Dataset.Sound lets pass.
func spoils(ds store.Dataset) []spoil {
	var out []spoil
	all := reflect.ValueOf(ds)
	for f, records := range all.Fields() {
		if records.Kind() != reflect.Slice || records.Len() == 0 || f.Name == "AuditEntries" || f.Name == "TransferOperations" {
			continue
		}
		seen := map[string]bool{}
		for i := range records.Len() {
			eachSpoil("", f.Name, records.Index(i), 0, func(where string, v reflect.Value) {
				if seen[where] || strings.HasPrefix(where, "DebtPaymentLinks.TransactionIDs") { // the store refuses these
					return
				}
				one := reflect.New(all.Type()).Elem()
				one.FieldByIndex(f.Index).Set(reflect.Append(reflect.MakeSlice(f.Type, 0, 1), v))
				if one.Interface().(store.Dataset).Sound() != nil {
					return
				}
				if id := v.FieldByName("ID"); id.IsValid() {
					id.SetString(fmt.Sprintf("spoiled %d", len(out)))
				} else if name := v.FieldByName("Name"); strings.HasPrefix(name.String(), "gone") || name.String() == "" {
					return
				} else {
					name.SetString(fmt.Sprintf("%s_%d", name.String(), len(out)))
				}
				seen[where] = true
				out = append(out, spoil{f.Name, where, v})
			})
		}
	}
	return out
}

// withSpoils adds spoiled records to a household.
func withSpoils(ds store.Dataset, all []spoil) store.Dataset {
	v := reflect.New(reflect.TypeFor[store.Dataset]()).Elem()
	v.Set(reflect.ValueOf(ds))
	for _, s := range all {
		f := v.FieldByName(s.table)
		f.Set(reflect.Append(f.Slice3(0, f.Len(), f.Len()), s.record))
	}
	return v.Interface().(store.Dataset)
}

// A damaged file, or one of an earlier version, can have anything in a record. No page may stay closed for that: not
// one of all the ways to spoil one value of a record of any table. All spoiled records are there at once, beside a
// household that is fine. Where the test fails, the kernel's log says which record it was.
func TestEveryPageOpensWithEveryKindOfSpoiledRecord(t *testing.T) {
	base := everyTable(t)
	all := spoils(base)
	if len(all) < 1500 {
		t.Fatalf("only %d records are spoiled", len(all))
	}
	app := newLived(t, withSpoils(base, all), dayOf(2026, 3, 18).Add(12*time.Hour))
	for _, addresses := range alwaysOpen {
		for _, address := range addresses {
			said := app.open(t, address, "en").HTML()
			for _, bad := range notLoaded {
				if _, why, found := strings.Cut(said, bad); found {
					t.Errorf("%s: %s%.400s", address, bad, why)
				}
			}
		}
	}
}

// everyTable is the household of the check with at least one record of every kind.
func everyTable(t *testing.T) store.Dataset {
	t.Helper()
	ds := livedBooks()
	created := dayOf(2026, 2, 11)
	own, sample := reflect.ValueOf(&ds).Elem(), reflect.ValueOf(store.SampleDatasetAt(created))
	ds.BalanceSnapshots = []domain.BalanceSnapshot{{ID: "snap", AccountID: "house", BalanceMinor: 20100000, Currency: "USD", AsOf: created}, {ID: "snap2", AccountID: "brk", BalanceMinor: 510000, Currency: "USD", AsOf: created}}
	ds.Earmarks = []domain.Earmark{{ID: "ear", DestinationID: "g-trip", DestinationKind: "goal", Amount: usd(2500), Currency: "USD", CreatedAt: created, FromID: "chk"}}
	ds.AccountGroups = []domain.AccountGroup{{ID: "grp", Name: "Daily", AccountIDs: []string{"chk", "joint"}, VarName: "daily"}}
	ds.SweepRules = []domain.SweepRule{{ID: "sweep", SourceAccountID: "chk", DestAccountID: "sav", KeepMinor: 100000, Cadence: domain.SweepMonthly, Enabled: true, MinSweepMinor: 1000}}
	ds.PayeeAliases = []domain.PayeeAlias{{ID: "alias", RawPayee: "GYM", Display: "Gym", CreatedAt: created}}
	ds.SubscriptionIgnores = []domain.SubscriptionIgnore{{ID: "ign", SubName: "Corner Shop", IgnoredOn: created}}
	ds.SubscriptionCancellations = []domain.SubscriptionCancellation{{ID: "can", SubName: "Streamly", CancelledOn: created}}
	ds.DebtPaymentLinks = []domain.DebtPaymentLink{{ID: "dp", TransactionIDs: []string{"carpay-2602-out", "carpay-2602-in"}, DebtAccountID: "car", Currency: "USD", PrincipalMinor: 23000, InterestMinor: 8245, CreatedAt: created}}
	ds.DebtPayeeRules = []domain.DebtPayeeRule{{ID: "dr", Payee: "Car Loan", DebtAccountID: "car", SourceAccountID: "joint", CreatedAt: created}}
	ds.Formulas = []domain.Formula{{ID: "f", Name: "twice", Expr: "cash * 2", Enabled: true}}
	ds.Institutions = []domain.Institution{{ID: "bank", Name: "First Bank", Color: "#123456", SupportURL: "https://bank.example"}}
	for i := range own.NumField() {
		if f := own.Field(i); f.Kind() == reflect.Slice && f.Len() == 0 {
			if n := sample.Field(i).Len(); n > 0 {
				f.Set(sample.Field(i).Slice3(0, min(n, 6), min(n, 6)))
			} else {
				t.Logf("no record of %s", own.Type().Field(i).Name)
			}
		}
	}
	return ds
}
