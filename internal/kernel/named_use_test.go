// SPDX-License-Identifier: MIT

package kernel_test

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Reading leaves out what is gone. When a record goes, every value that the history records lets go of it in
// the same step, whatever command removes it. The others keep the id, and only reading leaves it out. An Undo
// brings all of it back.
func TestAValueLetsGoOfWhatGoes(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "here", Name: "Main"}, domain.Account{ID: "other", Name: "Visa"})
	const damaged = "{broken here"
	draft := func(account string) string {
		return `{"head":{"account":"` + account + `"},"lines":[{"account":"` + account + `","text":"{no list"}]}`
	}
	pair := `{"accounts":"here,gone","member":"group"}`
	values := []struct{ name, raw, read, after, readAfter string }{
		{"cashflux:tx-filter", pair, `{"accounts":"here","member":"group"}`, pair, `{"accounts":"none","member":"group"}`},
		{"cashflux:import-draft:1", draft("here"), draft("here"), draft("here"), draft("")},
		{"cashflux:import-account:bank", "here", "here", "", ""},
		{"cashflux:import-account:old", "gone", "", "gone", ""},
		{"cashflux:goals:roundupconfig", `{"accountIds":["here"],"enabled":true}`, `{"accountIds":["here"],"enabled":true}`, `{"accountIds":[],"enabled":false}`, `{"accountIds":[],"enabled":false}`},
		{"cashflux:invest:pools", `[{"accountIds":["here","other"]}]`, `[{"accountIds":["here","other"]}]`, `[{"accountIds":["other"]}]`, `[{"accountIds":["other"]}]`},
		{"cashflux:reconcile:draft:here", "{}", "{}", "{}", "{}"},
		{"cashflux:reports", damaged, damaged, damaged, damaged},
		{"cashflux:keep", "here", "here", "here", "here"},
	}
	do(t, f, kernel.Command{Name: "test.values", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, v := range values {
			if err := kernel.SetValue(tx, kernel.Values, v.name, v.raw); err != nil {
				return err
			}
		}
		return nil
	}})
	read := func(of func(kernel.Reader, kernel.Keyspace, string) (string, bool, error), name string) string {
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
			raw, ok, err := of(r, kernel.Values, name)
			if ok != (raw != "") {
				t.Errorf("%s: %q, and there: %v", name, raw, ok)
			}
			return raw, err
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return got
	}
	for _, v := range values {
		if got := read(kernel.Value, v.name); got != v.read {
			t.Errorf("%s reads %s, want %s", v.name, got, v.read)
		}
	}
	if got := read(kernel.Value, "cashflux:planning:config"); got != "" {
		t.Errorf("a value that nobody saved reads %s", got)
	}
	removed := do(t, f, kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Accounts, "here")
		return err
	}})
	for _, v := range values {
		if got := read(kernel.Stored, v.name); got != v.after {
			t.Errorf("without the account %s holds %s, want %s", v.name, got, v.after)
		}
		if got := read(kernel.Value, v.name); got != v.readAfter {
			t.Errorf("without the account %s reads %s, want %s", v.name, got, v.readAfter)
		}
	}
	if _, err := f.Undo(t.Context(), removed); err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		if got := read(kernel.Stored, v.name); got != v.raw {
			t.Errorf("after the Undo %s holds %s, want %s", v.name, got, v.raw)
		}
	}
	for name, lets := range map[string]bool{"cashflux:import-account:x": true, "cashflux:reports": false, "cashflux:keep": false} {
		if got := kernel.NamesRecords(kernel.Values.Table(), name); got != lets {
			t.Errorf("%s lets go: %v", name, got)
		}
		if got := kernel.KeepsNames(kernel.Values.Table(), name); got != (name == "cashflux:reports") {
			t.Errorf("%s keeps: %v", name, got)
		}
	}
	do(t, f, kernel.Command{Name: "test.nobody", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.LetGo(tx, kernel.Accounts.Table(), "", "other")
	}})
}

