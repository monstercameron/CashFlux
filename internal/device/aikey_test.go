// SPDX-License-Identifier: MIT

package device_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicred"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

const (
	keyRecord = "cashflux:cred:openai"
	openAI    = "https://api.openai.com/v1"
	another   = "https://ai.example/v1"
)

// again is the same device after the app was closed and opened.
func (f *fixture) again() *device.Device {
	return device.New(f.app, device.Options{Drawer: f.drawer, AI: f.ai})
}

// holds returns the names of the values on the device that contain a text.
func (f *fixture) holds(text string) []string {
	var out []string
	for name, value := range f.drawer.values {
		if strings.Contains(value, text) {
			out = append(out, name)
		}
	}
	return out
}

func recorded(t *testing.T, f *fixture) aicred.Credential {
	t.Helper()
	record, err := aicred.Parse([]byte(f.drawer.values[keyRecord]))
	ok(t, err)
	return record
}

// nothingKept checks that the key is nowhere on the device, and that AI is off the next time.
func nothingKept(t *testing.T, f *fixture) {
	t.Helper()
	if at := f.holds(rightKey); len(at) != 0 {
		t.Errorf("the key is in %v", at)
	}
	next := f.again()
	s := must(t, next.Service)
	noKeyModels := (s.Address == "" && slices.Equal(s.Models, ai.DefaultModelIDs)) || (s.Address != "" && len(s.Models) == 0)
	if s.Mode != settings.AIOff || s.KeyEnd != "" || s.Remembered || s.Untested || !noKeyModels {
		t.Errorf("the next time: %+v", s)
	}
	if to := must(t, next.Access); to != (device.Access{}) {
		t.Error("the next time something can be sent")
	}
}

func TestAKeyIsOnlyKeptWhenAskedFor(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	refused(t, f.RememberKey(ctx, true), "key: "+settings.ProblemNoKey)
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: another}))
	ok(t, f.SetAIMode(ctx, settings.AIKey))
	ok(t, f.SetModel(ctx, "large"))
	use := device.Access{Mode: settings.AIKey, Address: another, Key: rightKey, Model: "large"}
	if s := must(t, f.Service); s.Remembered || s.Mode != settings.AIKey || must(t, f.Access) != use {
		t.Errorf("this window cannot use the key: %+v", s)
	}
	nothingKept(t, f)

	ok(t, f.RememberKey(ctx, true))
	if at := f.holds(rightKey); len(at) != 1 || at[0] != keyRecord {
		t.Errorf("the key is in %v", at)
	}
	if record := recorded(t, f); record.Key != rightKey || record.Address != another || !record.Remember {
		t.Errorf("the record is for %s", record.Address)
	}
	next := f.again()
	if s := must(t, next.Service); !s.Remembered || s.Untested || must(t, next.Access) != use {
		t.Errorf("the next time: %+v", s)
	}

	ok(t, f.RememberKey(ctx, false))
	if must(t, f.Access) != use {
		t.Error("taking the choice back took the key from this window")
	}
	nothingKept(t, f)

	// Another key takes the place of the kept one, and is kept only when that was asked for again.
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Remember: true}))
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey}))
	nothingKept(t, f)

	for name, gone := range map[string]func() error{
		"removed": func() error { return f.RemoveKey(ctx) },
		"erased":  func() error { return failed(f.Erase(ctx, "household")) },
	} {
		for _, remember := range []bool{true, false} {
			ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Remember: remember}))
			ok(t, gone())
			if s := must(t, f.Service); s.KeyEnd != "" || s.Remembered || s.Mode != settings.AIOff {
				t.Errorf("%s: %+v", name, s)
			}
			nothingKept(t, f)
		}
	}
}

