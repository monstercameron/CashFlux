// SPDX-License-Identifier: MIT

package kernel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// What Files and the methods about it fail with, besides ErrExists and ErrNotFound.
var (
	// ErrNoFiles means that there is no store for files, for example because the browser gives none.
	ErrNoFiles = errors.New("kernel: files cannot be kept here")
	// ErrNoRoom means that the device is full. errors.As with *NoRoomError says how much is missing.
	ErrNoRoom = errors.New("kernel: there is no room for the file")
	// ErrDamaged means that the contents are there and are not what was kept.
	ErrDamaged = errors.New("kernel: the contents of the file are damaged")
	// ErrOpenElsewhere means that another window of the app is open.
	ErrOpenElsewhere = errors.New("kernel: another window is open")
	// ErrNotSaved means that a command is done and has not reached the disk yet.
	ErrNotSaved = errors.New("kernel: the change is not saved yet")
)

// NoRoomError is an ErrNoRoom.
type NoRoomError struct {
	// Missing is how many more bytes are needed, or 0 when the device does not say.
	Missing int64
}

// Error implements error.
func (e *NoRoomError) Error() string {
	return fmt.Sprintf("%v: %d bytes missing", ErrNoRoom, e.Missing)
}

// Is reports that a NoRoomError is an ErrNoRoom.
func (e *NoRoomError) Is(target error) bool { return target == ErrNoRoom }

// FileContents is what is in a file. ID is that of the domain.Artifact it belongs to.
type FileContents struct {
	ID, MIME string
	Data     []byte
}

// HeldFile is what Files says about contents without reading them.
type HeldFile struct {
	ID    string
	Bytes int64
	// Written is the last time they were put, and Ours says that it was with this interface. Contents of
	// earlier versions have neither.
	Written time.Time
	Ours    bool
}

// FileRoom is how much the device has room for, for everything the app keeps there. Used and Allowed
// are both zero when it does not say.
type FileRoom struct {
	Used, Allowed int64
	// MayVanish says that the browser did not promise to keep the files when the device gets full.
	MayVanish bool
}

// Files keeps the contents of files, outside the dataset. All households on the device share it.
// Implementations must be safe for concurrent use.
type Files interface {
	// Put keeps contents. They are on the disk when it returns nil, and nothing has changed when it
	// returns an error. Contents never change under one ID: the same again renew the time, others are
	// refused with ErrExists, and only damaged ones are replaced. Without room it fails with ErrNoRoom.
	Put(ctx context.Context, contents FileContents) error
	// Get returns contents, or fails with ErrNotFound or ErrDamaged.
	Get(ctx context.Context, id string) (FileContents, error)
	// Held lists everything that is kept, also what no household knows.
	Held(ctx context.Context) ([]HeldFile, error)
	// Drop deletes those of the files that are still as they were listed. It cannot be taken back.
	Drop(ctx context.Context, files []HeldFile) error
	// Room says how much is taken.
	Room(ctx context.Context) (FileRoom, error)
	// NamedElsewhere returns those of the IDs that anything outside the open household names, or can name
	// again with an undo: what is saved of every household on the device, including this one, copies to go
	// back to, and changes that are still to be sent. When one of these places cannot be read, it fails.
	NamedElsewhere(ctx context.Context, ids []string) (map[string]bool, error)
	// Alone runs work while no other window of the app is open, and lets none open until it is done.
	// Otherwise it fails with ErrOpenElsewhere, also when it cannot tell.
	Alone(ctx context.Context, work func() error) error
}

// Files returns the store for files. It is nil when there is none.
func (k *Kernel) Files() Files { return k.files }

// DoWithFiles runs a command whose records name new files. The contents come first, so that no record
// is ever without them, and TidyFiles waits. When the contents cannot be kept, or are gone again when
// the records are about to be written, nothing is written. When the command is refused, the contents
// stay until the next TidyFiles.
//
// It returns nil only when the records are on the disk too. With ErrNotSaved the command is done, the
// receipt says what it did, and the app has not been able to save it.
//
// It must not be called from an Observer or as a part of a Together.
func (k *Kernel) DoWithFiles(ctx context.Context, contents []FileContents, cmd Command) (Receipt, error) {
	switch {
	case k.files == nil:
		return Receipt{}, fmt.Errorf("%w (%s)", ErrNoFiles, cmd.Name)
	case cmd.Plan == nil || ctx.Value(insideKey{}) != nil || seriesOf(ctx, k) != nil:
		return Receipt{}, fmt.Errorf("%w: %s needs a plan and has to be a command of its own", ErrInternal, cmd.Name)
	case !k.Allows(cmd.Needs):
		return Receipt{}, fmt.Errorf("%w (%s)", ErrForbidden, cmd.Name)
	}
	k.filesMu.Lock()
	defer k.filesMu.Unlock()
	for _, file := range contents {
		if err := k.files.Put(ctx, file); err != nil {
			k.logFailure(ctx, cmd.Name, err)
			return Receipt{}, fmt.Errorf("keep the contents of file %q: %w", file.ID, err)
		}
	}
	plan := cmd.Plan
	cmd.Plan = func(tx *Tx) error {
		if err := plan(tx); err != nil {
			return err
		}
		// A window of an earlier version may have deleted them since.
		for _, file := range contents {
			kept, err := k.files.Get(ctx, file.ID)
			if err == nil && (kept.MIME != file.MIME || !bytes.Equal(kept.Data, file.Data)) {
				err = ErrExists
			}
			if err != nil {
				return fmt.Errorf("read back the contents of file %q: %w", file.ID, err)
			}
		}
		return nil
	}
	receipt, err := k.Do(ctx, cmd)
	if err != nil || k.save == nil {
		return receipt, err
	}
	if err := k.save(ctx); err != nil {
		k.log.ErrorContext(ctx, "a command is done and not saved", "command", cmd.Name, "err", err)
		return receipt, fmt.Errorf("%w (%s): %w", ErrNotSaved, cmd.Name, err)
	}
	return receipt, nil
}

