// SPDX-License-Identifier: MIT

package lock

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Tries keeps one short text that is readable without the passcode. It has nothing in it but how many
// tries were wrong and when the last one was.
type Tries interface {
	Tries() string
	KeepTries(raw string) error
}

// tries are the wrong tries in a row.
type tries struct {
	Wrong int       `json:"wrong"`
	Last  time.Time `json:"last"`
}

// tried reads them. What cannot be read counts as none: a person must not be shut out by it.
func (l *Lock) tried() tries {
	var t tries
	if json.Unmarshal([]byte(l.o.Tries.Tries()), &t) != nil || t.Wrong < 0 {
		return tries{}
	}
	return t
}

// attempt runs check for a passcode that somebody typed at field. The try is kept as wrong before
// check runs, so that closing the window in between does not make it free. right counts from zero again.
func (l *Lock) attempt(field, passcode string, check func() (right bool, err error)) error {
	if passcode == "" {
		return invalid(field, settings.ProblemPasscode) // the form was sent before anything was typed
	}
	before, now := l.tried(), l.o.Now()
	if wait := applock.Wait(before.Wrong, before.Last, now); wait > 0 {
		return waits(field, wait)
	}
	after := tries{Wrong: before.Wrong + 1, Last: now}
	l.keep(after)
	right, err := check()
	switch {
	case err != nil:
		l.keep(before) // nobody knows whether it was wrong
		return err
	case !right:
		if wait := applock.Wait(after.Wrong, after.Last, now); wait > 0 {
			return waits(field, wait)
		}
		return invalid(field, settings.ProblemPasscode)
	}
	l.keep(tries{})
	return nil
}

func waits(field string, wait time.Duration) error {
	return invalid(field, settings.ProblemWait, int((wait+time.Minute-1)/time.Minute))
}

// keep keeps the tries. When the device refuses, a person can still get in.
func (l *Lock) keep(t tries) {
	raw := ""
	if t.Wrong > 0 {
		if text, err := json.Marshal(t); err == nil {
			raw = string(text)
		}
	}
	_ = l.o.Tries.KeepTries(raw)
}

// verify checks a passcode while CashFlux is open.
func (l *Lock) verify(_ context.Context, c applock.Config, passcode, field string) error {
	return l.attempt(field, passcode, func() (bool, error) {
		if !c.Enabled || c.Hash == "" {
			// The settings are lost, but this passcode has opened the storage.
			used := l.used()
			return used != "" && subtle.ConstantTimeCompare([]byte(used), []byte(passcode)) == 1, nil
		}
		right, _, err := applock.VerifyPasscode(passcode, c.Salt, c.Hash)
		if right {
			l.use(passcode)
		}
		return right, err
	})
}

// Locked reports whether CashFlux asks for the passcode.
func (l *Lock) Locked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.locked
}

func (l *Lock) ask(locked bool) {
	l.mu.Lock()
	before := l.locked
	l.locked = locked
	l.mu.Unlock()
	if before != locked && l.o.Tell != nil {
		l.o.Tell(locked)
	}
}

// Undo opens a household that an early version closed with the passcode, and returns any other as it is.
// Without the passcode it returns keep.ErrPasscode, and CashFlux asks for it.
func (l *Lock) Undo(raw string) (string, error) {
	if !cryptobox.IsEnvelope([]byte(raw)) {
		return raw, nil
	}
	passcode := l.used()
	if passcode != "" {
		if plain, err := l.o.Cipher.Open([]byte(raw), passcode); err == nil {
			return string(plain), nil
		}
	}
	l.mu.Lock()
	l.early = raw
	l.mu.Unlock()
	l.ask(true)
	return "", keep.ErrPasscode
}

// Open implements keep.Key.
func (l *Lock) Open(closed []byte) ([]byte, error) {
	l.mu.Lock()
	passcode, locked := l.passcode, l.locked
	l.mu.Unlock()
	if passcode == "" && locked {
		return nil, keep.ErrPasscode
	}
	return l.o.Cipher.Open(closed, passcode)
}

