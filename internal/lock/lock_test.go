// SPDX-License-Identifier: MIT

package lock_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/saved"
)

const (
	first  = "blue kite 7"
	second = "green boat 9"
)

var errDevice = errors.New("the device does not answer")

// storage is a device with its key. Two windows can share it.
type storage struct {
	values   map[string]string
	passcode string // that opens the key, or ""
	changed  int    // how often the key has changed
	tries    string
	fails    error // of writes
	keyFails error
	unsure   bool   // nobody can tell whether the key needs a passcode
	keyed    func() // runs once, right after the key has changed
}

// box is the key as one window holds it. It is the keep.Disk, the lock.Vault and the lock.Tries.
type box struct {
	*storage
	open bool
	at   int // the change that this window knows
}

func (b *box) usable() bool { return b.open && b.at == b.changed }

func (b *box) Read(_ context.Context, names, prefixes []string) (keep.Contents, error) {
	if !b.usable() {
		return keep.Contents{}, keep.ErrLocked
	}
	out := keep.Contents{Values: map[string]string{}, Source: maps.Clone(b.values)}
	for name, value := range b.values {
		if slices.Contains(names, name) || slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			out.Values[name] = value
		}
	}
	return out, nil
}

func (b *box) Write(_ context.Context, values, expected map[string]string) error {
	switch {
	case !b.usable():
		return keep.ErrLocked
	case b.fails != nil:
		return b.fails
	}
	for name, want := range expected {
		if b.values[name] != want {
			return keep.ErrChanged
		}
	}
	for name, value := range values {
		if b.values[name] = value; value == "" {
			delete(b.values, name)
		}
	}
	return nil
}

func (b *box) Repair(ctx context.Context, values map[string]string, _ keep.Contents, _ []string) error {
	return b.Write(ctx, values, nil)
}

func (b *box) Set(_ context.Context, passcode string) error {
	if b.keyFails != nil {
		return b.keyFails
	}
	b.passcode = passcode
	b.changed++
	b.at = b.changed
	if run := b.keyed; run != nil {
		b.keyed = nil
		run()
	}
	return nil
}

func (b *box) Reopen(context.Context) error {
	b.at, b.open = b.changed, b.passcode == ""
	return b.keyFails
}

func (b *box) On() bool     { return b.passcode != "" }
func (b *box) Locked() bool { return !b.open }
func (b *box) Plain() bool  { return !b.unsure && b.open && !b.On() }

func (b *box) Unlock(_ context.Context, passcode string) error {
	if b.keyFails != nil {
		return b.keyFails
	}
	if passcode != b.passcode {
		return lock.ErrWrong
	}
	b.open = true
	return nil
}

func (b *box) Lock(context.Context) error { b.open = false; return nil }

func (b *box) Tries() string              { return b.tries }
func (b *box) KeepTries(raw string) error { b.tries = raw; return b.fails }

// plainly has the format of the encryption and encrypts nothing.
type plainly struct{}

func (plainly) Close(plain []byte, passcode string) ([]byte, error) {
	return cryptobox.Marshal(cryptobox.Envelope{V: cryptobox.CurrentVersion, Alg: cryptobox.AlgAESGCM, Salt: passcode, IV: "iv", Cipher: base64.StdEncoding.EncodeToString(plain)}), nil
}

func (plainly) Open(closed []byte, passcode string) ([]byte, error) {
	env, ok := cryptobox.Parse(closed)
	if !ok || env.Salt != passcode {
		return nil, errors.New("the passcode does not fit")
	}
	return base64.StdEncoding.DecodeString(env.Cipher)
}

