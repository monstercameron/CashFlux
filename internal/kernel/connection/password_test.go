// SPDX-License-Identifier: MIT

package connection

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

var newPassword = PasswordDraft{Old: "right", New: "long enough for it"}

// The server ends every sign-in of the account. This device goes on with the new one, in all its tabs
// and after the next start.
func TestANewPasswordKeepsThisDeviceSignedIn(t *testing.T) {
	for _, kind := range []Credential{Saved, Cookie} {
		w := newWorld(t, 2)
		server := w.serve("https://one.example", "srv-1", kind)
		w.signedIn(w.tabs[0], "one.example", ana)
		w.news()
		first := w.rec
		w.now = w.now.Add(time.Hour) // the short credential ran out, so it takes two tries
		state, err := w.tabs[0].SetPassword(t.Context(), newPassword)
		if err != nil || w.tabs[0].Recovery().Code.Open() != "new recovery" || state.Kind != SignedIn {
			t.Fatalf("%s: %+v, %v", kind, state, err)
		}
		if !server.sessions[first.Device].over || w.rec.Device == first.Device || w.rec.SignIn != first.SignIn {
			t.Errorf("%s: the record is %+v", kind, w.rec)
		}
		w.news()
		w.tab()
		for i, s := range w.tabs {
			if state, err := s.Check(t.Context()); err != nil || state.Kind != SignedIn {
				t.Errorf("%s: tab %d: %+v, %v", kind, i, state, err)
			}
			if got, err := ask(t, s, "/x"); err != nil || got != "200 for ana" {
				t.Errorf("%s: tab %d: %q, %v", kind, i, got, err)
			}
		}
		list, err := w.tabs[0].Devices(t.Context())
		if this := slices.IndexFunc(list, func(d Device) bool { return d.This }); err != nil || this < 0 || list[this].ID != w.rec.Device {
			t.Errorf("%s: the devices are %+v, %v", kind, list, err)
		}
	}
}

func TestANewPasswordIsRefused(t *testing.T) {
	w := newWorld(t, 1)
	s := w.tabs[0]
	if _, err := s.SetPassword(t.Context(), newPassword); !errors.Is(err, ErrChanged) {
		t.Errorf("without a sign-in: %v", err)
	}
	w.signedIn(s, "one.example", ana)
	for field, c := range map[string]struct {
		draft PasswordDraft
		code  string
	}{
		"new":  {PasswordDraft{Old: "right", New: "short"}, ProblemPassword},
		"old":  {PasswordDraft{Old: "wrong", New: newPassword.New}, ProblemRefused},
		"name": {PasswordDraft{Name: " bo ", Old: "right", New: newPassword.New}, ProblemTaken},
	} {
		if _, err := s.SetPassword(t.Context(), c.draft); !problem(err, field, c.code) {
			t.Errorf("%s: %v", field, err)
		}
	}
	w.kinds(SignedIn)

	// A sign-in with a code from another device has no name, and the server would take an empty one.
	w.rec.Account.Name = ""
	nameless := w.tab()
	if _, err := nameless.SetPassword(t.Context(), newPassword); !problem(err, "name", ProblemName) {
		t.Errorf("without a name: %v", err)
	}
	named := newPassword
	named.Name = "ana"
	if state, err := nameless.SetPassword(t.Context(), named); err != nil || state.Account.Name != "ana" || w.rec.Account.Name != "ana" {
		t.Errorf("with a name: %+v, %v", state, err)
	}

	typed := newWorld(t, 1)
	typed.signedIn(typed.tabs[0], "one.example", Way{Kind: WithAccessCode, Code: "typed-code"})
	if _, err := typed.tabs[0].SetPassword(t.Context(), newPassword); !problem(err, "", ProblemWay) {
		t.Errorf("a typed code: %v", err)
	}
}

