// SPDX-License-Identifier: MIT

package artifactstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// ErrFull is what a Disk returns when it has no room.
var ErrFull = errors.New("artifactstore: the disk is full")

// Object is what a Disk keeps under an ID.
type Object struct {
	MIME string
	Data []byte
	// Sealed is what SealOlder puts beside Data before it takes its place. Nothing else looks at it.
	Sealed []byte
	// Size is how large the file is, before it was sealed. For objects of earlier versions it is the
	// size of Data.
	Size int64
	// Written is when Files put it, in milliseconds, and 0 for objects of earlier versions.
	Written int64
}

// Disk is the store of the browser. Its methods wait for it.
type Disk interface {
	// Read returns nil when there is nothing under the ID, and fails with kernel.ErrDamaged when what is
	// there is no file.
	Read(id string) (*Object, error)
	// Swap puts next in the place of old, in one transaction, and returns when it is on the disk. When
	// something else than old is there by now, it changes nothing and returns false. Nil means nothing
	// there. Old may leave out its Data, and its MIME, which then are not compared. Sealed never is.
	Swap(id string, old, next *Object) (bool, error)
	// List returns all objects without their Data and Sealed.
	List() (map[string]Object, error)
	// Room returns zeros when the browser does not say.
	Room() (used, allowed int64, err error)
	// Persist asks the browser to keep the store when the device gets full, and returns its answer.
	Persist() (bool, error)
	// Alone is that of kernel.Files.
	Alone(work func() error) error
}

// Files is the kernel.Files of a device. It seals everything with Cipher.
type Files struct {
	Disk   Disk
	Cipher Cipher
	// Names is the NamedElsewhere of kernel.Files, see NamedIn. Without it nobody can tell, and nothing is
	// deleted.
	Names func(ctx context.Context, ids []string) (map[string]bool, error)
	// Ready waits until this version of CashFlux may write to the device. Nil means at once.
	Ready func(ctx context.Context) error
	Now   func() time.Time

	ask       sync.Once
	mayVanish bool

	writes atomic.Int32 // how many calls of Put and Drop are under way
	older  older
}

var _ kernel.Files = (*Files)(nil)

// NewFiles returns the files on disk. Names may be nil.
func NewFiles(disk Disk, cipher Cipher, now func() time.Time, names func(ctx context.Context, ids []string) (map[string]bool, error)) *Files {
	return &Files{Disk: disk, Cipher: cipher, Now: now, Names: names}
}

// tries is how often Put starts again when another window writes the same file at the same time.
const tries = 5

// await waits until this window may write; see Ready.
func (f *Files) await(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.Ready == nil {
		return nil
	}
	if err := f.Ready(ctx); err != nil {
		return fmt.Errorf("artifactstore: this version has not started yet: %w", err)
	}
	return nil
}

// Put implements kernel.Files.
func (f *Files) Put(ctx context.Context, contents kernel.FileContents) error {
	if contents.ID == "" {
		return fmt.Errorf("%w: a file without an ID", kernel.ErrInternal)
	}
	if err := f.await(ctx); err != nil {
		return err
	}
	f.writes.Add(1)
	defer f.writes.Add(-1)
	f.persist()
	for range tries {
		if err := ctx.Err(); err != nil {
			return err
		}
		old, err := f.Disk.Read(contents.ID)
		if err != nil {
			return fmt.Errorf("artifactstore: read %s: %w", contents.ID, err)
		}
		next, err := f.next(old, contents)
		if err != nil {
			return err
		}
		done, err := f.Disk.Swap(contents.ID, old, next)
		if errors.Is(err, ErrFull) {
			return f.noRoom(int64(len(next.Data)))
		}
		if err != nil {
			return fmt.Errorf("artifactstore: write %s: %w", contents.ID, err)
		}
		if done {
			return nil
		}
	}
	return fmt.Errorf("%w (file %q)", kernel.ErrBusy, contents.ID)
}

// next returns what has to be on the disk instead of old, so that it holds contents.
func (f *Files) next(old *Object, contents kernel.FileContents) (*Object, error) {
	written := max(1, f.Now().UnixMilli())
	if old != nil {
		written = max(written, old.Written+1)
		kept, err := f.open(contents.ID, old)
		switch {
		case err == nil && kept.MIME == contents.MIME && bytes.Equal(kept.Data, contents.Data):
			if old.MIME == EncryptedMIME {
				return &Object{MIME: old.MIME, Data: old.Data, Size: int64(len(contents.Data)), Written: written}, nil
			}
		case err == nil:
			return nil, fmt.Errorf("%w (file %q)", kernel.ErrExists, contents.ID)
		case !errors.Is(err, kernel.ErrDamaged):
			return nil, err
		}
	}
	sealed, err := seal(f.Cipher, contents.ID, contents.MIME, contents.Data)
	if err != nil {
		return nil, err
	}
	return &Object{MIME: EncryptedMIME, Data: sealed, Size: int64(len(contents.Data)), Written: written}, nil
}