// window is CashFlux in one window.
type window struct {
	*lock.Lock
	*testing.T
	box     *box
	place   *keep.Place
	keeper  *keep.Keeper
	app     *appstate.App
	now     time.Time
	told    []bool
	done    []string
	copied  string
	syncing bool
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// start opens CashFlux on the device, as after loading the page.
func start(t *testing.T, s *storage) *window {
	t.Helper()
	w := &window{T: t, box: &box{storage: s, open: s.passcode == "", at: s.changed}, now: time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)}
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	t.Cleanup(func() { _ = app.Store().Close() })
	w.app = app
	w.place = keep.NewPlace(w.box, func(raw string) (string, error) { return w.Undo(raw) })
	w.keeper = keep.New(w.place, keep.Options{After: func(time.Duration, func()) func() { return func() {} }})
	w.Lock = lock.New(lock.Options{
		Place: w.place, Keeper: w.keeper, Vault: w.box, Cipher: plainly{}, Tries: w.box,
		Account: func(id string) (string, bool) {
			name, ok := map[string]string{"a": "Checking", "b": "Alimony"}[id]
			return name, ok
		},
		Copy:    func(_ context.Context, text string) error { w.copied = text; return nil },
		Syncing: func() bool { return w.syncing }, StopSync: func(context.Context) error { w.syncing = false; return nil },
		Observers: []kernel.Observer{observer(func(r kernel.Receipt) { w.done = append(w.done, r.Command) })},
		Tell:      func(locked bool) { w.told = append(w.told, locked) },
		Now:       func() time.Time { return w.now }, Salt: func() (string, error) { return "salt", nil },
	})
	w.place.WithKey(w.Lock)
	_, _ = w.keeper.Open(t.Context(), device.New(app, device.Options{Drawer: w.place, Observers: []kernel.Observer{w.keeper}}))
	return w
}

type observer func(kernel.Receipt)

func (o observer) Committed(_ context.Context, r kernel.Receipt) { o(r) }

func empty() *storage { return &storage{values: map[string]string{}} }

// add changes the household, as a command does.
func (w *window) add(name string) {
	w.Helper()
	at := w.now
	ok(w.T, w.app.Store().PutEvent(domain.Event{ID: name, Name: name, Start: at, CreatedAt: at}))
	w.keeper.Committed(w.Context(), kernel.Receipt{Command: "events.add"})
}

func (w *window) shows(want ...string) {
	w.Helper()
	events, err := w.app.Store().ListEvents()
	ok(w.T, err)
	var got []string
	for _, event := range events {
		got = append(got, event.Name)
	}
	if slices.Sort(got); !slices.Equal(got, want) {
		w.Errorf("it shows %q, want %q", got, want)
	}
}

func (w *window) status() settings.LockStatus {
	w.Helper()
	out, err := w.LockStatus(w.Context())
	ok(w.T, err)
	return out
}

func (w *window) set(old, code string) error {
	return w.SetPasscode(w.Context(), settings.PasscodeDraft{Old: old, New: code})
}

// refused checks the problem and where it is.
func refused(t *testing.T, err error, field, code string, args ...any) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 {
		t.Fatalf("got %v, want %s", err, code)
	}
	if p := invalid.Problems[0]; p.Field != field || p.Code != code || !slices.Equal(p.Args, args) {
		t.Errorf("got %+v, want %s at %q with %v", p, code, field, args)
	}
}

func TestAPasscodeFromTheFirstToNone(t *testing.T) {
	s := empty()
	w := start(t, s)
	if got := w.status(); got.On || w.Locked() {
		t.Errorf("it is on: %+v", got)
	}
	w.add("one")
	for _, weak := range []string{"", "12", "1111", "1234", "dcba"} {
		refused(t, w.set("", weak), "new", settings.ProblemWeak)
	}
	ok(t, w.set("ignored", first))
	if got := w.status(); !got.On || s.passcode != first {
		t.Errorf("%+v, %q opens the storage", got, s.passcode)
	}
	ok(t, w.SetLockMinutes(t.Context(), 15, ""))

	next := start(t, s)
	next.shows()
	if !next.Locked() {
		t.Fatal("it does not ask for the passcode")
	}
	refused(t, next.Unlock(t.Context(), second), "passcode", settings.ProblemPasscode)
	ok(t, next.Unlock(t.Context(), first))
	ok(t, next.Unlock(t.Context(), "not needed"))
	next.shows("one")
	if got := next.keeper.Status().State; got != settings.SavingQuiet {
		t.Errorf("saving is %v", got)
	}

	refused(t, next.set("", second), "old", settings.ProblemPasscode)
	refused(t, next.set(second, second), "old", settings.ProblemPasscode)
	ok(t, next.set(first, second))
	if got := next.status(); got.Minutes != 15 {
		t.Errorf("the minutes are gone: %+v", got)
	}
	refused(t, next.RemoveLock(t.Context(), first), "passcode", settings.ProblemPasscode)
	next.syncing = true
	ok(t, next.RemoveLock(t.Context(), second))
	ok(t, next.RemoveLock(t.Context(), "nothing to remove"))
	if got := next.status(); got.On || got.Minutes != 0 || next.syncing || s.passcode != "" {
		t.Errorf("it is still on: %+v", got)
	}
	start(t, s).shows("one")
	if want := []string{"lock.set", "lock.remove"}; !slices.Equal(next.done, want) {
		t.Errorf("observers heard %q, want %q", next.done, want)
	}
}

