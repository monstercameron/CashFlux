// SPDX-License-Identifier: MIT

package websync_test

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// nameStep is a step of formal/workflows/SyncNames.tla. It says what to do, with whom, and who the heir is.
type nameStep struct{ do, who, heir string }

const goesHome = "home"

var nameLeavers = []string{"ben-id", "cleo-id"}

func nameSteps() []nameStep {
	out := []nameStep{{do: "bill"}, {do: "remove account"}}
	for _, who := range []string{"ana-id", "ben-id", "cleo-id"} {
		out = append(out, nameStep{do: "goal", who: who})
	}
	for _, who := range nameLeavers {
		for _, heir := range []string{"ana-id", "ben-id", "cleo-id", goesHome} {
			if heir != who {
				out = append(out, nameStep{do: "remove", who: who, heir: heir})
			}
		}
	}
	return out
}

// nameHistory is what one device did, with its books after that.
type nameHistory struct {
	steps   []nameStep
	raw     []byte
	pending []store.RecordChange
}

// can says which steps the specification allows after others on one device.
func (s nameStep) can(before []nameStep) bool {
	gone := func(id string) bool {
		return slices.ContainsFunc(before, func(b nameStep) bool { return b.do == "remove" && b.who == id })
	}
	did := func(do string) bool { return slices.ContainsFunc(before, func(b nameStep) bool { return b.do == do }) }
	switch s.do {
	case "bill", "remove account":
		return !did("bill") && !did("remove account")
	case "goal":
		return !did("goal") && !gone(s.who)
	}
	return !gone(s.who) && !gone(s.heir)
}

