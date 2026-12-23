// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserstore

import (
	"context"
	"encoding/json"
	"errors"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/keyring"
)

// reboot simulates a fresh page load against the same IndexedDB databases.
func reboot(t *testing.T) {
	t.Helper()
	Barrier()
	if secureKeys != nil {
		secureKeys.Lock()
	}
	if secureKeyStore != nil {
		secureKeyStore.Close()
	}
	if db.Truthy() {
		db.Call("close")
	}
	reset()
	Init()
}

func rawRead(t *testing.T, key string) string {
	t.Helper()
	raw, have, err := (idbRecords{}).Read(key)
	if err != nil || !have {
		t.Fatalf("rawRead(%q): have=%v err=%v", key, have, err)
	}
	return raw
}

func rawOverwrite(t *testing.T, key, value string) {
	t.Helper()
	old := rawRead(t, key)
	if err := (idbRecords{}).Replace(key, value, &old); err != nil {
		t.Fatalf("rawOverwrite(%q): %v", key, err)
	}
}

func truncateTail(raw string) string {
	if len(raw) <= 12 {
		return "XXXXXXXXXXXX"
	}
	return raw[:len(raw)-12] + "XXXXXXXXXXXX"
}

func flipCiphertext(t *testing.T, raw string) string {
	t.Helper()
	var env atrest.Envelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	env.Ciphertext[0] ^= 0xff
	out, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return string(out)
}

func TestIsolatableDamagedRecordList(t *testing.T) {
	isolatable := []string{
		"cashflux:dataset",
		"cashflux:dataset:head",
		"cashflux:dataset:checkpoint-backup",
		"cashflux:dataset:record:default:g1:0001",
		"cashflux:dataset:record:ws2:g2:batch",
	}
	for _, key := range isolatable {
		if !IsolatableDamagedRecord(key) {
			t.Errorf("IsolatableDamagedRecord(%q) = false, want true", key)
		}
	}
	wholeStore := []string{
		"cashflux:dataset:gen",
		"cashflux:dataset-owner",
		"cashflux:prefs",
		"cashflux:workspaces",
		"cashflux:active-lang",
		"cashflux:credvault",
		"cashflux:theme",
		"cashflux:sync-status",
		"cashflux:ws-data:other",
		"cashflux:dataset:recovery-source",
	}
	for _, key := range wholeStore {
		if IsolatableDamagedRecord(key) {
			t.Errorf("IsolatableDamagedRecord(%q) = true, want false (must fail whole store)", key)
		}
	}
}