func TestWrongTriesMakeWait(t *testing.T) {
	s := empty()
	ok(t, start(t, s).set("", first))
	w := start(t, s)
	refused(t, w.Unlock(t.Context(), ""), "passcode", settings.ProblemPasscode)
	if s.tries != "" {
		t.Error("an empty form is a try")
	}
	for range 4 {
		refused(t, w.Unlock(t.Context(), second), "passcode", settings.ProblemPasscode)
	}
	refused(t, w.Unlock(t.Context(), second), "passcode", settings.ProblemWait, 1)
	var kept map[string]any
	ok(t, json.Unmarshal([]byte(s.tries), &kept))
	if len(kept) != 2 || kept["wrong"] != 5.0 || kept["last"] == nil {
		t.Errorf("readable without the passcode: %v", kept)
	}

	// Loading the page again does not help, and the right passcode has to wait too.
	w = start(t, s)
	w.now = w.now.Add(10 * time.Second)
	refused(t, w.Unlock(t.Context(), first), "passcode", settings.ProblemWait, 1)
	w.now = w.now.Add(time.Minute)
	refused(t, w.Unlock(t.Context(), second), "passcode", settings.ProblemWait, 2)
	refused(t, w.Unlock(t.Context(), first), "passcode", settings.ProblemWait, 2)
	w.now = w.now.Add(2 * time.Minute)
	ok(t, w.Unlock(t.Context(), first))
	if s.tries != "" {
		t.Errorf("the right one does not count from zero again: %q", s.tries)
	}
	// The settings page counts as well.
	for range 4 {
		refused(t, w.RemoveLock(t.Context(), second), "passcode", settings.ProblemPasscode)
	}
	refused(t, w.RemoveLock(t.Context(), second), "passcode", settings.ProblemWait, 1)
	refused(t, w.RemoveLock(t.Context(), first), "passcode", settings.ProblemWait, 1)
}

func TestADeviceThatDoesNotAnswerIsNoWrongTry(t *testing.T) {
	s := empty()
	ok(t, start(t, s).set("", first))
	w := start(t, s)
	s.tries, s.keyFails = `{"wrong":2}`, errDevice
	if err := w.Unlock(t.Context(), first); !errors.Is(err, errDevice) || !strings.Contains(s.tries, `"wrong":2`) {
		t.Errorf("%v, tries %s", err, s.tries)
	}
	// Tries that are not readable or cannot be kept shut nobody out.
	s.keyFails, s.tries = nil, "damaged"
	ok(t, w.Unlock(t.Context(), first))
	s.tries = `{"wrong":-3}`
	refused(t, w.set(second, second), "old", settings.ProblemPasscode)
}

func TestItLocksAfterAPause(t *testing.T) {
	s := empty()
	w := start(t, s)
	ok(t, w.Look(t.Context()))
	ok(t, w.LockNow(t.Context()))
	refused(t, w.SetLockMinutes(t.Context(), 5, ""), "", settings.ProblemNoLock)
	ok(t, w.set("", first))
	if err := w.SetLockMinutes(t.Context(), 7, ""); err == nil {
		t.Error("7 minutes is a choice")
	}
	w.now = w.now.Add(24 * time.Hour)
	ok(t, w.Look(t.Context()))
	if w.Locked() {
		t.Fatal("it locks without minutes")
	}
	ok(t, w.SetLockMinutes(t.Context(), 5, ""))
	if w.Seen() {
		t.Error("somebody who comes after a day is taken for one who was there")
	}
	ok(t, w.LockNow(t.Context()))
	ok(t, w.Unlock(t.Context(), first))
	w.now = w.now.Add(4 * time.Minute)
	ok(t, w.Back(t.Context()))
	w.now = w.now.Add(30 * time.Second)
	if !w.Seen() || w.Locked() {
		t.Fatal("it locks too early")
	}
	w.now = w.now.Add(4 * time.Minute)
	w.add("one")
	w.now = w.now.Add(time.Minute)
	ok(t, w.Look(t.Context()))
	ok(t, w.Look(t.Context()))
	if !w.Locked() || !w.box.Locked() {
		t.Fatal("it does not lock")
	}
	start := start(t, s)
	ok(t, start.Unlock(t.Context(), first))
	start.shows("one") // it was saved before the key went
	start.add("two")
	ok(t, start.keeper.Save(t.Context()))
	ok(t, w.Unlock(t.Context(), first))
	w.shows("one", "two")
	want := []bool{true, false, true, false}
	if !slices.Equal(w.told, want) {
		t.Errorf("told %v, want %v", w.told, want)
	}
}