// Deleting everything takes the key from every window, whatever the window that did it saves next.
func TestAKeyIsGoneFromTheOtherWindows(t *testing.T) {
	for name, next := range map[string]func(*fixture) error{
		"nothing": func(*fixture) error { return nil },
		"another key": func(f *fixture) error {
			return f.SetKey(t.Context(), settings.KeyDraft{Key: rightKey, Address: another})
		},
		"a household": func(f *fixture) error { return failed(f.StartSample(t.Context())) },
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			ctx := t.Context()
			passing := time.Date(2026, 3, 14, 9, 0, 0, 0, time.UTC)
			f.app.SetClock(func() time.Time { passing = passing.Add(time.Second); return passing })
			other := f.again()
			ok(t, other.SetAIMode(ctx, settings.AIOff))
			ok(t, other.SetKey(ctx, settings.KeyDraft{Key: rightKey}))
			ok(t, other.SetAIMode(ctx, settings.AIKey))
			ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: another}))
			if must(t, other.Access).Key == "" || must(t, f.Service).KeyEnd == "" {
				t.Fatal("a key in one window took that of the other")
			}
			ok(t, failed(f.Erase(ctx, "household")))
			ok(t, next(f))
			if to := must(t, other.Access); to != (device.Access{}) {
				t.Error("the other window can still send something")
			}
			if s := must(t, other.Service); s.KeyEnd != "" || s.Mode != settings.AIOff {
				t.Errorf("the other window: %+v", s)
			}
			if own := must(t, f.Service).KeyEnd != ""; own != (name == "another key") {
				t.Error("this window has the wrong key")
			}
		})
	}
}

// The app from before the new interface keeps the key in the same record.
func TestTheChoiceOfTheFormerAppCounts(t *testing.T) {
	for name, c := range map[string]struct{ address, settings, shown, to string }{
		"OpenAI":               {address: openAI, settings: another, to: openAI},
		"another service":      {address: another, shown: another, to: another},
		"no address":           {settings: another, shown: another, to: another},
		"no address, standard": {to: openAI},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			ctx := t.Context()
			set := f.app.Settings()
			set.OpenAIBaseURL = c.settings
			ok(t, f.app.PutSettings(set))
			record, err := aicred.New(rightKey, "", true)
			ok(t, err)
			record.Address = c.address
			raw, err := aicred.Marshal(record)
			ok(t, err)
			f.drawer.values[keyRecord] = string(raw)
			if s := must(t, f.Service); !s.Remembered || s.KeyEnd != "1234" || !s.Untested || s.Mode != settings.AIOff || s.Address != c.shown {
				t.Errorf("service %+v", s)
			}
			if must(t, f.Access) != (device.Access{}) || f.ai.requests != 0 {
				t.Error("nobody has turned AI on here")
			}
			ok(t, f.SetAIMode(ctx, settings.AIKey))
			if f.ai.address != c.to || must(t, f.Access).Address != c.to || recorded(t, f).Address != c.to {
				t.Errorf("the key went to %s", f.ai.address)
			}

			// Another address in the household's settings changes nothing any more.
			set.OpenAIBaseURL = "https://other.example/v1"
			ok(t, f.app.PutSettings(set))
			if to := must(t, f.again().Access); to.Address != c.to || to.Key != rightKey {
				t.Errorf("the key would go to %s", to.Address)
			}
		})
	}
}

// A key goes to no other address than its own: when the former app has saved one for another service, AI
// is off until somebody turns it on for that one.
func TestAKeyKeepsItsAddress(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Remember: true}))
	ok(t, f.SetAIMode(ctx, settings.AIKey))
	record := recorded(t, f)
	record.Address = another
	raw, err := aicred.Marshal(record)
	ok(t, err)
	f.drawer.values[keyRecord] = string(raw)
	if s := must(t, f.Service); s.Mode != settings.AIOff || !s.Untested || s.Address != another || s.Model != "" || must(t, f.Access) != (device.Access{}) {
		t.Errorf("service %+v", s)
	}
}

