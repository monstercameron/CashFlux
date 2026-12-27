// SPDX-License-Identifier: MIT

package artifactstore

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// memoryDisk is a Disk whose answers a test can change.
type memoryDisk struct {
	objects       map[string]Object
	used, allowed int64
	fails         error
	lasting       bool
	asked         int
	before        func() // runs once before the next Swap
	spoils        bool   // what Swap puts beside a file cannot be read back
}

func (d *memoryDisk) Read(id string) (*Object, error) {
	object, ok := d.objects[id]
	if d.fails != nil || !ok {
		return nil, d.fails
	}
	return &object, nil
}

func (d *memoryDisk) Swap(id string, old, next *Object) (bool, error) {
	if before := d.before; before != nil {
		d.before = nil
		before()
	}
	if d.fails != nil {
		return false, d.fails
	}
	if d.allowed > 0 && next != nil && d.used+int64(len(next.Data)) > d.allowed {
		return false, ErrFull
	}
	now, ok := d.objects[id]
	if ok != (old != nil) || ok && (now.Size != old.Size || now.Written != old.Written) {
		return false, nil
	}
	if next == nil {
		delete(d.objects, id)
		return true, nil
	}
	kept := *next
	if d.spoils && kept.Sealed != nil {
		kept.Sealed = append([]byte("x"), kept.Sealed...)
	}
	d.objects[id] = kept
	return true, nil
}

func (d *memoryDisk) List() (map[string]Object, error) {
	return maps.Clone(d.objects), d.fails
}
func (d *memoryDisk) Room() (int64, int64, error)   { return d.used, d.allowed, d.fails }
func (d *memoryDisk) Persist() (bool, error)        { d.asked++; return d.lasting, nil }
func (d *memoryDisk) Alone(work func() error) error { return work() }

// lockable is the test cipher of an app that can be locked.
type lockable struct {
	testArtifactCipher
	locked bool
}

func (c *lockable) SealArtifact(id string, plaintext []byte) ([]byte, error) {
	if c.locked {
		return nil, atrest.ErrLocked
	}
	return c.testArtifactCipher.SealArtifact(id, plaintext)
}

func (c *lockable) OpenArtifact(id string, sealed []byte) ([]byte, error) {
	if c.locked {
		return nil, atrest.ErrLocked
	}
	return c.testArtifactCipher.OpenArtifact(id, sealed)
}

func newFiles() (*Files, *memoryDisk, *lockable, *time.Time) {
	disk, cipher, now := &memoryDisk{objects: map[string]Object{}}, &lockable{}, time.UnixMilli(1000)
	return NewFiles(disk, cipher, func() time.Time { return now }, nil), disk, cipher, &now
}

func pdf(id, text string) kernel.FileContents {
	return kernel.FileContents{ID: id, MIME: "application/pdf", Data: []byte(text)}
}

func put(t *testing.T, f *Files, contents kernel.FileContents) {
	t.Helper()
	if err := f.Put(t.Context(), contents); err != nil {
		t.Fatal(err)
	}
}

