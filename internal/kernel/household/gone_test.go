// SPDX-License-Identifier: MIT

package household_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

const savedViews = "cashflux:saved-txn-views"

func (h *home) set(t *testing.T, space kernel.Keyspace, values map[string]string) {
	t.Helper()
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.values", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for name, value := range values {
			if err := kernel.SetValue(tx, space, name, value); err != nil {
				return err
			}
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
}

func (h *home) value(t *testing.T, space kernel.Keyspace, name string) string {
	t.Helper()
	got, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (string, error) {
		raw, _, err := kernel.Value(r, space, name)
		return raw, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (h *home) heirOf(t *testing.T, id string) string {
	t.Helper()
	heir, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (string, error) { return household.HeirOf(r, id) })
	if err != nil {
		t.Fatal(err)
	}
	return heir
}

// Whoever got the things of somebody can leave as well. The one who has them now is the heir.
func TestHeirOf(t *testing.T) {
	h := open(t)
	for _, step := range []struct{ leaves, heir string }{{"cleo", "ben"}, {"ben", "ana"}} {
		receipt, err := h.RemovePerson(t.Context(), step.leaves, step.heir)
		if err != nil {
			t.Fatal(err)
		}
		if got := h.heirOf(t, step.leaves); got != step.heir {
			t.Errorf("the heir of %s is %q, want %s", step.leaves, got, step.heir)
		}
		if step.leaves != "cleo" {
			continue
		}
		if receipt, err = h.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if got := h.heirOf(t, "cleo"); got != "" {
			t.Errorf("after undo the heir of cleo is %q", got)
		}
		if _, err = h.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
	}
	if got := h.heirOf(t, "cleo"); got != "ana" {
		t.Errorf("ben left as well, and the heir of cleo is %q, want ana", got)
	}
	if got := h.heirOf(t, "nobody"); got != "" {
		t.Errorf("the heir of nobody is %q", got)
	}
	h.set(t, kernel.Values, map[string]string{"cashflux:household:left:heir:x": "y", "cashflux:household:left:heir:y": "x"})
	if got := h.heirOf(t, "x"); got != "" {
		t.Errorf("two who are each other's heirs pass on to %q, want the household", got)
	}
}

// Saved filters name the heir afterwards, or nobody, and how somebody used the app goes with them.
func TestSavedValuesOfSomebodyWhoLeaves(t *testing.T) {
	stored := func(members string) string {
		return `{"v":"{\"id\":\"v\",\"name\":\"<A & B>\",\"view\":{\"members\":` + members + `,\"min\":{\"Amount\":12345678901234567}}}"}`
	}
	for _, c := range []struct {
		name, heir string
		space      kernel.Keyspace
		key        string
		raw, want  string
	}{
		{"a view of two", "ana", kernel.SettingValues, savedViews, stored(`[\"ben\",\"cleo\"]`), stored(`[\"ana\",\"cleo\"]`)},
		{"a view that has the heir", "ana", kernel.SettingValues, savedViews, stored(`[\"ana\",\"ben\"]`), stored(`[\"ana\"]`)},
		{"a view without an heir", "", kernel.SettingValues, savedViews, stored(`[\"ben\",\"cleo\"]`), stored(`[\"cleo\"]`)},
		{"a search for the same word", "ana", kernel.SettingValues, savedViews, `{"v":"{\"search\":\"ben\"}"}`, `{"v":"{\"search\":\"ben\"}"}`},
		{"the filter that is on", "ana", kernel.Values, "cashflux:tx-filter", `{"member":"ben,cleo","text":"ben"}`, `{"member":"ana,cleo","text":"ben"}`},
		{"what cannot be read", "ana", kernel.Values, "cashflux:tx-filter", `{"member":"ben`, `{"member":"ben`},
		{"reports", "ana", kernel.Values, "cashflux:reports", `{"ben":{"a":1},"cleo":{"views":[{"members":["ben",7]},3]}}`, `{"cleo":{"views":[{"members":["ben",7]},3]}}`},
		{"net worth", "", kernel.Values, "cashflux:networth:choices", `{"ben":{"a":1},"cleo":{"b":2}}`, `{"cleo":{"b":2}}`},
		{"their menu", "ana", kernel.Values, "cashflux:nav-menu:ben", `{}`, ``},
		{"their answer about a month", "ana", kernel.Values, "cashflux:budgets:sweepprompt:member:ben", `2026-03`, ``},
		{"the menu of somebody else", "ana", kernel.Values, "cashflux:nav-menu:cleo", `{}`, `{}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := open(t)
			h.set(t, c.space, map[string]string{c.key: c.raw})
			if _, err := h.RemovePerson(t.Context(), "ben", c.heir); err != nil {
				t.Fatal(err)
			}
			if got := h.value(t, c.space, c.key); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// The other device can add a goal and a cost for somebody whom this one removed.
func TestForgetSomebodyWhoIsGone(t *testing.T) {
	h := open(t)
	if _, err := h.RemovePerson(t.Context(), "ben", "ana"); err != nil {
		t.Fatal(err)
	}
	if got := h.value(t, kernel.Values, household.NameKey("ben")); got != "" {
		t.Errorf("without costs the name %q stays", got)
	}
	late := func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Goals, domain.Goal{ID: "late", Name: "Trip", OwnerID: "ben", Scope: domain.ScopeIndividual, TargetAmount: usd(1), CurrentAmount: usd(0)}); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Settlements, domain.Settlement{ID: "paid", FromID: "ana", ToID: "ben", Amount: usd(5), Date: day(time.March, 2)}); err != nil {
			return err
		}
		heir, err := household.HeirOf(tx, "ben")
		if err != nil {
			return err
		}
		return household.Forget(tx, "ben", heir, "Ben")
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.late", Needs: kernel.ManageMembers, Plan: late}); err != nil {
		t.Fatal(err)
	}
	goals := kerneltest.All(t, h.Fixture, kernel.Goals)
	if i := slices.IndexFunc(goals, func(g domain.Goal) bool { return g.ID == "late" }); i < 0 || goals[i].OwnerID != "ana" {
		t.Errorf("the goal is not Ana's: %+v", goals)
	}
	if got := h.value(t, kernel.Values, household.NameKey("ben")); got != "Ben" {
		t.Errorf("the old payment is with %q, want Ben", got)
	}
}
