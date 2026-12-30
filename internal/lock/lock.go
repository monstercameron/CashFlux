// SPDX-License-Identifier: MIT

// Package lock is the passcode of a device. It is the settings.Lock of the settings page and the
// settings.Gate that asks for the passcode.
//
// The passcode opens the key of the device's storage, so without it nothing that is stored can be read.
// It has no browser code: Options brings the storage and the encryption. How a change of the passcode
// survives a crash is in saved.LockChange and in formal/saved/LockChange.tla.
package lock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// Place is where the device's values lie. *keep.Place is one.
type Place interface {
	device.Drawer
	ChangeLock(ctx context.Context, prepare func(now map[string]string, dataset, generation string) (*saved.LockChange, error)) error
}

// Keeper saves the household. *keep.Keeper is one.
type Keeper interface {
	// Try opens the household, or saves what is not saved.
	Try(ctx context.Context) error
	// Save saves what is not saved.
	Save(ctx context.Context) error
	// SaveAll returns nil when everything is saved and nothing newer is waiting.
	SaveAll(ctx context.Context) error
	// Unsaved reports whether changes in memory have not been saved yet.
	Unsaved() bool
	// Elsewhere looks whether another window has saved something.
	Elsewhere(ctx context.Context) error
	// Alone runs do while nothing is saved.
	Alone(ctx context.Context, do func() error) error
}

// ErrWrong is what a Vault returns for a passcode that does not open it.
var ErrWrong = errors.New("lock: the passcode does not open the storage")

// Vault is the key of the device's storage.
type Vault interface {
	// Set is that of keep.Key.
	Set(ctx context.Context, passcode string) error
	// On reports whether the key needs a passcode, and Locked whether it is asked for now.
	On() bool
	Locked() bool
	// Plain reports that the storage opens without a passcode, for certain. It is false as well when
	// nobody can tell.
	Plain() bool
	// Unlock fails with ErrWrong when the passcode is not the one.
	Unlock(ctx context.Context, passcode string) error
	// Reopen looks at the key again after another window has changed it. Locked is true afterwards when
	// that needs a passcode now.
	Reopen(ctx context.Context) error
	// Lock forgets the key. Nothing can be read or written until Unlock.
	Lock(ctx context.Context) error
}

// Cipher encrypts with a passcode, in the format of internal/cryptobox.
type Cipher interface {
	Close(plain []byte, passcode string) ([]byte, error)
	// Open fails when the passcode is not the one or somebody has changed the bytes.
	Open(closed []byte, passcode string) ([]byte, error)
}

// Options are the parts of a Lock. Those without a comment are needed.
type Options struct {
	Place  Place
	Keeper Keeper
	Vault  Vault
	Cipher Cipher
	// Tries keeps the wrong tries. It is readable without the passcode.
	Tries Tries
	// Account returns the name of an account of the open household.
	Account func(id string) (name string, ok bool)
	// Copy puts a password into the clipboard and takes it out again after 30 seconds. Nil means that
	// this device cannot.
	Copy func(ctx context.Context, text string) error
	// Syncing reports whether sync is on for a household of this device, and StopSync ends it for all of them,
	// because it needs the passcode. PasscodeChanges hears the passcode of before when another one is about to
	// take its place, so that sync can still open what is on the server. All or none may be nil.
	Syncing         func() bool
	StopSync        func(ctx context.Context) error
	PasscodeChanges func(ctx context.Context, old string) error
	// Observers are told after each command, so that pages read again.
	Observers []kernel.Observer
	// Tell hears when CashFlux asks for the passcode, and when it no longer does. It must not call the
	// Lock.
	Tell func(locked bool)
	// TellUnsaved hears whether locking left unsaved changes in this window. Nil means nobody listens.
	TellUnsaved func(unsaved bool)
	// Reload loads the page again once everything is saved and the storage is locked. Nil stays in this
	// window.
	Reload func()
	// NotifyLocked tells other open windows that this window locked, so they lock as well. Nil means none.
	NotifyLocked func()
	// DeviceUnlock is the device's own lock, such as a fingerprint or face (WebAuthn PRF). Nil means
	// this device does not offer it.
	DeviceUnlock DeviceUnlock
	// Now is time.Now, and Salt a new random text.
	Now  func() time.Time
	Salt func() (string, error)
}

