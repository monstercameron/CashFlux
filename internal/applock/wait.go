// SPDX-License-Identifier: MIT

package applock

import (
	"encoding/json"
	"sync"
	"time"
)

// freeTries is how many wrong tries in a row need no waiting, and longestWait the most there is.
const (
	freeTries   = 5
	longestWait = time.Hour
)

// Wait returns how long it is until a passcode can be tried again after so many wrong tries in a row,
// the last of them at last: a minute after the fifth, and twice as long after each further one, up to
// an hour. When the clock was set back since, it is not at all: nobody should wait for a day far ahead.
func Wait(wrong int, last, now time.Time) time.Duration {
	if wrong < freeTries || now.Before(last) {
		return 0
	}
	length := longestWait
	if more := wrong - freeTries; more < 6 {
		length = time.Minute << more
	}
	return max(last.Add(length).Sub(now), 0)
}

// Tries are the wrong tries in a row.
type Tries struct {
	Wrong int       `json:"wrong"`
	Last  time.Time `json:"last"`
}

// ReadTries reads what String returned. What cannot be read counts as none: a person must not be shut
// out by it.
func ReadTries(raw string) Tries {
	var t Tries
	if json.Unmarshal([]byte(raw), &t) != nil || t.Wrong < 0 {
		return Tries{}
	}
	return t
}

// String returns the text to keep, "" for none.
func (t Tries) String() string {
	if t.Wrong <= 0 {
		return ""
	}
	text, err := json.Marshal(t)
	if err != nil {
		return ""
	}
	return string(text)
}

// Wait is how long it is until the next try.
func (t Tries) Wait(now time.Time) time.Duration { return Wait(t.Wrong, t.Last, now) }

// After returns the tries with one more at now.
func (t Tries) After(now time.Time) Tries { return Tries{Wrong: t.Wrong + 1, Last: now} }

// TryStore keeps wrong passcode tries across reloads.
type TryStore interface {
	Tries() string
	KeepTries(string) error
}

// TryGuard counts wrong passcode tries and enforces the wait between them. Tries are kept in store
// when it can be written to, and in memory whenever a write fails so an unwritable store cannot be
// used to bypass the wait.
type TryGuard struct {
	mu        sync.Mutex
	Now       func() time.Time
	kept      Tries
	unwritten bool
}

// Try checks whether a passcode try has to wait, records a non-empty try before calling verify, and
// clears the count when verify succeeds. If the clock moves backwards while waiting, the wait starts
// from now so setting the clock back neither ends the wait early nor locks a person out until a
// future time.
func (g *TryGuard) Try(store TryStore, entered string, verify func(string) bool) (ok bool, wait time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := time.Now()
	if g.Now != nil {
		now = g.Now()
	}

	tries := g.load(store)
	if tries.Wrong >= freeTries && now.Before(tries.Last) {
		tries.Last = now
		g.save(store, tries)
		return false, tries.Wait(now)
	}
	if wait := tries.Wait(now); wait > 0 {
		return false, wait
	}
	if entered != "" {
		tries = tries.After(now)
		g.save(store, tries)
	}
	if !verify(entered) {
		return false, tries.Wait(now)
	}
	g.clear(store)
	return true, 0
}

func (g *TryGuard) load(store TryStore) Tries {
	var stored Tries
	if store != nil {
		stored = ReadTries(store.Tries())
	}
	if !g.unwritten || stored.Wrong > g.kept.Wrong {
		return stored
	}
	return g.kept
}

func (g *TryGuard) save(store TryStore, tries Tries) {
	if store != nil && store.KeepTries(tries.String()) == nil {
		g.kept, g.unwritten = Tries{}, false
		return
	}
	g.kept, g.unwritten = tries, true
}

func (g *TryGuard) clear(store TryStore) {
	g.kept, g.unwritten = Tries{}, false
	if store != nil {
		_ = store.KeepTries("")
	}
}
