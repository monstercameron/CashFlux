// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"strings"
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
	if err != nil || again.Account.ID != made.Account.ID {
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
	if state, err := second.SetPassword(t.Context(), change); err != nil || state.Kind != connection.SignedIn {
		t.Fatalf("the same new password again: %+v, %v", state, err)
	}
	second.renews()
	if _, err := second.SetPassword(t.Context(), connection.PasswordDraft{Old: "a wrong password", New: password + "3"}); !problem(err, "old", connection.ProblemRefused) {
		t.Errorf("a wrong password: %v", err)
	}
}

// A recovery code counts once. When the server took it and its answer was lost, asking again gives the same sign-in and
// the same new code, and not the news that the code is wrong.
func TestResettingThePasswordAgainAfterALostAnswer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	first := w.device("https://app.example")
	made, err := first.signIn(w.address, connection.Way{Kind: connection.WithNewAccount, Name: "ana", Password: password})
	if err != nil {
		t.Fatal(err)
	}
	code := first.Recovery().Code.Open()
	typed := strings.ToLower(code[:4]) + " " + code[4:8] + "-" + code[8:] + "\n"
	forgot := connection.Way{Kind: connection.WithRecovery, Name: "ana", Code: typed, Password: password + "2"}
	second := w.device("https://other.example")
	w.line.lose("resetpassword")
	if _, err := second.signIn(w.address, forgot); err == nil {
		t.Fatal("the answer was not lost")
	}
	first.is(connection.Expired)
	state, err := second.signIn(w.address, forgot)
	if err != nil || state.Account.ID != made.Account.ID {
		t.Fatalf("the same again: %+v, %v", state, err)
	}
	second.renews()
	next := second.Recovery().Code.Open()
	if next == "" || next == code {
		t.Errorf("the new recovery code is %q after %q", next, code)
	}
	third := w.device("https://third.example")
	if _, err := third.signIn(w.address, forgot); !problem(err, "code", connection.ProblemRefused) {
		t.Errorf("a code that counted already: %v", err)
	}
	if _, err := third.signIn(w.address, connection.Way{Kind: connection.WithRecovery, Name: "nobody", Code: next, Password: password}); !problem(err, "code", connection.ProblemRefused) {
		t.Errorf("without such an account: %v", err)
	}
	if _, err := third.signIn(w.address, connection.Way{Kind: connection.WithRecovery, Name: "ana", Code: next, Password: password + "3"}); err != nil {
		t.Errorf("with the new code: %v", err)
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
