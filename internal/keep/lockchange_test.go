// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// key is the passcode that opens a device's storage.
type key struct {
	passcode string
	fails    error
	asks     error
	during   func() // runs once, right after it has changed
}

func (k *key) Ready(string) error { return k.asks }

func (k *key) Open(closed []byte) ([]byte, error) {
	if k.asks != nil {
		return nil, k.asks
	}
	plain, fits := strings.CutPrefix(string(closed), k.passcode+":")
	if !fits {
		return nil, errDamaged
	}
	return []byte(plain), nil
}

func (k *key) Set(_ context.Context, passcode string) error {
	if k.fails != nil {
		return k.fails
	}
	k.passcode = passcode
	if run := k.during; run != nil {
		k.during = nil
		run()
	}
	return nil
}

// withKey is a window that has opened the household and can change the passcode.
func withKey(t *testing.T, d *disk, k *key) *window {
	t.Helper()
	w := closed(t, d)
	w.place.WithKey(k)
	ok(t, w.open(t))
	return w
}

// setCode changes the passcode as the lock does.
func (w *window) setCode(t *testing.T, code string) error {
	t.Helper()
	return w.Alone(t.Context(), func() error {
		return w.place.ChangeLock(t.Context(), func(now map[string]string, dataset, generation string) (*saved.LockChange, error) {
			lock := applock.Config{}.WithPasscode(code, "salt", 5, "")
			same := func(raw []byte) ([]byte, error) { return raw, nil }
			return saved.NewLockChange(code, lock, now, dataset, generation, saved.Passcodes{Open: same, Close: same}, false)
		})
	})
}

func (d *disk) lockIs(t *testing.T, code string) {
	t.Helper()
	var lock applock.Config
	ok(t, json.Unmarshal([]byte(d.values[saved.LockKey]), &lock))
	if !lock.Verify(code) {
		t.Errorf("the records do not belong to %q", code)
	}
	if d.values[saved.LockChangeKey] != "" {
		t.Error("the change is still there")
	}
}

func TestANewPasscode(t *testing.T) {
	d, k := newDisk(), &key{}
	w := withKey(t, d, k)
	w.change(t, "one") // not saved yet
	ok(t, w.setCode(t, "first code"))
	d.lockIs(t, "first code")
	d.holds(t, "one")
	if k.passcode != "first code" {
		t.Errorf("%q opens the storage", k.passcode)
	}
	w.is(t, settings.SavingStatus{})
	if d.values[saved.BackupKey] == "" {
		t.Error("the household has no backup")
	}

	w.change(t, "two") // and it goes on
	w.clock.ring(t)
	d.holds(t, "one two")
	ok(t, w.setCode(t, "second code"))
	d.lockIs(t, "second code")
	d.holds(t, "one two")
	closed(t, d).opens(t, "one two")
}

func (w *window) opens(t *testing.T, want string) {
	t.Helper()
	ok(t, w.open(t))
	w.shows(t, want)
}

// The app can be stopped after every step. The next start goes on, whichever passcode opened it.
func TestAChangeThatWasStopped(t *testing.T) {
	for name, stop := range map[string]func(*disk, *key){
		"before the key changes": func(_ *disk, k *key) { k.fails = errDamaged },
		"after the key changed":  func(d *disk, k *key) { k.during = func() { d.fails = errDamaged } },
	} {
		t.Run(name, func(t *testing.T) {
			d, k := newDisk(), &key{}
			w := withKey(t, d, k)
			w.change(t, "one")
			stop(d, k)
			if err := w.setCode(t, "new code"); !errors.Is(err, keep.ErrPending) {
				t.Fatalf("%v", err)
			}
			w.is(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroublePending})
			w.change(t, "two")
			w.clock.ring(t) // it still does not work
			w.is(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroublePending, Unsaved: 1})
			before := maps.Clone(d.values)

			without := closed(t, d)
			d.fails = nil
			if err := without.open(t); !errors.Is(err, keep.ErrPending) || !maps.Equal(d.values, before) {
				t.Errorf("without a key it opens: %v", err)
			}
			without.is(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroublePending, Copied: true})

			k.fails = nil
			withKey(t, d, k).shows(t, "one")
			d.lockIs(t, "new code")
			if k.passcode != "new code" {
				t.Errorf("%q opens the storage", k.passcode)
			}
		})
	}
}

