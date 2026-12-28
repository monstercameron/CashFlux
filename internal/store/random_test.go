// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// filler gives every field of a household a random value. It goes by the types, so a field or a kind of
// record that is new is in it from the start.
type filler struct {
	*rand.Rand
	full bool // nothing is left empty
	last int
}

var letters = []string{"a", "Z", "0", " ", "é", "ß", "日", "👩‍👧", `"`, `\`, "<", "&", "\n", "\t", "\u2028", "'", "{", ",", "\x01"}

func (f *filler) text() string {
	f.last++
	out := fmt.Sprint("t", f.last)
	for range f.IntN(6) {
		out += letters[f.IntN(len(letters))]
	}
	return out
}

func (f *filler) anything(depth int) any {
	switch n := f.IntN(6); {
	case n == 0:
		return f.IntN(2) == 0
	case n == 1:
		return float64(f.Int64N(1<<53)) / 100
	case n == 2 && depth > 0:
		return []any{f.anything(depth - 1), f.anything(depth - 1)}
	case n == 3 && depth > 0:
		return map[string]any{f.text(): f.anything(depth - 1)}
	}
	return f.text()
}

func (f *filler) fill(t *testing.T, v reflect.Value, depth int) {
	t.Helper()
	if !f.full && f.IntN(4) == 0 {
		return
	}
	switch v.Interface().(type) {
	case time.Time:
		zone := time.UTC
		if f.IntN(3) == 0 {
			zone = time.FixedZone("", (f.IntN(27)-12)*3600+1800)
		}
		v.Set(reflect.ValueOf(time.Unix(f.Int64N(4e9), f.Int64N(1e9)).In(zone)))
		return
	case json.RawMessage:
		raw, err := json.Marshal(f.anything(2))
		if err != nil {
			t.Fatal(err)
		}
		v.SetBytes(raw)
		return
	case quantity.Decimal:
		v.SetInt(1 + f.Int64N(1e15))
		return
	case money.Rate:
		rate, err := money.NewRate(1+f.Int64N(1e6), 1+f.Int64N(1e6))
		if err != nil {
			t.Fatal(err)
		}
		v.Set(reflect.ValueOf(rate))
		return
	case currency.Units: // reading keeps only the currencies that can be one of them, sorted
		once := currency.OnceTwoDecimals()
		v.Set(reflect.ValueOf(currency.Units{}.With(once[f.IntN(len(once))], once[f.IntN(len(once))])))
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(f.text())
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(1 + f.Int64N(1<<53))
		if f.IntN(2) == 0 {
			v.SetInt(-v.Int())
		}
	case reflect.Uint8, reflect.Uint64:
		v.SetUint(1 + f.Uint64N(200))
	case reflect.Float64:
		v.SetFloat(1 + f.NormFloat64()*1e6)
	case reflect.Interface:
		v.Set(reflect.ValueOf(f.anything(2)))
	case reflect.Pointer:
		if depth > 0 {
			v.Set(reflect.New(v.Type().Elem()))
			f.fill(t, v.Elem(), depth-1)
		}
	case reflect.Slice:
		if depth > 0 {
			v.Set(reflect.MakeSlice(v.Type(), 1+f.IntN(3), 3))
			for i := range v.Len() {
				f.fill(t, v.Index(i), depth-1)
			}
		}
	case reflect.Array:
		for i := range v.Len() {
			f.fill(t, v.Index(i), depth-1)
		}
	case reflect.Map:
		if depth > 0 {
			v.Set(reflect.MakeMap(v.Type()))
			for range 1 + f.IntN(3) {
				value := reflect.New(v.Type().Elem()).Elem()
				f.fill(t, value, depth-1)
				v.SetMapIndex(reflect.ValueOf(f.text()).Convert(v.Type().Key()), value)
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if field := v.Type().Field(i); field.IsExported() && field.Tag.Get("json") != "-" {
				f.fill(t, v.Field(i), depth-1)
			}
		}
	default:
		t.Fatalf("this test cannot fill a %v", v.Type())
	}
}

// household is a random one with some of every kind of record. It has the form that this version writes, so
// that reading it has nothing to fill in.
func (f *filler) household(t *testing.T) Dataset {
	t.Helper()
	var ds Dataset
	v := reflect.ValueOf(&ds).Elem()
	for i := range v.NumField() {
		field := v.Field(i)
		if field.Kind() != reflect.Slice {
			f.fill(t, field, 9)
			continue
		}
		field.Set(reflect.MakeSlice(field.Type(), 3, 3))
		for n := range field.Len() {
			f.fill(t, field.Index(n), 9)
			if id := field.Index(n).FieldByName("ID"); id.IsValid() {
				id.SetString(fmt.Sprint("id ", n, letters[f.IntN(len(letters))])) // a database returns them in this order
			}
		}
	}
	for i := range ds.Accounts {
		ds.Accounts[i].LiabilitySign = []domain.LiabilitySign{domain.LiabilityPositiveOwed, domain.LiabilityNegativeOwed}[f.IntN(2)]
	}
	for i := range ds.Budgets {
		ds.Budgets[i].Limit.Currency, ds.Budgets[i].TargetAmount.Currency = "EUR", "USD"
	}
	// An amount without a currency is given one when it is read, see nameCurrencies.
	named := func(m *money.Money) {
		if m.Currency == "" && m.Amount != 0 {
			m.Currency = "EUR"
		}
	}
	for i := range ds.Accounts {
		ds.Accounts[i].Currency = cmp.Or(ds.Accounts[i].Currency, "EUR")
	}
	for i := range ds.Earmarks {
		named(&ds.Earmarks[i].Amount)
	}
	for i := range ds.Recurring {
		named(&ds.Recurring[i].Amount)
		ds.Recurring[i].Label = f.text()
	}
	for i := range ds.Transactions {
		one := &ds.Transactions[i]
		named(&one.Amount)
		one.TransferGroupID = f.text()
		one.SetOwners(append(one.MemberIDs, one.MemberID)) // it is written as a list
	}
	for i := range ds.TransferOperations {
		ds.TransferOperations[i].Transactions = ds.Transactions[:1+i] // others are dropped
	}
	for i := range ds.Placements {
		ds.Placements[i].Surface = "home"
	}
	for i := range ds.Molecules {
		ds.Molecules[i].Name = fmt.Sprint("name ", i)
	}
	for i := range ds.DebtPaymentLinks {
		ds.DebtPaymentLinks[i].TransactionIDs = []string{"one", "two"}
	}
	for i := range ds.AuditEntries {
		for n := range ds.AuditEntries[i].Changes {
			ds.AuditEntries[i].Changes[n].Table = []string{"accounts", "goals"}[f.IntN(2)]
		}
	}
	ds.SchemaVersion = SchemaVersion
	return ds
}

// differ returns the first line in which two exports differ, with the lines around it.
func differ(a, b []byte) string {
	one, two := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for i := range min(len(one), len(two)) {
		if one[i] != two[i] {
			from := max(0, i-6)
			return fmt.Sprintf("line %d\n%s\n--- and ---\n%s", i, strings.Join(one[from:i+1], "\n"), strings.Join(two[from:min(len(two), i+3)], "\n"))
		}
	}
	return fmt.Sprintf("one has %d lines, the other one %d", len(one), len(two))
}

// Whatever a household holds, a file of it is read back as the same household, and so is what the app keeps
// while somebody works. Half of the households have a value in every field there is.
func TestRandomHouseholdsComeBackAsTheyWere(t *testing.T) {
	for seed := range uint64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			ds := (&filler{Rand: rand.New(rand.NewPCG(seed, 442)), full: seed%2 == 0}).household(t)
			ds.SchemaVersion = SchemaVersion
			// The export is compared with what the plain encoder makes of it, so that it cannot leave out anything.
			file, err := Export(ds)
			if err != nil {
				t.Fatal(err)
			}
			if plain, err := json.MarshalIndent(ds, "", "  "); err != nil || !bytes.Equal(plain, file) {
				t.Fatalf("%v; the export differs from the household in %s", err, differ(plain, file))
			}
			back, err := Import(file)
			if err != nil {
				t.Fatal(err)
			}
			again, err := Export(back)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(file, again) {
				t.Errorf("the file was read as something else, in %s", differ(file, again))
			}

			s, err := NewMemory()
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.Load(back); err != nil {
				t.Fatal(err)
			}
			kept, err := s.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if again, err = Export(kept); err != nil || !bytes.Equal(file, again) {
				t.Errorf("%v; the app keeps something else, in %s", err, differ(file, again))
			}
		})
	}
}

// The random households are of use only while they hold something of everything.
func TestARandomHouseholdHasEveryField(t *testing.T) {
	file, err := Export((&filler{Rand: rand.New(rand.NewPCG(1, 442)), full: true}).household(t))
	if err != nil {
		t.Fatal(err)
	}
	var tree any
	if err := json.Unmarshal(file, &tree); err != nil {
		t.Fatal(err)
	}
	there := map[string]bool{}
	var walk func(value any, path string)
	walk = func(value any, path string) {
		there[path] = true
		switch value := value.(type) {
		case []any:
			for _, each := range value {
				walk(each, path+"[]")
			}
		case map[string]any:
			for name, each := range value {
				walk(each, strings.TrimPrefix(path+"."+name, "."))
				walk(each, path+"{}")
			}
		}
	}
	walk(tree, "")
	fields := map[string]bool{}
	format(reflect.TypeFor[Dataset](), "", nil, fields)
	missing := 0
	for field := range fields {
		path := field[:strings.LastIndex(field, " ")]
		if path = strings.TrimSuffix(path, " again"); strings.HasSuffix(field, " again") {
			path = strings.Fields(field)[0]
		}
		if !there[path] {
			missing++
			t.Logf("no value: %s", field)
		}
	}
	// The field of one owner is only read, from files of earlier versions.
	if missing > len(fields)/50 {
		t.Errorf("%d of %d fields have no value", missing, len(fields))
	}
}