// Lock is the passcode of this device. Its methods may be used at the same time.
type Lock struct {
	o Options

	// turn is held by one command at a time.
	turn sync.Mutex

	mu sync.Mutex
	// passcode is the one that opened CashFlux, while it is open.
	passcode string
	// early is a household that an early version closed with the passcode, until it was opened.
	early          string
	locked         bool
	unsaved        bool
	reloaded       bool
	prompting      bool
	seen           time.Time // when somebody last did something
	keptTries      applock.Tries
	triesUnwritten bool
}

var (
	_ settings.Lock = (*Lock)(nil)
	_ settings.Gate = (*Lock)(nil)
	_ keep.Key      = (*Lock)(nil)
)

// New returns the lock of the device. Give it to the Place as its Key, and Undo as what undoes the
// encryption of early versions.
func New(o Options) *Lock {
	// The time on the wall also passes while the computer sleeps.
	now := o.Now
	o.Now = func() time.Time { return now().Round(0) }
	l := &Lock{o: o, seen: o.Now()}
	l.locked = o.Vault.Locked()
	return l
}

// Set implements keep.Key.
func (l *Lock) Set(ctx context.Context, passcode string) error {
	if err := l.o.Vault.Set(ctx, passcode); err != nil {
		return err
	}
	l.use(passcode)
	return nil
}

// Ready implements keep.Key. Early versions asked for a passcode that did not open the storage, and they
// may have left the household as it was. A person could also pause such a lock, and then nobody is asked.
func (l *Lock) Ready(raw string) error {
	c, err := parse(raw)
	if err != nil {
		return err
	}
	if !c.Enabled || c.Suspended && l.o.Vault.Plain() || l.o.Vault.On() || l.used() != "" {
		return nil
	}
	l.ask(true)
	return keep.ErrPasscode
}

func (l *Lock) use(passcode string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.passcode = passcode
}

func (l *Lock) used() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.passcode
}

func (l *Lock) syncing() bool { return l.o.Syncing != nil && l.o.Syncing() }

// PassphraseProblem is that of settings for the passcode in use. It is empty when there is none or CashFlux is
// locked. Like Is, it does not wait for a command.
func (l *Lock) PassphraseProblem() string {
	if used := l.used(); used != "" {
		return settings.PassphraseProblem(used)
	}
	return ""
}

// Is reports whether passcode is the one in use.
func (l *Lock) Is(passcode string) bool { return passcode != "" && passcode == l.used() }

// config reads the settings of the lock.
func (l *Lock) config() (applock.Config, error) {
	raw, err := l.o.Place.Get(saved.LockKey)
	if err != nil {
		return applock.Config{}, err
	}
	return parse(raw)
}

func parse(raw string) (applock.Config, error) {
	var c applock.Config
	if raw == "" {
		return c, nil
	}
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return applock.Config{}, fmt.Errorf("lock: read the settings: %w", err)
	}
	return c, nil
}

// LockStatus implements settings.Lock. A hint saved by an earlier version is never returned and is
// removed on the next change of the lock.
func (l *Lock) LockStatus(ctx context.Context) (settings.LockStatus, error) {
	out, err := l.lockStatus()
	if err != nil {
		return settings.LockStatus{}, err
	}
	if out.On && !out.Paused && l.o.DeviceUnlock != nil {
		out.CanDeviceUnlock = l.o.DeviceUnlock.Available(ctx)
	}
	return out, nil
}