func TestHowLongItStaysOpen(t *testing.T) {
	w := start(t, empty())
	left := func(want time.Duration, wanted bool) {
		t.Helper()
		if got, ok := w.Left(); got != want || ok != wanted {
			t.Errorf("got %v, %v, want %v, %v", got, ok, want, wanted)
		}
	}
	left(0, false) // no lock
	ok(t, w.set("", first))
	left(0, false) // only when closing
	ok(t, w.SetLockMinutes(t.Context(), 5, ""))
	ok(t, w.Back(t.Context()))
	left(5*time.Minute, true)
	w.now = w.now.Add(4*time.Minute + 40*time.Second)
	left(20*time.Second, true)
	ok(t, w.Back(t.Context()))
	left(5*time.Minute, true)
	w.now = w.now.Add(6 * time.Minute)
	left(0, true)
	ok(t, w.Look(t.Context()))
	left(0, false) // it is locked
}

// Earlier versions could pause the lock. The page shows the lock with its minutes, so it has to lock.
func TestItLocksAfterAPauseOfAnEarlierVersion(t *testing.T) {
	s := empty()
	w := start(t, s)
	ok(t, w.set("", first))
	ok(t, w.SetLockMinutes(t.Context(), 5, ""))
	var c applock.Config
	ok(t, json.Unmarshal([]byte(s.values[saved.LockKey]), &c))
	c.Suspended = true
	raw, err := json.Marshal(c)
	ok(t, err)
	s.values[saved.LockKey] = string(raw)
	w = start(t, s)
	ok(t, w.Unlock(t.Context(), first))
	w.now = w.now.Add(5 * time.Minute)
	ok(t, w.Look(t.Context()))
	if !w.Locked() {
		t.Error("it does not lock")
	}
}

// Staying open for longer takes the passcode, and locking sooner does not.
func TestLockingLaterNeedsThePasscode(t *testing.T) {
	s := empty()
	w := start(t, s)
	ok(t, w.set("", first))
	stays := func(want int) {
		t.Helper()
		if got := w.status().Minutes; got != want {
			t.Errorf("got %d minutes, want %d", got, want)
		}
	}
	for _, sooner := range []int{60, 15, 15, 5} { // it was only when closing
		ok(t, w.SetLockMinutes(t.Context(), sooner, ""))
		stays(sooner)
	}
	for _, later := range []int{15, 0} {
		refused(t, w.SetLockMinutes(t.Context(), later, ""), "passcode", settings.ProblemPasscode)
		refused(t, w.SetLockMinutes(t.Context(), later, second), "passcode", settings.ProblemPasscode)
		stays(5)
		ok(t, w.SetLockMinutes(t.Context(), later, first))
		stays(later)
		ok(t, w.SetLockMinutes(t.Context(), 5, ""))
	}
	for range 5 {
		_ = w.SetLockMinutes(t.Context(), 0, second)
	}
	refused(t, w.SetLockMinutes(t.Context(), 0, first), "passcode", settings.ProblemWait, 1)
	refused(t, w.RemoveLock(t.Context(), first), "passcode", settings.ProblemWait, 1)
	ok(t, w.SetLockMinutes(t.Context(), 1, ""))
	stays(1)
}

func TestAnotherWindowChangesTheLock(t *testing.T) {
	s := empty()
	w, other := start(t, s), start(t, s)
	other.add("one")
	ok(t, other.set("", first))
	ok(t, w.Look(t.Context()))
	if !w.Locked() {
		t.Fatal("it does not ask for the passcode that another window has set")
	}
	w.shows()
	ok(t, w.Unlock(t.Context(), first))
	w.shows("one")

	ok(t, w.set(first, second))
	s.keyFails = errDevice
	if err := other.Look(t.Context()); !errors.Is(err, errDevice) {
		t.Errorf("%v", err)
	}
	s.keyFails = nil
	ok(t, other.Look(t.Context()))
	refused(t, other.Unlock(t.Context(), first), "passcode", settings.ProblemPasscode)
	ok(t, other.Unlock(t.Context(), second))

	w.add("two")
	ok(t, w.RemoveLock(t.Context(), second))
	ok(t, other.Look(t.Context()))
	if other.Locked() {
		t.Error("it asks for a passcode that nobody needs any more")
	}
	other.shows("one", "two")
}