func holds(t *testing.T, f *Files, want kernel.FileContents) {
	t.Helper()
	got, err := f.Get(t.Context(), want.ID)
	if err != nil || got.ID != want.ID || got.MIME != want.MIME || string(got.Data) != string(want.Data) {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}

func TestPutAndGet(t *testing.T) {
	f, disk, _, now := newFiles()
	put(t, f, pdf("a", "one"))
	holds(t, f, pdf("a", "one"))
	if kept := disk.objects["a"]; kept.MIME != EncryptedMIME || strings.Contains(string(kept.Data), "one") {
		t.Errorf("it is kept as %+v", kept)
	}
	if _, err := f.Get(t.Context(), "b"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a file that is not there: got %v", err)
	}
	// The same again renews the time, also when the clock stands still or goes back.
	for _, at := range []int64{2000, 2000, 500} {
		before := disk.objects["a"].Written
		*now = time.UnixMilli(at)
		put(t, f, pdf("a", "one"))
		if after := disk.objects["a"].Written; after <= before {
			t.Errorf("the time was %d and is %d", before, after)
		}
	}
	for _, other := range []kernel.FileContents{pdf("a", "two"), {ID: "a", MIME: "text/plain", Data: []byte("one")}} {
		if err := f.Put(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
			t.Errorf("other contents: got %v", err)
		}
	}
	holds(t, f, pdf("a", "one"))
	if err := f.Put(t.Context(), pdf("", "one")); !errors.Is(err, kernel.ErrInternal) {
		t.Errorf("a file without an ID: got %v", err)
	}
	if err := f.Put(t.Context(), kernel.FileContents{ID: "c", MIME: "a\x00b"}); err == nil {
		t.Error("a type that cannot be read back is kept")
	}
}

// What an earlier version kept counts as what it is, and only putting it again makes it ours.
func TestFilesOfEarlierVersions(t *testing.T) {
	f, disk, cipher, _ := newFiles()
	disk.objects["plain"] = Object{MIME: "application/pdf", Data: []byte("one"), Size: 3}
	sealed, err := seal(cipher, "sealed", "application/pdf", []byte("two"))
	if err != nil {
		t.Fatal(err)
	}
	disk.objects["sealed"] = Object{MIME: EncryptedMIME, Data: sealed, Size: int64(len(sealed))}
	holds(t, f, pdf("plain", "one"))
	holds(t, f, pdf("sealed", "two"))
	held, err := f.Held(t.Context())
	if err != nil || len(held) != 2 || held[0] != (kernel.HeldFile{ID: "plain", Bytes: 3}) || held[1].ID != "sealed" || held[1].Ours {
		t.Errorf("got %+v, %v", held, err)
	}
	put(t, f, pdf("plain", "one"))
	put(t, f, pdf("sealed", "two"))
	for _, id := range []string{"plain", "sealed"} {
		if kept := disk.objects[id]; kept.MIME != EncryptedMIME || kept.Written == 0 || kept.Size != 3 {
			t.Errorf("%s is kept as %+v", id, kept)
		}
	}
	holds(t, f, pdf("plain", "one"))
	holds(t, f, pdf("sealed", "two"))
}

// Damaged contents are told apart from a locked app and may be replaced.
func TestDamagedFiles(t *testing.T) {
	f, disk, cipher, _ := newFiles()
	put(t, f, pdf("a", "one"))
	cipher.locked = true
	if _, err := f.Get(t.Context(), "a"); !errors.Is(err, atrest.ErrLocked) || errors.Is(err, kernel.ErrDamaged) {
		t.Errorf("while locked: got %v", err)
	}
	if err := f.Put(t.Context(), pdf("a", "two")); !errors.Is(err, atrest.ErrLocked) {
		t.Errorf("putting while locked: got %v", err)
	}
	cipher.locked = false
	holds(t, f, pdf("a", "one"))
	kept := disk.objects["a"]
	kept.Data = []byte("nonsense")
	disk.objects["a"] = kept
	if _, err := f.Get(t.Context(), "a"); !errors.Is(err, kernel.ErrDamaged) {
		t.Errorf("got %v", err)
	}
	put(t, f, pdf("a", "two"))
	holds(t, f, pdf("a", "two"))
	kept = disk.objects["a"]
	kept.Size++
	disk.objects["a"] = kept
	if _, err := f.Get(t.Context(), "a"); !errors.Is(err, kernel.ErrDamaged) {
		t.Errorf("another size than was kept: got %v", err)
	}
}

func TestPutWithoutRoom(t *testing.T) {
	f, disk, _, _ := newFiles()
	disk.used, disk.allowed = 95, 100
	var room *kernel.NoRoomError
	if err := f.Put(t.Context(), pdf("a", strings.Repeat("x", 50))); !errors.As(err, &room) || room.Missing < 45 {
		t.Errorf("got %v", err)
	}
	if len(disk.objects) != 0 {
		t.Error("something was kept")
	}
	got, err := f.Room(t.Context())
	if err != nil || got != (kernel.FileRoom{Used: 95, Allowed: 100, MayVanish: true}) || disk.asked != 1 {
		t.Errorf("got %+v, %v, asked %d times", got, err, disk.asked)
	}
	f, disk, _, _ = newFiles()
	disk.lasting = true
	if got, err := f.Room(t.Context()); err != nil || got.MayVanish {
		t.Errorf("a store that lasts: got %+v, %v", got, err)
	}
}

// Another window that writes at the same moment is seen.
func TestPutBesideAnotherWindow(t *testing.T) {
	f, disk, _, _ := newFiles()
	other := NewFiles(disk, &lockable{}, func() time.Time { return time.UnixMilli(9000) }, nil)
	disk.before = func() { put(t, other, pdf("a", "two")) }
	if err := f.Put(t.Context(), pdf("a", "one")); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("got %v", err)
	}
	holds(t, f, pdf("a", "two"))
	var again func()
	again = func() {
		if disk.objects["b"].Written < 10000 {
			disk.objects["b"] = Object{MIME: "application/pdf", Data: []byte("one"), Size: 3, Written: disk.objects["b"].Written + 1}
		}
		disk.before = again
	}
	disk.before = again
	if err := f.Put(t.Context(), pdf("b", "one")); !errors.Is(err, kernel.ErrBusy) {
		t.Errorf("without an end: got %v", err)
	}
}