func (l *Lock) lockStatus() (settings.LockStatus, error) {
	l.turn.Lock()
	defer l.turn.Unlock()
	c, err := l.config()
	if err != nil {
		return settings.LockStatus{}, err
	}
	out := settings.LockStatus{On: l.on(c), Minutes: c.AutoLockMinutes, Syncing: l.syncing()}
	if out.Paused = l.paused(c); out.Paused {
		out.ClosedSignIns, out.ClosedAIKey, err = l.closed()
		out.NeedsOld = out.ClosedSignIns || out.ClosedAIKey
		return out, err
	}
	if out.NeedsOld = out.On; !out.On {
		return out, nil
	}
	if l.o.DeviceUnlock != nil {
		if out.DeviceUnlock, err = l.deviceUnlockOn(); err != nil {
			return settings.LockStatus{}, err
		}
	}
	all, err := l.signIns()
	if errors.Is(err, saved.ErrSignIns) {
		out.SignInsUnread = true
		return out, nil
	}
	if err != nil {
		return settings.LockStatus{}, err
	}
	for id, s := range all {
		if name, ok := l.o.Account(id); ok {
			out.SignIns = append(out.SignIns, shown(id, name, s))
		} else {
			out.OtherSignIns++
		}
	}
	slices.SortFunc(out.SignIns, byName)
	return out, nil
}

func (l *Lock) on(c applock.Config) bool {
	return l.o.Vault.On() || c.Enabled && !l.paused(c)
}

// paused reports whether a person has paused the lock of an early version, whose passcode never closed
// the storage. When nobody can tell, or the household is closed all the same, the lock is on.
func (l *Lock) paused(c applock.Config) bool {
	return c.Enabled && c.Suspended && l.o.Vault.Plain() && !l.Locked()
}

// closed reports what the passcode of an early version has closed by itself while the storage is open, and
// nobody can read now: the sign-ins, and the key of the AI service.
func (l *Lock) closed() (signIns, aiKey bool, err error) {
	if _, err := l.signIns(); errors.Is(err, saved.ErrSignIns) {
		signIns = true
	} else if err != nil {
		return false, false, err
	}
	raw, err := l.o.Place.Get(saved.AIKey)
	if errors.Is(err, device.ErrUnreadableKey) {
		return signIns, true, nil
	}
	if err != nil {
		return false, false, err
	}
	record, err := aicred.Parse([]byte(raw))
	return signIns, err == nil && record.Envelope != "", nil
}

// SetPasscode implements settings.Lock.
func (l *Lock) SetPasscode(ctx context.Context, draft settings.PasscodeDraft) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	c, err := l.config()
	if err != nil {
		return err
	}
	asks, forgot := l.on(c), draft.Forgot && l.paused(c)
	if l.paused(c) && !forgot {
		signIns, aiKey, err := l.closed()
		if err != nil {
			return err
		}
		asks = signIns || aiKey
	}
	if asks {
		if err := l.verify(ctx, c, draft.Old, "old"); err != nil {
			return err
		}
	}
	if applock.PasscodeStrength(draft.New) == applock.StrengthTooShort || applock.IsTrivial(draft.New) || !kernel.Seen(draft.New) {
		return invalid("new", settings.ProblemWeak)
	}
	if draft.ForSync || l.syncing() {
		if problem := settings.PassphraseProblem(draft.New); problem != "" {
			return invalid("new", problem, settings.LeastPassphrase)
		}
	}
	salt, err := l.o.Salt()
	if err != nil {
		return fmt.Errorf("lock: prepare a passcode: %w", err)
	}
	// AutoLockMinutes stays; any hint saved by an earlier version is removed.
	prepare := prepares(saved.NewLockChange)
	if forgot {
		prepare = givesUp
	}
	if old := l.used(); old != "" && l.o.PasscodeChanges != nil {
		if err := l.o.PasscodeChanges(ctx, old); err != nil {
			return fmt.Errorf("lock: tell sync: %w", named(err))
		}
	}
	if err := l.change(ctx, draft.New, c.WithPasscode(draft.New, salt, c.AutoLockMinutes, ""), false, prepare); err != nil {
		return err
	}
	l.told(ctx, "lock.set")
	return nil
}

// RemoveLock implements settings.Lock.
func (l *Lock) RemoveLock(ctx context.Context, passcode string) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	c, err := l.config()
	if err != nil {
		return err
	}
	if !l.on(c) && !l.paused(c) {
		return nil
	}
	if err := l.verify(ctx, c, passcode, "passcode"); err != nil {
		return err
	}
	if err := l.change(ctx, "", applock.Config{}, true, saved.NewLockChange); err != nil {
		return err
	}
	if l.o.StopSync != nil {
		if err := l.o.StopSync(ctx); err != nil {
			return fmt.Errorf("lock: stop sync: %w", err)
		}
	}
	l.told(ctx, "lock.remove")
	return nil
}