func TestWhatCannotBeSavedSurvivesTheLock(t *testing.T) {
	s := empty()
	w := start(t, s)
	ok(t, w.set("", first))
	w.add("one")
	s.fails = keep.ErrFull
	ok(t, w.LockNow(t.Context()))
	refused(t, w.Unlock(t.Context(), second), "passcode", settings.ProblemPasscode)
	s.fails = nil
	ok(t, w.Unlock(t.Context(), first))
	w.shows("one")
	next := start(t, s)
	ok(t, next.Unlock(t.Context(), first))
	next.shows("one")
}

func TestSignIns(t *testing.T) {
	ctx, s := t.Context(), empty()
	w := start(t, s)
	refused(t, w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "a"}), "", settings.ProblemNoLock)
	ok(t, w.set("", first))
	if err := w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "gone"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}
	for _, address := range []string{"javascript:alert(1)", "javascript://bank/%0aalert(1)", "https://", "ftp://bank.example", "https://me:secret@bank.example", "a b"} {
		refused(t, w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "a", Address: address}), "address", settings.ProblemAddress)
	}
	ok(t, w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "a", User: " me ", Password: " secret ", Address: "bank.example/login", Note: "ask Kim"}))
	ok(t, w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "b", User: "you"}))
	ok(t, w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "a", User: "me", Address: "https://bank.example/login", Note: "ask Kim"}))
	checking := settings.SavedSignIn{AccountID: "a", Account: "Checking", User: "me", Address: "https://bank.example/login", Note: "ask Kim", HasPassword: true}
	if got, err := w.SignInOf(ctx, "a"); err != nil || got != checking {
		t.Errorf("%+v, %v", got, err)
	}
	if strings.Contains(s.values[saved.SignInsKey], "secret") {
		t.Error("the password lies open")
	}

	ok(t, w.set(first, second)) // they come along
	if got := w.status().SignIns; len(got) != 2 || got[0].Account != "Alimony" || got[1] != checking {
		t.Errorf("%+v", got)
	}
	refused(t, w.CopyPassword(ctx, "a", first), "passcode", settings.ProblemPasscode)
	if w.copied != "" {
		t.Error("it is copied anyway")
	}
	ok(t, w.CopyPassword(ctx, "a", second))
	if w.copied != " secret " {
		t.Errorf("copied %q", w.copied)
	}
	if err := w.CopyPassword(ctx, "b", second); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("%v", err)
	}

	ok(t, w.RemoveSignIn(ctx, "a"))
	ok(t, w.RemoveSignIn(ctx, "a"))
	ok(t, w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "b"})) // everything erased
	if s.values[saved.SignInsKey] != "" {
		t.Error("there is still something")
	}
	s.fails = keep.ErrFull
	refused(t, w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "b", User: "you"}), "", settings.ProblemNoRoom)
}

func TestSignInsOfOthersAndDamagedOnes(t *testing.T) {
	ctx, s := t.Context(), empty()
	w := start(t, s)
	ok(t, w.set("", first))
	put := func(plain string) {
		closed, err := plainly{}.Close([]byte(plain), first)
		ok(t, err)
		s.values[saved.SignInsKey] = base64.StdEncoding.EncodeToString(closed)
	}
	put(`{"elsewhere":{"username":"x"},"a":{"password":"y"}}`)
	if got := w.status(); got.OtherSignIns != 1 || len(got.SignIns) != 1 {
		t.Errorf("%+v", got)
	}
	ok(t, w.RemoveSignIn(ctx, "a"))
	if got := w.status(); got.OtherSignIns != 1 {
		t.Error("that of another workspace is gone")
	}
	for _, spoil := range []func(){
		func() { put("[") },
		func() { s.values[saved.SignInsKey] = "%" },
		func() { s.values[saved.SignInsKey] = "AAAA" },
	} {
		spoil()
		if got := w.status(); !got.SignInsUnread || !got.On {
			t.Errorf("%+v", got)
		}
		refused(t, w.RemoveSignIn(ctx, "a"), "", settings.ProblemSignIns)
		refused(t, w.set(first, second), "", settings.ProblemSignIns)
	}
	ok(t, w.RemoveLock(ctx, first)) // the way out
}