// A trial version wrote the key beside the other answers. It is not used, and gone with the next write.
func TestAKeyOutsideItsRecordIsNotUsed(t *testing.T) {
	f := home(t)
	const state = "cashflux:device-state"
	f.drawer.values[state] = `{"ai":{"mode":"key","key":"` + rightKey + `","model":"small","models":["small"]}}`
	if s := must(t, f.Service); s.Mode != settings.AIOff || s.KeyEnd != "" || must(t, f.Access) != (device.Access{}) {
		t.Errorf("service %+v", s)
	}
	ok(t, f.Handed(t.Context(), must(t, with(f.Backup, "")).ID))
	nothingKept(t, f)
	if !json.Valid([]byte(f.drawer.values[state])) {
		t.Error("the rest is damaged")
	}
}

// A kept key that does not open counts as none, so that nobody is stuck with it. It stays until somebody
// enters another one or removes it.
func TestAKeptKeyThatDoesNotOpen(t *testing.T) {
	locked, err := aicred.New("", "an envelope", true)
	ok(t, err)
	envelope, err := aicred.Marshal(locked)
	ok(t, err)
	for name, c := range map[string]struct {
		value string
		fails error
	}{
		"damaged":        {value: "{"},
		"in an envelope": {value: string(envelope)},
		"of the Drawer":  {value: "x", fails: fmt.Errorf("wrong passcode: %w", device.ErrUnreadableKey)},
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			ctx := t.Context()
			broken := func() { f.drawer.values[keyRecord], f.drawer.keyFails = c.value, c.fails }
			broken()
			if s := must(t, f.Service); s.KeyEnd != "" || s.Remembered || s.Mode != settings.AIOff || must(t, f.Access) != (device.Access{}) {
				t.Errorf("service %+v", s)
			}
			refused(t, f.SetAIMode(ctx, settings.AIKey), "mode: "+settings.ProblemNoKey)
			refused(t, f.RememberKey(ctx, true), "key: "+settings.ProblemNoKey)
			ok(t, f.SetAIMode(ctx, settings.AIOff))
			if f.drawer.values[keyRecord] != c.value {
				t.Error("a command about something else removed the record")
			}
			ok(t, f.RemoveKey(ctx))
			nothingKept(t, f)
			for _, remember := range []bool{true, false} {
				broken()
				ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Remember: remember}))
				if s := must(t, f.Service); s.KeyEnd != "1234" || s.Remembered != remember || remember != (len(f.holds(rightKey)) == 1) || f.drawer.values[keyRecord] == c.value {
					t.Errorf("remember %v: %+v", remember, s)
				}
				ok(t, f.RemoveKey(ctx))
			}
		})
	}
}

// While the device is locked nobody can say whether there is a key, so nothing is answered and nothing is
// changed.
func TestTheKeyOfALockedDevice(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Remember: true}))
	before := fmt.Sprint(f.drawer.values)
	f.drawer.keyFails = fmt.Errorf("closed: %w", device.ErrLocked)
	for name, err := range map[string]error{
		"service": failed(f.Service(ctx)), "access": failed(f.Access(ctx)), "ask": failed(f.Ask(ctx, "q")), "mode": f.SetAIMode(ctx, settings.AIOff), "model": f.SetModel(ctx, "large"),
		"key": f.SetKey(ctx, settings.KeyDraft{Key: rightKey}), "remember": f.RememberKey(ctx, false), "remove": f.RemoveKey(ctx),
	} {
		if !errors.Is(err, device.ErrLocked) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if fmt.Sprint(f.drawer.values) != before {
		t.Error("something changed")
	}
}

// Opening a backup or a copy changes neither a kept key nor where it goes, and saving that fails leaves
// this window as it was.
func TestAKeyStaysWhenAHouseholdIsOpened(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	file := must(t, with(f.Backup, ""))
	ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: another, Remember: true}))
	ok(t, f.SetAIMode(ctx, settings.AIKey))
	before, use := f.drawer.values[keyRecord], must(t, f.Access)
	must(t, with(f.Accept, f.read(t, file.Data, "").ID))
	kept := must(t, f.StartSample)
	must(t, with(f.GoBack, kept.ID))
	if f.drawer.values[keyRecord] != before || must(t, f.Access) != use {
		t.Error("the key or its address changed")
	}
	f.drawer.fails = errors.New("broken")
	if err := f.RememberKey(ctx, false); !errors.Is(err, f.drawer.fails) || !must(t, f.Service).Remembered {
		t.Errorf("got %v", err)
	}
}