func playNames(t *testing.T, device string, base []byte, steps []nameStep) nameHistory {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.ImportJSON(base); err != nil {
		t.Fatal(err)
	}
	h, err := apphost.New(app, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := nameHistory{steps: steps}
	put := func(plan func(*kernel.Tx) error) (kernel.Receipt, error) {
		return h.Kernel.Do(t.Context(), kernel.Command{Name: "test." + device, Needs: kernel.ManageMembers, Plan: plan})
	}
	for _, s := range steps {
		var receipt kernel.Receipt
		switch s.do {
		case "bill":
			receipt, err = put(func(tx *kernel.Tx) error {
				bill := namedBill("bill-" + device)
				bill.AccountID = "spare-id"
				return kernel.Put(tx, kernel.Recurring, bill)
			})
		case "goal":
			receipt, err = put(func(tx *kernel.Tx) error {
				goal := namedGoal("goal-" + device)
				goal.OwnerID, goal.Scope = s.who, domain.ScopeIndividual
				return kernel.Put(tx, kernel.Goals, goal)
			})
		case "remove account":
			receipt, err = h.Accounts.Remove(t.Context(), "spare-id")
		case "remove":
			receipt, err = h.Household.RemovePerson(t.Context(), s.who, strings.TrimSuffix(s.heir, goesHome))
		}
		if err != nil {
			t.Fatalf("%s does %v: %v", device, steps, err)
		}
		for _, c := range receipt.Changes {
			out.pending = append(out.pending, store.RecordChange(c))
		}
	}
	if out.raw, err = app.ExportJSON(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestSyncNamesFollowsTheSpecification plays the histories of formal/workflows/SyncNames.tla through the real
// commands and the real merge, and holds the result against the same rules: no name leads nowhere, a goal
// belongs to an heir that somebody named, and a bill keeps its account. Every run plays a part of the
// histories of up to two steps on each device; SYNC_NAMES_ALL=1 plays all of them.
func TestSyncNamesFollowsTheSpecification(t *testing.T) {
	every := 23
	if os.Getenv("SYNC_NAMES_ALL") != "" {
		every = 1
	}
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = "USD"
	ds.Members = []domain.Member{{ID: "ana-id", Name: "Ana", Role: domain.RoleOwner, IsDefault: true}, {ID: "ben-id", Name: "Ben"}, {ID: "cleo-id", Name: "Cleo"}}
	ds.Accounts = []domain.Account{edgeAccount("chk", "Checking", 100_00), edgeAccount("spare-id", "Spare", 0)}
	ds.Categories = []domain.Category{{ID: "c1", Name: "Food", Kind: domain.KindExpense}}
	base, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	histories := map[string][]nameHistory{}
	for _, device := range []string{"phone", "laptop"} {
		for _, first := range nameSteps() {
			histories[device] = append(histories[device], playNames(t, device, base, []nameStep{first}))
			for _, second := range nameSteps() {
				if second.can([]nameStep{first}) {
					histories[device] = append(histories[device], playNames(t, device, base, []nameStep{first, second}))
				}
			}
		}
	}
	n := 0
	for _, phone := range histories["phone"] {
		for _, laptop := range histories["laptop"] {
			if n++; n%every != 0 {
				continue
			}
			merged, summary, err := syncengine.MergeDatasets(phone.raw, laptop.raw, phone.pending, nil, syncengine.PreferLocal)
			if err != nil {
				t.Fatalf("phone %v, laptop %v: %v", phone.steps, laptop.steps, err)
			}
			if bad := brokenNames(t, merged, summary, phone.steps, laptop.steps); bad != "" {
				t.Errorf("phone %v, laptop %v: %s", phone.steps, laptop.steps, bad)
			}
		}
	}
	if n < 5000 {
		t.Errorf("there are only %d histories, the specification has more", n)
	}
}

// brokenNames says which rule of the specification a merged household breaks.
func brokenNames(t *testing.T, raw []byte, summary syncengine.MergeSummary, phone, laptop []nameStep) string {
	t.Helper()
	ds, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range append(slices.Clone(nameLeavers), "spare-id") {
		table := "members"
		if id == "spare-id" {
			table = "accounts"
		}
		if hasRecord(t, ds, table, id) {
			continue
		}
		if left := places(t, ds, id, []string{"cashflux:household:left:"}); len(left) > 0 {
			return fmt.Sprintf("NoNameLeadsNowhere: %s is in %v", id, left)
		}
	}
	heirs := map[string][]string{}
	for _, s := range slices.Concat(phone, laptop) {
		if s.do == "remove" {
			heirs[s.who] = append(heirs[s.who], s.heir)
		}
	}
	for device, steps := range map[string][]nameStep{"phone": phone, "laptop": laptop} {
		for _, s := range steps {
			switch s.do {
			case "bill":
				if !hasRecord(t, ds, "recurring", "bill-"+device) || !hasRecord(t, ds, "accounts", "spare-id") {
					return "NothingIsLost: the bill of the " + device + " or its account is gone"
				}
			case "goal":
				i := slices.IndexFunc(ds.Goals, func(g domain.Goal) bool { return g.ID == "goal-"+device })
				both := slices.ContainsFunc(phone, func(p nameStep) bool { return p.do == "remove" && p.who == s.who }) &&
					slices.ContainsFunc(laptop, func(l nameStep) bool { return l.do == "remove" && l.who == s.who })
				if i < 0 && both && slices.ContainsFunc(summary.Dropped, func(e auditlog.Entry) bool {
					return slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.ID == "goal-"+device && c.Added() })
				}) {
					continue // it gave way with the other removal, and the question said so
				}
				if i < 0 {
					return "NothingIsLost: the goal of the " + device + " is gone"
				}
				reach, circle := []string{s.who}, false
				for at := 0; at < len(reach); at++ {
					for _, next := range heirs[reach[at]] {
						if slices.Contains(reach, next) {
							circle = true
						} else {
							reach = append(reach, next)
						}
					}
				}
				owner := ds.Goals[i].OwnerID
				if owner == domain.GroupOwnerID {
					owner = goesHome
				}
				if !slices.Contains(reach, owner) && !(owner == goesHome && circle) {
					return fmt.Sprintf("GoesToTheHeir: the goal of the %s for %s belongs to %s, want one of %v", device, s.who, owner, reach)
				}
			}
		}
	}
	return ""
}