// A change that stops in between is told, and goes on by itself.
func TestAChangeThatIsNotFinished(t *testing.T) {
	s := empty()
	w := start(t, s)
	w.add("one")
	s.keyFails = errDevice
	refused(t, w.set("", first), "", settings.ProblemUnfinished)
	s.keyFails = nil
	ok(t, w.keeper.Try(t.Context()))
	if s.passcode != first {
		t.Error("it did not go on")
	}
	ok(t, w.SaveSignIn(t.Context(), settings.SignInOfDraft{AccountID: "a", User: "me"}))

	// It can also stop after the key has changed. The next start asks for the new passcode.
	s.keyFails = errDevice
	refused(t, w.set(first, second), "", settings.ProblemUnfinished)
	s.keyFails, s.passcode = nil, second
	next := start(t, s)
	refused(t, next.Unlock(t.Context(), first), "passcode", settings.ProblemPasscode)
	ok(t, next.Unlock(t.Context(), second))
	next.shows("one")
	if got := next.status(); len(got.SignIns) != 1 {
		t.Errorf("%+v", got)
	}
	ok(t, next.set(second, first))
}

// It can stop before the key has changed. Then the old passcode opens CashFlux, once more.
func TestTheOldPasscodeOpensWhatDidNotGetFar(t *testing.T) {
	s := empty()
	w := start(t, s)
	ok(t, w.set("", first))
	ok(t, w.SaveSignIn(t.Context(), settings.SignInOfDraft{AccountID: "a", User: "me"}))
	s.keyFails = errDevice
	refused(t, w.set(first, second), "", settings.ProblemUnfinished)
	s.keyFails = nil
	next := start(t, s)
	ok(t, next.Unlock(t.Context(), first))
	if s.passcode != second {
		t.Fatal("the change did not go on")
	}
	if got := next.status(); len(got.SignIns) != 1 {
		t.Errorf("the sign-ins do not open: %+v", got)
	}
}

func TestAPasscodeNeedsASavedHousehold(t *testing.T) {
	s := empty()
	w, other := start(t, s), start(t, s)
	other.add("one")
	ok(t, other.keeper.Save(t.Context()))
	w.add("two")
	refused(t, w.set("", first), "", settings.ProblemUnsaved)
	if s.passcode != "" {
		t.Error("the key has changed")
	}
	s.fails = keep.ErrFull
	other.add("three")
	refused(t, other.set("", first), "", settings.ProblemNoRoom)
}

// An early version closed the household with the passcode and left the storage open.
func TestTheHouseholdOfAnEarlyVersion(t *testing.T) {
	s := empty()
	w := start(t, s)
	w.add("one")
	ok(t, w.keeper.Save(t.Context()))
	raw, err := w.place.Get(saved.DatasetKey)
	ok(t, err)
	closed, err := plainly{}.Close([]byte(raw), first)
	ok(t, err)
	config, err := json.Marshal(applock.Config{Enabled: true, Salt: "s", Hash: applock.HashPasscode(first, "s"), Hint: "a bird"})
	ok(t, err)
	s.values = map[string]string{saved.DatasetKey: string(closed), saved.LockKey: string(config)}

	next := start(t, s)
	if !next.Locked() {
		t.Fatal("it does not ask")
	}
	refused(t, next.Unlock(t.Context(), second), "passcode", settings.ProblemPasscode)
	s.keyFails = errDevice
	if err := next.Unlock(t.Context(), first); !errors.Is(err, errDevice) || !next.Locked() {
		t.Errorf("it opens without protecting the storage: %v", err)
	}
	s.keyFails = nil
	ok(t, next.Unlock(t.Context(), first))
	next.shows("one")
	if s.passcode != first {
		t.Error("the storage opens without the passcode")
	}
	if got := next.status(); !got.On {
		t.Errorf("%+v", got)
	}
	ok(t, next.set(first, second))
	if s.passcode != second || strings.Contains(s.values[saved.LockKey], "a bird") {
		t.Errorf("the storage stays open, or the old hint stayed: %s", s.values[saved.LockKey])
	}
	// Changing lock minutes also removes a hint saved by today's app.
	withHint, err := json.Marshal(applock.Config{Enabled: true, Salt: "s", Hash: applock.HashPasscode(second, "s"), AutoLockMinutes: 5, Hint: "a bird"})
	ok(t, err)
	s.values[saved.LockKey] = string(withHint)
	ok(t, next.SetLockMinutes(t.Context(), 1, ""))
	if strings.Contains(s.values[saved.LockKey], "a bird") {
		t.Errorf("SetLockMinutes kept the old hint: %s", s.values[saved.LockKey])
	}
	again := start(t, s)
	ok(t, again.Unlock(t.Context(), second))
	again.shows("one")
}