func TestBootWithOneDamagedRecordIsolatesErrorAndPreservesBytes(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(t *testing.T, raw string) string
		wantErr error
	}{
		{
			name:    "truncated json envelope",
			corrupt: func(_ *testing.T, raw string) string { return truncateTail(raw) },
			wantErr: atrest.ErrInvalidStoredValue,
		},
		{
			name:    "corrupted ciphertext tag",
			corrupt: flipCiphertext,
			wantErr: keyring.ErrAuthenticationFailed,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			initFixture(t)
			put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
			put(t, "cashflux:dataset:gen", "gen-1")
			put(t, "cashflux:dataset:checkpoint-backup", `{"backup":true}`)
			put(t, "cashflux:theme", "dark")

			damaged := tc.corrupt(t, rawRead(t, "cashflux:dataset"))
			rawOverwrite(t, "cashflux:dataset", damaged)

			reboot(t)
			if err := InitError(); err != nil {
				t.Fatalf("InitError = %v, want nil (per-record household damage must not fail whole store)", err)
			}
			if Locked() {
				t.Fatal("Locked() = true, want false")
			}
			if got := GetString("cashflux:dataset:gen"); got != "gen-1" {
				t.Fatalf("intact record gen = %q, want gen-1", got)
			}
			if got := GetString("cashflux:theme"); got != "dark" {
				t.Fatalf("theme = %q, want dark", got)
			}
			if err := ReadError("cashflux:dataset"); !errors.Is(err, tc.wantErr) {
				t.Fatalf("ReadError(dataset) = %v, want %v", err, tc.wantErr)
			}
			func() {
				defer func() {
					r := recover()
					var recErr *RecordError
					if err, ok := r.(error); !ok || !errors.As(err, &recErr) {
						t.Fatalf("Get on damaged key recovered %v, want *RecordError", r)
					}
				}()
				Get("cashflux:dataset")
			}()
			if _, have, err := GetSecure("cashflux:dataset"); !have || !errors.Is(err, tc.wantErr) {
				t.Fatalf("GetSecure(dataset): have=%v err=%v, want %v", have, err, tc.wantErr)
			}
			snap, err := ReadSecureSnapshotContext(context.Background(), []string{"cashflux:dataset", "cashflux:dataset:gen", "cashflux:dataset:checkpoint-backup"}, nil)
			if err != nil {
				t.Fatalf("ReadSecureSnapshot: %v", err)
			}
			if !errors.Is(snap.Errors["cashflux:dataset"], tc.wantErr) {
				t.Fatalf("snap.Errors[dataset] = %v, want %v", snap.Errors["cashflux:dataset"], tc.wantErr)
			}
			if snap.Values["cashflux:dataset:checkpoint-backup"] != `{"backup":true}` {
				t.Fatalf("backup = %q, want intact backup", snap.Values["cashflux:dataset:checkpoint-backup"])
			}
			if got, ok := snap.EncodedRecord("cashflux:dataset"); !ok || got != damaged {
				t.Fatalf("EncodedRecord did not preserve exact damaged bytes")
			}
			if got := rawRead(t, "cashflux:dataset"); got != damaged {
				t.Fatalf("damaged record in IDB was altered")
			}
		})
	}
}

func TestBootWithAllRecordsAndBackupDamaged(t *testing.T) {
	for _, mode := range []string{"truncated", "ciphertext"} {
		t.Run(mode, func(t *testing.T) {
			initFixture(t)
			keys := []string{
				"cashflux:dataset",
				"cashflux:dataset:head",
				"cashflux:dataset:checkpoint-backup",
				"cashflux:dataset:record:default:g1:0001",
			}
			put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
			put(t, "cashflux:dataset:head", `{"generation":"g1"}`)
			put(t, "cashflux:dataset:gen", "g1")
			put(t, "cashflux:dataset:checkpoint-backup", `{"backup":true}`)
			put(t, "cashflux:dataset:record:default:g1:0001", `{"entry":1}`)

			damaged := map[string]string{}
			for _, k := range keys {
				raw := rawRead(t, k)
				if mode == "truncated" {
					damaged[k] = truncateTail(raw)
				} else {
					damaged[k] = flipCiphertext(t, raw)
				}
				rawOverwrite(t, k, damaged[k])
			}

			reboot(t)
			if err := InitError(); err != nil {
				t.Fatalf("InitError = %v, want nil", err)
			}
			if got := GetString("cashflux:dataset:gen"); got != "g1" {
				t.Fatalf("gen = %q, want g1", got)
			}
			snap, err := ReadSecureSnapshotContext(context.Background(), keys, nil)
			if err != nil {
				t.Fatalf("ReadSecureSnapshot: %v", err)
			}
			for _, k := range keys {
				if snap.Errors[k] == nil {
					t.Errorf("key %q missing from snap.Errors", k)
				}
				if got, ok := snap.EncodedRecord(k); !ok || got != damaged[k] {
					t.Errorf("EncodedRecord(%q) changed", k)
				}
				if got := rawRead(t, k); got != damaged[k] {
					t.Errorf("IDB bytes for %q changed", k)
				}
			}
		})
	}
}