func TestTheSameWindowFinishesTheChange(t *testing.T) {
	d, k := newDisk(), &key{fails: errDamaged}
	w := withKey(t, d, k)
	if err := w.setCode(t, "new code"); !errors.Is(err, keep.ErrPending) {
		t.Fatalf("%v", err)
	}
	w.change(t, "one")
	if err := w.setCode(t, "another code"); err == nil {
		t.Error("a second change begins before the first is finished")
	}
	k.fails = nil
	w.clock.ring(t)
	d.lockIs(t, "new code")
	d.holds(t, "one")
	w.is(t, settings.SavingStatus{})
}

// Another window saves while the key changes. What it saved stays, and this window shows it.
func TestAnotherWindowSavesDuringTheChange(t *testing.T) {
	d, k := newDisk(), &key{}
	w, other := withKey(t, d, k), open(t, d)
	k.during = func() {
		other.change(t, "from the other window")
		other.clock.ring(t)
	}
	ok(t, w.setCode(t, "new code"))
	d.lockIs(t, "new code")
	d.holds(t, "from the other window")
	ok(t, w.Elsewhere(t.Context()))
	w.shows(t, "from the other window")
	w.change(t, "one")
	w.clock.ring(t)
	d.holds(t, "from the other window one")
}

func TestAChangeThatCannotBegin(t *testing.T) {
	d, k := newDisk(), &key{}
	w := withKey(t, d, k)
	w.change(t, "one")
	d.fails = keep.ErrFull
	if err := w.setCode(t, "new code"); err == nil || errors.Is(err, keep.ErrPending) || k.passcode != "" {
		t.Errorf("without room: %v, %q opens the storage", err, k.passcode)
	}
	d.fails = nil
	ok(t, w.Save(t.Context()))

	ok(t, w.Alone(t.Context(), func() error { d.fails = keep.ErrFull; return nil }))
	d.fails = nil
	broken := errors.New("the sign-ins cannot be read")
	err := w.Alone(t.Context(), func() error {
		return w.place.ChangeLock(t.Context(), func(map[string]string, string, string) (*saved.LockChange, error) { return nil, broken })
	})
	if !errors.Is(err, broken) || d.values[saved.LockChangeKey] != "" {
		t.Errorf("%v", err)
	}
	d.damaged[saved.SignInsKey], d.values[saved.SignInsKey] = true, "damaged"
	if err := w.setCode(t, "new code"); !errors.Is(err, errDamaged) {
		t.Errorf("what cannot be read is replaced: %v", err)
	}
	delete(d.damaged, saved.SignInsKey)
	delete(d.values, saved.SignInsKey)

	other := open(t, d)
	other.change(t, "two")
	other.clock.ring(t)
	if err := w.place.ChangeLock(t.Context(), nil); !errors.Is(err, keep.ErrChanged) {
		t.Errorf("a household that this window does not know: %v", err)
	}
	w.change(t, "three")
	if err := w.setCode(t, "new code"); !errors.Is(err, keep.ErrUnsaved) {
		t.Errorf("a window with changes that cannot be saved: %v", err)
	}
	if err := open(t, newDisk()).place.ChangeLock(t.Context(), nil); !errors.Is(err, keep.ErrClosed) {
		t.Errorf("a device without a key: %v", err)
	}
}

