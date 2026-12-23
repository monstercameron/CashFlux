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
		{
			name: "newer envelope version",
			corrupt: func(_ *testing.T, _ string) string {
				return `{"format":"cashflux-atrest","version":999,"keyId":"AAAAAAAAAAAAAAAAAAAAAA==","keyVersion":1,"nonce":"AAAAAAAAAAAAAAAA","ciphertext":"AAAAAAAAAAAAAAAAAAAAAA=="}`
			},
			wantErr: atrest.ErrInvalidEnvelope,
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
				t.Fatalf("InitError = %v, want nil (per-record damage must not fail whole store)", err)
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
			keys := []string{"cashflux:dataset", "cashflux:dataset:gen", "cashflux:dataset:checkpoint-backup"}
			put(t, "cashflux:dataset", `{"accounts":[{"id":"a1"}]}`)
			put(t, "cashflux:dataset:gen", "gen-1")
			put(t, "cashflux:dataset:checkpoint-backup", `{"backup":true}`)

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
