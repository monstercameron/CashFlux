// SPDX-License-Identifier: MIT

package lock_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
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

func TestUnreadableAIKeyRefusesPasscodeChangeWithProblemAIKey(t *testing.T) {
	s := empty()
	w := start(t, s)
	w.add("one")
	ok(t, w.keeper.Save(t.Context()))
	ok(t, w.set("", first))

	wrongEnv, err := plainly{}.Close([]byte("sk-1"), "other-passcode")
	ok(t, err)
	wrongRecord, err := aicred.Marshal(aicred.Credential{Version: 1, Provider: aicred.ProviderOpenAI, Envelope: string(wrongEnv), Remember: true})
	ok(t, err)
	emptyEnv, err := plainly{}.Close([]byte(""), first)
	ok(t, err)
	emptyRecord, err := aicred.Marshal(aicred.Credential{Version: 1, Provider: aicred.ProviderOpenAI, Envelope: string(emptyEnv), Remember: true})
	ok(t, err)

	for _, tc := range []struct {
		name string
		bad  string
	}{
		{"malformed json", "{"},
		{"empty decrypted value", string(emptyRecord)},
		{"wrong passcode", string(wrongRecord)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.values[saved.AIKey] = tc.bad
			refused(t, w.set(first, second), "", settings.ProblemAIKey)
			refused(t, w.RemoveLock(t.Context(), first), "", settings.ProblemAIKey)
			if s.passcode != first || s.values[saved.AIKey] != tc.bad {
				t.Fatalf("failed change altered passcode=%q or AI key", s.passcode)
			}
		})
	}

	// Reading the unreadable AI key (as Settings does) and clearing it unblocks changing and removing the passcode.
	if _, err := w.place.Get(saved.AIKey); !errors.Is(err, device.ErrUnreadableKey) {
		t.Fatalf("Place.Get(AIKey) = %v, want ErrUnreadableKey", err)
	}
	ok(t, w.place.Set(map[string]string{saved.AIKey: ""}))
	ok(t, w.set(first, second))
	ok(t, w.RemoveLock(t.Context(), second))
}

func TestParkedWorkspaceEnvelopeFollowsPasscodeChangeAndRemoval(t *testing.T) {
	const boatKey = saved.ParkedPrefix + "boat"
	const carKey = saved.ParkedPrefix + "car"
	s := empty()
	w := start(t, s)
	w.add("one")
	ok(t, w.keeper.Save(t.Context()))
	ok(t, w.set("", first))

	closedFirst, err := plainly{}.Close([]byte(`{"accounts":[{"id":"boat"}]}`), first)
	ok(t, err)
	boatRaw, err := json.Marshal(map[string]string{saved.DatasetKey: string(closedFirst), "cashflux:prefs": `{"theme":"light"}`})
	ok(t, err)
	carRaw, err := json.Marshal(map[string]string{saved.DatasetKey: `{"accounts":[{"id":"car"}]}`})
	ok(t, err)
	s.values[boatKey] = string(boatRaw)
	s.values[carKey] = string(carRaw)

	// Changing the passcode re-closes the parked early-version envelope under the new passcode.
	ok(t, w.set(first, second))
	var boat map[string]string
	ok(t, json.Unmarshal([]byte(s.values[boatKey]), &boat))
	if !cryptobox.IsEnvelope([]byte(boat[saved.DatasetKey])) {
		t.Fatalf("parked dataset not closed after change: %q", boat[saved.DatasetKey])
	}
	if _, err := (plainly{}).Open([]byte(boat[saved.DatasetKey]), first); err == nil {
		t.Fatal("old passcode still opens parked workspace")
	}
	plain, err := (plainly{}).Open([]byte(boat[saved.DatasetKey]), second)
	ok(t, err)
	if string(plain) != `{"accounts":[{"id":"boat"}]}` || boat["cashflux:prefs"] != `{"theme":"light"}` {
		t.Fatalf("parked workspace contents = %q, prefs=%q", plain, boat["cashflux:prefs"])
	}
	if s.values[carKey] != string(carRaw) {
		t.Fatal("modern parked workspace was altered")
	}

	// An unopenable parked envelope blocks a passcode change without altering anything.
	wrongClosed, err := plainly{}.Close([]byte(`{"accounts":[]}`), "other")
	ok(t, err)
	badBoat, err := json.Marshal(map[string]string{saved.DatasetKey: string(wrongClosed)})
	ok(t, err)
	s.values[boatKey] = string(badBoat)
	if err := w.set(second, first); !errors.Is(err, saved.ErrParked) {
		t.Fatalf("unopenable parked workspace err = %v, want ErrParked", err)
	}
	if s.passcode != second || s.values[boatKey] != string(badBoat) {
		t.Fatal("failed passcode change altered storage")
	}

	// Restoring a valid envelope and removing the lock opens the parked dataset.
	closedSecond, err := plainly{}.Close([]byte(`{"accounts":[{"id":"boat"}]}`), second)
	ok(t, err)
	boatSecond, err := json.Marshal(map[string]string{saved.DatasetKey: string(closedSecond)})
	ok(t, err)
	s.values[boatKey] = string(boatSecond)
	ok(t, w.RemoveLock(t.Context(), second))
	var opened map[string]string
	ok(t, json.Unmarshal([]byte(s.values[boatKey]), &opened))
	if opened[saved.DatasetKey] != `{"accounts":[{"id":"boat"}]}` {
		t.Fatalf("parked dataset after RemoveLock = %q", opened[saved.DatasetKey])
	}
}