// prepares is the form of saved.NewLockChange.
type prepares func(passcode string, lock applock.Config, now map[string]string, dataset, generation string, codes saved.Passcodes, dropSignIns bool) (*saved.LockChange, error)

// givesUp is saved.NewLockChange for a person who has forgotten the passcode until now. The sign-ins and
// the key of the AI service go if they cannot be read, in the same change as everything else.
func givesUp(passcode string, lock applock.Config, now map[string]string, dataset, generation string, codes saved.Passcodes, _ bool) (*saved.LockChange, error) {
	left := maps.Clone(now)
	if record, err := aicred.Parse([]byte(now[saved.AIKey])); err == nil && record.Envelope != "" {
		if _, err := codes.Open([]byte(record.Envelope)); err != nil {
			left[saved.AIKey] = ""
		}
	}
	change, err := saved.NewLockChange(passcode, lock, left, dataset, generation, codes, false)
	if errors.Is(err, saved.ErrSignIns) {
		change, err = saved.NewLockChange(passcode, lock, left, dataset, generation, codes, true)
	}
	if err != nil {
		return nil, err
	}
	change.Expected = now
	return change, nil
}

// change puts everything under another passcode. What is closed was closed with the one in use.
func (l *Lock) change(ctx context.Context, passcode string, c applock.Config, drop bool, prepare prepares) error {
	old := l.used()
	codes := saved.Passcodes{
		Open:  func(raw []byte) ([]byte, error) { return l.o.Cipher.Open(raw, old) },
		Close: func(plain []byte) ([]byte, error) { return l.o.Cipher.Close(plain, passcode) },
	}
	err := l.o.Keeper.Alone(ctx, func() error {
		return l.o.Place.ChangeLock(ctx, func(now map[string]string, dataset, generation string) (*saved.LockChange, error) {
			return prepare(passcode, c, now, dataset, generation, codes, drop)
		})
	})
	switch {
	case errors.Is(err, keep.ErrPending):
		return invalid("", settings.ProblemUnfinished)
	case errors.Is(err, keep.ErrUnsaved), errors.Is(err, keep.ErrChanged):
		return invalid("", settings.ProblemUnsaved)
	case errors.Is(err, saved.ErrSignIns):
		return invalid("", settings.ProblemSignIns)
	case errors.Is(err, saved.ErrAIKey):
		return invalid("", settings.ProblemAIKey)
	}
	return named(err)
}

// SetLockMinutes implements settings.Lock.
func (l *Lock) SetLockMinutes(ctx context.Context, minutes int, passcode string) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	if !slices.Contains(settings.LockMinutes(), minutes) {
		return fmt.Errorf("lock: %d minutes is not a choice", minutes)
	}
	c, err := l.config()
	if err != nil {
		return err
	}
	if !c.Enabled || l.paused(c) {
		return invalid("", settings.ProblemNoLock)
	}
	if settings.LocksLater(c.AutoLockMinutes, minutes) {
		if err := l.verify(ctx, c, passcode, "passcode"); err != nil {
			return err
		}
	}
	c.AutoLockMinutes, c.Suspended, c.Hint = minutes, false, ""
	raw, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("lock: save the settings: %w", err)
	}
	if err := l.o.Place.Set(map[string]string{saved.LockKey: string(raw)}); err != nil {
		return named(err)
	}
	l.told(ctx, "lock.minutes")
	return nil
}

func (l *Lock) told(ctx context.Context, command string) {
	for _, observer := range l.o.Observers {
		observer.Committed(ctx, kernel.Receipt{Command: command})
	}
}

func invalid(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}

// named returns why the device keeps nothing in words for a person.
func named(err error) error {
	for _, known := range []struct {
		err  error
		code string
	}{
		{device.ErrNoRoom, settings.ProblemNoRoom}, {keep.ErrFull, settings.ProblemNoRoom},
		{device.ErrRefused, device.ProblemRefused}, {keep.ErrRefused, device.ProblemRefused},
		{device.ErrElsewhere, device.ProblemElsewhere},
	} {
		if errors.Is(err, known.err) {
			return invalid("", known.code)
		}
	}
	return err
}
