// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/saved"
)

func ensureIDB(t *testing.T) {
	t.Helper()
	if !js.Global().Get("indexedDB").Truthy() {
		script, err := os.ReadFile("../../localdb/testdata/fake_indexeddb.js")
		if err != nil {
			t.Fatal(err)
		}
		js.Global().Call("eval", string(script))
		js.Global().Call("eval", `globalThis.BroadcastChannel = undefined;
			if (!globalThis.crypto?.subtle) globalThis.crypto = require("node:crypto").webcrypto;`)
	}
}

func idbKV(t *testing.T, fn string, args ...any) js.Value {
	t.Helper()
	promise := js.Global().Get("Function").New("args", `
return new Promise((resolve, reject) => {
  const req = indexedDB.open("cashflux-kv", 1);
  req.onerror = () => reject(req.error);
  req.onsuccess = () => {
    const db = req.result;
    const tx = db.transaction("kv", args[0]);
    const st = tx.objectStore("kv");
    let out;
    if (args[1] === "get") {
      const r = st.get(args[2]);
      r.onsuccess = () => { out = r.result; };
      r.onerror = () => reject(r.error);
    } else if (args[1] === "put") {
      st.put(args[3], args[2]);
    }
    tx.oncomplete = () => { db.close(); resolve(out); };
    tx.onabort = () => { db.close(); reject(tx.error || new Error("aborted")); };
  };
});`).Invoke(append([]any{fn}, args...))
	done := make(chan struct {
		val js.Value
		err error
	}, 1)
	ok := js.FuncOf(func(_ js.Value, a []js.Value) any {
		v := js.Undefined()
		if len(a) > 0 {
			v = a[0]
		}
		done <- struct {
			val js.Value
			err error
		}{val: v}
		return nil
	})
	bad := js.FuncOf(func(_ js.Value, a []js.Value) any {
		done <- struct {
			val js.Value
			err error
		}{err: errors.New("idb helper failed")}
		return nil
	})
	defer ok.Release()
	defer bad.Release()
	promise.Call("then", ok, bad)
	res := <-done
	if res.err != nil {
		t.Fatal(res.err)
	}
	return res.val
}

func rawGet(t *testing.T, key string) string {
	t.Helper()
	v := idbKV(t, "readonly", "get", key)
	if v.Type() != js.TypeString {
		t.Fatalf("rawGet(%q): not a string (%v)", key, v.Type())
	}
	return v.String()
}

func rawPut(t *testing.T, key, value string) {
	t.Helper()
	idbKV(t, "readwrite", "put", key, value)
}

func corruptTail(raw string) string {
	if len(raw) <= 12 {
		return "XXXXXXXXXXXX"
	}
	return raw[:len(raw)-12] + "XXXXXXXXXXXX"
}

func newKeeper(t *testing.T) (*appstate.App, *keep.Place, *keep.Keeper, *device.Device) {
	t.Helper()
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Store().Close() })
	place := keep.NewPlace(browserdisk.Disk{}, nil)
	keeper := keep.New(place, keep.Options{Log: state.Log(), Now: time.Now})
	here := device.New(state, device.Options{Drawer: place, Observers: []kernel.Observer{keeper}})
	return state, place, keeper, here
}