// Unlock implements settings.Gate.
func (l *Lock) Unlock(ctx context.Context, passcode string) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	if !l.Locked() {
		return nil
	}
	check := l.fits
	if l.o.Vault.Locked() {
		check = l.opens
	}
	if err := l.attempt("passcode", passcode, func() (bool, error) { return check(ctx, passcode) }); err != nil {
		return err
	}
	l.mu.Lock()
	l.passcode, l.early, l.seen = passcode, "", l.o.Now()
	l.mu.Unlock()
	// The household is read again, and what was not saved is saved. The Keeper shows what is wrong.
	if err := l.o.Keeper.Try(ctx); errors.Is(err, keep.ErrPasscode) {
		return invalid("passcode", settings.ProblemPasscode)
	}
	_ = l.o.Keeper.Elsewhere(ctx)
	l.ask(false)
	return nil
}

// opens reports whether the passcode opens the storage.
func (l *Lock) opens(ctx context.Context, passcode string) (bool, error) {
	err := l.o.Vault.Unlock(ctx, passcode)
	if errors.Is(err, ErrWrong) {
		return false, nil
	}
	return err == nil, err
}

// fits reports whether the passcode is that of an early version, which left the storage open. The next
// save writes the household without the encryption of that version, so from now on the passcode opens the
// storage.
func (l *Lock) fits(ctx context.Context, passcode string) (bool, error) {
	c, err := l.config()
	if err != nil {
		return false, err
	}
	l.mu.Lock()
	early := l.early
	l.mu.Unlock()
	switch {
	case c.Enabled && c.Hash != "":
		if right, _, err := applock.VerifyPasscode(passcode, c.Salt, c.Hash); !right {
			return false, err
		}
	case cryptobox.IsEnvelope([]byte(early)):
		if _, err := l.o.Cipher.Open([]byte(early), passcode); err != nil {
			return false, nil
		}
	default:
		return true, nil // another window has turned the lock off
	}
	if l.o.Vault.On() {
		return true, nil
	}
	err = l.o.Vault.Set(ctx, passcode)
	return err == nil, err
}

// LockNow implements settings.Gate. What cannot be saved stays in the memory of this window.
func (l *Lock) LockNow(ctx context.Context) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	if !l.o.Vault.On() || l.Locked() {
		return nil
	}
	l.ask(true) // the household is out of sight at once
	_ = l.o.Keeper.Save(ctx)
	err := l.o.Vault.Lock(ctx)
	l.use("")
	return err
}

// reopen follows another window that has changed the passcode or turned the lock off. A new passcode is
// asked for here as well.
func (l *Lock) reopen(ctx context.Context) error {
	if err := l.o.Vault.Reopen(ctx); err != nil {
		return err
	}
	l.use("")
	if l.o.Vault.Locked() {
		l.ask(true)
		return nil
	}
	_ = l.o.Keeper.Try(ctx)
	return l.o.Keeper.Elsewhere(ctx)
}

// Seen notes that somebody is using CashFlux. After a while without anybody it returns false and notes
// nothing: then Back is due. It is quick enough for every move of the pointer.
func (l *Lock) Seen() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.o.Now()
	if now.Sub(l.seen) >= time.Minute {
		return false
	}
	l.seen = now
	return true
}

// Back locks CashFlux when the person who is there now has come too late, as after the computer slept,
// and otherwise notes that somebody is there.
func (l *Lock) Back(ctx context.Context) error {
	if err := l.Look(ctx); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen = l.o.Now()
	return nil
}

// Look locks CashFlux when nobody has used it for as long as the settings say. The app calls it from
// time to time, when the window comes back into view, and when another window has changed something.
func (l *Lock) Look(ctx context.Context) error {
	if l.Locked() {
		return nil
	}
	l.turn.Lock()
	c, err := l.config()
	if errors.Is(err, keep.ErrLocked) {
		err = l.reopen(ctx)
	}
	l.turn.Unlock()
	if err != nil {
		return err
	}
	l.mu.Lock()
	idle := l.o.Now().Sub(l.seen)
	l.mu.Unlock()
	if !c.ShouldAutoLock(int(idle / time.Minute)) {
		return nil
	}
	return l.LockNow(ctx)
}
