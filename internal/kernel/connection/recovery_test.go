// SPDX-License-Identifier: MIT

package connection

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// recovers fails when the tab has another code than this one of cy.
func (w *world) recovers(tab int, code string) {
	w.t.Helper()
	want := Recovery{Server: "https://one.example", Account: "cy", Code: NewSecret(code)}
	if got := w.tabs[tab].Recovery(); got != want || !w.tabs[tab].Now().Recovery {
		w.fail("the recovery code is %q of %q at %q", got.Code.Open(), got.Account, got.Server)
	}
}

// The account is there with its recovery code whatever becomes of the sign-in, so the code has to reach the person.
func TestTheRecoveryCodeOfANewAccount(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(w *world)
		field   string
		code    string // of the refusal, or empty
	}{
		"in time":           {func(*world) {}, "", ""},
		"late":              {func(w *world) { w.slow = map[string]time.Duration{"signed in": 40 * time.Second} }, "", ProblemSilent},
		"beside an error":   {func(w *world) { w.unsaved = true }, "", ProblemNotSaved},
		"late and an error": {func(w *world) { w.unsaved, w.slow = true, map[string]time.Duration{"signed in": 40 * time.Second} }, "", ProblemSilent},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, 2)
				c.prepare(w)
				if _, err := tries(t, w.tabs[0], cy); (c.code != "" || err != nil) && !problem(err, c.field, c.code) {
					t.Errorf("signing in: %v", err)
				}
				time.Sleep(time.Minute)
				w.recovers(0, "recovery")
				if w.tabs[1].Recovery() != (Recovery{}) {
					t.Error("another tab has the code too")
				}
				w.tabs[0].RecoverySaved(Recovery{Account: "cy", Code: NewSecret("one before")})
				w.recovers(0, "recovery")
				w.tabs[0].RecoverySaved(w.tabs[0].Recovery())
				if w.tabs[0].Recovery() != (Recovery{}) || w.tabs[0].Now().Recovery {
					t.Error("the code is still there after it was saved")
				}
			})
		})
	}
}

// When the answer with the code was lost, the person hears that there is none. A code that is here already stays.
func TestALostRecoveryCode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 1)
		w.slow = map[string]time.Duration{"signed in": time.Hour}
		if _, err := tries(t, w.tabs[0], cy); !problem(err, "", ProblemSilent) {
			t.Errorf("signing in: %v", err)
		}
		w.mu.Lock()
		w.slow = nil
		w.mu.Unlock()
		if _, err := tries(t, w.tabs[0], cy); err != nil {
			t.Errorf("signing in again: %v", err)
		}
		w.recovers(0, "")
	})
	w := newWorld(t, 1)
	w.unsaved = true
	if _, err := tries(t, w.tabs[0], cy); !problem(err, "", ProblemNotSaved) {
		t.Errorf("signing in: %v", err)
	}
	w.unsaved = false
	if _, err := tries(t, w.tabs[0], cy); err != nil {
		t.Errorf("signing in again: %v", err)
	}
	w.recovers(0, "recovery")
}

// A sign-in to an account that was there has no code, and whoever signs out leaves none behind.
func TestNoRecoveryCode(t *testing.T) {
	w := newWorld(t, 1)
	w.signedIn(w.tabs[0], "one.example", ana)
	if now := w.tabs[0].Now(); now.Recovery || w.tabs[0].Recovery() != (Recovery{}) {
		t.Errorf("signing in with a password: %+v", now)
	}
	if _, err := w.tabs[0].SetPassword(t.Context(), newPassword); err != nil {
		t.Fatal(err)
	}
	code := w.tabs[0].Recovery()
	text, err := json.Marshal(code)
	if shown := fmt.Sprintf("%v %+v %#v %s", code, code, code, text); err != nil || code.Code.Open() != "new recovery" || strings.Contains(shown, "new recovery") {
		t.Errorf("the code in a log: %s, %v", shown, err)
	}
	if _, err := w.tabs[0].SignOut(t.Context()); err != nil || w.tabs[0].Recovery() != (Recovery{}) || w.tabs[0].Now().Recovery {
		t.Errorf("after signing out: %+v, %v", w.tabs[0].Recovery(), err)
	}
}
