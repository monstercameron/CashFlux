// SPDX-License-Identifier: MIT

package lock_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// pause pauses the lock as an earlier version did. Without a lock it is one that never closed the storage.
func (s *storage) pause(t *testing.T) {
	t.Helper()
	c := applock.Config{}.WithPasscode(first, "s", 5, "a bird")
	if raw := s.values[saved.LockKey]; raw != "" {
		ok(t, json.Unmarshal([]byte(raw), &c))
	}
	c.Suspended = true
	raw, err := json.Marshal(c)
	ok(t, err)
	s.values[saved.LockKey] = string(raw)
}

// one is a device with a household that has one event.
func one(t *testing.T) *storage {
	t.Helper()
	s := empty()
	w := start(t, s)
	w.add("one")
	ok(t, w.keeper.Save(t.Context()))
	return s
}

// The passcode never closed anything, so CashFlux opens without it, and a new one turns the lock on.
func TestAPausedLockThatNeverClosedTheStorage(t *testing.T) {
	s := one(t)
	s.pause(t)
	w := start(t, s)
	w.shows("one")
	if got := w.status(); w.Locked() || got.On || !got.Paused || got.NeedsOld {
		t.Errorf("locked %v, %+v", w.Locked(), got)
	}
	w.now = w.now.Add(24 * time.Hour)
	ok(t, w.Look(t.Context()))
	ok(t, w.LockNow(t.Context()))
	if w.Locked() {
		t.Error("it asks for a passcode that protects nothing")
	}
	refused(t, w.SetLockMinutes(t.Context(), 1, ""), "", settings.ProblemNoLock)
	refused(t, w.SaveSignIn(t.Context(), settings.SignInOfDraft{AccountID: "a", User: "me"}), "", settings.ProblemNoLock)
	refused(t, w.set("", "1234"), "new", settings.ProblemWeak)
	if got := start(t, s).status(); !got.Paused {
		t.Errorf("what was refused has changed it: %+v", got)
	}

	ok(t, w.set("", second))
	if got := w.status(); !got.On || got.Paused || !got.NeedsOld || got.Minutes != 5 || s.passcode != second {
		t.Errorf("%+v, %q opens the storage", got, s.passcode)
	}
	if strings.Contains(s.values[saved.LockKey], "a bird") {
		t.Error("the old hint stayed")
	}
	next := start(t, s)
	next.shows()
	refused(t, next.Unlock(t.Context(), first), "passcode", settings.ProblemPasscode)
	ok(t, next.Unlock(t.Context(), second))
	next.shows("one")
}

// A pause does not open what is closed.
func TestAPausedLockWithAClosedStorage(t *testing.T) {
	s := one(t)
	ok(t, start(t, s).set("", first))
	s.pause(t)
	w := start(t, s)
	w.shows()
	if !w.Locked() {
		t.Fatal("it does not ask for the passcode")
	}
	refused(t, w.Unlock(t.Context(), second), "passcode", settings.ProblemPasscode)
	ok(t, w.Unlock(t.Context(), first))
	w.shows("one")
	if got := w.status(); !got.On || got.Paused || !got.NeedsOld {
		t.Errorf("%+v", got)
	}
	refused(t, w.set("", second), "old", settings.ProblemPasscode)
	ok(t, w.set(first, second))
}

// The storage is open, but an early version closed the household by itself.
func TestAPausedLockWithAClosedHousehold(t *testing.T) {
	s := one(t)
	raw, err := start(t, s).place.Get(saved.DatasetKey)
	ok(t, err)
	closed, err := plainly{}.Close([]byte(raw), first)
	ok(t, err)
	s.values = map[string]string{saved.DatasetKey: string(closed)}
	s.pause(t)
	w := start(t, s)
	w.shows()
	if got := w.status(); !w.Locked() || !got.On || got.Paused {
		t.Fatalf("locked %v, %+v", w.Locked(), got)
	}
	refused(t, w.set("", second), "old", settings.ProblemPasscode)
	ok(t, w.Unlock(t.Context(), first))
	w.shows("one")
	if got := w.status(); !got.On || got.Paused || s.passcode != first {
		t.Errorf("%+v, %q opens the storage", got, s.passcode)
	}
}

// When nobody can tell whether the storage is closed, the passcode is asked for as always.
func TestAPausedLockWhenNobodyCanTell(t *testing.T) {
	s := one(t)
	s.pause(t)
	open := start(t, s)
	s.unsure = true
	if got := open.status(); !got.On || got.Paused || !got.NeedsOld {
		t.Errorf("%+v", got)
	}
	refused(t, open.set("", second), "old", settings.ProblemPasscode)

	w := start(t, s)
	w.shows()
	if !w.Locked() {
		t.Fatal("it does not ask for the passcode")
	}
	refused(t, w.Unlock(t.Context(), second), "passcode", settings.ProblemPasscode)
	ok(t, w.Unlock(t.Context(), first))
	w.shows("one")
	if got := w.status(); !got.On || got.Paused || s.passcode != first {
		t.Errorf("%+v, %q opens the storage", got, s.passcode)
	}
}

// Sign-ins and the AI key were closed by themselves. They need the old passcode, or they would be lost.
func TestAPausedLockThatClosedSomething(t *testing.T) {
	closed := func(plain string) string {
		raw, err := plainly{}.Close([]byte(plain), first)
		ok(t, err)
		return string(raw)
	}
	key, err := aicred.Marshal(aicred.Credential{Version: 1, Provider: aicred.ProviderOpenAI, Envelope: closed("sk-1"), Remember: true, Address: "https://ai.example/v1"})
	ok(t, err)
	for name, value := range map[string]string{
		saved.SignInsKey: base64.StdEncoding.EncodeToString([]byte(closed(`{"a":{"username":"me"}}`))),
		saved.AIKey:      string(key),
	} {
		t.Run(name, func(t *testing.T) {
			s := one(t)
			s.values[name] = value
			s.pause(t)
			w := start(t, s)
			w.shows("one")
			if got := w.status(); !got.Paused || got.On || !got.NeedsOld {
				t.Errorf("%+v", got)
			}
			refused(t, w.set("", second), "old", settings.ProblemPasscode)
			refused(t, w.set(second, second), "old", settings.ProblemPasscode)
			if s.values[name] != value || s.passcode != "" {
				t.Error("what was refused has changed something")
			}
			ok(t, w.set(first, second))
			if got := w.status(); !got.On || name == saved.SignInsKey && (len(got.SignIns) != 1 || got.SignIns[0].User != "me") {
				t.Errorf("%+v", got)
			}
			if name == saved.AIKey {
				w.has("sk-1")
			}
		})
	}
}

// A key that lies open, as without a lock, needs no passcode.
func TestAPausedLockWithAnOpenAIKey(t *testing.T) {
	s := one(t)
	s.pause(t)
	w := start(t, s)
	w.remember("sk-1")
	if got := w.status(); !got.Paused || got.NeedsOld {
		t.Errorf("%+v", got)
	}
	ok(t, w.set("", second))
	w.has("sk-1")
}

func TestAPausedLockIsRemovedWithItsPasscode(t *testing.T) {
	s := one(t)
	s.pause(t)
	w := start(t, s)
	refused(t, w.RemoveLock(t.Context(), second), "passcode", settings.ProblemPasscode)
	ok(t, w.RemoveLock(t.Context(), first))
	if got := w.status(); got.On || got.Paused {
		t.Errorf("%+v", got)
	}
	start(t, s).shows("one")
}
