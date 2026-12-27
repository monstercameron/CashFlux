// SPDX-License-Identifier: MIT

package kernel_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Reading leaves out what is gone. When a record goes, every value lets go of it in the same step, whatever
// command removes it, and an Undo brings both back.
func TestAValueLetsGoOfWhatGoes(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "here", Name: "Main"}, domain.Account{ID: "other", Name: "Visa"})
	const damaged = "{broken here"
	draft := func(account string) string {
		return `{"head":{"account":"` + account + `"},"lines":[{"account":"` + account + `","text":"{no list"}]}`
	}
	values := []struct{ name, raw, read, after string }{
		{"cashflux:tx-filter", `{"accounts":"here,gone","member":"group"}`, `{"accounts":"here","member":"group"}`, `{"accounts":"gone","member":"group"}`},
		{"cashflux:import-draft:1", draft("here"), draft("here"), draft("")},
		{"cashflux:import-account:bank", "here", "here", ""},
		{"cashflux:import-account:old", "gone", "", "gone"},
		{"cashflux:goals:roundupconfig", `{"accountIds":["here"],"enabled":true}`, `{"accountIds":["here"],"enabled":true}`, `{"accountIds":[],"enabled":false}`},
		{"cashflux:invest:pools", `[{"accountIds":["here","other"]}]`, `[{"accountIds":["here","other"]}]`, `[{"accountIds":["other"]}]`},
		{"cashflux:reconcile:draft:here", "{}", "{}", ""},
		{"cashflux:reports", damaged, damaged, damaged},
		{"cashflux:keep", "here", "here", "here"},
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
		if got := read(kernel.Present, v.name); got != v.read {
			t.Errorf("%s reads %s, want %s", v.name, got, v.read)
		}
	}
	if got := read(kernel.Present, "cashflux:planning:config"); got != "" {
		t.Errorf("a value that nobody saved reads %s", got)
	}
	removed := do(t, f, kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Accounts, "here")
		return err
	}})
	for _, v := range values {
		if got := read(kernel.Value, v.name); got != v.after {
			t.Errorf("without the account %s holds %s, want %s", v.name, got, v.after)
		}
	}
	if _, err := f.Undo(t.Context(), removed); err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		if got := read(kernel.Value, v.name); got != v.raw {
			t.Errorf("after the Undo %s holds %s, want %s", v.name, got, v.raw)
		}
	}
	for table, names := range map[string]bool{kernel.Values.Table(): true, kernel.SettingValues.Table(): false} {
		if got := kernel.NamesRecords(table, "cashflux:reports"); got != names {
			t.Errorf("reports in %s name records: %v", table, got)
		}
	}
	do(t, f, kernel.Command{Name: "test.nobody", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.LetGo(tx, kernel.Accounts.Table(), "", "other")
	}})
}
