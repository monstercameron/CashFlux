// SPDX-License-Identifier: MIT

package artifactstore

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// early puts files on the disk as an early version wrote them.
func early(disk *memoryDisk, files ...kernel.FileContents) {
	for _, file := range files {
		disk.objects[file.ID] = Object{MIME: file.MIME, Data: file.Data, Size: int64(len(file.Data))}
	}
}

// sealAll calls SealOlder until there are no more, and returns how often.
func sealAll(t *testing.T, f *Files) int {
	t.Helper()
	for calls := 1; calls < 20; calls++ {
		more, err := f.SealOlder(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			return calls
		}
	}
	t.Fatal("there are always more")
	return 0
}

func isNew(disk *memoryDisk, file kernel.FileContents) bool {
	kept := disk.objects[file.ID]
	return kept.MIME == EncryptedMIME && kept.Sealed == nil && !bytes.Contains(kept.Data, file.Data)
}

// Every file of an early version is stored anew, one at a time. It opens as before, and whoever lists the
// files sees no difference, so it is tidied up or kept as before.
func TestOlderFilesAreStoredAnew(t *testing.T) {
	f, disk, _, _ := newFiles()
	put(t, f, pdf("new", "zero"))
	older := []kernel.FileContents{pdf("a", "one"), {ID: "b", MIME: "", Data: []byte("two")}, {ID: "c", MIME: "image/png", Data: []byte("three")}}
	early(disk, older...)
	disk.objects["damaged"] = Object{}
	before, err := f.Held(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	kept := disk.objects["new"]
	if calls := sealAll(t, f); calls != len(older) {
		t.Errorf("%d calls for %d files", calls, len(older))
	}
	for _, file := range older {
		holds(t, f, file)
		if !isNew(disk, file) {
			t.Errorf("%s is kept as %+v", file.ID, disk.objects[file.ID])
		}
	}
	if after, err := f.Held(t.Context()); err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("the list was %+v and is %+v, %v", before, after, err)
	}
	if !reflect.DeepEqual(disk.objects["new"], kept) {
		t.Error("a new file is written again")
	}
}

// The app can end before or after any write. The file opens at every point, and the next time goes on.
func TestStoringAnewCanEndAtAnyPoint(t *testing.T) {
	for writes := range 3 {
		f, disk, cipher, _ := newFiles()
		file := pdf("a", "one")
		early(disk, file)
		done := 0
		var stop func()
		stop = func() {
			if done == writes {
				disk.fails = errors.New("the app has ended")
				return
			}
			done++
			disk.before = stop
		}
		disk.before = stop
		_, _ = f.SealOlder(t.Context())
		disk.fails, disk.before = nil, nil
		again := NewFiles(disk, cipher, f.Now, nil)
		holds(t, again, file)
		if isNew(disk, file) != (writes == 2) {
			t.Errorf("after %d writes it is kept as %+v", writes, disk.objects["a"])
		}
		sealAll(t, again)
		if holds(t, again, file); !isNew(disk, file) {
			t.Errorf("after %d writes it is never stored anew", writes)
		}
	}
}

// What does not come back as it was stored never takes the place of the file.
func TestWhatDoesNotComeBackIsNotUsed(t *testing.T) {
	f, disk, cipher, _ := newFiles()
	file := pdf("a", "one")
	early(disk, file)
	disk.spoils = true
	if more, err := f.SealOlder(t.Context()); more || err == nil {
		t.Errorf("SealOlder = %v, %v", more, err)
	}
	holds(t, f, file)
	if disk.objects["a"].MIME != file.MIME {
		t.Errorf("it is kept as %+v", disk.objects["a"])
	}
	disk.spoils = false
	other, err := seal(cipher, "a", file.MIME, []byte("two"))
	if err != nil {
		t.Fatal(err)
	}
	beside := disk.objects["a"]
	beside.Sealed = other // it can be opened, and is something else
	disk.objects["a"] = beside
	again := NewFiles(disk, cipher, f.Now, nil)
	sealAll(t, again)
	if holds(t, again, file); !isNew(disk, file) {
		t.Error("the next time does not store it anew")
	}
}

// Another window deletes the file or adds it again, before the first write or between the two.
func TestAnotherWindowWritesAnOlderFile(t *testing.T) {
	file := pdf("a", "one")
	for name, does := range map[string]func(*Files, *memoryDisk) error{
		"deletes": func(f *Files, disk *memoryDisk) error {
			return f.Drop(t.Context(), []kernel.HeldFile{{ID: "a", Bytes: disk.objects["a"].Size}})
		},
		"adds": func(f *Files, _ *memoryDisk) error { return f.Put(t.Context(), file) },
	} {
		for _, first := range []bool{true, false} {
			f, disk, cipher, _ := newFiles()
			early(disk, file)
			window := NewFiles(disk, cipher, f.Now, nil)
			var after Object
			act := func() {
				if err := does(window, disk); err != nil {
					t.Errorf("%s: %v", name, err)
				}
				after = disk.objects["a"]
			}
			disk.before = act
			if !first {
				disk.before = func() { disk.before = act }
			}
			sealAll(t, f)
			if !reflect.DeepEqual(disk.objects["a"], after) {
				t.Errorf("%s, before the first write %v: it is kept as %+v", name, first, disk.objects["a"])
			}
		}
	}
}

// While the app is locked, or a file is being added, nothing is written, and it goes on afterwards.
func TestStoringAnewWaits(t *testing.T) {
	f, disk, cipher, _ := newFiles()
	file := pdf("a", "one")
	early(disk, file)
	same := func(when string) {
		t.Helper()
		if more, err := f.SealOlder(t.Context()); !more || err != nil {
			t.Errorf("%s: SealOlder = %v, %v", when, more, err)
		}
		if kept := disk.objects["a"]; kept.MIME != file.MIME || kept.Sealed != nil {
			t.Errorf("%s: it is kept as %+v", when, kept)
		}
	}
	cipher.locked = true
	same("locked")
	cipher.locked = false
	disk.before = func() { same("while a file is added") }
	put(t, f, pdf("b", "two"))
	sealAll(t, f)
	if !isNew(disk, file) {
		t.Error("it is not stored anew afterwards")
	}
}

// A file that cannot be stored anew stays as it is, holds up no other, and is not tried over and over.
func TestAFileThatCannotBeStoredAnewStays(t *testing.T) {
	f, disk, cipher, _ := newFiles()
	file := pdf("a", "one")
	early(disk, file, pdf("b", "two"))
	disk.allowed = 1
	disk.before = func() {}
	if more, err := f.SealOlder(t.Context()); !more || !errors.Is(err, ErrFull) {
		t.Errorf("on a full disk: SealOlder = %v, %v", more, err)
	}
	disk.allowed = 0
	sealAll(t, f)
	if holds(t, f, file); isNew(disk, file) || !isNew(disk, pdf("b", "two")) {
		t.Errorf("they are kept as %+v", disk.objects)
	}
	sealAll(t, NewFiles(disk, cipher, f.Now, nil))
	if !isNew(disk, file) {
		t.Error("the next time does not store it anew")
	}
}
