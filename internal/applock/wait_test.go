// SPDX-License-Identifier: MIT

package applock

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestWait(t *testing.T) {
	last := time.Date(2026, 3, 18, 9, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		wrong       int
		since, want time.Duration
	}{
		{0, 0, 0}, {4, 0, 0},
		{5, 0, time.Minute}, {5, 59 * time.Second, time.Second}, {5, time.Minute, 0}, {5, time.Hour, 0},
		{6, 0, 2 * time.Minute}, {10, 0, 32 * time.Minute}, {11, 0, time.Hour}, {12, 0, time.Hour}, {math.MaxInt, 0, time.Hour},
		{12, -time.Second, 0}, // The clock was set back.
	} {
		if got := Wait(test.wrong, last, last.Add(test.since)); got != test.want {
			t.Errorf("%d wrong, %v later: %v, want %v", test.wrong, test.since, got, test.want)
		}
	}
}

func TestTriesAreKeptAsText(t *testing.T) {
	now := time.Date(2026, 3, 18, 9, 0, 0, 0, time.UTC)
	var tries Tries
	if tries.String() != "" {
		t.Errorf("no tries are %q", tries)
	}
	for range 5 {
		if wait := tries.Wait(now); wait != 0 {
			t.Errorf("%d wrong: %v", tries.Wrong, wait)
		}
		tries = ReadTries(tries.After(now).String())
	}
	if tries.Wrong != 5 || !tries.Last.Equal(now) || tries.Wait(now) != time.Minute {
		t.Errorf("%+v, %v", tries, tries.Wait(now))
	}
	for _, raw := range []string{"", "damaged", `{"wrong":-3}`} {
		if got := ReadTries(raw); got != (Tries{}) {
			t.Errorf("%q: %+v", raw, got)
		}
	}
}

type memTryStore struct {
	raw     string
	failSet error
}

func (s *memTryStore) Tries() string { return s.raw }

func (s *memTryStore) KeepTries(raw string) error {
	if s.failSet != nil {
		return s.failSet
	}
	s.raw = raw
	return nil
}

