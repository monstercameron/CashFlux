// SPDX-License-Identifier: MIT

package syncengine

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestCompareDatasetSnapshotsCoversOpeningBalanceEquivalentAndUnshown(t *testing.T) {
	base := store.Dataset{
		Accounts: []domain.Account{{
			ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(10000, "USD"),
		}},
		Settings: store.Settings{BaseCurrency: "USD"},
	}
	rawBase, err := store.Export(base)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("revision-only equivalent snapshots", func(t *testing.T) {
		cmp, err := CompareDatasetSnapshots(rawBase, rawBase)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Changes) != 0 || !cmp.SnapshotsEquivalent || cmp.HasUnshownDifferences {
			t.Fatalf("got changes=%d equiv=%v unshown=%v, want 0/true/false", len(cmp.Changes), cmp.SnapshotsEquivalent, cmp.HasUnshownDifferences)
		}
	})

	t.Run("opening balance difference is surfaced in record diff", func(t *testing.T) {
		changed := base
		changed.Accounts = []domain.Account{{
			ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(25000, "USD"),
		}}
		rawChanged, err := store.Export(changed)
		if err != nil {
			t.Fatal(err)
		}
		cmp, err := CompareDatasetSnapshots(rawBase, rawChanged)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Changes) != 1 || cmp.Changes[0].Entity != "account" || cmp.Changes[0].ID != "a1" {
			t.Fatalf("expected account balance change to be reported, got %+v", cmp.Changes)
		}
	})

	t.Run("non-listed settings difference is flagged as unshown", func(t *testing.T) {
		other := base
		other.Settings.BaseCurrency = "EUR"
		rawOther, err := store.Export(other)
		if err != nil {
			t.Fatal(err)
		}
		cmp, err := CompareDatasetSnapshots(rawBase, rawOther)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Changes) != 0 || cmp.SnapshotsEquivalent || !cmp.HasUnshownDifferences {
			t.Fatalf("got changes=%d equiv=%v unshown=%v, want 0/false/true", len(cmp.Changes), cmp.SnapshotsEquivalent, cmp.HasUnshownDifferences)
		}
	})

	t.Run("transaction moneyBack difference is surfaced in record diff", func(t *testing.T) {
		a := base
		a.Transactions = []domain.Transaction{{
			ID: "tx1", AccountID: "a1", Payee: "Refund", Amount: money.New(3500, "USD"), MoneyBack: false,
		}}
		b := base
		b.Transactions = []domain.Transaction{{
			ID: "tx1", AccountID: "a1", Payee: "Refund", Amount: money.New(3500, "USD"), MoneyBack: true,
		}}
		rawA, err := store.Export(a)
		if err != nil {
			t.Fatal(err)
		}
		rawB, err := store.Export(b)
		if err != nil {
			t.Fatal(err)
		}
		cmp, err := CompareDatasetSnapshots(rawA, rawB)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmp.Changes) != 1 || cmp.Changes[0].Entity != "transaction" || cmp.Changes[0].ID != "tx1" {
			t.Fatalf("expected transaction moneyBack change to be reported, got %+v", cmp.Changes)
		}
	})
}

