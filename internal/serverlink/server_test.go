// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// The whole life of an account, with the server that people use: once where the app comes from another
// address, and once where the browser keeps the sign-in in a cookie.
func TestAnAccountWithTheRealServer(t *testing.T) {
	for _, kind := range []connection.Credential{connection.Saved, connection.Cookie} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			page := "https://app.example"
			if kind == connection.Cookie {
				page = w.address
			}
			d := w.device(page)
			first, err := d.signIn(w.address, connection.Way{Kind: connection.WithNewAccount, Name: " ana ", Password: password})
			if err != nil || !first.Recovery || first.Account.Name != "ana" || first.Account.ID == "" || !first.Subscription.Active {
				t.Fatalf("%+v, %v", first, err)
			}
			if d.rec.Credential != kind || d.rec.Secret.Empty() != (kind == connection.Cookie) || d.rec.Device == "" {
				t.Fatalf("the record is %+v", d.rec)
			}
			firstCode := d.Recovery().Code
			d.asks(first.Account.ID)
			d.renews()
			d.changesPassword(w, page)

			// Somebody who lost the password signs in with the recovery code, which signs everybody else out.
			other := w.device("https://other.example")
			if _, err := d.SetPassword(t.Context(), connection.PasswordDraft{Old: password + "2", New: password + "3"}); err != nil {
				t.Fatal(err)
			}
			if _, err := other.signIn(w.address, connection.Way{Kind: connection.WithRecovery, Name: "ana", Code: firstCode.Open(), Password: password}); !problem(err, "code", connection.ProblemRefused) {
				t.Errorf("an old recovery code: %v", err)
			}
			again, err := other.signIn(w.address, connection.Way{Kind: connection.WithRecovery, Name: "ana", Code: d.Recovery().Code.Open(), Password: password})
			if err != nil || other.Recovery().Code.Empty() || again.Account.ID != first.Account.ID {
				t.Fatalf("%+v, %v", again, err)
			}
			d.is(connection.Expired)

			// After signing out, what was kept here is worth nothing.
			was := other.rec
			if exit, err := other.SignOut(t.Context()); err != nil || !exit.Deleted || !exit.Told {
				t.Errorf("%+v, %v", exit, err)
			}
			if _, err := other.link.Renew(t.Context(), was); err != connection.ErrRefused {
				t.Errorf("after signing out: %v", err)
			}
		})
	}
}

// asks sends a request and a call as whoever is signed in.
func (d *device) asks(account string) {
	d.t.Helper()
	if code, body := d.send(http.MethodGet, "/v1/me"); code != 200 || !strings.Contains(body, account) {
		d.t.Errorf("a request: %d %s", code, body)
	}
	if code, body := d.send(http.MethodPost, backendrpc.MethodBlobSyncListWorkspaces); code != 200 || !strings.HasPrefix(body, "{") {
		d.t.Errorf("a call: %d %s", code, body)
	}
	if code, _ := d.send(http.MethodGet, "/v1/admin/users"); code != 403 {
		d.t.Errorf("not allowed: %d", code)
	}
}

func (d *device) renews() {
	d.t.Helper()
	for range 3 {
		before := d.rec
		d.is(connection.SignedIn)
		if d.rec.Credential == connection.Saved && d.rec.Secret == before.Secret || d.rec.SignIn != before.SignIn {
			d.t.Errorf("not renewed: %+v", d.rec)
		}
	}
}

// changesPassword does it with a second device signed in, which has to sign in again after that.
func (d *device) changesPassword(w *world, page string) {
	d.t.Helper()
	ctx := d.t.Context()
	other := w.device("https://other.example")
	if _, err := other.signIn(w.address, connection.Way{Kind: connection.WithPassword, Name: "ana", Password: "wrong"}); !problem(err, "password", connection.ProblemRefused) {
		d.t.Errorf("a wrong password: %v", err)
	}
	if _, err := other.signIn(w.address, connection.Way{Kind: connection.WithPassword, Name: "ana", Password: password}); err != nil {
		d.t.Fatal(err)
	}
	list, err := d.Devices(ctx)
	this := slices.IndexFunc(list, func(e connection.Device) bool { return e.This })
	if err != nil || len(list) != 2 || this < 0 || list[this].ID != d.rec.Device || list[this].Name != "a browser" || d.now.Sub(list[this].Last).Abs() > 60e9 {
		d.t.Fatalf("the devices are %+v, %v", list, err)
	}
	if _, err := d.SetPassword(ctx, connection.PasswordDraft{Old: "wrong", New: password + "2"}); !problem(err, "old", connection.ProblemRefused) {
		d.t.Errorf("a wrong old password: %v", err)
	}
	if _, err := d.SetPassword(ctx, connection.PasswordDraft{New: password + "2"}); !problem(err, "old", connection.ProblemRefused) {
		d.t.Errorf("no old password: %v", err)
	}
	d.is(connection.SignedIn)
	if state, err := d.SetPassword(ctx, connection.PasswordDraft{Old: password, New: password + "2"}); err != nil || d.Recovery().Code.Empty() || state.Kind != connection.SignedIn {
		d.t.Fatalf("%+v, %v", state, err)
	}
	d.renews()
	other.is(connection.Expired)

	third := w.device(page)
	if _, err := third.signIn(w.address, connection.Way{Kind: connection.WithNewAccount, Name: "ana", Password: password}); !problem(err, "name", connection.ProblemTaken) {
		d.t.Errorf("a name that is taken: %v", err)
	}
	if _, err := third.signIn(w.address, connection.Way{Kind: connection.WithPassword, Name: "ana", Password: password + "2"}); err != nil {
		d.t.Fatal(err)
	}
	if err := d.SignOutDevice(ctx, third.rec.Device); err != nil {
		d.t.Error(err)
	}
	third.is(connection.Expired)
	d.is(connection.SignedIn)
}

func TestTheCodeOfAnOwnServer(t *testing.T) {
	w := newWorld(t)
	d := w.device("https://app.example")
	for _, wrong := range []string{"wrong", "", "two words", "a\nb"} {
		if _, err := d.signIn(w.address, connection.Way{Kind: connection.WithAccessCode, Code: wrong}); !problem(err, "code", connection.ProblemRefused) {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	state, err := d.signIn(w.address, connection.Way{Kind: connection.WithAccessCode, Code: typedCode + "\n"})
	if err != nil || !state.Typed || !state.Server.Own {
		t.Fatalf("%+v, %v", state, err)
	}
	d.asksTyped()
	d.is(connection.SignedIn)
	if _, err := d.signIn(w.address, connection.Way{Kind: connection.WithDeviceCode, Code: "123456"}); !problem(err, "", connection.ProblemSignedIn) {
		t.Errorf("signed in already: %v", err)
	}
	if exit, err := d.SignOut(t.Context()); err != nil || !exit.Told {
		t.Errorf("%+v, %v", exit, err)
	}
	if _, err := d.signIn(w.address, connection.Way{Kind: connection.WithDeviceCode, Code: "123456"}); !problem(err, "code", connection.ProblemRefused) {
		t.Errorf("a wrong code of another device: %v", err)
	}
}

func (d *device) asksTyped() {
	d.t.Helper()
	if code, body := d.send(http.MethodPost, backendrpc.MethodBlobSyncListWorkspaces); code != 200 {
		d.t.Errorf("a call: %d %s", code, body)
	}
}
