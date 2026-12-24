// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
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
		"Assistant.Judge":    {"shift", assistant.Expected},
		"Assistant.SetCheck": {assistant.FoundDuplicate, true},
		"Goals.AddPhoto":     {app.Goals()[0].ID, goals.Photo{FileID: "photo", Data: []byte("\x89PNG\r\n\x1a\n")}},
		"Recurring.Dismiss":  {"rent", "Rent"},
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
			if typ.NumOut() < 2 || typ.Out(0) != receipt || typ.Out(typ.NumOut()-1) != failure {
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

// own are the commands for what belongs to each person.
var own = map[string]bool{
	"Accounts.SetFolded": true, "Accounts.SetGrouping": true,
	"Assistant.Remove": true, "Assistant.Rename": true, "Assistant.SetDigest": true,
	"Dashboard.CaughtUp": true, "Dashboard.Configure": true, "Dashboard.DismissSetup": true, "Dashboard.DismissUnconfirmed": true, "Dashboard.Focus": true, "Dashboard.Move": true, "Dashboard.RemoveTile": true, "Dashboard.Resize": true, "Dashboard.SetHidden": true, "Dashboard.Visit": true,
	"OldDashboard.CaughtUp": true, "OldDashboard.Configure": true, "OldDashboard.DismissSetup": true, "OldDashboard.DismissUnconfirmed": true, "OldDashboard.Focus": true, "OldDashboard.Move": true, "OldDashboard.RemoveTile": true, "OldDashboard.Reset": true, "OldDashboard.Resize": true, "OldDashboard.SetHidden": true, "OldDashboard.SetImportance": true, "OldDashboard.SetOrder": true, "OldDashboard.Visit": true,
	"Menu.AddGroup": true, "Menu.Arrange": true, "Menu.EditGroup": true, "Menu.Favourite": true, "Menu.Hide": true, "Menu.Move": true, "Menu.RemoveGroup": true, "Menu.Reset": true, "Menu.ShowAll": true,
	"NetWorth.Choose":            true,
	"Notifications.ClearHistory": true, "Notifications.Post": true, "Notifications.Restore": true, "Notifications.SetRead": true, "Notifications.Snooze": true, "Notifications.Visit": true, "Notifications.Wake": true,
	"Reports.Choose": true, "Reports.ForgetView": true, "Reports.SaveView": true,
	"Tasks.RemoveView": true, "Tasks.SaveView": true,
}
