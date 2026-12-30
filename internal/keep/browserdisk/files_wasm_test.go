// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
)

func ensureFilesEnv(t *testing.T) {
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
	browserstore.Init()
	runIDB(t, "cashflux-kv", "kv", "readwrite", "clear", "", nil)
	clearArtifactsIfPresent(t)
	if err := browserstore.ReopenSecure(); err != nil {
		t.Fatalf("ReopenSecure: %v", err)
	}
	if err := browserstore.InitError(); err != nil {
		t.Fatalf("browserstore.InitError: %v", err)
	}
}

func clearArtifactsIfPresent(t *testing.T) {
	t.Helper()
	disk, err := artifactstore.OpenBrowserDisk()
	if err != nil {
		return
	}
	disk.Close()
	runIDB(t, "cashflux", "artifacts", "readwrite", "clear", "", nil)
}

func openWebStack(t *testing.T, withFiles bool) (*appstate.App, *keep.Keeper, *artifactstore.Files, *apphost.Host) {
	t.Helper()
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	var kept *artifactstore.Files
	var files kernel.Files
	if withFiles {
		kept, err = browserdisk.OpenFiles(state.ClockNow)
		if err != nil {
			t.Fatal(err)
		}
		files = kept
		t.Cleanup(func() {
			if bd, ok := kept.Disk.(*artifactstore.BrowserDisk); ok {
				bd.Close()
			}
		})
	}
	place := keep.NewPlace(browserdisk.Disk{}, nil)
	keeper := keep.New(place, keep.Options{Log: state.Log()})
	here := device.New(state, device.Options{Drawer: place, Observers: []kernel.Observer{keeper}})
	host, err := apphost.New(state, apphost.Options{
		Observers: []kernel.Observer{keeper},
		Files:     files,
		Save:      keeper.Save,
		Settings:  here,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keeper.Open(t.Context(), here); err != nil {
		t.Fatalf("keeper.Open: %v", err)
	}
	return state, keeper, kept, host
}

func runIDB(t *testing.T, dbName, storeName, mode, op, key string, val any) js.Value {
	t.Helper()
	promise := js.Global().Get("Function").New("dbName", "storeName", "mode", "op", "key", "val", `
return new Promise((resolve, reject) => {
  const req = indexedDB.open(dbName, 1);
  req.onerror = () => reject(req.error);
  req.onsuccess = () => {
    const db = req.result;
    const tx = db.transaction(storeName, mode);
    const st = tx.objectStore(storeName);
    let out;
    if (op === "get") {
      const r = st.get(key);
      r.onsuccess = () => { out = r.result; };
      r.onerror = () => reject(r.error);
    } else if (op === "put") {
      st.put(val, key);
    } else if (op === "clear") {
      st.clear();
    }
    tx.oncomplete = () => { db.close(); resolve(out); };
    tx.onabort = () => { db.close(); reject(tx.error || new Error("aborted")); };
  };
});`).Invoke(dbName, storeName, mode, op, key, val)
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
		}{err: errors.New("idb op failed")}
		return nil
	})
	defer ok.Release()
	defer bad.Release()
	promise.Call("then", ok, bad)
	res := <-done
	if res.err != nil {
		t.Fatalf("runIDB(%s/%s %s %s): %v", dbName, storeName, op, key, res.err)
	}
	return res.val
}

func hasProblem(err error, codes ...string) bool {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return false
	}
	for _, p := range invalid.Problems {
		for _, want := range codes {
			if p.Code == want {
				return true
			}
		}
	}
	return false
}

func samplePDF(body string) []byte {
	return []byte("%PDF-1.4\n1 0 obj\n(" + body + ")\nendobj\n%%EOF\n")
}

