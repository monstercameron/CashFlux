// SPDX-License-Identifier: MIT

package kerneltest

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Files is an in-memory kernel.Files. The zero value is empty and has room for everything.
type Files struct {
	mu        sync.Mutex
	kept      map[string]file
	last      time.Time
	allowed   int64
	elsewhere map[string]bool
	fails     map[string]error
	otherOpen bool
}

type file struct {
	kernel.FileContents
	written       time.Time
	ours, damaged bool
}

var _ kernel.Files = (*Files)(nil)

// WithFiles gives a Fixture this store.
func WithFiles(files *Files) func(*kernel.Config) {
	return func(cfg *kernel.Config) { cfg.Files = files }
}

// Fail makes a method, such as "Put" or "NamedElsewhere", fail with err. Pass nil to stop.
func (f *Files) Fail(method string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails == nil {
		f.fails = make(map[string]error)
	}
	f.fails[method] = err
}

// Allow sets how many bytes there is room for.
func (f *Files) Allow(bytes int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allowed = bytes
}

// NameElsewhere says that something outside the household names a file.
func (f *Files) NameElsewhere(id string, named bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.elsewhere == nil {
		f.elsewhere = make(map[string]bool)
	}
	f.elsewhere[id] = named
}

// OpenOther says whether another window of the app is open.
func (f *Files) OpenOther(open bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.otherOpen = open
}

// KeepEarlier stores contents as an earlier version did.
func (f *Files) KeepEarlier(id, mime string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.set(file{FileContents: kernel.FileContents{ID: id, MIME: mime, Data: data}})
}

// Damage makes the contents of a file unreadable.
func (f *Files) Damage(tb testing.TB, id string) {
	tb.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	kept, ok := f.kept[id]
	if !ok {
		tb.Fatalf("there is no file %q to damage", id)
	}
	kept.damaged = true
	f.kept[id] = kept
}

// Lose takes the contents of a file away, as clearing the browser does.
func (f *Files) Lose(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.kept, id)
}

// IDs lists what is kept.
func (f *Files) IDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.kept))
}

func (f *Files) set(kept file) {
	if f.kept == nil {
		f.kept = make(map[string]file)
	}
	kept.Data = bytes.Clone(kept.Data)
	f.kept[kept.ID] = kept
}

// Put implements kernel.Files.
func (f *Files) Put(_ context.Context, contents kernel.FileContents) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fails["Put"]; err != nil {
		return err
	}
	kept, ok := f.kept[contents.ID]
	if ok && !kept.damaged && (kept.MIME != contents.MIME || !bytes.Equal(kept.Data, contents.Data)) {
		return fmt.Errorf("%w (file %q)", kernel.ErrExists, contents.ID)
	}
	if missing := f.used() - int64(len(kept.Data)) + int64(len(contents.Data)) - f.allowed; f.allowed > 0 && missing > 0 {
		return &kernel.NoRoomError{Missing: missing}
	}
	// No two writings have the same time.
	f.last = later(Now, f.last.Add(time.Millisecond))
	f.set(file{FileContents: contents, written: f.last, ours: true})
	return nil
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (f *Files) used() int64 {
	sum := int64(0)
	for _, kept := range f.kept {
		sum += int64(len(kept.Data))
	}
	return sum
}

// Get implements kernel.Files.
func (f *Files) Get(_ context.Context, id string) (kernel.FileContents, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept, ok := f.kept[id]
	switch {
	case f.fails["Get"] != nil:
		return kernel.FileContents{}, f.fails["Get"]
	case !ok:
		return kernel.FileContents{}, fmt.Errorf("%w (file %q)", kernel.ErrNotFound, id)
	case kept.damaged:
		return kernel.FileContents{}, fmt.Errorf("%w (file %q)", kernel.ErrDamaged, id)
	}
	out := kept.FileContents
	out.Data = bytes.Clone(out.Data)
	return out, nil
}

// Held implements kernel.Files.
func (f *Files) Held(context.Context) ([]kernel.HeldFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fails["Held"]; err != nil {
		return nil, err
	}
	out := make([]kernel.HeldFile, 0, len(f.kept))
	for _, id := range slices.Sorted(maps.Keys(f.kept)) {
		out = append(out, f.kept[id].held())
	}
	return out, nil
}

func (f file) held() kernel.HeldFile {
	return kernel.HeldFile{ID: f.ID, Bytes: int64(len(f.Data)), Written: f.written, Ours: f.ours}
}

// Drop implements kernel.Files.
func (f *Files) Drop(_ context.Context, files []kernel.HeldFile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fails["Drop"]; err != nil {
		return err
	}
	for _, listed := range files {
		if kept, ok := f.kept[listed.ID]; ok && kept.held() == listed {
			delete(f.kept, listed.ID)
		}
	}
	return nil
}

// Room implements kernel.Files.
func (f *Files) Room(context.Context) (kernel.FileRoom, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fails["Room"]; err != nil {
		return kernel.FileRoom{}, err
	}
	return kernel.FileRoom{Used: f.used(), Allowed: f.allowed}, nil
}

// NamedElsewhere implements kernel.Files.
func (f *Files) NamedElsewhere(context.Context, []string) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fails["NamedElsewhere"]; err != nil {
		return nil, err
	}
	return maps.Clone(f.elsewhere), nil
}

// Alone implements kernel.Files.
func (f *Files) Alone(_ context.Context, work func() error) error {
	f.mu.Lock()
	open, err := f.otherOpen, f.fails["Alone"]
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if open {
		return kernel.ErrOpenElsewhere
	}
	return work()
}