// Another one asked for a passcode and encrypted nothing with it.
func TestAPasscodeThatProtectedNothing(t *testing.T) {
	s := empty()
	w := start(t, s)
	w.add("one")
	ok(t, w.keeper.Save(t.Context()))
	config, err := json.Marshal(applock.Config{}.WithPasscode(first, "s", 5, ""))
	ok(t, err)
	s.values[saved.LockKey] = string(config)
	next := start(t, s)
	next.shows()
	refused(t, next.Unlock(t.Context(), second), "passcode", settings.ProblemPasscode)
	ok(t, next.Unlock(t.Context(), first))
	next.shows("one")
	if s.passcode != first {
		t.Error("the storage opens without the passcode")
	}
}

func TestSettingsThatAreLost(t *testing.T) {
	s := empty()
	w := start(t, s)
	ok(t, w.set("", first))
	delete(s.values, saved.LockKey)
	next := start(t, s)
	ok(t, next.Unlock(t.Context(), first))
	if !next.status().On {
		t.Error("a passcode that is asked for is not shown")
	}
	refused(t, next.set(second, second), "old", settings.ProblemPasscode)
	ok(t, next.set(first, second))

	s.values[saved.LockKey] = "{"
	damaged := start(t, s)
	ok(t, damaged.Unlock(t.Context(), second))
	for what, err := range map[string]error{
		"status": func() error { _, err := damaged.LockStatus(t.Context()); return err }(), "set": damaged.set(second, first),
		"minutes": damaged.SetLockMinutes(t.Context(), 5, ""), "remove": damaged.RemoveLock(t.Context(), second),
		"look": damaged.Look(t.Context()), "sign-in": damaged.RemoveSignIn(t.Context(), "a"),
	} {
		if err == nil {
			t.Errorf("%s: damaged settings are not told", what)
		}
	}
	refused(t, w.SetDeviceUnlock(t.Context(), true), "", settings.ProblemDeviceUnlock)
}

func TestLockoutSurvivesClockRollbackAndUnwritableTries(t *testing.T) {
	ctx := t.Context()

	t.Run("clock rollback while waiting", func(t *testing.T) {
		s := empty()
		w := start(t, s)
		ok(t, w.set("", first))
		ok(t, w.LockNow(ctx))

		for range 4 {
			refused(t, w.Unlock(ctx, "wrong-guess"), "passcode", settings.ProblemPasscode)
		}
		refused(t, w.Unlock(ctx, "wrong-guess"), "passcode", settings.ProblemWait, 1)
		refused(t, w.Unlock(ctx, first), "passcode", settings.ProblemWait, 1)

		// Moving the clock backward by 1 second must not drop the wait.
		w.now = w.now.Add(-time.Second)
		refused(t, w.Unlock(ctx, first), "passcode", settings.ProblemWait, 1)
		if !w.Locked() {
			t.Fatal("clock rollback bypassed passcode lockout")
		}

		// The wait is re-anchored to the rolled-back clock and expires after 1 minute.
		w.now = w.now.Add(59 * time.Second)
		refused(t, w.Unlock(ctx, first), "passcode", settings.ProblemWait, 1)
		w.now = w.now.Add(time.Second)
		ok(t, w.Unlock(ctx, first))
		if w.Locked() {
			t.Fatal("valid passcode should unlock once re-anchored wait expires")
		}
	})

	t.Run("unwritable tries store", func(t *testing.T) {
		s := empty()
		w := start(t, s)
		ok(t, w.set("", first))
		ok(t, w.LockNow(ctx))

		s.fails = errors.New("quota exceeded")
		for range 4 {
			s.tries = ""
			refused(t, w.Unlock(ctx, "wrong-guess"), "passcode", settings.ProblemPasscode)
		}
		s.tries = ""
		refused(t, w.Unlock(ctx, "wrong-guess"), "passcode", settings.ProblemWait, 1)

		s.tries = ""
		refused(t, w.Unlock(ctx, first), "passcode", settings.ProblemWait, 1)
		if !w.Locked() {
			t.Fatal("unwritable tries store bypassed passcode lockout")
		}

		// Even a clock rollback while the store is unwritable keeps the wait active.
		w.now = w.now.Add(-time.Second)
		s.tries = ""
		refused(t, w.Unlock(ctx, first), "passcode", settings.ProblemWait, 1)

		w.now = w.now.Add(time.Minute)
		s.tries = ""
		ok(t, w.Unlock(ctx, first))
	})
}