func TestBootWithDamagedNonHouseholdRecordFailsWholeStore(t *testing.T) {
	keys := []struct {
		name  string
		key   string
		value string
	}{
		{name: "preferences", key: "cashflux:prefs", value: `{"theme":"light"}`},
		{name: "workspaces", key: "cashflux:workspaces", value: `{"activeId":"default","workspaces":[{"id":"default","name":"Default"}]}`},
		{name: "dataset generation", key: "cashflux:dataset:gen", value: "gen-1"},
	}
	for _, tc := range keys {
		for _, withPasscode := range []bool{false, true} {
			mode := "no-passcode"
			if withPasscode {
				mode = "with-passcode"
			}
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				initFixture(t)
				put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
				put(t, tc.key, tc.value)
				if withPasscode {
					if err := secureKeys.EnableAppLock("blue kite 7"); err != nil {
						t.Fatal(err)
					}
				}
				damaged := truncateTail(rawRead(t, tc.key))
				rawOverwrite(t, tc.key, damaged)
				if err := (idbRecords{}).Replace("cashflux:tx-filter", "plain-filter", nil); err != nil {
					t.Fatal(err)
				}

				reboot(t)
				if withPasscode {
					if !errors.Is(InitError(), atrest.ErrLocked) {
						t.Fatalf("InitError = %v, want ErrLocked", InitError())
					}
					err := UnlockSecure("blue kite 7")
					if err == nil || !errors.Is(err, atrest.ErrInvalidStoredValue) {
						t.Fatalf("UnlockSecure = %v, want ErrInvalidStoredValue", err)
					}
					if InitError() == nil {
						t.Fatal("InitError cleared after damaged non-household record; recovery page would not show")
					}
				} else {
					if !errors.Is(InitError(), atrest.ErrInvalidStoredValue) {
						t.Fatalf("InitError = %v, want ErrInvalidStoredValue (recovery page must show)", InitError())
					}
				}
				if !Locked() {
					t.Fatal("Locked() = false, want true")
				}
				if got := rawRead(t, "cashflux:tx-filter"); got != "plain-filter" {
					t.Fatalf("store wrote despite damaged %s: tx-filter=%q", tc.key, got)
				}
				if got := rawRead(t, tc.key); got != damaged {
					t.Fatalf("damaged %s bytes altered", tc.key)
				}
			})
		}
	}
}

