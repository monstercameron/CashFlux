// SPDX-License-Identifier: MIT

package lock_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// has says that the page gets this AI key.
func (w *window) has(key string) {
	w.Helper()
	raw, err := w.place.Get(saved.AIKey)
	ok(w.T, err)
	record, err := aicred.Parse([]byte(raw))
	ok(w.T, err)
	if record.Key != key || record.Address != "https://ai.example/v1" {
		w.Errorf("the key is %+v", record)
	}
}

// remember keeps an AI key on the device, as internal/device does.
func (w *window) remember(key string) {
	w.Helper()
	raw, err := aicred.Marshal(aicred.Credential{Version: 1, Provider: aicred.ProviderOpenAI, Key: key, Remember: true, Address: "https://ai.example/v1"})
	ok(w.T, err)
	ok(w.T, w.place.Set(map[string]string{saved.AIKey: string(raw)}))
}

func TestTheAIKeyGoesWithThePasscode(t *testing.T) {
	s := empty()
	w := start(t, s)
	w.add("one")
	ok(t, w.keeper.Save(t.Context()))
	w.remember("sk-1")
	ok(t, w.set("", first))
	if record, err := aicred.Parse([]byte(s.values[saved.AIKey])); err != nil || record.Envelope == "" {
		t.Errorf("the change did not close the key: %+v, %v", record, err)
	}
	w.has("sk-1")
	ok(t, w.set(first, second))
	w.has("sk-1")

	ok(t, w.LockNow(t.Context()))
	if _, err := w.place.Get(saved.AIKey); !errors.Is(err, device.ErrLocked) {
		t.Errorf("Get while it is locked = %v", err)
	}
	ok(t, w.Unlock(t.Context(), second))
	w.has("sk-1")

	w.remember("sk-2") // under the passcode, without an envelope
	next := start(t, s)
	if _, err := next.place.Get(saved.AIKey); !errors.Is(err, device.ErrLocked) {
		t.Errorf("Get before it is opened = %v", err)
	}
	ok(t, next.Unlock(t.Context(), second))
	next.has("sk-2")
	ok(t, next.RemoveLock(t.Context(), second))
	next.has("sk-2")
	start(t, s).has("sk-2")
}

// An early version left the storage open and closed the key by itself.
func TestTheAIKeyOfAnEarlyVersion(t *testing.T) {
	s := empty()
	w := start(t, s)
	w.add("one")
	ok(t, w.keeper.Save(t.Context()))
	closed, err := plainly{}.Close([]byte("sk-1"), first)
	ok(t, err)
	record, err := aicred.Marshal(aicred.Credential{Version: 1, Provider: aicred.ProviderOpenAI, Envelope: string(closed), Remember: true, Address: "https://ai.example/v1"})
	ok(t, err)
	config, err := json.Marshal(applock.Config{}.WithPasscode(first, "s", 5, ""))
	ok(t, err)
	s.values[saved.LockKey], s.values[saved.AIKey] = string(config), string(record)

	next := start(t, s)
	if _, err := next.place.Get(saved.AIKey); !errors.Is(err, device.ErrLocked) {
		t.Errorf("Get before the passcode = %v", err)
	}
	ok(t, next.Unlock(t.Context(), first))
	next.has("sk-1")

	// Without the settings of the lock nobody asks, and the key is lost.
	delete(s.values, saved.LockKey)
	s.passcode = ""
	if _, err := start(t, s).place.Get(saved.AIKey); !errors.Is(err, device.ErrUnreadableKey) {
		t.Errorf("Get without a lock = %v", err)
	}
}