func TestAutoLockDoesNotStretchOnClockRollback(t *testing.T) {
	ctx := t.Context()

	t.Run("look clamps seen on rollback", func(t *testing.T) {
		s := empty()
		w := start(t, s)
		ok(t, w.set("", first))
		ok(t, w.SetLockMinutes(ctx, 5, ""))

		// Roll clock backward 2 hours (e.g. NTP or DST fall-back).
		w.now = w.now.Add(-2 * time.Hour)
		ok(t, w.Look(ctx))
		left, okLeft := w.Left()
		if !okLeft || left != 5*time.Minute {
			t.Fatalf("after 2h rollback: left=%v ok=%v, want 5m true", left, okLeft)
		}

		// Advancing 5 minutes with no activity locks immediately.
		w.now = w.now.Add(5 * time.Minute)
		ok(t, w.Look(ctx))
		if !w.Locked() {
			t.Fatal("expected auto-lock after 5m idle following clock rollback")
		}
	})

	t.Run("left clamps seen on rollback", func(t *testing.T) {
		s := empty()
		w := start(t, s)
		ok(t, w.set("", first))
		ok(t, w.SetLockMinutes(ctx, 5, ""))

		w.now = w.now.Add(-2 * time.Hour)
		left, okLeft := w.Left()
		if !okLeft || left != 5*time.Minute {
			t.Fatalf("after 2h rollback: left=%v ok=%v, want 5m true", left, okLeft)
		}

		w.now = w.now.Add(10 * time.Minute)
		ok(t, w.Look(ctx))
		if !w.Locked() {
			t.Fatal("expected auto-lock after 10m idle following Left rollback")
		}
	})
}

func TestSetPasscodeRejectsWhitespaceAndInvisibleOnly(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name string
		code string
	}{
		{"spaces and tabs", " \t \t"},
		{"invisible Cf", "\u200b\u200c\u200b\u200c"},
		{"hangul and braille fillers", "\u115f\u1160\u3164\u2800"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := start(t, empty())
			refused(t, w.SetPasscode(ctx, settings.PasscodeDraft{New: tc.code}), "new", settings.ProblemWeak)
		})
	}
}

func TestSaveSignInDoesNotPanicOnNullJSON(t *testing.T) {
	ctx, s := t.Context(), empty()
	w := start(t, s)
	ok(t, w.set("", first))

	closed, err := (plainly{}).Close([]byte("null"), first)
	ok(t, err)
	s.values[saved.SignInsKey] = base64.StdEncoding.EncodeToString(closed)

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("SaveSignIn panicked on null JSON: %v", r)
		}
	}()
	refused(t, w.SaveSignIn(ctx, settings.SignInOfDraft{AccountID: "a", User: "me", Password: "pw"}), "", settings.ProblemSignIns)
	if got := w.status(); !got.SignInsUnread {
		t.Fatalf("expected SignInsUnread=true for null JSON sign-ins, got %+v", got)
	}
}

func TestRemoveLockFailureKeepsSyncIntact(t *testing.T) {
	ctx, s := t.Context(), empty()
	w := start(t, s)
	ok(t, w.set("", first))
	w.syncing = true
	s.fails = keep.ErrFull

	refused(t, w.RemoveLock(ctx, first), "", settings.ProblemNoRoom)
	if !w.status().On {
		t.Fatal("lock turned off despite ChangeLock failure")
	}
	if !w.syncing {
		t.Fatal("StopSync ran even though ChangeLock failed")
	}
}
