// SPDX-License-Identifier: MIT

//go:build js && wasm

package artifactstore

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func ensureFakeIDB(t *testing.T) {
	t.Helper()
	if !js.Global().Get("indexedDB").Truthy() {
		script, err := os.ReadFile("../localdb/testdata/fake_indexeddb.js")
		if err != nil {
			t.Fatal(err)
		}
		js.Global().Call("eval", string(script))
	}
	if ctrl := js.Global().Get("__fakeIDB"); ctrl.Truthy() {
		ctrl.Call("reset")
	}
}

func installStorageEstimate(t *testing.T, usage, quota int64, persisted bool) {
	t.Helper()
	global := js.Global()
	obj := global.Get("Object")
	origNav := obj.Call("getOwnPropertyDescriptor", global, "navigator")
	storage := obj.New()
	storage.Set("estimate", js.FuncOf(func(js.Value, []js.Value) any {
		res := obj.New()
		res.Set("usage", float64(usage))
		res.Set("quota", float64(quota))
		return global.Get("Promise").Call("resolve", res)
	}))
	storage.Set("persisted", js.FuncOf(func(js.Value, []js.Value) any {
		return global.Get("Promise").Call("resolve", persisted)
	}))
	storage.Set("persist", js.FuncOf(func(js.Value, []js.Value) any {
		return global.Get("Promise").Call("resolve", persisted)
	}))
	nav := obj.New()
	nav.Set("storage", storage)
	obj.Call("defineProperty", global, "navigator", map[string]any{"configurable": true, "writable": true, "value": nav})
	t.Cleanup(func() {
		if origNav.Truthy() {
			obj.Call("defineProperty", global, "navigator", origNav)
		} else {
			global.Delete("navigator")
		}
	})
}

func rawArtifactOp(t *testing.T, mode, op, key string, val any) js.Value {
	t.Helper()
	promise := js.Global().Get("Function").New("mode", "op", "key", "val", `
return new Promise((resolve, reject) => {
  const req = indexedDB.open("cashflux", 1);
  req.onerror = () => reject(req.error);
  req.onsuccess = () => {
    const db = req.result;
    const tx = db.transaction("artifacts", mode);
    const st = tx.objectStore("artifacts");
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
});`).Invoke(mode, op, key, val)
	got, err := await(promise)
	if err != nil {
		t.Fatalf("rawArtifactOp(%s, %s): %v", op, key, err)
	}
	return got
}

func TestBrowserDiskReloadPersistsEncryptedContents(t *testing.T) {
	ensureFakeIDB(t)
	installStorageEstimate(t, 1024, 1024*1024, true)
	now := time.UnixMilli(5000)
	cipher := &lockable{}

	disk1, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	files1 := NewFiles(disk1, cipher, func() time.Time { return now }, nil)
	want := kernel.FileContents{ID: "doc-reload", MIME: "application/pdf", Data: []byte("%PDF-1.4\nhello household")}
	if err := files1.Put(t.Context(), want); err != nil {
		t.Fatal(err)
	}

	// Raw IndexedDB record must be sealed and hide plaintext bytes.
	raw := rawArtifactOp(t, "readonly", "get", "doc-reload", nil)
	if raw.Get("mime").String() != EncryptedMIME {
		t.Fatalf("stored mime = %q, want %q", raw.Get("mime").String(), EncryptedMIME)
	}
	buf := make([]byte, raw.Get("data").Get("byteLength").Int())
	js.CopyBytesToGo(buf, raw.Get("data"))
	if bytes.Contains(buf, []byte("hello household")) {
		t.Fatal("plaintext bytes found in IndexedDB artifacts store")
	}

	// Simulate reload: close the first connection and open a fresh BrowserDisk + Files.
	disk1.Close()
	disk2, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	defer disk2.Close()
	files2 := NewFiles(disk2, cipher, func() time.Time { return now.Add(time.Second) }, nil)

	got, err := files2.Get(t.Context(), "doc-reload")
	if err != nil {
		t.Fatalf("Get after reload: %v", err)
	}
	if got.ID != want.ID || got.MIME != want.MIME || !bytes.Equal(got.Data, want.Data) {
		t.Fatalf("Get after reload = %+v, want %+v", got, want)
	}
	held, err := files2.Held(t.Context())
	if err != nil || len(held) != 1 || held[0].ID != "doc-reload" || !held[0].Ours || held[0].Bytes != int64(len(want.Data)) {
		t.Fatalf("Held after reload = %+v, %v", held, err)
	}
	room, err := files2.Room(t.Context())
	if err != nil || room.Used != 1024 || room.Allowed != 1024*1024 || room.MayVanish {
		t.Fatalf("Room = %+v, %v", room, err)
	}
}