// accountSession is a Sync stub that tracks sign-in state and refuses a second SignOut once signed out.
type accountSession struct {
	settings.Sync
	signedIn bool
	signOuts int
}

func (a *accountSession) SyncStatus(context.Context) (settings.SyncStatus, error) {
	if !a.signedIn {
		return settings.SyncStatus{State: settings.SyncOff}, nil
	}
	return settings.SyncStatus{Account: "ana", Server: "https://home.example", State: settings.SyncDone}, nil
}

func (a *accountSession) SignOut(context.Context) (settings.Exit, error) {
	if !a.signedIn {
		return settings.Exit{}, errors.New("not signed in")
	}
	a.signedIn = false
	a.signOuts++
	return settings.Exit{Deleted: true, Told: true}, nil
}

// Signing out removes both remembered and session-only keys (across open windows too),
// and restoring a backup carrying an AI key never brings one onto this device.
func TestSignOutAndRestoredBackupNeverLeaveOrBringAKey(t *testing.T) {
	ctx := t.Context()

	for _, remember := range []bool{true, false} {
		t.Run(fmt.Sprintf("sign-out/remember=%v", remember), func(t *testing.T) {
			f, server := synced(t)
			f.Device = device.New(f.app, device.Options{
				Drawer:    f.drawer,
				Observers: []kernel.Observer{f.told},
				Sync:      server,
				AI:        f.ai,
			})
			passing := time.Date(2026, 3, 14, 9, 0, 0, 0, time.UTC)
			f.app.SetClock(func() time.Time { passing = passing.Add(time.Second); return passing })

			other := device.New(f.app, device.Options{Drawer: f.drawer, Sync: server, AI: f.ai})
			ok(t, other.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: another}))
			ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: another, Remember: remember}))
			ok(t, f.SetAIMode(ctx, settings.AIKey))

			ok(t, second(f.SignOut(ctx)))
			if s := must(t, f.Service); s.KeyEnd != "" || s.Remembered || s.Mode != settings.AIOff {
				t.Errorf("this window after sign-out: %+v", s)
			}
			if to := must(t, f.Access); to != (device.Access{}) {
				t.Errorf("this window can still send after sign-out: %+v", to)
			}
			if s := must(t, other.Service); s.KeyEnd != "" || s.Remembered || s.Mode != settings.AIOff {
				t.Errorf("other window after sign-out: %+v", s)
			}
			if to := must(t, other.Access); to != (device.Access{}) {
				t.Errorf("other window can still send after sign-out: %+v", to)
			}
			nothingKept(t, f)
		})
	}

	t.Run("sign-out-unreadable-key", func(t *testing.T) {
		f, server := synced(t)
		f.Device = device.New(f.app, device.Options{Drawer: f.drawer, Sync: server, AI: f.ai})
		f.drawer.values[keyRecord] = "{"
		ok(t, second(f.SignOut(ctx)))
		if _, left := f.drawer.values[keyRecord]; left {
			t.Fatal("sign-out left unreadable key record behind")
		}
	})

	t.Run("sign-out-locked-refused", func(t *testing.T) {
		f := home(t)
		server := &accountSession{signedIn: true}
		f.Device = device.New(f.app, device.Options{Drawer: f.drawer, Sync: server, AI: f.ai})
		ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Remember: true}))
		before := fmt.Sprint(f.drawer.values)
		f.drawer.keyFails = fmt.Errorf("closed: %w", device.ErrLocked)
		if _, err := f.SignOut(ctx); !errors.Is(err, device.ErrLocked) {
			t.Fatalf("SignOut while locked = %v, want ErrLocked", err)
		}
		if !server.signedIn || server.signOuts != 0 {
			t.Fatalf("locked SignOut signed out of sync: signedIn=%v signOuts=%d", server.signedIn, server.signOuts)
		}
		if fmt.Sprint(f.drawer.values) != before {
			t.Fatal("locked SignOut modified drawer")
		}
	})

	for _, remember := range []bool{true, false} {
		t.Run(fmt.Sprintf("sign-out-failed-save-retry/remember=%v", remember), func(t *testing.T) {
			f := home(t)
			server := &accountSession{signedIn: true}
			f.Device = device.New(f.app, device.Options{Drawer: f.drawer, Sync: server, AI: f.ai})
			ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Address: another, Remember: remember}))
			ok(t, f.SetAIMode(ctx, settings.AIKey))

			f.drawer.fails = errors.New("save failed")
			if _, err := f.SignOut(ctx); !errors.Is(err, f.drawer.fails) {
				t.Fatalf("first SignOut = %v, want %v", err, f.drawer.fails)
			}
			if server.signedIn || server.signOuts != 1 {
				t.Fatalf("expected sync sign-out to have succeeded once: signedIn=%v signOuts=%d", server.signedIn, server.signOuts)
			}

			// Second SignOut must still remove the key even though there is no sync account any more.
			f.drawer.fails = nil
			ok(t, second(f.SignOut(ctx)))
			if server.signOuts != 1 {
				t.Fatalf("second SignOut called Sync.SignOut again: signOuts=%d", server.signOuts)
			}
			if s := must(t, f.Service); s.KeyEnd != "" || s.Remembered || s.Mode != settings.AIOff {
				t.Errorf("after retry SignOut: %+v", s)
			}
			if to := must(t, f.Access); to != (device.Access{}) {
				t.Errorf("after retry SignOut access = %+v", to)
			}
			nothingKept(t, f)
		})
	}

	t.Run("restored-backup-never-brings-key", func(t *testing.T) {
		const backupKey = "sk-from-backup-9876"
		cred, err := aicred.New(backupKey, "", true)
		ok(t, err)
		cred.Address = another
		rawCred, err := aicred.Marshal(cred)
		ok(t, err)

		ds := store.EmptyDataset()
		ds.Settings.OpenAIKey = backupKey
		ds.Settings.OpenAIBaseURL = another
		ds.KV = map[string]string{keyRecord: string(rawCred)}
		ds.SettingsKV = map[string]string{keyRecord: string(rawCred)}
		rawDS, err := store.Export(ds)
		ok(t, err)

		envRaw, err := backup.MarshalEnvelope(backup.Envelope{
			SchemaVersion: backup.EnvelopeSchemaVersion,
			Datasets:      []string{string(rawDS)},
		})
		ok(t, err)

		for name, fileBytes := range map[string][]byte{
			"household-json":  rawDS,
			"backup-envelope": envRaw,
		} {
			t.Run(name, func(t *testing.T) {
				f := home(t)
				// home() seeds a legacy OpenAIKey in app settings; clear it so this device starts with no key.
				set := f.app.Settings()
				set.OpenAIKey, set.OpenAIBaseURL = "", ""
				ok(t, f.app.PutSettings(set))

				must(t, with(f.Accept, f.read(t, fileBytes, "").ID))
				if at := f.holds(backupKey); len(at) != 0 {
					t.Errorf("restored %s wrote key into drawer %v", name, at)
				}
				if got := f.app.Settings().OpenAIKey; got != "" {
					t.Errorf("restored %s brought OpenAIKey %q into settings", name, got)
				}
				if raw, has := f.app.GetSettingKV(keyRecord); has || raw != "" {
					t.Errorf("restored %s brought %s into SettingsKV", name, keyRecord)
				}
				if s := must(t, f.Service); s.KeyEnd != "" || s.Remembered || s.Mode != settings.AIOff {
					t.Errorf("restored %s service: %+v", name, s)
				}
				if to := must(t, f.Access); to != (device.Access{}) {
					t.Errorf("restored %s access: %+v", name, to)
				}
				next := f.again()
				if s := must(t, next.Service); s.KeyEnd != "" || s.Remembered || s.Mode != settings.AIOff {
					t.Errorf("restored %s next open: %+v", name, s)
				}
			})
		}
	})
}

// second is the error of a call that also answers something.
func second[T any](_ T, err error) error { return err }