func TestOpenFilesSurvivesReloadAndPasscodeLock(t *testing.T) {
	ensureFilesEnv(t)
	state1, _, kept1, host1 := openWebStack(t, true)
	if err := state1.PutMember(domain.Member{ID: "m1", Name: "Owner", Role: "owner"}); err != nil {
		t.Fatal(err)
	}

	pdfBytes := samplePDF("electric bill november")
	if _, err := host1.Artifacts.Add(t.Context(), artifacts.Draft{
		FileID: "file-reload-1",
		Upload: artifacts.Upload{Name: "electric.pdf", MIME: "application/pdf", Data: pdfBytes},
	}); err != nil {
		t.Fatalf("Artifacts.Add: %v", err)
	}

	// Raw IndexedDB record is encrypted with LocalArtifactCipher and hides plaintext.
	raw := runIDB(t, "cashflux", "artifacts", "readonly", "get", "file-reload-1", nil)
	if raw.Get("mime").String() != artifactstore.EncryptedMIME {
		t.Fatalf("raw mime = %q, want %q", raw.Get("mime").String(), artifactstore.EncryptedMIME)
	}
	rawBytes := make([]byte, raw.Get("data").Get("byteLength").Int())
	js.CopyBytesToGo(rawBytes, raw.Get("data"))
	if bytes.Contains(rawBytes, []byte("electric bill november")) {
		t.Fatal("file contents stored unencrypted in IndexedDB")
	}

	// Simulate reload: close browser disk, reopen browserstore, rebuild appstate + apphost.
	if bd, ok := kept1.Disk.(*artifactstore.BrowserDisk); ok {
		bd.Close()
	}
	if err := browserstore.ReopenSecure(); err != nil {
		t.Fatalf("ReopenSecure: %v", err)
	}
	_, _, kept2, host2 := openWebStack(t, true)

	page, err := host2.Artifacts.Page(t.Context(), artifacts.View{})
	if err != nil {
		t.Fatalf("Page after reload: %v", err)
	}
	if page.Opening.Files != 1 || page.Opening.Broken != 0 || page.Opening.Closed {
		t.Fatalf("Opening after reload = %+v, want 1 healthy file", page.Opening)
	}
	got, err := host2.Artifacts.Contents(t.Context(), "file-reload-1")
	if err != nil {
		t.Fatalf("Contents after reload: %v", err)
	}
	if !bytes.Equal(got.Data, pdfBytes) {
		t.Fatalf("Contents data mismatch after reload")
	}

	// Remove the file, then undo: its encrypted contents stay on the device and open again.
	removed, err := host2.Artifacts.Remove(t.Context(), []string{"file-reload-1"})
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := host2.Kernel.Undo(t.Context(), removed); err != nil {
		t.Fatalf("Undo Remove: %v", err)
	}
	gotAfterUndo, err := host2.Artifacts.Contents(t.Context(), "file-reload-1")
	if err != nil || !bytes.Equal(gotAfterUndo.Data, pdfBytes) {
		t.Fatalf("Contents after Remove+Undo = %v", err)
	}

	// With app lock active, reading while locked returns atrest.ErrLocked (not ErrDamaged),
	// and unlocking restores access.
	lockDone := make(chan error, 1)
	browserstore.EnableAppLockSecure("cashflux77", func(err error) { lockDone <- err })
	if err := <-lockDone; err != nil {
		t.Fatalf("EnableAppLockSecure: %v", err)
	}
	t.Cleanup(func() {
		_ = browserstore.UnlockSecure("cashflux77")
		done := make(chan error, 1)
		browserstore.DisableAppLockSecure(func(err error) { done <- err })
		<-done
	})
	locked := make(chan struct{})
	browserstore.LockSecureThen(func() { close(locked) })
	<-locked
	if _, err := kept2.Get(t.Context(), "file-reload-1"); !errors.Is(err, atrest.ErrLocked) || errors.Is(err, kernel.ErrDamaged) {
		t.Fatalf("Get while locked = %v, want atrest.ErrLocked", err)
	}
	if err := browserstore.UnlockSecure("cashflux77"); err != nil {
		t.Fatalf("UnlockSecure: %v", err)
	}
	got2, err := host2.Artifacts.Contents(t.Context(), "file-reload-1")
	if err != nil || !bytes.Equal(got2.Data, pdfBytes) {
		t.Fatalf("Contents after unlock = %v", err)
	}
}

func TestOpenFilesStorageFullRefusesWithoutAddingRecord(t *testing.T) {
	ensureFilesEnv(t)
	_, _, _, host := openWebStack(t, true)

	js.Global().Get("__fakeIDB").Call("failNextWrite", "QuotaExceededError")
	_, err := host.Artifacts.Add(t.Context(), artifacts.Draft{
		FileID: "file-full-1",
		Upload: artifacts.Upload{Name: "huge.pdf", MIME: "application/pdf", Data: samplePDF("big statement")},
	})
	if !hasProblem(err, artifacts.ProblemNoRoom, artifacts.ProblemNoRoomFor) {
		t.Fatalf("Add on full storage = %v, want ProblemNoRoom/ProblemNoRoomFor", err)
	}
	page, err := host.Artifacts.Page(t.Context(), artifacts.View{})
	if err != nil || page.Opening.Files != 0 {
		t.Fatalf("household kept record after full storage: opening=%+v err=%v", page.Opening, err)
	}
}

