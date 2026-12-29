// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Every command of every area is refused for somebody who only looks, except those in own. Undo depends
// on what is undone; its tests are those of the kernel and of activity.
func TestAViewerChangesNothing(t *testing.T) {
	app, _ := newHost(t, Options{})
	h, err := New(app, Options{
		Settings: device.New(app, device.Options{}),
		Files:    &kerneltest.Files{},
	})
	if err != nil {
		t.Fatal(err)
	}
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleViewer })
	filled := map[string][]any{ // those that look at what was entered first
		"Artifacts.Add":      {artifacts.Draft{FileID: "file", Upload: artifacts.Upload{Name: "a.txt", MIME: "text/plain", Data: []byte("a")}}},
		"Assistant.Approve":  {assistant.Approval{ProposalID: "p", ChangeIDs: []string{"c"}}},
		"Assistant.Ask":      {assistant.Question{ID: "q", AnswerID: "a", ConversationID: "c", Text: "How much?"}},
		"Assistant.Judge":    {"shift", assistant.Expected},
		"Assistant.SetCheck": {assistant.FoundDuplicate, true},
		"Documents.Read":     {"imp", documents.File{Name: "a.csv", MIME: "text/csv", Data: []byte("date,amount\n2026-03-01,-10\n")}},
		"Goals.AddPhoto":     {app.Goals()[0].ID, goals.Photo{FileID: "photo", Data: []byte("\x89PNG\r\n\x1a\n")}},
		"Studio.AddTile":     {studio.Draft{ID: "tile:new"}},
	}
	cursor := func(t *testing.T) uint64 {
		t.Helper()
		at, err := app.Store().ChangeCursor()
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	receipt, failure := reflect.TypeFor[kernel.Receipt](), reflect.TypeFor[error]()
	commands := 0
	host := reflect.ValueOf(h).Elem()
	for i := range host.NumField() {
		area, name := host.Field(i), host.Type().Field(i).Name
		if area.Kind() != reflect.Interface || area.IsNil() {
			continue
		}
		for j := range area.NumMethod() {
			method, typ := area.Method(j), area.Type().Method(j).Type
			if typ.NumOut() < 2 || !embedsReceipt(typ.Out(0), receipt) || typ.Out(typ.NumOut()-1) != failure {
				continue
			}
			command := name + "." + area.Type().Method(j).Name
			if command == "Activity.Undo" {
				continue
			}
			commands++
			t.Run(command, func(t *testing.T) {
				args := []reflect.Value{reflect.ValueOf(t.Context())}
				fixed := typ.NumIn()
				if typ.IsVariadic() {
					fixed--
				}
				for k := 1; k < fixed; k++ {
					arg := reflect.Zero(typ.In(k))
					if with := filled[command]; with != nil {
						arg = reflect.ValueOf(with[k-1])
					}
					args = append(args, arg)
				}
				before := cursor(t)
				err, _ := method.Call(args)[typ.NumOut()-1].Interface().(error)
				if refused := errors.Is(err, kernel.ErrForbidden); refused == own[command] {
					t.Errorf("got %v", err)
				}
				if !own[command] && cursor(t) != before {
					t.Error("records changed")
				}
			})
		}
	}
	if commands < 100 {
		t.Errorf("only %d commands were found", commands)
	}
}

func embedsReceipt(t, receipt reflect.Type) bool {
	if t == receipt {
		return true
	}
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := range t.NumField() {
		if f := t.Field(i); f.Anonymous && f.Type == receipt {
			return true
		}
	}
	return false
}