// A change of the passcode that began in a household which this version must not write stays as it is.
func TestAChangeThatThisVersionMustNotFinish(t *testing.T) {
	server := func(d *disk) { d.values[saved.OwnerKey] = "someone" }
	for name, test := range map[string]struct {
		spoil func(*disk)
		want  error
	}{
		"a newer household":        {spoiled["as an export"], keep.ErrNewer},
		"a newer form of a record": {spoiled["encrypted in another way"], keep.ErrNewer},
		"a newer change": {func(d *disk) {
			var c saved.LockChange
			ok(t, json.Unmarshal([]byte(d.values[saved.LockChangeKey]), &c))
			c.Values[saved.DatasetKey] = later
			raw, err := json.Marshal(c)
			ok(t, err)
			d.values[saved.LockChangeKey] = string(raw)
		}, keep.ErrNewer},
		"a household on a server": {server, keep.ErrServer},
	} {
		t.Run(name, func(t *testing.T) {
			d, k := newDisk(), &key{}
			w := withKey(t, d, k)
			w.change(t, "one")
			k.fails = errDamaged
			if err := w.setCode(t, "new code"); !errors.Is(err, keep.ErrPending) {
				t.Fatal(err)
			}
			k.fails = nil
			test.spoil(d)
			before := maps.Clone(d.values)

			next := closed(t, d)
			next.place.WithKey(k)
			if err := next.open(t); !errors.Is(err, test.want) {
				t.Errorf("Open = %v", err)
			}
			if err := w.Save(t.Context()); !errors.Is(err, test.want) {
				t.Errorf("Save = %v", err)
			}
			if w.Status().State != settings.SavingStopped || w.clock.planned != nil {
				t.Errorf("it tries again: %+v", w.Status())
			}
			if !maps.Equal(before, d.values) || k.passcode != "" {
				t.Error("something was written")
			}
		})
	}
}

// A change that nobody can read stops everything, because nobody knows which passcode the records have.
func TestADamagedChangeIsLeftAlone(t *testing.T) {
	d := newDisk()
	first := open(t, d)
	first.change(t, "one")
	first.clock.ring(t)
	for _, spoil := range []func(){
		func() { d.values[saved.LockChangeKey] = "{" },
		func() { d.damaged[saved.LockChangeKey] = true },
	} {
		spoil()
		before := maps.Clone(d.values)
		w := closed(t, d)
		w.place.WithKey(&key{})
		if err := w.open(t); !errors.Is(err, keep.ErrPending) || !maps.Equal(d.values, before) {
			t.Errorf("%v", err)
		}
	}
	d.unread = keep.ErrLocked
	if err := closed(t, d).open(t); !errors.Is(err, keep.ErrLocked) {
		t.Errorf("%v", err)
	}
}

// Versions before the journal knew neither head nor generation.
func TestAChangeThatAnEarlyVersionBegan(t *testing.T) {
	d, k := newDisk(), &key{}
	w := withKey(t, d, k)
	w.change(t, "one")
	w.clock.ring(t)
	dataset, err := w.place.Get(saved.DatasetKey)
	ok(t, err)
	now := map[string]string{saved.DatasetKey: d.values[saved.DatasetKey]}
	for _, name := range saved.LockNames() {
		now[name] = ""
	}
	c, err := saved.NewLockChange("new code", applock.Config{}.WithPasscode("new code", "salt", 0, ""), now, dataset, "", saved.Passcodes{}, true)
	ok(t, err)
	for _, name := range []string{saved.HeadKey, saved.GenerationKey, saved.OwnerKey, saved.WorkspacesKey} {
		delete(c.Values, name)
		delete(c.Expected, name)
	}
	raw, err := json.Marshal(c)
	ok(t, err)
	d.values[saved.LockChangeKey] = string(raw)

	after := withKey(t, d, k)
	after.shows(t, "one")
	d.lockIs(t, "new code")
	if d.values[saved.GenerationKey] == "" {
		t.Error("another window cannot tell that something has changed")
	}
}

