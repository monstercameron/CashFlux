// SPDX-License-Identifier: MIT

package signinstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// server is a server that accepts everybody. What it is not asked here fails.
type server struct{ connection.Backend }

func (server) Look(context.Context, string) (connection.Server, error) {
	return connection.Server{ID: "server-1", Ways: []connection.WayKind{connection.WithPassword}}, nil
}

func (server) SignIn(context.Context, connection.Server, connection.Way) (connection.Grant, error) {
	return connection.Grant{Account: connection.Account{ID: "account-1", Name: "priya"}, Credential: connection.Saved, Secret: connection.NewSecret(madeUp), Short: connection.NewSecret("short"), Ends: time.Now().Add(time.Hour)}, nil
}

func (server) End(context.Context, connection.Record, connection.Secret) error { return nil }

type turn struct{}

func (turn) Take(context.Context) (func(), error) { return func() {}, nil }

// The area goes on after a restart with what this package kept, and leaves no credential after signing
// out.
func TestTheAreaWithThisStore(t *testing.T) {
	k, _, _ := newKeeper()
	start := func() connection.Tab {
		tab := connection.NewTab(connection.Ports{Keeper: k, Turn: turn{}, Backend: server{}, Clock: time.Now, NewID: func() string { return "sign-in-1" }})
		if err := tab.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		return tab
	}
	tab := start()
	if got := tab.Now().Kind; got != connection.NoServer {
		t.Errorf("a new device: %s", got)
	}
	found, err := tab.Find(t.Context(), "money.example", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tab.SignIn(t.Context(), found, connection.Way{Kind: connection.WithPassword, Name: "priya", Password: "correct horse battery"}); err != nil {
		t.Fatal(err)
	}
	again := start()
	if got := again.Now(); got.Kind != connection.SignedIn || got.Account.Name != "priya" || got.Server.Address != "https://money.example" {
		t.Errorf("after a restart: %+v", got)
	}
	if out, err := again.SignOut(t.Context()); err != nil || !out.Deleted || !out.Told {
		t.Errorf("signing out: %+v, %v", out, err)
	}
	if got := mustRead(t, k); !got.Secret.Empty() || got.SignIn != "" {
		t.Error("the credential is still there")
	}
	if got := start().Now().Kind; got != connection.SignedOut {
		t.Errorf("after signing out and a restart: %s", got)
	}
}
