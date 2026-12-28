// SPDX-License-Identifier: MIT

package device_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// connection is a Sync with a server that writes down what it is asked to do. What it does not have here
// ends the test.
type connection struct {
	settings.Sync
	asked []string
}

func (*connection) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{Account: "ana", Server: "https://home.example", State: settings.SyncDone}, nil
}

func (c *connection) SignOut(context.Context) (settings.Exit, error) {
	c.asked = append(c.asked, "sign out")
	return settings.Exit{Deleted: true, Told: true}, nil
}

// synced is home with a server.
func synced(t *testing.T) (*fixture, *connection) {
	t.Helper()
	f, server := home(t), &connection{}
	f.Device = device.New(f.app, device.Options{Drawer: f.drawer, Observers: []kernel.Observer{f.told}, Sync: server})
	return f, server
}

// tellsNoDeletion says that no receipt names a record that is gone, from which others would delete it.
func (f *fixture) tellsNoDeletion(t *testing.T) {
	t.Helper()
	for _, r := range f.told.receipts {
		if len(r.Changes) > 0 {
			t.Errorf("%s hands on %d changes", r.Command, len(r.Changes))
		}
	}
}

// Erasing is about this device, so everybody may, and nothing of it reaches the others.
func TestErasingStaysOnThisDevice(t *testing.T) {
	f, server := synced(t)
	area := f.usedBy(t, "mia", lived("now", ana, mia), lived("copy", ana))
	must(t, with(area.Erase, "household"))
	if len(f.drawer.values) != 0 || f.accounts() != "" {
		t.Errorf("left are %v and %q", f.drawer.values, f.accounts())
	}
	if !slices.Equal(server.asked, []string{"sign out"}) {
		t.Errorf("the server was asked to %v", server.asked)
	}
	f.tellsNoDeletion(t)
}

// Removing a workspace is about this device too. What comes of its file is another workspace, which no
// server knows, and going back to it connects nothing.
func TestARemovedWorkspaceStaysApart(t *testing.T) {
	f, server := synced(t)
	ctx := t.Context()
	ok(t, f.AddBook(ctx, "boat", "Boat"))
	ok(t, f.app.PutMember(ana))
	fill(t, f.app, "boat-loan")
	ok(t, f.OpenBook(ctx, "default"))
	file := must(t, with(f.BookFile, "boat"))
	kept := must(t, with(f.RemoveBook, "boat"))
	if len(server.asked) != 0 {
		t.Errorf("the server was asked to %v", server.asked)
	}
	f.tellsNoDeletion(t)

	apart := func(way string) {
		t.Helper()
		if prefs, _ := f.app.GetSettingKV("cashflux:prefs"); strings.Contains(prefs, "home.example") || strings.Contains(prefs, "secret-token") {
			t.Errorf("%s: it is connected: %s", way, prefs)
		}
		if f.accounts() != "boat-loan" || len(f.app.Members()) != 2 {
			t.Errorf("%s: it has %s and %d members", way, f.accounts(), len(f.app.Members()))
		}
	}
	ok(t, f.app.DeleteSettingKV("cashflux:prefs")) // the open workspace has no connection to hand on
	must(t, with(f.Accept, f.read(t, file.Data, "").ID))
	apart("from the file")
	for _, book := range must(t, f.Books).List {
		if book.ID == "boat" {
			t.Error("the workspace of the file has the id of the removed one")
		}
	}
	ok(t, f.OpenBook(ctx, "default"))
	must(t, with(f.GoBack, kept.ID))
	ok(t, f.OpenBook(ctx, "boat"))
	apart("from the copy")
	if len(server.asked) != 0 {
		t.Errorf("the server was asked to %v", server.asked)
	}
}
