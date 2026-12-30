// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"bytes"
	"errors"
	"slices"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// storedAs returns what lies in the browser's store under an ID, and the names of its fields.
func storedAs(t *testing.T, id string) (mime string, data []byte, fields []string) {
	t.Helper()
	value := runIDB(t, "cashflux", "artifacts", "readonly", "get", id, nil)
	data = make([]byte, value.Get("data").Get("byteLength").Int())
	js.CopyBytesToGo(data, value.Get("data"))
	names := js.Global().Get("Object").Call("keys", value)
	for i := range names.Length() {
		fields = append(fields, names.Index(i).String())
	}
	slices.Sort(fields)
	return value.Get("mime").String(), data, fields
}

// A file that lies in the browser's store as the first version wrote it is stored anew, without a passcode,
// with one, and when the passcode is set or taken away afterwards. It opens in every state in between, also
// when the app ends there.
func TestOlderFilesInTheBrowser(t *testing.T) {
	file := kernel.FileContents{ID: "early", MIME: "application/pdf", Data: samplePDF("an early receipt")}
	setPasscode := func(on bool) {
		t.Helper()
		done := make(chan error, 1)
		if on {
			browserstore.EnableAppLockSecure("cashflux77", func(err error) { done <- err })
		} else {
			browserstore.DisableAppLockSecure(func(err error) { done <- err })
		}
		if err := <-done; err != nil {
			t.Fatalf("passcode %v: %v", on, err)
		}
	}
	open := func() *artifactstore.Files {
		t.Helper()
		files, err := browserdisk.OpenFiles(time.Now)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(files.Disk.(*artifactstore.BrowserDisk).Close)
		return files
	}
	opens := func(when string, files *artifactstore.Files) {
		t.Helper()
		got, err := files.Get(t.Context(), file.ID)
		if err != nil || got.MIME != file.MIME || !bytes.Equal(got.Data, file.Data) {
			t.Fatalf("%s it opens as %q, %v", when, got.Data, err)
		}
	}
	for name, passcode := range map[string]bool{"without a passcode": false, "with a passcode": true} {
		t.Run(name, func(t *testing.T) {
			ensureFilesEnv(t)
			first, err := artifactstore.OpenIDB()
			if err != nil {
				t.Fatal(err)
			}
			if err := first.Put(file.ID, file.MIME, file.Data); err != nil {
				t.Fatal(err)
			}
			if mime, data, fields := storedAs(t, file.ID); mime != file.MIME || !bytes.Equal(data, file.Data) || !slices.Equal(fields, []string{"data", "mime"}) {
				t.Fatalf("the first version writes %q, %q with %v", mime, data, fields)
			}
			if passcode {
				setPasscode(true)
				t.Cleanup(func() {
					if state := browserstore.SecureKeyState(); state != nil && state.AppLock {
						_ = browserstore.UnlockSecure("cashflux77")
						setPasscode(false)
					}
				})
				gone := make(chan struct{})
				browserstore.LockSecureThen(func() { close(gone) })
				<-gone
				if more, err := open().SealOlder(t.Context()); !more || err != nil {
					t.Fatalf("while the app is locked: %v, %v", more, err)
				}
				if mime, _, fields := storedAs(t, file.ID); mime != file.MIME || len(fields) != 2 {
					t.Fatalf("while the app is locked it becomes %q with %v", mime, fields)
				}
				if err := browserstore.UnlockSecure("cashflux77"); err != nil {
					t.Fatal(err)
				}
			}

			files := open()
			opens("before", files)
			js.Global().Get("__fakeIDB").Call("failNextWrite", "QuotaExceededError")
			if more, err := files.SealOlder(t.Context()); more || !errors.Is(err, artifactstore.ErrFull) {
				t.Fatalf("on a full disk: %v, %v", more, err)
			}
			opens("after a write that fails", files)

			// The app ends between the two writes.
			beside := open()
			beside.Disk = &endsAfter{Disk: beside.Disk, writes: 1}
			if _, err := beside.SealOlder(t.Context()); err == nil {
				t.Fatal("the app does not end")
			}
			if mime, _, fields := storedAs(t, file.ID); mime != file.MIME || !slices.Contains(fields, "sealed") {
				t.Fatalf("between the writes it is %q with %v", mime, fields)
			}
			files = open()
			opens("between the writes", files)

			held, err := files.Held(t.Context())
			if err != nil || len(held) != 1 || held[0].Ours || held[0].Bytes != int64(len(file.Data)) {
				t.Fatalf("between the writes the list is %+v, %v", held, err)
			}
			if more, err := files.SealOlder(t.Context()); more || err != nil {
				t.Fatalf("SealOlder = %v, %v", more, err)
			}
			mime, data, fields := storedAs(t, file.ID)
			if mime != artifactstore.EncryptedMIME || bytes.Contains(data, []byte("an early receipt")) || slices.Contains(fields, "sealed") {
				t.Fatalf("it ends as %q, %q with %v", mime, data, fields)
			}
			if after, err := files.Held(t.Context()); err != nil || !slices.Equal(after, held) {
				t.Errorf("the list was %+v and is %+v, %v", held, after, err)
			}
			opens("in the end", files)

			setPasscode(!passcode)
			opens("after the passcode changed", files)
			if passcode {
				return
			}
			gone := make(chan struct{})
			browserstore.LockSecureThen(func() { close(gone) })
			<-gone
			if _, err := files.Get(t.Context(), file.ID); !errors.Is(err, atrest.ErrLocked) {
				t.Errorf("while the app is locked it opens: %v", err)
			}
			if err := browserstore.UnlockSecure("cashflux77"); err != nil {
				t.Fatal(err)
			}
			setPasscode(false)
			opens("after the passcode is gone", files)
		})
	}
}

// endsAfter is a store in an app that ends after some writes.
type endsAfter struct {
	artifactstore.Disk
	writes int
}

func (d *endsAfter) Swap(id string, old, next *artifactstore.Object) (bool, error) {
	if d.writes == 0 {
		return false, errors.New("the app has ended")
	}
	d.writes--
	return d.Disk.Swap(id, old, next)
}