// TidyFiles deletes contents that were put with this interface and that nothing names any more, and
// returns how many. A file is named by its record and by what named returns, by a change that can still
// be undone, and by anything outside the household. When any of these cannot be read, or another window
// is open, nothing is deleted.
//
// Contents of earlier versions always stay: see StrayFiles.
func (k *Kernel) TidyFiles(ctx context.Context, named func(Reader) (map[string]bool, error)) (int, error) {
	unused := 0
	err := k.whileFilesRest(ctx, named, func(stray []HeldFile) error {
		drop := make([]HeldFile, 0, len(stray))
		for _, file := range stray {
			if file.Ours {
				drop = append(drop, file)
			}
		}
		if unused = len(drop); unused == 0 {
			return nil
		}
		k.log.InfoContext(ctx, "delete contents of files that nothing names", "files", unused)
		return k.files.Drop(ctx, drop)
	})
	if err != nil {
		return 0, err
	}
	return unused, nil
}

// StrayFiles returns the contents that nothing names, for a person to look at. Named is as in TidyFiles.
func (k *Kernel) StrayFiles(ctx context.Context, named func(Reader) (map[string]bool, error)) ([]HeldFile, error) {
	if k.files == nil {
		return nil, ErrNoFiles
	}
	return k.stray(ctx, named)
}

// DropStray deletes those of the given contents that nothing names, because a person said so, whichever
// version kept them. If one of them is named after all, none is deleted and it fails with ErrConflict.
func (k *Kernel) DropStray(ctx context.Context, files []HeldFile, named func(Reader) (map[string]bool, error)) error {
	if !k.Allows(EditRecords) {
		return fmt.Errorf("%w (files.drop)", ErrForbidden)
	}
	return k.whileFilesRest(ctx, named, func(stray []HeldFile) error {
		left := make(map[string]bool, len(stray))
		for _, file := range stray {
			left[file.ID] = true
		}
		for _, file := range files {
			if !left[file.ID] {
				return fmt.Errorf("%w: file %q", ErrConflict, file.ID)
			}
		}
		k.log.InfoContext(ctx, "delete stored files on request", "files", len(files))
		return k.files.Drop(ctx, files)
	})
}

// whileFilesRest finds the contents that nothing names and calls work with them while nobody can name
// them again: no command runs and no other window is open.
func (k *Kernel) whileFilesRest(ctx context.Context, named func(Reader) (map[string]bool, error), work func(stray []HeldFile) error) error {
	if k.files == nil {
		return ErrNoFiles
	}
	k.filesMu.Lock()
	defer k.filesMu.Unlock()
	k.commands.Lock()
	defer k.commands.Unlock()
	return k.files.Alone(ctx, func() error {
		stray, err := k.stray(ctx, named)
		if err != nil {
			return err
		}
		return work(stray)
	})
}

// stray lists what is kept before it asks who names it: contents that come later are not in the list.
func (k *Kernel) stray(ctx context.Context, named func(Reader) (map[string]bool, error)) (stray []HeldFile, err error) {
	defer func() {
		if err != nil {
			k.logFailure(ctx, "files.stray", err)
		}
	}()
	held, err := k.files.Held(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the stored files: %w", err)
	}
	here, err := Query(ctx, k, func(r Reader) (map[string]bool, error) { return k.namedHere(r, named) })
	if err != nil {
		return nil, fmt.Errorf("find what names a file: %w", err)
	}
	held = slices.DeleteFunc(held, func(file HeldFile) bool { return here[file.ID] })
	if len(held) == 0 {
		return nil, nil
	}
	ids := make([]string, len(held))
	for i, file := range held {
		ids[i] = file.ID
	}
	elsewhere, err := k.files.NamedElsewhere(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("find what names a file: %w", err)
	}
	return slices.DeleteFunc(held, func(file HeldFile) bool { return elsewhere[file.ID] }), nil
}

// namedHere returns the IDs of files that the open household names, or can name again with an undo.
func (k *Kernel) namedHere(r Reader, named func(Reader) (map[string]bool, error)) (map[string]bool, error) {
	out, err := named(r)
	if err != nil {
		return nil, err
	}
	out = maps.Clone(out)
	if out == nil {
		out = make(map[string]bool)
	}
	files, err := List(r, Artifacts)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		out[file.ID] = true
	}
	entries, err := List(r, History)
	if err != nil {
		return nil, err
	}
	now := k.Now()
	for _, entry := range entries {
		if tooOld(entry, now) {
			continue
		}
		for _, change := range entry.Changes {
			if change.Table == Artifacts.Table() {
				out[change.ID] = true
			}
		}
	}
	return out, nil
}