// TestDatasetToCheckpointSnapshotDetectsEverySyncedRecordField reflects over every JSON-serialized
// field of every record type projected by DatasetToCheckpointSnapshot and verifies that mutating
// any single field produces a diff in CompareDatasetSnapshots so newly added fields are never
// silently missed in conflict comparisons.
func TestDatasetToCheckpointSnapshotDetectsEverySyncedRecordField(t *testing.T) {
	checkRecordType := func(t *testing.T, entity string, sample any, makeDS func(v any) store.Dataset) {
		t.Helper()
		rv := reflect.ValueOf(sample)
		rt := rv.Type()
		for i := range rt.NumField() {
			sf := rt.Field(i)
			if !sf.IsExported() {
				continue
			}
			tag := sf.Tag.Get("json")
			name, _, _ := strings.Cut(tag, ",")
			if name == "-" || name == "id" {
				continue
			}
			mutated := reflect.New(rt).Elem()
			mutated.Set(rv)
			if !setDistinctNonZero(mutated.Field(i)) {
				t.Fatalf("%s.%s (%s): could not synthesize distinct test value", entity, sf.Name, sf.Type)
			}
			rawA, err := store.Export(makeDS(rv.Interface()))
			if err != nil {
				t.Fatalf("%s.%s export base: %v", entity, sf.Name, err)
			}
			rawB, err := store.Export(makeDS(mutated.Interface()))
			if err != nil {
				t.Fatalf("%s.%s export mutated: %v", entity, sf.Name, err)
			}
			cmp, err := CompareDatasetSnapshots(rawA, rawB)
			if err != nil {
				t.Fatalf("%s.%s compare: %v", entity, sf.Name, err)
			}
			if len(cmp.Changes) != 1 || cmp.Changes[0].Entity != entity {
				t.Errorf("%s.%s (json %q) change was not surfaced by DatasetToCheckpointSnapshot: changes=%+v", entity, sf.Name, name, cmp.Changes)
			}
		}
	}

	baseAcc := domain.Account{
		ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	}
	checkRecordType(t, "account", baseAcc, func(v any) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{v.(domain.Account)}, Settings: store.Settings{BaseCurrency: "USD"}}
	})
	checkRecordType(t, "category", domain.Category{ID: "c1", Name: "Food", Kind: domain.KindExpense}, func(v any) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{baseAcc}, Categories: []domain.Category{v.(domain.Category)}, Settings: store.Settings{BaseCurrency: "USD"}}
	})
	checkRecordType(t, "transaction", domain.Transaction{
		ID: "tx1", AccountID: "a1", Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-1000, "USD"),
	}, func(v any) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{baseAcc}, Transactions: []domain.Transaction{v.(domain.Transaction)}, Settings: store.Settings{BaseCurrency: "USD"}}
	})
	checkRecordType(t, "budget", domain.Budget{
		ID: "b1", Name: "Groceries", Period: domain.PeriodMonthly, Limit: money.New(50000, "USD"),
	}, func(v any) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{baseAcc}, Budgets: []domain.Budget{v.(domain.Budget)}, Settings: store.Settings{BaseCurrency: "USD"}}
	})
	checkRecordType(t, "goal", domain.Goal{
		ID: "g1", Name: "Trip", TargetAmount: money.New(100000, "USD"), CurrentAmount: money.New(10000, "USD"),
	}, func(v any) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{baseAcc}, Goals: []domain.Goal{v.(domain.Goal)}, Settings: store.Settings{BaseCurrency: "USD"}}
	})
	checkRecordType(t, "task", domain.Task{
		ID: "tk1", Title: "Call bank", Status: domain.TaskStatus("todo"),
	}, func(v any) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{baseAcc}, Tasks: []domain.Task{v.(domain.Task)}, Settings: store.Settings{BaseCurrency: "USD"}}
	})
	checkRecordType(t, "recurring", domain.Recurring{
		ID: "r1", Label: "Rent", AccountID: "a1", Amount: money.New(-100000, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
	}, func(v any) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{baseAcc}, Recurring: []domain.Recurring{v.(domain.Recurring)}, Settings: store.Settings{BaseCurrency: "USD"}}
	})
}

func setDistinctNonZero(v reflect.Value) bool {
	if !v.CanSet() {
		return false
	}
	if v.Type() == reflect.TypeFor[domain.LiabilitySign]() {
		v.Set(reflect.ValueOf(domain.LiabilityNegativeOwed))
		return true
	}
	if v.Type() == reflect.TypeFor[domain.MonthDays]() {
		v.Set(reflect.ValueOf(domain.MonthDays{10, 25})) // only two days that a month can have are stored
		return true
	}
	if v.Type() == reflect.TypeFor[time.Time]() {
		cur := v.Interface().(time.Time)
		next := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
		if cur.Equal(next) {
			next = next.Add(24 * time.Hour)
		}
		v.Set(reflect.ValueOf(next))
		return true
	}
	if v.Type() == reflect.TypeFor[money.Money]() {
		cur := v.Interface().(money.Money)
		cur.Amount += 777
		if cur.Currency == "" {
			cur.Currency = "USD"
		}
		v.Set(reflect.ValueOf(cur))
		return true
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(v.String() + "-changed")
		return true
	case reflect.Bool:
		v.SetBool(!v.Bool())
		return true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(v.Int() + 17)
		return true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(v.Uint() + 17)
		return true
	case reflect.Float32, reflect.Float64:
		v.SetFloat(v.Float() + 1.25)
		return true
	case reflect.Pointer:
		elem := reflect.New(v.Type().Elem())
		if !setDistinctNonZero(elem.Elem()) {
			return false
		}
		v.Set(elem)
		return true
	case reflect.Slice:
		elem := reflect.New(v.Type().Elem()).Elem()
		if !setDistinctNonZero(elem) {
			return false
		}
		sl := reflect.MakeSlice(v.Type(), 1, 1)
		sl.Index(0).Set(elem)
		v.Set(sl)
		return true
	case reflect.Map:
		k := reflect.New(v.Type().Key()).Elem()
		val := reflect.New(v.Type().Elem()).Elem()
		if !setDistinctNonZero(k) || !setDistinctNonZero(val) {
			return false
		}
		m := reflect.MakeMap(v.Type())
		m.SetMapIndex(k, val)
		v.Set(m)
		return true
	case reflect.Interface:
		v.Set(reflect.ValueOf("changed"))
		return true
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() && setDistinctNonZero(v.Field(i)) {
				return true
			}
		}
		return false
	default:
		return false
	}
}