// Somebody who only looks chooses the account that their own new transactions start with, and that is all that changes:
// not the choice of another member, which they cannot take back in Activity or set in the form of a person either.
func TestAViewerChoosesOnlyTheirOwnDefaultAccount(t *testing.T) {
	device := new(household.Memory)
	app, h := newHost(t, Options{Device: device})
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []domain.Member{{ID: "ana", Name: "Ana", Role: domain.RoleOwner}, {ID: "ben", Name: "Ben", Role: domain.RoleViewer}} {
		must(app.PutMember(m))
	}
	for id, start := range map[string]int64{"first": 100_00, "second": 200_00} {
		must(app.PutAccount(domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset,
			Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(start, "USD")}))
	}
	books := func() store.Dataset {
		t.Helper()
		ds, err := app.Store().Snapshot()
		must(err)
		return ds
	}
	must(device.Choose("ana"))
	_, err := h.Accounts.SetMemberDefault(ctx, "first")
	must(err)
	anas := books().AuditEntries
	entry := anas[slices.IndexFunc(anas, func(e auditlog.Entry) bool { return e.Command == "accounts.set-member-default" })].ID

	must(device.Choose("ben"))
	before := books()
	_, err = h.Accounts.SetMemberDefault(ctx, "second")
	must(err)
	after := books()
	at := slices.IndexFunc(after.Members, func(m domain.Member) bool { return m.ID == "ben" })
	if got := after.Members[at].Prefs.DefaultAccountID; got != "second" {
		t.Errorf("Ben starts with %q", got)
	}
	if len(after.AuditEntries) != len(before.AuditEntries)+1 {
		t.Errorf("the history has %d entries more", len(after.AuditEntries)-len(before.AuditEntries))
	}
	after.Members[at].Prefs.DefaultAccountID = ""
	after.AuditEntries = before.AuditEntries
	if !reflect.DeepEqual(before, after) {
		t.Error("something else changed too")
	}

	before = books()
	plan, err := h.Activity.Plan(ctx, entry)
	must(err)
	for what, do := range map[string]func() (kernel.Receipt, error){
		"takes Ana's choice back": func() (kernel.Receipt, error) { return h.Activity.Undo(ctx, entry, plan.Stamp) },
		"uses the form of a person": func() (kernel.Receipt, error) {
			return h.Household.EditPerson(ctx, household.PersonEdit{PersonDraft: household.PersonDraft{ID: "ana", Name: "Ana", Role: domain.RoleOwner, AccountID: "second"}})
		},
		"chooses for everybody": func() (kernel.Receipt, error) { return h.Accounts.SetHouseholdDefault(ctx, "second") },
	} {
		if _, err := do(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("Ben %s: %v", what, err)
		}
	}
	if !reflect.DeepEqual(before, books()) {
		t.Error("a refused command changed something")
	}
}

// own are the commands for what belongs to each person.
var own = map[string]bool{
	"Accounts.SetFolded": true, "Accounts.SetGrouping": true, "Accounts.SetMemberDefault": true,
	"Assistant.Ask": true, "Assistant.Remove": true, "Assistant.Rename": true, "Assistant.SetDigest": true,
	"Dashboard.CaughtUp": true, "Dashboard.Configure": true, "Dashboard.DismissSetup": true, "Dashboard.DismissUnconfirmed": true, "Dashboard.Focus": true, "Dashboard.Move": true, "Dashboard.RemoveTile": true, "Dashboard.Resize": true, "Dashboard.SetHidden": true, "Dashboard.Visit": true,
	"OldDashboard.CaughtUp": true, "OldDashboard.Configure": true, "OldDashboard.DismissSetup": true, "OldDashboard.DismissUnconfirmed": true, "OldDashboard.Focus": true, "OldDashboard.Move": true, "OldDashboard.RemoveTile": true, "OldDashboard.Reset": true, "OldDashboard.Resize": true, "OldDashboard.SetHidden": true, "OldDashboard.SetImportance": true, "OldDashboard.SetOrder": true, "OldDashboard.Visit": true,
	"Menu.AddGroup": true, "Menu.Arrange": true, "Menu.EditGroup": true, "Menu.Favourite": true, "Menu.Hide": true, "Menu.Move": true, "Menu.RemoveGroup": true, "Menu.Reset": true, "Menu.ShowAll": true,
	"NetWorth.Choose":            true,
	"Notifications.ClearHistory": true, "Notifications.Post": true, "Notifications.Restore": true, "Notifications.SetRead": true, "Notifications.Snooze": true, "Notifications.Visit": true, "Notifications.Wake": true,
	"Reports.Choose": true, "Reports.ForgetView": true, "Reports.SaveView": true,
	"Tasks.RemoveView": true, "Tasks.SaveView": true,
}
