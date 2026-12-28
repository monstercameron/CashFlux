// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

// The real server has done what it was asked, and its answer is lost. Asking again gives what the first answer would
// have given: one account, one sign-in of this device in its list, and the new password.
func TestAskingAgainAfterALostAnswer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.device("https://app.example")
	fresh := connection.Way{Kind: connection.WithNewAccount, Name: "ana", Password: password}
	w.line.lose("register")
	if _, err := d.signIn(w.address, fresh); !problem(err, "address", connection.ProblemUnreachable) {
		t.Fatalf("the lost answer to a new account: %v", err)
	}
	made, err := d.signIn(w.address, fresh)
	if err != nil {
		t.Fatalf("the same new account again: %v", err)
	}
	if _, err := w.device("https://other.example").signIn(w.address, connection.Way{Kind: connection.WithNewAccount, Name: "ana", Password: password + "x"}); !problem(err, "name", connection.ProblemTaken) {
		t.Errorf("somebody else with this name: %v", err)
	}
	if _, err := d.SignOut(t.Context()); err != nil {
		t.Fatal(err)
	}

	before := devices(t, w)
	second := w.device("https://app.example")
	known := connection.Way{Kind: connection.WithPassword, Name: "ana", Password: password}
	w.line.lose("login")
	if _, err := second.signIn(w.address, known); err == nil {
		t.Fatal("the answer was not lost")
	}
	again, err := second.signIn(w.address, known)
	if err != nil || again.State.Account.ID != made.State.Account.ID {
		t.Fatalf("signing in again: %+v, %v", again, err)
	}
	second.renews()
	if got := devices(t, w); got != before+1 {
		t.Errorf("the account has %d sign-ins, want %d", got, before+1)
	}

	change := connection.PasswordDraft{Old: password, New: password + "2"}
	w.line.lose("setpassword")
	if _, err := second.SetPassword(t.Context(), change); err == nil {
		t.Fatal("the answer was not lost")
	}
	if entry, err := second.SetPassword(t.Context(), change); err != nil || entry.State.Kind != connection.SignedIn {
		t.Fatalf("the same new password again: %+v, %v", entry, err)
	}
	second.renews()
	if _, err := second.SetPassword(t.Context(), connection.PasswordDraft{Old: "a wrong password", New: password + "3"}); !problem(err, "old", connection.ProblemRefused) {
		t.Errorf("a wrong password: %v", err)
	}
}

// devices counts the sign-ins of ana, with one that is there only for that.
func devices(t *testing.T, w *world) int {
	t.Helper()
	d := w.device("https://counts.example")
	if _, err := d.signIn(w.address, connection.Way{Kind: connection.WithPassword, Name: "ana", Password: password}); err != nil {
		t.Fatal(err)
	}
	list, err := d.Devices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.SignOut(t.Context()); err != nil {
		t.Fatal(err)
	}
	return len(list) - 1
}