func TestBootWithNewerEnvelopeVersionFailsWholeStoreAndWritesNothing(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		value string
	}{
		{name: "dataset", key: "cashflux:dataset", value: `{"accounts":[{"id":"a1"}]}`},
		{name: "preferences", key: "cashflux:prefs", value: `{"theme":"light"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			initFixture(t)
			put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
			put(t, "cashflux:dataset:checkpoint-backup", `{"backup":"older-version-copy"}`)
			if tc.key != "cashflux:dataset" {
				put(t, tc.key, tc.value)
			}
			newer := `{"format":"cashflux-atrest","version":999,"keyId":"AAAAAAAAAAAAAAAAAAAAAA==","keyVersion":1,"nonce":"AAAAAAAAAAAAAAAA","ciphertext":"AAAAAAAAAAAAAAAAAAAAAA=="}`
			rawOverwrite(t, tc.key, newer)
			if err := (idbRecords{}).Replace("cashflux:tx-filter", "plain-filter", nil); err != nil {
				t.Fatal(err)
			}

			reboot(t)
			if !errors.Is(InitError(), atrest.ErrUnsupportedEnvelopeVersion) {
				t.Fatalf("InitError = %v, want ErrUnsupportedEnvelopeVersion", InitError())
			}
			if !Locked() {
				t.Fatal("Locked() = false, want true")
			}
			if _, err := ReadSecureSnapshotContext(context.Background(), []string{"cashflux:dataset", "cashflux:dataset:checkpoint-backup", tc.key}, nil); !errors.Is(err, atrest.ErrUnsupportedEnvelopeVersion) {
				t.Fatalf("ReadSecureSnapshot = %v, want ErrUnsupportedEnvelopeVersion", err)
			}
			if got := rawRead(t, "cashflux:tx-filter"); got != "plain-filter" {
				t.Fatalf("store wrote on newer envelope version: tx-filter=%q", got)
			}
			if got := rawRead(t, tc.key); got != newer {
				t.Fatalf("newer-version %s bytes were altered", tc.key)
			}
		})
	}
}

func TestDamagedRecordCannotBeOverwrittenBeforeSnapshotRecovery(t *testing.T) {
	initFixture(t)
	put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
	put(t, "cashflux:dataset:gen", "gen-1")
	put(t, "cashflux:dataset:checkpoint-backup", `{"accounts":[{"id":"backup"}]}`)

	damaged := truncateTail(rawRead(t, "cashflux:dataset"))
	rawOverwrite(t, "cashflux:dataset", damaged)

	// Second open window: already booted before the damage occurred, so its
	// in-memory readErrors is empty and it still holds gen-1.
	if err := ReadError("cashflux:dataset"); err != nil {
		t.Fatalf("precondition: open window should have empty ReadError, got %v", err)
	}
	done := make(chan error, 1)
	SetSecure("cashflux:dataset", `{"overwrite":"open-window-setsecure"}`, func(err error) { done <- err })
	if err := waitResult(t, done); !errors.Is(err, atrest.ErrInvalidStoredValue) {
		t.Fatalf("open window SetSecure = %v, want ErrInvalidStoredValue", err)
	}
	SetSecureBatch(
		map[string]string{"cashflux:dataset": `{"overwrite":"open-window-gen-cas"}`, "cashflux:dataset:gen": "gen-2"},
		map[string]string{"cashflux:dataset:gen": "gen-1"},
		func(err error) { done <- err },
	)
	if err := waitResult(t, done); !errors.Is(err, atrest.ErrInvalidStoredValue) {
		t.Fatalf("open window gen-only SetSecureBatch = %v, want ErrInvalidStoredValue", err)
	}
	SetSecureBatch(
		map[string]string{"cashflux:dataset": `{"overwrite":"open-window-plain-cas"}`, "cashflux:dataset:gen": "gen-2"},
		map[string]string{"cashflux:dataset": `{"accounts":[{"id":"a1"}]}`, "cashflux:dataset:gen": "gen-1"},
		func(err error) { done <- err },
	)
	if err := waitResult(t, done); !errors.Is(err, atrest.ErrInvalidStoredValue) {
		t.Fatalf("open window plaintext-CAS SetSecureBatch = %v, want ErrInvalidStoredValue", err)
	}
	if got := rawRead(t, "cashflux:dataset"); got != damaged {
		t.Fatal("open window overwrote damaged dataset bytes")
	}
	if got, _, err := GetSecure("cashflux:dataset:gen"); err != nil || got != "gen-1" {
		t.Fatalf("open window advanced gen despite refused overwrite: gen=%q err=%v", got, err)
	}

	// Rebooted window: readErrors has cashflux:dataset isolated. Plain Set,
	// SetSecure, and SetSecureBatch must all refuse to overwrite before recovery.
	reboot(t)
	if err := InitError(); err != nil {
		t.Fatalf("InitError = %v, want nil", err)
	}
	Set("cashflux:dataset", `{"overwrite":"rebooted-set"}`)
	Barrier()
	if got := rawRead(t, "cashflux:dataset"); got != damaged {
		t.Fatal("Set overwrote damaged dataset bytes")
	}
	if err := ReadError("cashflux:dataset"); !errors.Is(err, atrest.ErrInvalidStoredValue) {
		t.Fatalf("ReadError cleared after refused Set: %v", err)
	}
	SetSecure("cashflux:dataset", `{"overwrite":"rebooted-setsecure"}`, func(err error) { done <- err })
	if err := waitResult(t, done); !errors.Is(err, atrest.ErrInvalidStoredValue) {
		t.Fatalf("rebooted SetSecure = %v, want ErrInvalidStoredValue", err)
	}
	SetSecureBatch(
		map[string]string{"cashflux:dataset": `{"overwrite":"rebooted-gen-cas"}`, "cashflux:dataset:gen": "gen-2"},
		map[string]string{"cashflux:dataset:gen": "gen-1"},
		func(err error) { done <- err },
	)
	if err := waitResult(t, done); !errors.Is(err, atrest.ErrInvalidStoredValue) {
		t.Fatalf("rebooted gen-only SetSecureBatch = %v, want ErrInvalidStoredValue", err)
	}
	if got := rawRead(t, "cashflux:dataset"); got != damaged {
		t.Fatal("rebooted window overwrote damaged dataset bytes")
	}
	if err := ReadError("cashflux:dataset"); !errors.Is(err, atrest.ErrInvalidStoredValue) {
		t.Fatalf("ReadError cleared before snapshot recovery: %v", err)
	}

	// Explicit snapshot recovery stores the exact damaged bytes alongside the
	// repaired checkpoint under ciphertext CAS, then clears readErrors.
	snap, err := ReadSecureSnapshotContext(context.Background(), []string{"cashflux:dataset", "cashflux:dataset:gen", "cashflux:dataset:checkpoint-backup"}, nil)
	if err != nil {
		t.Fatalf("ReadSecureSnapshot: %v", err)
	}
	rawDamaged, ok := snap.EncodedRecord("cashflux:dataset")
	if !ok || rawDamaged != damaged {
		t.Fatal("snapshot did not retain exact damaged bytes")
	}
	SetSecureSnapshotBatch(
		map[string]string{
			"cashflux:journal-recovery:keep-damaged": rawDamaged,
			"cashflux:dataset":                       snap.Values["cashflux:dataset:checkpoint-backup"],
			"cashflux:dataset:gen":                   "gen-repaired",
		},
		snap,
		[]string{"cashflux:dataset", "cashflux:dataset:gen"},
		func(err error) { done <- err },
	)
	if err := waitResult(t, done); err != nil {
		t.Fatalf("SetSecureSnapshotBatch recovery failed: %v", err)
	}
	if err := ReadError("cashflux:dataset"); err != nil {
		t.Fatalf("ReadError still set after recovery: %v", err)
	}
	if got := GetString("cashflux:dataset"); got != `{"accounts":[{"id":"backup"}]}` {
		t.Fatalf("repaired dataset = %q", got)
	}
	if kept, have, err := GetSecure("cashflux:journal-recovery:keep-damaged"); err != nil || !have || kept != damaged {
		t.Fatalf("retained damaged copy: have=%v err=%v match=%v", have, err, kept == damaged)
	}
}

func TestBootWithAppLockAndDamagedRecordUnlocksAndIsolatesDamage(t *testing.T) {
	initFixture(t)
	put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
	put(t, "cashflux:dataset:gen", "gen-1")
	put(t, "cashflux:dataset:checkpoint-backup", `{"backup":true}`)
	if err := secureKeys.EnableAppLock("blue kite 7"); err != nil {
		t.Fatal(err)
	}
	damaged := truncateTail(rawRead(t, "cashflux:dataset"))
	rawOverwrite(t, "cashflux:dataset", damaged)

	reboot(t)
	if !errors.Is(InitError(), atrest.ErrLocked) {
		t.Fatalf("InitError = %v, want ErrLocked", InitError())
	}
	if err := UnlockSecure("wrong passcode"); err == nil {
		t.Fatal("wrong passcode accepted")
	}
	if err := UnlockSecure("blue kite 7"); err != nil {
		t.Fatalf("UnlockSecure with right passcode failed: %v", err)
	}
	if err := InitError(); err != nil {
		t.Fatalf("InitError after unlock = %v", err)
	}
	if got := GetString("cashflux:dataset:gen"); got != "gen-1" {
		t.Fatalf("gen = %q, want gen-1", got)
	}
	if got, have, err := GetSecure("cashflux:dataset:checkpoint-backup"); err != nil || !have || got != `{"backup":true}` {
		t.Fatalf("backup = %q have=%v err=%v", got, have, err)
	}
	if _, have, err := GetSecure("cashflux:dataset"); !have || !errors.Is(err, atrest.ErrInvalidStoredValue) {
		t.Fatalf("GetSecure(dataset): have=%v err=%v", have, err)
	}
	if got := rawRead(t, "cashflux:dataset"); got != damaged {
		t.Fatal("damaged bytes altered during unlock")
	}
}

func TestBootWithWrongOrMissingKeyFailsWholeStore(t *testing.T) {
	t.Run("wrong workspace key mismatch writes nothing", func(t *testing.T) {
		initFixture(t)
		put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
		put(t, "cashflux:dataset:gen", "gen-1")

		foreignKey, err := keyring.NewWorkspaceKey()
		if err != nil {
			t.Fatal(err)
		}
		defer foreignKey.Destroy()
		env, err := atrest.SealRecord(foreignKey, secureScope, secureWorkspace, "cashflux:dataset", []byte(`{"foreign":true}`))
		if err != nil {
			t.Fatal(err)
		}
		foreignRaw, err := env.Encode()
		if err != nil {
			t.Fatal(err)
		}
		rawOverwrite(t, "cashflux:dataset", string(foreignRaw))
		// Place an unmigrated plaintext record to prove nothing is written when a key mismatch is found.
		if err := (idbRecords{}).Replace("cashflux:tx-filter", "plain-filter", nil); err != nil {
			t.Fatal(err)
		}

		reboot(t)
		if !errors.Is(InitError(), atrest.ErrKeyMismatch) {
			t.Fatalf("InitError = %v, want ErrKeyMismatch", InitError())
		}
		if !Locked() {
			t.Fatal("Locked() = false, want true")
		}
		if _, err := ReadSecureSnapshotContext(context.Background(), []string{"cashflux:dataset:gen"}, nil); !errors.Is(err, atrest.ErrKeyMismatch) {
			t.Fatalf("ReadSecureSnapshot = %v, want ErrKeyMismatch", err)
		}
		if got := rawRead(t, "cashflux:tx-filter"); got != "plain-filter" {
			t.Fatalf("store wrote during key mismatch: tx-filter=%q", got)
		}
		if got := rawRead(t, "cashflux:dataset"); got != string(foreignRaw) {
			t.Fatal("foreign ciphertext altered")
		}
	})

	t.Run("missing key metadata fails whole store", func(t *testing.T) {
		initFixture(t)
		put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
		before := rawRead(t, "cashflux:dataset")
		Barrier()
		secureKeys.Lock()
		secureKeyStore.Close()
		db.Call("close")
		// Delete the key database while leaving ciphertext in cashflux-kv.
		delReq := js.Global().Get("indexedDB").Call("deleteDatabase", keyDatabaseNameForTest())
		done := make(chan struct{})
		fn := js.FuncOf(func(js.Value, []js.Value) any { close(done); return nil })
		delReq.Set("onsuccess", fn)
		delReq.Set("onerror", fn)
		<-done
		fn.Release()

		reset()
		Init()
		if !errors.Is(InitError(), atrest.ErrRecoveryRequired) {
			t.Fatalf("InitError = %v, want ErrRecoveryRequired", InitError())
		}
		if got := rawRead(t, "cashflux:dataset"); got != before {
			t.Fatal("ciphertext altered when keys missing")
		}
	})

	t.Run("sensitive plaintext still sealed beside a damaged record", func(t *testing.T) {
		initFixture(t)
		put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
		damaged := truncateTail(rawRead(t, "cashflux:dataset"))
		rawOverwrite(t, "cashflux:dataset", damaged)
		if err := (idbRecords{}).Replace("cashflux:tx-filter", "secret-filter-value", nil); err != nil {
			t.Fatal(err)
		}

		reboot(t)
		if err := InitError(); err != nil {
			t.Fatalf("InitError = %v, want nil", err)
		}
		stored := rawRead(t, "cashflux:tx-filter")
		if !atrest.IsSealed(stored) || stored == "secret-filter-value" {
			t.Fatalf("sensitive record left unencrypted: %q", stored)
		}
		if got := GetString("cashflux:tx-filter"); got != "secret-filter-value" {
			t.Fatalf("migrated value = %q", got)
		}
		if got := rawRead(t, "cashflux:dataset"); got != damaged {
			t.Fatal("damaged dataset altered")
		}
	})
}
