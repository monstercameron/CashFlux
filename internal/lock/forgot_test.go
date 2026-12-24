// SPDX-License-Identifier: MIT

package lock_test

import (
	"encoding/base64"
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// closing is a device whose lock is paused, with sign-ins and an AI key that its passcode has closed.
func closing(t *testing.T) *storage {
	t.Helper()
	s := one(t)
	signIns, err := plainly{}.Close([]byte(`{"a":{"username":"me"}}`), first)
	ok(t, err)
	key, err := plainly{}.Close([]byte("sk-1"), first)
	ok(t, err)
	record, err := aicred.Marshal(aicred.Credential{Version: 1, Provider: aicred.ProviderOpenAI, Envelope: string(key), Remember: true, Address: "https://ai.example/v1"})
	ok(t, err)
	s.values[saved.SignInsKey], s.values[saved.AIKey] = base64.StdEncoding.EncodeToString(signIns), string(record)
	s.pause(t)
	return s
}

func (w *window) forgot(code string) error {
	return w.SetPasscode(w.Context(), settings.PasscodeDraft{New: code, Forgot: true})
}

// givenUp checks a device after all of it: the new passcode closes the storage, the household is there, and
// what nobody could read is gone.
func givenUp(t *testing.T, s *storage) {
	t.Helper()
	if s.passcode != second || s.values[saved.SignInsKey] != "" || s.values[saved.AIKey] != "" || s.values[saved.LockChangeKey] != "" {
		t.Errorf("%q opens the storage, which has %q", s.passcode, s.values)
	}
	w := start(t, s)
	w.shows()
	refused(t, w.Unlock(t.Context(), first), "passcode", settings.ProblemPasscode)
	ok(t, w.Unlock(t.Context(), second))
	w.shows("one")
	if got := w.status(); !got.On || got.Paused || got.ClosedSignIns || got.ClosedAIKey || got.SignInsUnread {
		t.Errorf("%+v", got)
	}
}

func TestAForgottenPasscodeOfAPausedLock(t *testing.T) {
	s := closing(t)
	w := start(t, s)
	if got := w.status(); !got.Paused || !got.NeedsOld || !got.ClosedSignIns || !got.ClosedAIKey {
		t.Errorf("%+v", got)
	}
	before := maps.Clone(s.values)
	refused(t, w.forgot("1234"), "new", settings.ProblemWeak)
	if !maps.Equal(s.values, before) || s.passcode != "" {
		t.Error("what was refused has changed something")
	}
	ok(t, w.forgot(second))
	w.shows("one")
	givenUp(t, s)
}

// It stops at any step. Before the change is stored everything stays, and afterwards the next start
// carries out all of it.
func TestAForgottenPasscodeAndAStop(t *testing.T) {
	t.Run("before it is stored", func(t *testing.T) {
		s := closing(t)
		before := maps.Clone(s.values)
		w := start(t, s)
		s.fails = keep.ErrFull
		refused(t, w.forgot(second), "", settings.ProblemNoRoom)
		s.fails = nil
		if !maps.Equal(s.values, before) || s.passcode != "" {
			t.Error("something has changed")
		}
		next := start(t, s)
		next.shows("one")
		if got := next.status(); !got.Paused || !got.ClosedSignIns || !got.ClosedAIKey {
			t.Errorf("%+v", got)
		}
	})
	t.Run("before the key", func(t *testing.T) {
		s := closing(t)
		before := maps.Clone(s.values)
		w := start(t, s)
		s.keyFails = errDevice
		refused(t, w.forgot(second), "", settings.ProblemUnfinished)
		s.keyFails = nil
		for name, value := range before {
			if s.values[name] != value {
				t.Errorf("%s has changed before the key", name)
			}
		}
		start(t, s).shows("one")
		givenUp(t, s)
	})
	t.Run("after the key", func(t *testing.T) {
		s := closing(t)
		w := start(t, s)
		s.keyed = func() { s.fails = errDevice }
		refused(t, w.forgot(second), "", settings.ProblemUnfinished)
		s.fails = nil
		if s.passcode != second || s.values[saved.SignInsKey] == "" {
			t.Fatal("it did not stop between the key and the records")
		}
		// The passcode opens the storage first, and then the rest is carried out.
		ok(t, start(t, s).Unlock(t.Context(), second))
		givenUp(t, s)
	})
}

// The next start can fail to carry it out as well. Then the household lies on the device as it was, and
// CashFlux tries again, at once when somebody asks for it and at every start.
func TestAForgottenPasscodeThatFailsAgain(t *testing.T) {
	household := func(s *storage) string {
		t.Helper()
		raw, err := start(t, s).place.Get(saved.DatasetKey)
		ok(t, err)
		return raw
	}
	t.Run("before the key", func(t *testing.T) {
		s := closing(t)
		before := household(s)
		w := start(t, s)
		s.keyFails = errDevice
		refused(t, w.forgot(second), "", settings.ProblemUnfinished)
		for range 2 {
			next := start(t, s)
			if raw, err := next.place.Get(saved.DatasetKey); err != nil || raw != before || s.passcode != "" || s.values[saved.LockChangeKey] == "" {
				t.Errorf("%v, %q opens the storage, and the household is %q", err, s.passcode, raw)
			}
		}
		last := start(t, s)
		s.keyFails = nil
		ok(t, last.keeper.Try(t.Context()))
		last.shows("one")
		givenUp(t, s)
	})
	t.Run("after the key", func(t *testing.T) {
		s := closing(t)
		before := household(s)
		w := start(t, s)
		s.keyed = func() { s.fails = errDevice }
		refused(t, w.forgot(second), "", settings.ProblemUnfinished)
		for range 2 {
			next := start(t, s)
			refused(t, next.Unlock(t.Context(), first), "passcode", settings.ProblemPasscode)
			ok(t, next.Unlock(t.Context(), second))
			if raw, err := next.place.Get(saved.DatasetKey); err != nil || raw != before || s.values[saved.LockChangeKey] == "" {
				t.Errorf("%v, the household is %q", err, raw)
			}
		}
		s.fails = nil
		// The passcode opens the storage first, and then the rest is carried out.
		ok(t, start(t, s).Unlock(t.Context(), second))
		givenUp(t, s)
	})
}

// Nothing is given up while the lock is on or nobody can tell, and nothing that can be read.
func TestWhatAForgottenPasscodeCannotDo(t *testing.T) {
	refuses := func(t *testing.T, s *storage, w *window) {
		t.Helper()
		if got := w.status(); got.Paused || got.ClosedSignIns || got.ClosedAIKey {
			t.Errorf("it is offered: %+v", got)
		}
		before, passcode := maps.Clone(s.values), s.passcode
		refused(t, w.forgot(second), "old", settings.ProblemPasscode)
		if !maps.Equal(s.values, before) || s.passcode != passcode {
			t.Error("what was refused has changed something")
		}
	}
	t.Run("the lock is on", func(t *testing.T) {
		s := one(t)
		w := start(t, s)
		ok(t, w.set("", first))
		ok(t, w.SaveSignIn(t.Context(), settings.SignInOfDraft{AccountID: "a", User: "me"}))
		refuses(t, s, w)
	})
	t.Run("the storage is closed", func(t *testing.T) {
		s := one(t)
		ok(t, start(t, s).set("", first))
		s.pause(t)
		w := start(t, s)
		ok(t, w.Unlock(t.Context(), first))
		refuses(t, s, w)
	})
	t.Run("nobody can tell", func(t *testing.T) {
		s := closing(t)
		w := start(t, s)
		s.unsure = true
		refuses(t, s, w)
	})
	t.Run("a key that lies open", func(t *testing.T) {
		s := closing(t)
		delete(s.values, saved.AIKey)
		w := start(t, s)
		w.remember("sk-2")
		if got := w.status(); !got.ClosedSignIns || got.ClosedAIKey {
			t.Errorf("%+v", got)
		}
		ok(t, w.forgot(second))
		w.has("sk-2")
	})
	t.Run("the old passcode was typed before", func(t *testing.T) {
		s := closing(t)
		w := start(t, s)
		refused(t, w.set(first, "1234"), "new", settings.ProblemWeak)
		if got := w.status(); !got.Paused || got.ClosedSignIns || got.ClosedAIKey {
			t.Errorf("%+v", got)
		}
		ok(t, w.forgot(second))
		w.has("sk-1")
		if got := w.status(); len(got.SignIns) != 1 {
			t.Errorf("%+v", got)
		}
	})
}