func TestOpenFilesStorageGone(t *testing.T) {
	ensureFilesEnv(t)

	t.Run("unavailable at boot leaves host with nil Files and ErrNoFiles", func(t *testing.T) {
		js.Global().Get("__fakeIDB").Call("failNextOpen", "UnknownError")
		if _, err := browserdisk.OpenFiles(time.Now); err == nil {
			t.Fatal("OpenFiles succeeded when IndexedDB open failed")
		}
		_, _, _, host := openWebStack(t, false)
		page, err := host.Artifacts.Page(t.Context(), artifacts.View{})
		if err != nil || !page.Opening.Closed {
			t.Fatalf("Page without Files: opening=%+v err=%v, want Closed=true", page.Opening, err)
		}
		if _, err := host.Artifacts.Add(t.Context(), artifacts.Draft{
			FileID: "file-nofiles",
			Upload: artifacts.Upload{Name: "doc.pdf", MIME: "application/pdf", Data: samplePDF("nope")},
		}); !errors.Is(err, kernel.ErrNoFiles) {
			t.Fatalf("Add without Files = %v, want ErrNoFiles", err)
		}
	})

	t.Run("cleared artifacts store after reload shows Missing", func(t *testing.T) {
		ensureFilesEnv(t)
		state1, keeper1, kept1, host1 := openWebStack(t, true)
		if _, err := host1.Artifacts.Add(t.Context(), artifacts.Draft{
			FileID: "file-evicted",
			Upload: artifacts.Upload{Name: "tax.pdf", MIME: "application/pdf", Data: samplePDF("tax return")},
		}); err != nil {
			t.Fatal(err)
		}
		// The app's own work notes that the file is here, so that it counts as lost afterwards.
		if noted, err := device.New(state1, device.Options{Files: kept1}).TendFiles(t.Context()); !noted || err != nil {
			t.Fatalf("TendFiles = %v, %v", noted, err)
		}
		if err := keeper1.Save(t.Context()); err != nil {
			t.Fatal(err)
		}
		if bd, ok := kept1.Disk.(*artifactstore.BrowserDisk); ok {
			bd.Close()
		}
		runIDB(t, "cashflux", "artifacts", "readwrite", "clear", "", nil)
		if err := browserstore.ReopenSecure(); err != nil {
			t.Fatal(err)
		}
		_, _, _, host2 := openWebStack(t, true)
		page, err := host2.Artifacts.Page(t.Context(), artifacts.View{})
		if err != nil {
			t.Fatal(err)
		}
		if page.Opening.Files != 1 || page.Opening.Broken != 1 || page.Groups[0].Rows[0].State != artifacts.Missing {
			t.Fatalf("Page after store cleared = opening:%+v groups:%+v, want Missing", page.Opening, page.Groups)
		}
		_, err = host2.Artifacts.Contents(t.Context(), "file-evicted")
		if !hasProblem(err, artifacts.ProblemMissing) {
			t.Fatalf("Contents after clear = %v, want ProblemMissing", err)
		}
	})

	t.Run("closed disk while open reports Closed and ErrNoFiles", func(t *testing.T) {
		ensureFilesEnv(t)
		_, _, kept, host := openWebStack(t, true)
		if _, err := host.Artifacts.Add(t.Context(), artifacts.Draft{
			FileID: "file-closed-live",
			Upload: artifacts.Upload{Name: "lease.pdf", MIME: "application/pdf", Data: samplePDF("lease")},
		}); err != nil {
			t.Fatal(err)
		}
		if bd, ok := kept.Disk.(*artifactstore.BrowserDisk); ok {
			bd.Close()
		}
		page, err := host.Artifacts.Page(t.Context(), artifacts.View{})
		if err != nil || !page.Opening.Closed || page.Groups[0].Rows[0].State != artifacts.Unknown {
			t.Fatalf("Page on closed disk = opening:%+v groups:%+v err=%v, want Closed/Unknown", page.Opening, page.Groups, err)
		}
		if _, err := host.Artifacts.Contents(t.Context(), "file-closed-live"); !errors.Is(err, kernel.ErrNoFiles) {
			t.Fatalf("Contents on closed disk = %v, want ErrNoFiles", err)
		}
	})
}