func TestTheKeyCanAskForThePasscodeFirst(t *testing.T) {
	d := newDisk()
	first := open(t, d)
	first.change(t, "one")
	first.clock.ring(t)
	w, k := closed(t, d), &key{asks: keep.ErrPasscode}
	w.place.WithKey(k)
	if err := w.open(t); !errors.Is(err, keep.ErrPasscode) {
		t.Fatalf("%v", err)
	}
	w.shows(t, "")
	k.asks = nil
	ok(t, w.Try(t.Context()))
	w.shows(t, "one")
	d.damaged[saved.LockKey], d.values[saved.LockKey] = true, "damaged"
	if err := w.open(t); !errors.Is(err, errDamaged) {
		t.Errorf("nobody knows whether to ask, and it opens: %v", err)
	}
}

// A household that is empty or was never saved can have a passcode as well.
func TestAPasscodeBeforeTheFirstHousehold(t *testing.T) {
	d, k := newDisk(), &key{}
	w := withKey(t, d, k)
	ok(t, w.setCode(t, "new code"))
	d.lockIs(t, "new code")
	if raw := d.values[saved.DatasetKey]; raw != "" {
		if _, err := store.Import([]byte(raw)); err != nil {
			t.Error(err)
		}
	}
	withKey(t, d, k).shows(t, "")
}

func TestChangeLockUpdatesParkedWorkspacesAndWrapsReadErrors(t *testing.T) {
	const boatKey = saved.ParkedPrefix + "boat"
	d, k := newDisk(), &key{passcode: "old"}
	w := withKey(t, d, k)
	w.change(t, "one")
	ok(t, w.Save(t.Context()))

	// Unreadable AI key on disk surfaces saved.ErrAIKey before anything is written.
	d.values[saved.AIKey], d.damaged[saved.AIKey] = "corrupt", true
	if err := w.setCode(t, "new"); !errors.Is(err, saved.ErrAIKey) {
		t.Fatalf("damaged AIKey err = %v, want ErrAIKey", err)
	}
	delete(d.damaged, saved.AIKey)
	delete(d.values, saved.AIKey)

	// Unreadable parked workspace on disk surfaces saved.ErrParked before anything is written.
	d.values[boatKey], d.damaged[boatKey] = "corrupt", true
	if err := w.setCode(t, "new"); !errors.Is(err, saved.ErrParked) {
		t.Fatalf("damaged parked workspace err = %v, want ErrParked", err)
	}
	delete(d.damaged, boatKey)

	// An early-version parked workspace envelope is re-closed atomically with the passcode change.
	parked, err := json.Marshal(map[string]string{saved.DatasetKey: cryptobox.EnvelopeMarker + "old:boat-data"})
	ok(t, err)
	d.values[boatKey] = string(parked)
	err = w.Alone(t.Context(), func() error {
		return w.place.ChangeLock(t.Context(), func(now map[string]string, dataset, generation string) (*saved.LockChange, error) {
			lock := applock.Config{}.WithPasscode("new", "salt", 5, "")
			codes := saved.Passcodes{
				Open: func(raw []byte) ([]byte, error) {
					plain, found := strings.CutPrefix(string(raw), cryptobox.EnvelopeMarker+"old:")
					if !found {
						return nil, errors.New("wrong passcode")
					}
					return []byte(plain), nil
				},
				Close: func(plain []byte) ([]byte, error) {
					return append([]byte(cryptobox.EnvelopeMarker+"new:"), plain...), nil
				},
			}
			return saved.NewLockChange("new", lock, now, dataset, generation, codes, false)
		})
	})
	ok(t, err)
	var after map[string]string
	ok(t, json.Unmarshal([]byte(d.values[boatKey]), &after))
	if after[saved.DatasetKey] != cryptobox.EnvelopeMarker+"new:boat-data" {
		t.Fatalf("parked dataset after ChangeLock = %q", after[saved.DatasetKey])
	}
}