// Whoever took the place of a record is there for it: the heir of somebody who left, also when that one left as
// well, and the category that another one went into. Budgets tells when a category it counts is gone for good.
func TestAValueFollowsWhoTookOver(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
	kerneltest.Seed(t, f, kernel.Categories, category("food", "Food"))
	f.Store.Write(t, "appkv", kernel.HeirKey("cleo"), "ben")
	f.Store.Write(t, "appkv", kernel.HeirKey("ben"), "ana")
	f.Store.Write(t, "appkv", kernel.HeirKey("x"), "y")
	f.Store.Write(t, "appkv", kernel.HeirKey("y"), "x")
	f.Store.Write(t, "appkv", kernel.MergesKey, `{"shop":"meals","meals":"food","lost":"nowhere"}`)
	for _, c := range []struct {
		space           kernel.Keyspace
		name, raw, want string
	}{
		{kernel.SettingValues, "cashflux:todo-views", `{"views":[{"member":"cleo"},{"member":"x"}]}`, `{"views":[{"member":"ana"},{"member":""}]}`},
		{kernel.Values, "cashflux:tx-filter", `{"category":"shop,food,lost","member":"cleo,ana"}`, `{"category":"food","member":"ana"}`},
		{kernel.SettingValues, "cashflux:prefs", `{"budgetIncomeCategoryIds":["shop","lost"]}`, `{"budgetIncomeCategoryIds":["food","lost"]}`},
	} {
		f.Store.Write(t, c.space.Table(), c.name, c.raw)
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
			raw, _, err := kernel.Value(r, c.space, c.name)
			return raw, err
		})
		if err != nil || got != c.want {
			t.Errorf("%s reads %s, want %s (%v)", c.name, got, c.want, err)
		}
	}
	f.Store.Write(t, "appkv", kernel.MergesKey, "{damaged")
	if got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		return kernel.Successor(r, kernel.Categories.Table(), "shop")
	}); err != nil || got != "" {
		t.Errorf("without a list to read, shop is %q, %v", got, err)
	}
}

// An import that somebody goes on with after its account went away keeps the account for everything they leave
// alone. What they answer counts.
func TestSetReadKeepsWhatNobodyChanged(t *testing.T) {
	const name = "cashflux:import-draft:1"
	stored := `{"head":{"account":"gone","n":1},"lines":[{"account":"gone","id":"a"},{"account":"gone","id":"b"},{"id":"c","proposed":"lost"}]}`
	for what, c := range map[string]struct{ next, want string }{
		"nothing":           {`{"head":{"account":"","n":1},"lines":[{"account":"","id":"a"},{"account":"","id":"b"},{"id":"c","proposed":""}]}`, stored},
		"left out as empty": {`{"head":{"n":2},"lines":[{"id":"a"},{"id":"b"},{"id":"c"}]}`, `{"head":{"account":"gone","n":2},"lines":[{"account":"gone","id":"a"},{"account":"gone","id":"b"},{"id":"c","proposed":"lost"}]}`},
		"answers":           {`{"head":{"account":"here"},"lines":[{"account":"here","id":"b"},{"account":"","id":"new"},{"id":"c","proposed":"food"}]}`, `{"head":{"account":"here"},"lines":[{"account":"here","id":"b"},{"account":"","id":"new"},{"id":"c","proposed":"food"}]}`},
		"another shape":     {`{"head":[],"lines":{}}`, `{"head":[],"lines":{}}`},
	} {
		t.Run(what, func(t *testing.T) {
			f := kerneltest.New(t)
			set := func(name, next string) error {
				_, err := f.Do(t.Context(), kernel.Command{Name: "test.set", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.SetRead(tx, kernel.Values, name, next)
				}})
				return err
			}
			f.Store.Write(t, "appkv", name, stored)
			if err := set(name, c.next); err != nil {
				t.Fatal(err)
			}
			if got := f.Store.Dump()["appkv"][name]; got != quoted(t, c.want) {
				t.Errorf("got  %s\nwant %s", got, quoted(t, c.want))
			}
			if set(name, "{broken") == nil && c.want == stored {
				t.Error("saved what nobody can read")
			}
			for _, other := range []string{"cashflux:keep", "cashflux:import-draft:new"} {
				if err := set(other, "{}"); err != nil || f.Store.Dump()["appkv"][other] != `"{}"` {
					t.Errorf("%s: %v", other, err)
				}
			}
		})
	}
}

func quoted(t *testing.T, text string) string {
	t.Helper()
	raw, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
