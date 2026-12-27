// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// TestAnswersShareNoDataWithTheKernel asks every area of the sample household everything that can be asked with
// nothing chosen, or with the id of a record, twice. A list, a map or a pointer that is the same one in both answers
// is kept by the kernel: a page that changes its answer would change what every other page reads.
func TestAnswersShareNoDataWithTheKernel(t *testing.T) {
	t.Parallel()
	app, host := newHost(t, Options{})
	now := time.Now()
	app.SetClock(func() time.Time { return now })
	if _, err := host.Kernel.Do(t.Context(), kernel.Command{Name: "test.fields", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, of := range []string{"transaction", "account", "budget", "goal", "member"} {
			if err := kernel.Put(tx, kernel.CustomFields, customfields.Def{
				ID: "field-" + of, EntityType: of, Key: "choice" + of, Label: "Choice", Type: customfields.TypeSelect, Options: []string{"One", "Two"},
			}); err != nil {
				return err
			}
		}
		budgets, err := kernel.List(tx, kernel.Budgets)
		if err != nil {
			return err
		}
		for _, b := range budgets { // one that counts several categories and tags keeps lists of them
			if b.CategoryID != "" && len(b.CategoryIDs) == 0 {
				b.CategoryIDs, b.TrackedTags = []string{b.CategoryID, "another"}, []string{"trip", "work"}
				return kernel.Put(tx, kernel.Budgets, b)
			}
		}
		t.Error("the sample household has no budget with one category")
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	ids := map[string][]string{}
	some(ids, "Accounts Loans Credit", app.Accounts(), 6)
	some(ids, "Transactions", app.Transactions(), 6)
	some(ids, "Budgets", app.Budgets(), 4)
	some(ids, "Goals", app.Goals(), 4)
	some(ids, "Categories", app.Categories(), 4)
	some(ids, "Recurring", app.Recurring(), 4)
	some(ids, "Investments", app.Holdings(), 4)
	some(ids, "Tasks", app.Tasks(), 4)

	answered, found := 0, map[string]bool{}
	areas := reflect.ValueOf(host).Elem()
	for i := range areas.NumField() {
		area := areas.Type().Field(i)
		if area.Type.Kind() != reflect.Interface || strings.HasPrefix(area.Name, "Old") || areas.Field(i).IsNil() {
			continue
		}
		for m := range area.Type.NumMethod() {
			method := area.Type.Method(m)
			if !onlyReads(method) {
				continue
			}
			for _, id := range append([]string{""}, ids[area.Name]...) {
				ask := func() (reflect.Value, bool) {
					out := areas.Field(i).MethodByName(method.Name).Call(arguments(t.Context(), method.Type, id))
					return out[0], out[1].IsNil()
				}
				one, ok := ask()
				two, okToo := ask()
				if !ok || !okToo {
					continue
				}
				answered++
				first, second := map[uintptr]string{}, map[uintptr]string{}
				placesOf(one, "", first, 0)
				placesOf(two, "", second, 0)
				for place, path := range first {
					if second[place] != "" {
						found[area.Name+"."+method.Name+path] = true
					}
				}
				runtime.KeepAlive(one)
				runtime.KeepAlive(two)
			}
		}
	}
	if answered < 150 {
		t.Errorf("only %d questions had an answer", answered)
	}
	for _, path := range slices.Sorted(maps.Keys(found)) {
		t.Errorf("%s belongs to the kernel, and a page can change it", path)
	}
}

func some[T any](ids map[string][]string, areas string, records []T, most int) {
	for _, record := range records[:min(len(records), most)] {
		for _, area := range strings.Fields(areas) {
			ids[area] = append(ids[area], reflect.ValueOf(record).FieldByName("ID").String())
		}
	}
}

// onlyReads goes by the first word of a name, and by the answer: a command returns a receipt.
func onlyReads(m reflect.Method) bool {
	if m.Type.NumOut() != 2 || m.Type.NumIn() < 1 || m.Type.In(0) != reflect.TypeFor[context.Context]() {
		return false
	}
	answer := m.Type.Out(0)
	if answer == reflect.TypeFor[kernel.Receipt]() {
		return false
	}
	if answer.Kind() == reflect.Struct {
		if _, command := answer.FieldByName("Receipt"); command {
			return false
		}
	}
	return !slices.ContainsFunc([]string{
		"Add", "Edit", "Remove", "Set", "Save", "Merge", "Move", "Apply", "Run", "Approve", "Repair", "Look", "Offer", "Propose", "Ask", "Sort",
		"Take", "Send", "Import", "Export", "File", "Complete", "Reopen", "Prior", "Assign", "Resched", "Finish", "Split", "Start", "Draft", "Read",
	}, func(verb string) bool { return strings.HasPrefix(m.Name, verb) })
}

// arguments are empty but for the first text, which is id.
func arguments(ctx context.Context, method reflect.Type, id string) []reflect.Value {
	args := []reflect.Value{reflect.ValueOf(ctx)}
	last := method.NumIn()
	if method.IsVariadic() {
		last--
	}
	for i := 1; i < last; i++ {
		arg := reflect.New(method.In(i)).Elem()
		if i == 1 && arg.Kind() == reflect.String {
			arg.SetString(id)
		}
		args = append(args, arg)
	}
	return args
}

// placesOf notes where the lists, maps and pointers of an answer are kept in memory.
func placesOf(v reflect.Value, path string, out map[uintptr]string, depth int) {
	if depth > 30 || !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() && v.Type().Elem().Size() > 0 && v.Type() != reflect.TypeFor[*time.Location]() {
			if out[v.Pointer()] == "" {
				out[v.Pointer()] = path + "*"
				placesOf(v.Elem(), path, out, depth+1)
			}
		}
	case reflect.Interface:
		if !v.IsNil() {
			placesOf(v.Elem(), path, out, depth+1)
		}
	case reflect.Slice:
		if v.Len() > 0 && v.Type().Elem().Size() > 0 {
			if out[v.Pointer()] == "" {
				out[v.Pointer()] = path + "[]"
			}
			for i := range v.Len() {
				placesOf(v.Index(i), path+"[]", out, depth+1)
			}
		}
	case reflect.Map:
		if v.Len() > 0 {
			out[v.Pointer()] = path + "{}"
			for _, k := range v.MapKeys() {
				placesOf(v.MapIndex(k), path+"{}", out, depth+1)
			}
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			return
		}
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				placesOf(v.Field(i), path+"."+v.Type().Field(i).Name, out, depth+1)
			}
		}
	}
}