func TestBrowserDiskStorageFullReturnsNoRoomAndWritesNothing(t *testing.T) {
	ensureFakeIDB(t)
	installStorageEstimate(t, 980, 1000, false)
	disk, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	files := NewFiles(disk, &lockable{}, func() time.Time { return time.UnixMilli(6000) }, nil)

	js.Global().Get("__fakeIDB").Call("failNextWrite", "QuotaExceededError")
	payload := []byte(strings.Repeat("A", 120))
	err = files.Put(t.Context(), kernel.FileContents{ID: "doc-full", MIME: "application/pdf", Data: payload})
	var noRoom *kernel.NoRoomError
	if !errors.Is(err, kernel.ErrNoRoom) || !errors.As(err, &noRoom) || noRoom.Missing < 100 {
		t.Fatalf("Put on full storage = %v (missing=%v), want ErrNoRoom with Missing>=100", err, noRoom)
	}
	held, err := files.Held(t.Context())
	if err != nil || len(held) != 0 {
		t.Fatalf("Held after failed full Put = %+v, %v; want empty", held, err)
	}
}

func TestBrowserDiskStorageGone(t *testing.T) {
	ensureFakeIDB(t)

	t.Run("indexedDB absent returns ErrUnavailable", func(t *testing.T) {
		global := js.Global()
		orig := global.Get("indexedDB")
		global.Set("indexedDB", js.Undefined())
		defer global.Set("indexedDB", orig)
		if _, err := OpenBrowserDisk(); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("OpenBrowserDisk without indexedDB = %v, want ErrUnavailable", err)
		}
	})

	t.Run("indexedDB open failure returns error without panicking", func(t *testing.T) {
		js.Global().Get("__fakeIDB").Call("failNextOpen", "UnknownError")
		if _, err := OpenBrowserDisk(); err == nil {
			t.Fatal("OpenBrowserDisk succeeded despite open failure")
		}
	})

	t.Run("closed connection fails cleanly without crashing", func(t *testing.T) {
		disk, err := OpenBrowserDisk()
		if err != nil {
			t.Fatal(err)
		}
		files := NewFiles(disk, &lockable{}, func() time.Time { return time.UnixMilli(7000) }, nil)
		if err := files.Put(t.Context(), kernel.FileContents{ID: "doc-closed", MIME: "application/pdf", Data: []byte("pdf")}); err != nil {
			t.Fatal(err)
		}
		disk.Close()
		if _, err := files.Get(t.Context(), "doc-closed"); err == nil {
			t.Fatal("Get on closed DB succeeded")
		}
		if _, err := files.Held(t.Context()); err == nil {
			t.Fatal("Held on closed DB succeeded")
		}
		if err := files.Put(t.Context(), kernel.FileContents{ID: "doc-after-close", MIME: "application/pdf", Data: []byte("pdf")}); err == nil {
			t.Fatal("Put on closed DB succeeded")
		}
	})

	t.Run("cleared store reports ErrNotFound and empty Held", func(t *testing.T) {
		disk, err := OpenBrowserDisk()
		if err != nil {
			t.Fatal(err)
		}
		defer disk.Close()
		files := NewFiles(disk, &lockable{}, func() time.Time { return time.UnixMilli(8000) }, nil)
		if err := files.Put(t.Context(), kernel.FileContents{ID: "doc-gone", MIME: "application/pdf", Data: []byte("pdf")}); err != nil {
			t.Fatal(err)
		}
		rawArtifactOp(t, "readwrite", "clear", "", nil)
		if _, err := files.Get(t.Context(), "doc-gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Fatalf("Get after clear = %v, want ErrNotFound", err)
		}
		held, err := files.Held(t.Context())
		if err != nil || len(held) != 0 {
			t.Fatalf("Held after clear = %+v, %v", held, err)
		}
	})

	t.Run("browser-forced close after clearing site data reopens cleanly", func(t *testing.T) {
		global := js.Global()
		origIDB := global.Get("indexedDB")
		wrappedIDB := global.Get("Function").New("orig", `
const handles = [];
function track(db) {
  if (!db || db.__cfTracked) return;
  db.__cfTracked = true;
  db.__cfClosed = false;
  const origTx = db.transaction.bind(db);
  db.transaction = function(...args) {
    if (db.__cfClosed) {
      throw new DOMException("The database connection is closing.", "InvalidStateError");
    }
    return origTx(...args);
  };
  handles.push(db);
}
return {
  open(name, version) {
    const req = orig.open(name, version);
    const origDesc = Object.getOwnPropertyDescriptor(req, "onsuccess") ||
      (Object.getPrototypeOf(req) && Object.getOwnPropertyDescriptor(Object.getPrototypeOf(req), "onsuccess"));
    let userFn = null;
    const invoke = function(ev) {
      track(req.result);
      if (userFn) return userFn.call(this, ev);
    };
    if (origDesc && origDesc.set) {
      Object.defineProperty(req, "onsuccess", {
        configurable: true,
        get() { return userFn; },
        set(fn) { userFn = fn; origDesc.set.call(req, invoke); },
      });
    } else {
      Object.defineProperty(req, "onsuccess", {
        configurable: true,
        get() { return invoke; },
        set(fn) { userFn = fn; },
      });
    }
    return req;
  },
  deleteDatabase(name) { return orig.deleteDatabase(name); },
  forceClose() {
    while (handles.length) {
      const db = handles.pop();
      db.__cfClosed = true;
      if (typeof db.onclose === "function") {
        try { db.onclose({ type: "close", target: db }); } catch {}
      }
    }
  },
};`).Invoke(origIDB)
		global.Set("indexedDB", wrappedIDB)
		t.Cleanup(func() { global.Set("indexedDB", origIDB) })

		disk, err := OpenBrowserDisk()
		if err != nil {
			t.Fatal(err)
		}
		defer disk.Close()
		files := NewFiles(disk, &lockable{}, func() time.Time { return time.UnixMilli(8500) }, nil)
		if err := files.Put(t.Context(), kernel.FileContents{ID: "doc-before", MIME: "application/pdf", Data: []byte("before")}); err != nil {
			t.Fatal(err)
		}
		rawArtifactOp(t, "readwrite", "clear", "", nil)
		wrappedIDB.Call("forceClose")

		held, err := files.Held(t.Context())
		if err != nil || len(held) != 0 {
			t.Fatalf("Held after browser-forced close = %+v, %v; want empty, nil", held, err)
		}
		if err := files.Put(t.Context(), kernel.FileContents{ID: "doc-after", MIME: "application/pdf", Data: []byte("after")}); err != nil {
			t.Fatalf("Put after browser-forced close = %v, want nil", err)
		}
		got, err := files.Get(t.Context(), "doc-after")
		if err != nil || !bytes.Equal(got.Data, []byte("after")) {
			t.Fatalf("Get after reopen = %+v, %v", got, err)
		}
	})
}