func (f *Files) noRoom(need int64) error {
	missing := int64(0)
	if used, allowed, err := f.Disk.Room(); err == nil && allowed > 0 {
		missing = max(0, need-(allowed-used))
	}
	return &kernel.NoRoomError{Missing: missing}
}

// Get implements kernel.Files.
func (f *Files) Get(ctx context.Context, id string) (kernel.FileContents, error) {
	if err := ctx.Err(); err != nil {
		return kernel.FileContents{}, err
	}
	object, err := f.Disk.Read(id)
	if err != nil {
		return kernel.FileContents{}, fmt.Errorf("artifactstore: read %s: %w", id, err)
	}
	if object == nil {
		return kernel.FileContents{}, fmt.Errorf("%w (file %q)", kernel.ErrNotFound, id)
	}
	return f.open(id, object)
}

// open returns what is in an object. While the app is locked it fails with atrest.ErrLocked, which says
// nothing about the file.
func (f *Files) open(id string, object *Object) (kernel.FileContents, error) {
	if object.MIME != EncryptedMIME {
		return kernel.FileContents{ID: id, MIME: object.MIME, Data: object.Data}, nil
	}
	mime, data, err := unseal(f.Cipher, id, object.Data)
	if errors.Is(err, atrest.ErrLocked) || errors.Is(err, ErrUnavailable) {
		return kernel.FileContents{}, err
	}
	if err != nil || object.Written > 0 && int64(len(data)) != object.Size {
		return kernel.FileContents{}, fmt.Errorf("%w (file %q)", kernel.ErrDamaged, id)
	}
	return kernel.FileContents{ID: id, MIME: mime, Data: data}, nil
}

// Held implements kernel.Files.
func (f *Files) Held(ctx context.Context) ([]kernel.HeldFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	objects, err := f.Disk.List()
	if err != nil {
		return nil, fmt.Errorf("artifactstore: list the files: %w", err)
	}
	out := make([]kernel.HeldFile, 0, len(objects))
	for id, object := range objects {
		held := kernel.HeldFile{ID: id, Bytes: object.Size, Ours: object.Written > 0}
		if held.Ours {
			held.Written = time.UnixMilli(object.Written)
		}
		out = append(out, held)
	}
	slices.SortFunc(out, func(a, b kernel.HeldFile) int { return bytes.Compare([]byte(a.ID), []byte(b.ID)) })
	return out, nil
}

// Drop implements kernel.Files.
func (f *Files) Drop(ctx context.Context, files []kernel.HeldFile) error {
	if err := f.await(ctx); err != nil {
		return err
	}
	f.writes.Add(1)
	defer f.writes.Add(-1)
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		listed := &Object{Size: file.Bytes}
		if file.Ours {
			listed.Written = file.Written.UnixMilli()
		}
		if _, err := f.Disk.Swap(file.ID, listed, nil); err != nil {
			return fmt.Errorf("artifactstore: delete %s: %w", file.ID, err)
		}
	}
	return nil
}

// persist asks for a lasting store, once each time the app is open.
func (f *Files) persist() {
	f.ask.Do(func() {
		granted, err := f.Disk.Persist()
		f.mayVanish = err != nil || !granted
	})
}

// Room implements kernel.Files.
func (f *Files) Room(ctx context.Context) (kernel.FileRoom, error) {
	if err := ctx.Err(); err != nil {
		return kernel.FileRoom{}, err
	}
	f.persist()
	used, allowed, err := f.Disk.Room()
	if err != nil {
		return kernel.FileRoom{}, fmt.Errorf("artifactstore: ask for the room: %w", err)
	}
	return kernel.FileRoom{Used: used, Allowed: allowed, MayVanish: f.mayVanish}, nil
}

// NamedElsewhere implements kernel.Files.
func (f *Files) NamedElsewhere(ctx context.Context, ids []string) (map[string]bool, error) {
	if f.Names == nil {
		return nil, fmt.Errorf("artifactstore: what else names files is unknown: %w", ErrUnavailable)
	}
	if err := f.await(ctx); err != nil {
		return nil, err
	}
	return f.Names(ctx, ids)
}

// Alone implements kernel.Files.
func (f *Files) Alone(ctx context.Context, work func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return f.Disk.Alone(work)
}