func TestOpenFilesDamagedFileAndNamedElsewhere(t *testing.T) {
	ensureFilesEnv(t)
	_, _, kept1, host1 := openWebStack(t, true)
	goodBytes := samplePDF("healthy receipt")
	badBytes := samplePDF("damaged receipt")
	if _, err := host1.Artifacts.Add(t.Context(), artifacts.Draft{
		FileID: "file-good-1",
		Upload: artifacts.Upload{Name: "good.pdf", MIME: "application/pdf", Data: goodBytes},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := host1.Artifacts.Add(t.Context(), artifacts.Draft{
		FileID: "file-bad-1",
		Upload: artifacts.Upload{Name: "bad.pdf", MIME: "application/pdf", Data: badBytes},
	}); err != nil {
		t.Fatal(err)
	}

	// Corrupt encrypted bytes of file-bad-1 in IndexedDB.
	raw := runIDB(t, "cashflux", "artifacts", "readonly", "get", "file-bad-1", nil)
	corrupted := js.Global().Get("Uint8Array").New(8)
	js.CopyBytesToJS(corrupted, []byte("corrupt!"))
	raw.Set("data", corrupted)
	runIDB(t, "cashflux", "artifacts", "readwrite", "put", "file-bad-1", raw)

	// Reload and inspect via Artifacts.Page & Artifacts.Contents.
	if bd, ok := kept1.Disk.(*artifactstore.BrowserDisk); ok {
		bd.Close()
	}
	if err := browserstore.ReopenSecure(); err != nil {
		t.Fatal(err)
	}
	_, _, kept2, host2 := openWebStack(t, true)

	// Only this view reads the contents, which the page asks for once its list is there (#433).
	page, err := host2.Artifacts.Page(t.Context(), artifacts.View{Show: artifacts.ShowBroken})
	if err != nil {
		t.Fatal(err)
	}
	if page.Opening.Files != 2 || page.Opening.Broken != 1 {
		t.Fatalf("Opening with 1 damaged file = %+v, want Files=2 Broken=1", page.Opening)
	}
	gotGood, err := host2.Artifacts.Contents(t.Context(), "file-good-1")
	if err != nil || !bytes.Equal(gotGood.Data, goodBytes) {
		t.Fatalf("healthy file unreadable beside damaged one: %v", err)
	}
	_, err = host2.Artifacts.Contents(t.Context(), "file-bad-1")
	if !hasProblem(err, artifacts.ProblemDamaged) {
		t.Fatalf("Contents(file-bad-1) = %v, want ProblemDamaged", err)
	}

	// Restore replaces the damaged encrypted file and makes it readable again.
	restoredBytes := samplePDF("restored receipt")
	if _, err := host2.Artifacts.Restore(t.Context(), "file-bad-1", artifacts.Upload{
		Name: "bad.pdf", MIME: "application/pdf", Data: restoredBytes,
	}); err != nil {
		t.Fatalf("Restore damaged file: %v", err)
	}
	gotRestored, err := host2.Artifacts.Contents(t.Context(), "file-bad-1")
	if err != nil || !bytes.Equal(gotRestored.Data, restoredBytes) {
		t.Fatalf("Contents after Restore = %v", err)
	}

	// NamedElsewhere detects file IDs mentioned in parked workspaces so cleanup keeps them.
	setDone := make(chan error, 1)
	browserstore.SetSecure("cashflux:ws-data:parked-ws", `{"cashflux:dataset":"{\"artifacts\":[{\"id\":\"file-parked-99\"}]}"}`, func(err error) { setDone <- err })
	if err := <-setDone; err != nil {
		t.Fatal(err)
	}
	named, err := kept2.NamedElsewhere(t.Context(), []string{"file-parked-99", "file-unreferenced-00"})
	if err != nil {
		t.Fatalf("NamedElsewhere: %v", err)
	}
	if !named["file-parked-99"] || named["file-unreferenced-00"] {
		t.Fatalf("NamedElsewhere = %+v, want parked=true unreferenced=false", named)
	}

	// An unreadable encrypted record in cashflux-kv fails NamedElsewhere so cleanup deletes nothing.
	runIDB(t, "cashflux-kv", "kv", "readwrite", "put", "cashflux:ws-data:broken", `{"format":"cashflux-atrest","version":1,"ciphertext":"broken`)
	if _, err := kept2.NamedElsewhere(t.Context(), []string{"file-unreferenced-00"}); err == nil {
		t.Fatal("NamedElsewhere succeeded despite an unreadable record")
	}
}