func TestTryGuard(t *testing.T) {
	now := time.Date(2026, 3, 18, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	const secret = "blue kite 7"

	t.Run("kept before checked and survives reload", func(t *testing.T) {
		store := &memTryStore{}
		g := &TryGuard{Now: clock}
		seenDuringVerify := 0
		ok, wait := g.Try(store, "wrong", func(entered string) bool {
			seenDuringVerify = ReadTries(store.Tries()).Wrong
			return entered == secret
		})
		if ok || wait != 0 || seenDuringVerify != 1 {
			t.Fatalf("first try: ok=%v wait=%v seenDuringVerify=%d", ok, wait, seenDuringVerify)
		}

		// Two more tries before a reload, then two more on a fresh TryGuard reach the wait.
		for range 2 {
			ok, wait = g.Try(store, "wrong", func(s string) bool { return s == secret })
			if ok || wait != 0 {
				t.Fatalf("try before reload: ok=%v wait=%v", ok, wait)
			}
		}
		reloaded := &TryGuard{Now: clock}
		ok, wait = reloaded.Try(store, "wrong", func(s string) bool { return s == secret })
		if ok || wait != 0 {
			t.Fatalf("fourth try after reload: ok=%v wait=%v", ok, wait)
		}
		ok, wait = reloaded.Try(store, "wrong", func(s string) bool { return s == secret })
		if ok || wait != time.Minute {
			t.Fatalf("fifth try: ok=%v wait=%v, want 1m", ok, wait)
		}

		// Another reload while waiting still blocks even the right passcode.
		verified := false
		ok, wait = (&TryGuard{Now: clock}).Try(store, secret, func(string) bool { verified = true; return true })
		if ok || wait != time.Minute || verified {
			t.Fatalf("during wait after reload: ok=%v wait=%v verified=%v", ok, wait, verified)
		}

		// Wait ends when it should, and a right passcode clears the count.
		now = now.Add(59 * time.Second)
		ok, wait = reloaded.Try(store, secret, func(string) bool { verified = true; return true })
		if ok || wait != time.Second || verified {
			t.Fatalf("at 59s: ok=%v wait=%v verified=%v", ok, wait, verified)
		}
		now = now.Add(time.Second)
		ok, wait = reloaded.Try(store, secret, func(s string) bool { return s == secret })
		if !ok || wait != 0 || store.Tries() != "" {
			t.Fatalf("at 60s: ok=%v wait=%v raw=%q", ok, wait, store.Tries())
		}
	})

	t.Run("clock set back neither ends wait early nor locks out for good", func(t *testing.T) {
		now = time.Date(2036, 3, 18, 9, 0, 0, 0, time.UTC)
		store := &memTryStore{}
		g := &TryGuard{Now: clock}
		for range 5 {
			g.Try(store, "wrong", func(string) bool { return false })
		}

		// Clock moves back 10 years: wait does not end early, and is re-anchored to 1m (not 10 years).
		now = time.Date(2026, 3, 18, 9, 0, 0, 0, time.UTC)
		verified := false
		ok, wait := g.Try(store, secret, func(string) bool { verified = true; return true })
		if ok || wait != time.Minute || verified {
			t.Fatalf("right after clock set back: ok=%v wait=%v verified=%v", ok, wait, verified)
		}
		// Still waiting 30s later, even across reload.
		now = now.Add(30 * time.Second)
		ok, wait = (&TryGuard{Now: clock}).Try(store, secret, func(string) bool { verified = true; return true })
		if ok || wait != 30*time.Second || verified {
			t.Fatalf("30s after clock set back: ok=%v wait=%v verified=%v", ok, wait, verified)
		}
		// Wait ends after the full minute instead of locking out until 2036.
		now = now.Add(30 * time.Second)
		ok, wait = (&TryGuard{Now: clock}).Try(store, secret, func(s string) bool { return s == secret })
		if !ok || wait != 0 {
			t.Fatalf("60s after clock set back: ok=%v wait=%v", ok, wait)
		}
	})

	t.Run("unwritable store cannot bypass wait", func(t *testing.T) {
		now = time.Date(2026, 3, 18, 9, 0, 0, 0, time.UTC)
		store := &memTryStore{failSet: errors.New("read-only")}
		g := &TryGuard{Now: clock}
		for i := range 5 {
			ok, wait := g.Try(store, "wrong", func(string) bool { return false })
			if ok {
				t.Fatalf("try %d succeeded", i+1)
			}
			if i == 4 && wait != time.Minute {
				t.Fatalf("fifth try wait = %v, want 1m", wait)
			}
		}
		if store.Tries() != "" {
			t.Fatalf("unwritable store unexpectedly stored %q", store.Tries())
		}
		now = now.Add(30 * time.Second)
		verified := false
		ok, wait := g.Try(store, secret, func(string) bool { verified = true; return true })
		if ok || wait != 30*time.Second || verified {
			t.Fatalf("during wait on unwritable store: ok=%v wait=%v verified=%v", ok, wait, verified)
		}
		now = now.Add(30 * time.Second)
		ok, wait = g.Try(store, secret, func(s string) bool { return s == secret })
		if !ok || wait != 0 {
			t.Fatalf("after wait on unwritable store: ok=%v wait=%v", ok, wait)
		}
	})

	t.Run("zero guard and nil store still enforce wait", func(t *testing.T) {
		var g TryGuard
		for i := range 5 {
			ok, wait := g.Try(nil, "wrong", func(string) bool { return false })
			if ok || (i == 4 && wait <= 0) {
				t.Fatalf("try %d: ok=%v wait=%v", i+1, ok, wait)
			}
		}
		if ok, wait := g.Try(nil, secret, func(string) bool { return true }); ok || wait <= 0 {
			t.Fatalf("during wait with nil store: ok=%v wait=%v", ok, wait)
		}
	})
}
