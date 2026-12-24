// SPDX-License-Identifier: MIT

package keep_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// credential is the record of the AI key as the device has it.
func credential(t *testing.T, key, envelope string) string {
	t.Helper()
	record, err := aicred.New(key, envelope, true)
	ok(t, err)
	record.Address = "https://ai.example/v1"
	raw, err := aicred.Marshal(record)
	ok(t, err)
	return string(raw)
}

func TestTheAIKeyComesInTheOpen(t *testing.T) {
	open := credential(t, "sk-1", "")
	for name, c := range map[string]struct{ stored, want string }{
		"nothing":     {"", ""},
		"in the open": {open, open},
		"closed":      {credential(t, "", "code:sk-1"), open},
		"damaged":     {"{", "{"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			w := withKey(t, d, &key{passcode: "code"})
			if c.stored != "" {
				d.values[saved.AIKey] = c.stored
			}
			got, err := w.place.Get(saved.AIKey)
			ok(t, err)
			if got != c.want {
				t.Errorf("it is %s", got)
			}
			if d.values[saved.AIKey] != c.stored {
				t.Error("reading has changed the record")
			}
			next := credential(t, "sk-2", "")
			ok(t, w.place.Set(map[string]string{saved.AIKey: next}))
			if d.values[saved.AIKey] != next {
				t.Errorf("the device has %s", d.values[saved.AIKey])
			}
		})
	}
}

// Whoever has not seen the key of another window does not write over it.
func TestTheAIKeyOfAnotherWindowStays(t *testing.T) {
	d := newDisk()
	d.values[saved.AIKey] = credential(t, "", "code:sk-1")
	w := withKey(t, d, &key{passcode: "code"})
	_, err := w.place.Get(saved.AIKey)
	ok(t, err)
	other := credential(t, "", "code:sk-2")
	d.values[saved.AIKey] = other
	if err := w.place.Set(map[string]string{saved.AIKey: credential(t, "sk-3", "")}); !errors.Is(err, device.ErrElsewhere) {
		t.Errorf("Set = %v", err)
	}
	if d.values[saved.AIKey] != other {
		t.Errorf("the device has %s", d.values[saved.AIKey])
	}
}

func TestAnAIKeyThatCannotBeRead(t *testing.T) {
	closed := credential(t, "", "old code:sk-1")
	for name, c := range map[string]struct {
		spoil func(*disk, *key, *window)
		want  error
		// replaced says that a new record can take its place.
		replaced bool
	}{
		"the storage is locked":      {func(d *disk, _ *key, _ *window) { d.unread = keep.ErrLocked }, device.ErrLocked, false},
		"the passcode is asked for":  {func(_ *disk, k *key, _ *window) { k.asks = keep.ErrPasscode }, device.ErrLocked, false},
		"another passcode":           {func(*disk, *key, *window) {}, device.ErrUnreadableKey, true},
		"no passcode at all":         {func(_ *disk, _ *key, w *window) { w.place.WithKey(nil) }, device.ErrUnreadableKey, true},
		"an empty key":               {func(d *disk, _ *key, _ *window) { d.values[saved.AIKey] = credential(t, "", "code:") }, device.ErrUnreadableKey, true},
		"the record is damaged":      {func(d *disk, _ *key, _ *window) { d.damaged[saved.AIKey] = true }, device.ErrUnreadableKey, true},
		"a newer version wrote it":   {func(d *disk, _ *key, _ *window) { d.damaged[saved.AIKey], d.why = true, keep.ErrNewer }, keep.ErrNewer, false},
		"the device does not answer": {func(d *disk, _ *key, _ *window) { d.unread = errDamaged }, errDamaged, false},
	} {
		t.Run(name, func(t *testing.T) {
			for _, next := range []string{credential(t, "sk-2", ""), ""} {
				d, k := newDisk(), &key{passcode: "code"}
				d.values[saved.AIKey] = closed
				w := withKey(t, d, k)
				c.spoil(d, k, w)
				got, err := w.place.Get(saved.AIKey)
				if !errors.Is(err, c.want) || got != "" {
					t.Fatalf("Get = %q, %v", got, err)
				}
				if unreadable := errors.Is(err, device.ErrUnreadableKey); unreadable != c.replaced {
					t.Errorf("unreadable = %v", unreadable)
				}
				if !c.replaced {
					continue
				}
				ok(t, w.place.Set(map[string]string{saved.AIKey: next}))
				if d.values[saved.AIKey] != next {
					t.Errorf("the device has %q", d.values[saved.AIKey])
				}
				got, err = w.place.Get(saved.AIKey)
				ok(t, err)
				if got != next {
					t.Errorf("it is %q", got)
				}
			}
		})
	}
}