func TestBrowserDiskDamagedFileIsolatedAndRecoverable(t *testing.T) {
	ensureFakeIDB(t)
	disk, err := OpenBrowserDisk()
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	files := NewFiles(disk, &lockable{}, func() time.Time { return time.UnixMilli(9000) }, nil)

	good := kernel.FileContents{ID: "doc-good", MIME: "application/pdf", Data: []byte("%PDF-1.4\nok")}
	bad := kernel.FileContents{ID: "doc-bad", MIME: "application/pdf", Data: []byte("%PDF-1.4\nbroken")}
	if err := files.Put(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	if err := files.Put(t.Context(), bad); err != nil {
		t.Fatal(err)
	}

	// Corrupt encrypted ciphertext bytes of doc-bad in IndexedDB.
	raw := rawArtifactOp(t, "readonly", "get", "doc-bad", nil)
	badBytes := js.Global().Get("Uint8Array").New(6)
	js.CopyBytesToJS(badBytes, []byte("broken"))
	raw.Set("data", badBytes)
	rawArtifactOp(t, "readwrite", "put", "doc-bad", raw)

	// Also place a structurally malformed non-object record in IndexedDB.
	rawArtifactOp(t, "readwrite", "put", "doc-malformed", "not-an-object")

	// Healthy file still lists and opens cleanly.
	held, err := files.Held(t.Context())
	if err != nil || len(held) != 3 {
		t.Fatalf("Held with damaged sibling = %+v, %v", held, err)
	}
	gotGood, err := files.Get(t.Context(), "doc-good")
	if err != nil || !bytes.Equal(gotGood.Data, good.Data) {
		t.Fatalf("Get(doc-good) = %+v, %v", gotGood, err)
	}
	if _, err := files.Get(t.Context(), "doc-bad"); !errors.Is(err, kernel.ErrDamaged) {
		t.Fatalf("Get(doc-bad) = %v, want ErrDamaged", err)
	}
	if _, err := files.Get(t.Context(), "doc-malformed"); !errors.Is(err, kernel.ErrDamaged) {
		t.Fatalf("Get(doc-malformed) = %v, want ErrDamaged", err)
	}

	// Putting replacement bytes over the damaged encrypted file succeeds and restores readability.
	replacement := kernel.FileContents{ID: "doc-bad", MIME: "application/pdf", Data: []byte("%PDF-1.4\nrepaired")}
	if err := files.Put(t.Context(), replacement); err != nil {
		t.Fatalf("Put replacing damaged file: %v", err)
	}
	gotRepaired, err := files.Get(t.Context(), "doc-bad")
	if err != nil || !bytes.Equal(gotRepaired.Data, replacement.Data) {
		t.Fatalf("Get after replace = %+v, %v", gotRepaired, err)
	}
}