func addEvent(t *testing.T, ctx context.Context, state *appstate.App, keeper *keep.Keeper, name string) {
	t.Helper()
	at := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	if err := state.Store().PutEvent(domain.Event{ID: name, Name: name, Start: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	keeper.Committed(ctx, kernel.Receipt{Command: "events.add"})
}

// One test because browserstore owns one IndexedDB per process.
func TestKeeperRecoversAndIsolatesDamagedEncryptedRecords(t *testing.T) {
	ensureIDB(t)
	browserstore.Init()
	if err := browserstore.InitError(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Seed a real saved household with a checkpoint backup.
	state, _, keeper, here := newKeeper(t)
	if _, err := keeper.Open(ctx, here); err != nil {
		t.Fatalf("initial Open: %v", err)
	}
	addEvent(t, ctx, state, keeper, "rent")
	if err := keeper.Save(ctx); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	// A second save writes the previous dataset to checkpoint-backup.
	addEvent(t, ctx, state, keeper, "groceries")
	if err := keeper.Save(ctx); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	if _, _, err := browserstore.GetSecure(saved.BackupKey); err != nil {
		t.Fatalf("expected checkpoint-backup after second save: %v", err)
	}

	// 1. One record damaged (cashflux:dataset): ReopenSecure succeeds, Keeper.Open repairs from backup.
	damagedDataset := corruptTail(rawGet(t, saved.DatasetKey))
	rawPut(t, saved.DatasetKey, damagedDataset)
	if err := browserstore.ReopenSecure(); err != nil {
		t.Fatalf("ReopenSecure with one damaged record: %v", err)
	}
	repairedState, _, repairedKeeper, repairedHere := newKeeper(t)
	if _, err := repairedKeeper.Open(ctx, repairedHere); err != nil {
		t.Fatalf("Keeper.Open should repair from backup, got %v (status %+v)", err, repairedKeeper.Status())
	}
	if got := repairedKeeper.Status(); got.State != settings.SavingQuiet {
		t.Fatalf("after repair: status = %+v", got)
	}
	events, err := repairedState.Store().ListEvents()
	if err != nil {
		t.Fatal(err)
	}
	foundRent := false
	for _, ev := range events {
		if ev.Name == "rent" {
			foundRent = true
		}
	}
	if !foundRent {
		t.Fatalf("repaired household lost rent event from backup: %+v", events)
	}
	// Damaged bytes must be preserved in a quarantine/recovery copy.
	snap, err := browserstore.ReadSecureSnapshotContext(ctx, nil, []string{saved.RecoveryPrefix})
	if err != nil {
		t.Fatalf("read recovery copies: %v", err)
	}
	keptDamaged := false
	for _, v := range snap.Values {
		var rec saved.RecoveryCopy
		if json.Unmarshal([]byte(v), &rec) == nil && rec.ProtectedRecords[saved.DatasetKey] == damagedDataset {
			keptDamaged = true
		}
	}
	if !keptDamaged {
		t.Fatal("repair did not retain exact damaged record bytes in recovery copy")
	}

	// 2. Newer envelope version on cashflux:dataset -> TroubleNewer (not TroubleUnread).
	newerEnv := `{"format":"cashflux-atrest","version":999,"keyId":"AAAAAAAAAAAAAAAAAAAAAA==","keyVersion":1,"nonce":"AAAAAAAAAAAAAAAA","ciphertext":"AAAAAAAAAAAAAAAAAAAAAA=="}`
	origDataset := rawGet(t, saved.DatasetKey)
	restoredNewer := false
	t.Cleanup(func() {
		if !restoredNewer {
			rawPut(t, saved.DatasetKey, origDataset)
			_ = browserstore.ReopenSecure()
		}
	})
	rawPut(t, saved.DatasetKey, newerEnv)
	if err := browserstore.ReopenSecure(); !errors.Is(err, atrest.ErrNewer) {
		t.Fatalf("ReopenSecure with newer envelope = %v, want atrest.ErrNewer", err)
	}
	_, _, newerKeeper, newerHere := newKeeper(t)
	_, _ = newerKeeper.Open(ctx, newerHere)
	if got := newerKeeper.Status(); got.State != settings.SavingUnopened || got.Trouble != settings.TroubleNewer {
		t.Fatalf("newer envelope: status = %+v, want TroubleNewer", got)
	}
	if rawGet(t, saved.DatasetKey) != newerEnv {
		t.Fatal("newer envelope was overwritten")
	}
	rawPut(t, saved.DatasetKey, origDataset)
	restoredNewer = true

	// 3. All dataset records + backup damaged -> TroubleDamaged (not TroubleUnread), nothing overwritten.
	origGen := rawGet(t, saved.GenerationKey)
	origBackup := rawGet(t, saved.BackupKey)
	restoredDamaged := false
	t.Cleanup(func() {
		if !restoredDamaged {
			rawPut(t, saved.DatasetKey, origDataset)
			rawPut(t, saved.GenerationKey, origGen)
			rawPut(t, saved.BackupKey, origBackup)
			_ = browserstore.ReopenSecure()
		}
	})
	damagedLive := corruptTail(origDataset)
	damagedBackup := corruptTail(origBackup)
	rawPut(t, saved.DatasetKey, damagedLive)
	rawPut(t, saved.BackupKey, damagedBackup)
	if err := browserstore.ReopenSecure(); err != nil {
		t.Fatalf("ReopenSecure with all dataset records damaged: %v", err)
	}
	_, damagedPlace, damagedKeeper, damagedHere := newKeeper(t)
	_, _ = damagedKeeper.Open(ctx, damagedHere)
	if got := damagedKeeper.Status(); got.State != settings.SavingUnopened || got.Trouble != settings.TroubleDamaged {
		t.Fatalf("all damaged: status = %+v, want TroubleDamaged", got)
	}
	if rawGet(t, saved.DatasetKey) != damagedLive || rawGet(t, saved.BackupKey) != damagedBackup {
		t.Fatal("damaged records were overwritten")
	}
	rescue, err := damagedPlace.Rescue(ctx)
	var rescueCopy saved.RecoveryCopy
	if err != nil || json.Unmarshal(rescue, &rescueCopy) != nil || rescueCopy.ProtectedRecords[saved.DatasetKey] != damagedLive {
		t.Fatalf("Rescue failed or missing exact damaged bytes: err=%v", err)
	}

	// 4. Wrong key on backup (atrest.ErrKeyMismatch) -> whole-store error (TroubleUnread, never TroubleDamaged).
	foreignKey, err := keyring.NewWorkspaceKey()
	if err != nil {
		t.Fatal(err)
	}
	defer foreignKey.Destroy()
	env, err := atrest.SealRecord(foreignKey, keyring.LocalScope(""), "legacy-browser-profile", saved.BackupKey, []byte(`{"foreign":true}`))
	if err != nil {
		t.Fatal(err)
	}
	foreignRaw, err := env.Encode()
	if err != nil {
		t.Fatal(err)
	}
	rawPut(t, saved.BackupKey, string(foreignRaw))
	if err := browserstore.ReopenSecure(); err != nil {
		t.Fatalf("ReopenSecure before cold backup read: %v", err)
	}
	_, _, foreignKeeper, foreignHere := newKeeper(t)
	_, _ = foreignKeeper.Open(ctx, foreignHere)
	if got := foreignKeeper.Status(); got.State != settings.SavingUnopened || got.Trouble != settings.TroubleUnread {
		t.Fatalf("wrong key on backup: status = %+v, want TroubleUnread (not TroubleDamaged)", got)
	}
	rawPut(t, saved.DatasetKey, origDataset)
	rawPut(t, saved.GenerationKey, origGen)
	rawPut(t, saved.BackupKey, origBackup)
	_ = browserstore.ReopenSecure()
	restoredDamaged = true
}
