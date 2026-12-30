// SPDX-License-Identifier: MIT

package connection

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// TestContractAllMethodsErrorsAndEmptyState verifies the Part 2 contract across all methods of
// connection.Tab (API + Door + Start/Heard) using a stub backend and an unconfigured no-server
// instance: error rejection, unauthenticated denial, clean empty/no-server behavior, and full
// sign-in/sign-out/password lifecycle.
func TestContractAllMethodsErrorsAndEmptyState(t *testing.T) {
	ctx := t.Context()

	t.Run("empty unconfigured tab without ports", func(t *testing.T) {
		tab := NewTab(Ports{})
		if err := tab.Start(ctx); err != nil {
			t.Errorf("Start: %v", err)
		}
		if err := tab.Heard(ctx); err != nil {
			t.Errorf("Heard: %v", err)
		}
		if got := tab.Now(); got.Kind != NoServer {
			t.Errorf("Now: got %+v, want NoServer", got)
		}
		if who := tab.Who(); who != (Who{}) {
			t.Errorf("Who: got %+v, want zero", who)
		}
		if st, err := tab.Check(ctx); err != nil || st.Kind != NoServer {
			t.Errorf("Check: got %+v, %v", st, err)
		}
		if _, err := tab.Find(ctx, "one.example", false); !errors.Is(err, errNoServer) {
			t.Errorf("Find: got %v, want errNoServer", err)
		}
		if _, err := tab.SignIn(ctx, Server{ID: "srv-1", Address: "https://one.example"}, ana); !errors.Is(err, errNoServer) {
			t.Errorf("SignIn: got %v, want errNoServer", err)
		}
		if exit, err := tab.SignOut(ctx); err != nil || exit != (Exit{Deleted: true, Told: true}) {
			t.Errorf("SignOut: got %+v, %v", exit, err)
		}
		if _, err := tab.Devices(ctx); !errors.Is(err, ErrChanged) {
			t.Errorf("Devices: got %v, want ErrChanged", err)
		}
		if err := tab.SignOutDevice(ctx, "d1"); !errors.Is(err, ErrChanged) {
			t.Errorf("SignOutDevice: got %v, want ErrChanged", err)
		}
		if _, err := tab.SetPassword(ctx, PasswordDraft{Old: "right", New: "twelve-chars!"}); !errors.Is(err, ErrChanged) {
			t.Errorf("SetPassword: got %v, want ErrChanged", err)
		}
		if _, err := tab.Send(ctx, Who{}, Request{Method: "GET", Path: "/v1/files"}); !errors.Is(err, ErrChanged) {
			t.Errorf("Send: got %v, want ErrChanged", err)
		}
	})

	t.Run("stub backend errors and full lifecycle", func(t *testing.T) {
		w := newWorld(t, 1)
		tab := w.tabs[0]

		// Signed-out errors leave record and state untouched.
		if st, err := tab.Check(ctx); err != nil || st.Kind != NoServer {
			t.Errorf("Check signed out: got %+v, %v", st, err)
		}
		if _, err := tab.Find(ctx, "://bad", false); !problem(err, "address", ProblemAddress) {
			t.Errorf("Find bad address: got %v", err)
		}
		if _, err := tab.Find(ctx, "http://one.example", false); !problem(err, "address", ProblemPlain) {
			t.Errorf("Find plain http: got %v", err)
		}
		srv, err := tab.Find(ctx, "one.example", false)
		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		if _, err := tab.SignIn(ctx, srv, Way{Kind: WithPassword, Name: "ana", Password: "wrong"}); !problem(err, "password", ProblemRefused) {
			t.Errorf("SignIn wrong password: got %v", err)
		}
		if tab.Now().Kind != NoServer || tab.Who() != (Who{}) || w.rec.SignIn != "" {
			t.Errorf("failed SignIn changed state: now=%+v rec=%+v", tab.Now(), w.rec)
		}
		if _, err := tab.Devices(ctx); !errors.Is(err, ErrChanged) {
			t.Errorf("Devices signed out: got %v, want ErrChanged", err)
		}
		if err := tab.SignOutDevice(ctx, ""); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("SignOutDevice empty id: got %v, want ErrNotFound", err)
		}
		if err := tab.SignOutDevice(ctx, "d1"); !errors.Is(err, ErrChanged) {
			t.Errorf("SignOutDevice signed out: got %v, want ErrChanged", err)
		}
		if _, err := tab.SetPassword(ctx, PasswordDraft{Old: "right", New: "twelve-chars!"}); !errors.Is(err, ErrChanged) {
			t.Errorf("SetPassword signed out: got %v, want ErrChanged", err)
		}
		if _, err := tab.Send(ctx, Who{}, Request{Method: "GET", Path: "/v1/auth/login"}); !errors.Is(err, ErrPath) {
			t.Errorf("Send forbidden path: got %v, want ErrPath", err)
		}

		// Sign in and exercise every signed-in method + error paths.
		state, err := tab.SignIn(ctx, srv, ana)
		if err != nil || state.Kind != SignedIn {
			t.Fatalf("SignIn: got %+v, %v", state, err)
		}
		if st, err := tab.Check(ctx); err != nil || st.Kind != SignedIn {
			t.Errorf("Check signed in: got %+v, %v", st, err)
		}
		if devices, err := tab.Devices(ctx); err != nil || len(devices) != 2 {
			t.Errorf("Devices: got %+v, %v", devices, err)
		}
		if err := tab.SignOutDevice(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("SignOutDevice missing: got %v, want ErrNotFound", err)
		}
		if err := tab.SignOutDevice(ctx, "d1"); err != nil {
			t.Errorf("SignOutDevice d1: %v", err)
		}
		if got, err := ask(t, tab, "/v1/files"); err != nil || got != "200 for ana" {
			t.Errorf("Send valid: got %q, %v", got, err)
		}
		if _, err := tab.Send(ctx, tab.Who(), Request{Method: "GET", Path: "/v1/files", Header: map[string]string{"Authorization": "Bearer x"}}); !errors.Is(err, ErrPath) {
			t.Errorf("Send forbidden header: got %v, want ErrPath", err)
		}
		if _, err := tab.Send(ctx, Who{Server: srv.ID, Account: "ana", SignIn: "other"}, Request{Method: "GET", Path: "/v1/files"}); !errors.Is(err, ErrChanged) {
			t.Errorf("Send stale Who: got %v, want ErrChanged", err)
		}
		if _, err := tab.SetPassword(ctx, PasswordDraft{Old: "right", New: "short"}); !problem(err, "new", ProblemPassword) {
			t.Errorf("SetPassword short: got %v", err)
		}
		if _, err := tab.SetPassword(ctx, PasswordDraft{Old: "wrong", New: "twelve-chars!"}); !problem(err, "old", ProblemRefused) {
			t.Errorf("SetPassword wrong old: got %v", err)
		}
		state, err = tab.SetPassword(ctx, PasswordDraft{Old: "right", New: "twelve-chars!"})
		if err != nil || state.Kind != SignedIn || tab.Recovery().Code.Empty() || !state.Recovery {
			t.Errorf("SetPassword valid: got %+v, %v", state, err)
		}
		if err := tab.Heard(ctx); err != nil {
			t.Errorf("Heard: %v", err)
		}

		// Sign out cleanly clears state and secret.
		exit, err := tab.SignOut(ctx)
		if err != nil || !exit.Deleted || !exit.Told {
			t.Fatalf("SignOut: got %+v, %v", exit, err)
		}
		if tab.Now().Kind != SignedOut || tab.Who() != (Who{}) || w.rec.SignIn != "" || !w.rec.Secret.Empty() {
			t.Errorf("SignOut left state behind: now=%+v rec=%+v", tab.Now(), w.rec)
		}
	})
}