// The password is changed in each of these, so the recovery code has to reach the person.
func TestTheRecoveryCodeIsNeverLost(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(w *world)
		want    Kind
	}{
		"no new sign-in": {func(w *world) { w.bare = true }, Expired},
		"not saved":      {func(w *world) { w.unsaved = true }, SignedIn},
		"signed out in another tab": {func(w *world) {
			w.locks = false
			w.between = func(what string) error {
				if what == "the password" {
					w.between = nil
					if _, err := w.tabs[1].SignOut(t.Context()); err != nil {
						t.Error(err)
					}
				}
				return nil
			}
		}, SignedOut},
		"renewed in another tab": {func(w *world) {
			w.locks = false
			w.between = func(what string) error {
				if what == "asking" {
					w.between = nil
					if _, err := w.tabs[1].Check(t.Context()); err != nil {
						t.Error(err)
					}
				}
				return nil
			}
		}, SignedIn},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, 2)
			w.signedIn(w.tabs[0], "one.example", ana)
			w.news()
			c.prepare(w)
			state, err := w.tabs[0].SetPassword(t.Context(), newPassword)
			if err != nil || w.tabs[0].Recovery().Code.Open() != "new recovery" || state.Kind != c.want {
				w.fail("%+v, %v", state, err)
			}
			if got, err := ask(t, w.tabs[0], "/x"); (err == nil && got == "200 for ana") != (c.want == SignedIn) {
				w.fail("asked: %q, %v", got, err)
			}
			if c.want == SignedIn {
				return
			}
			for id, se := range w.servers["https://one.example"].sessions {
				if !se.over {
					w.fail("%s is still signed in at the server", id)
				}
			}
		})
	}
}

// A sign-in that ended elsewhere stays ended: the new password opens nothing, or it is by chance the one of somebody
// else, whose account this device must not get.
func TestANewPasswordOpensNoOtherAccount(t *testing.T) {
	for name, draft := range map[string]PasswordDraft{
		"nobody has it": newPassword,
		"bo has it":     {Name: "bo", Old: "right", New: "the password of bo"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, 1)
			w.signedIn(w.tabs[0], "one.example", ana)
			server := w.servers["https://one.example"]
			server.changePassword("bo", "the password of bo")
			for _, se := range server.sessions {
				se.over = true
			}
			if _, err := w.tabs[0].SetPassword(t.Context(), draft); !errors.Is(err, ErrExpired) {
				t.Errorf("got %v", err)
			}
			w.kinds(Expired)
			if n := server.going("bo"); n != 0 || server.password("ana") != "right" {
				t.Errorf("%d sign-ins of bo go on, and the password of ana is %q", n, server.password("ana"))
			}
		})
	}
}

// A server looks at 72 bytes. A longer password is refused before it is sent, also when it has few letters, and one
// that the server refuses for its length says so too.
func TestALongPasswordIsRefused(t *testing.T) {
	full := strings.Repeat("ñ", 36) // 36 letters, 72 bytes
	w := newWorld(t, 1)
	s := w.tabs[0]
	for kind, field := range map[WayKind]string{WithNewAccount: "password", WithRecovery: "password"} {
		if err := w.signIn(s, "one.example", Way{Kind: kind, Name: "cy", Code: "code", Password: full + "x"}); !problem(err, field, ProblemPasswordLong) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if err := w.signIn(s, "one.example", Way{Kind: WithPassword, Name: "ana", Password: full + "x"}); !problem(err, "password", ProblemRefused) {
		t.Errorf("signing in with a long password: %v", err)
	}
	w.signedIn(s, "one.example", ana)
	if _, err := s.SetPassword(t.Context(), PasswordDraft{Old: "right", New: full + "x"}); !problem(err, "new", ProblemPasswordLong) {
		t.Errorf("a new password: %v", err)
	}
	if _, err := s.SetPassword(t.Context(), PasswordDraft{Old: "right", New: full}); err != nil {
		t.Errorf("a new password of 72 bytes: %v", err)
	}
	w.between = func(what string) error {
		if what == "asking" {
			return ErrPasswordLong
		}
		return nil
	}
	if _, err := s.SetPassword(t.Context(), PasswordDraft{Old: full, New: "long enough for it"}); !problem(err, "new", ProblemPasswordLong) || s.Now().Kind != SignedIn {
		t.Errorf("a server that takes less: %v", err)
	}
	if err := whyNot(t.Context(), ErrPasswordLong, WithRecovery); !problem(err, "password", ProblemPasswordLong) {
		t.Errorf("a reset at a server that takes less: %v", err)
	}
}