// Only what is still as it was listed is deleted.
func TestDrop(t *testing.T) {
	f, disk, _, _ := newFiles()
	put(t, f, pdf("a", "one"))
	put(t, f, pdf("b", "two"))
	disk.objects["old"] = Object{MIME: "application/pdf", Data: []byte("old"), Size: 3}
	held, err := f.Held(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	put(t, f, pdf("b", "two"))
	if err := f.Drop(t.Context(), held); err != nil {
		t.Fatal(err)
	}
	if len(disk.objects) != 1 || disk.objects["b"].Written == 0 {
		t.Errorf("left: %+v", disk.objects)
	}
}

func TestFilesPassOnFailures(t *testing.T) {
	broken := errors.New("broken")
	f, disk, _, _ := newFiles()
	disk.fails = broken
	over, cancel := context.WithCancel(t.Context())
	cancel()
	for name, call := range map[string]func(context.Context) error{
		"put":  func(ctx context.Context) error { return f.Put(ctx, pdf("a", "one")) },
		"get":  func(ctx context.Context) error { _, err := f.Get(ctx, "a"); return err },
		"held": func(ctx context.Context) error { _, err := f.Held(ctx); return err },
		"drop": func(ctx context.Context) error { return f.Drop(ctx, []kernel.HeldFile{{ID: "a"}}) },
		"room": func(ctx context.Context) error { _, err := f.Room(ctx); return err },
	} {
		if err := call(t.Context()); !errors.Is(err, broken) {
			t.Errorf("%s: got %v", name, err)
		}
		if err := call(over); !errors.Is(err, context.Canceled) {
			t.Errorf("%s with a context that is over: got %v", name, err)
		}
	}
	if err := f.Alone(over, func() error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("alone: got %v", err)
	}
	if err := f.Alone(t.Context(), func() error { return broken }); !errors.Is(err, broken) {
		t.Errorf("alone: got %v", err)
	}
	if _, err := f.NamedElsewhere(t.Context(), []string{"a"}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("nobody can tell what names files: got %v", err)
	}
	f.Names = func(_ context.Context, ids []string) (map[string]bool, error) {
		return map[string]bool{ids[0]: true}, nil
	}
	if got, err := f.NamedElsewhere(t.Context(), []string{"a"}); err != nil || !got["a"] {
		t.Errorf("got %v, %v", got, err)
	}
}

// Nothing is written before the new version has started, while reading still works.
func TestFilesWaitForReady(t *testing.T) {
	f, disk, _, _ := newFiles()
	disk.objects["before"] = Object{MIME: "application/pdf", Data: []byte("kept"), Size: 4}

	allow, waiting := make(chan struct{}), make(chan struct{})
	f.Ready = func(ctx context.Context) error {
		close(waiting)
		select {
		case <-allow:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	holds(t, f, pdf("before", "kept"))
	if held, err := f.Held(t.Context()); err != nil || len(held) != 1 {
		t.Fatalf("held before ready: %+v, %v", held, err)
	}
	done := make(chan error, 1)
	go func() { done <- f.Put(t.Context(), pdf("after", "new")) }()
	<-waiting
	if _, ok := disk.objects["after"]; ok || disk.asked != 0 {
		t.Fatalf("disk touched before Ready: objects=%d asked=%d", len(disk.objects), disk.asked)
	}
	close(allow)
	if err := <-done; err != nil {
		t.Fatalf("Put after Ready: %v", err)
	}
	if disk.asked != 1 {
		t.Errorf("Persist asked %d times after Ready", disk.asked)
	}
	holds(t, f, pdf("after", "new"))

	// When Ready fails, nothing is written, deleted, or scanned.
	f2, disk2, _, _ := newFiles()
	disk2.objects["kept"] = Object{MIME: "application/pdf", Data: []byte("kept"), Size: 4}
	notReady := errors.New("not ready")
	f2.Ready = func(context.Context) error { return notReady }
	namesCalled := false
	f2.Names = func(context.Context, []string) (map[string]bool, error) {
		namesCalled = true
		return nil, nil
	}
	if err := f2.Put(t.Context(), pdf("blocked", "no")); !errors.Is(err, notReady) || len(disk2.objects) != 1 || disk2.asked != 0 {
		t.Errorf("Put when not ready: err=%v objects=%d asked=%d", err, len(disk2.objects), disk2.asked)
	}
	held, err := f2.Held(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := f2.Drop(t.Context(), held); !errors.Is(err, notReady) || len(disk2.objects) != 1 {
		t.Errorf("Drop when not ready: err=%v objects=%d", err, len(disk2.objects))
	}
	if _, err := f2.NamedElsewhere(t.Context(), []string{"kept"}); !errors.Is(err, notReady) || namesCalled {
		t.Errorf("NamedElsewhere when not ready: err=%v called=%v", err, namesCalled)
	}

	// A cancelled context fails before calling Ready.
	over, cancel := context.WithCancel(t.Context())
	cancel()
	readyCalled := false
	f2.Ready = func(context.Context) error { readyCalled = true; return nil }
	if err := f2.Put(over, pdf("c", "no")); !errors.Is(err, context.Canceled) || readyCalled {
		t.Errorf("Put cancelled: err=%v called=%v", err, readyCalled)
	}
	if err := f2.Drop(over, held); !errors.Is(err, context.Canceled) || readyCalled {
		t.Errorf("Drop cancelled: err=%v called=%v", err, readyCalled)
	}
}
