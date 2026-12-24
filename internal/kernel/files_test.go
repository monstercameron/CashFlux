// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func receiptFile(id, text string) kernel.FileContents {
	return kernel.FileContents{ID: id, MIME: "text/plain", Data: []byte(text)}
}

// keep is a command that records files.
func keep(ids ...string) kernel.Command {
	return kernel.Command{Name: "test.keep", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, id := range ids {
			if err := kernel.Create(tx, kernel.Artifacts, domain.Artifact{ID: id, Name: id, Kind: "pdf"}); err != nil {
				return err
			}
		}
		return nil
	}}
}

func fileRemoval(id string) kernel.Command {
	return kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Artifacts, id)
		return err
	}}
}

func nothingElse(kernel.Reader) (map[string]bool, error) { return nil, nil }

func wantFiles(t *testing.T, files *kerneltest.Files, want ...string) {
	t.Helper()
	if got := files.IDs(); !slices.Equal(got, want) {
		t.Errorf("the store keeps %q, want %q", got, want)
	}
}

// A record that names a file is written after its contents, and only with them.
func TestDoWithFiles(t *testing.T) {
	broken := errors.New("broken")
	for name, test := range map[string]struct {
		before func(*kerneltest.Files, *kerneltest.Fixture)
		want   error
		kept   []string
	}{
		"kept":                  {nil, nil, []string{"a", "b"}},
		"the same is there":     {func(f *kerneltest.Files, _ *kerneltest.Fixture) { f.KeepEarlier("a", "text/plain", []byte("one")) }, nil, []string{"a", "b"}},
		"other contents there":  {func(f *kerneltest.Files, _ *kerneltest.Fixture) { f.KeepEarlier("a", "text/plain", []byte("two")) }, kernel.ErrExists, []string{"a"}},
		"no room for the last":  {func(f *kerneltest.Files, _ *kerneltest.Fixture) { f.Allow(4) }, kernel.ErrNoRoom, []string{"a"}},
		"the store fails":       {func(f *kerneltest.Files, _ *kerneltest.Fixture) { f.Fail("Put", broken) }, broken, nil},
		"gone before the write": {func(f *kerneltest.Files, _ *kerneltest.Fixture) { f.Fail("Get", kernel.ErrNotFound) }, kernel.ErrNotFound, []string{"a", "b"}},
		"the record is refused": {func(_ *kerneltest.Files, f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "b", Name: "another"})
		}, kernel.ErrExists, []string{"a", "b"}},
		"a viewer": {func(_ *kerneltest.Files, f *kerneltest.Fixture) { f.Identity.Become(domain.RoleViewer) }, kernel.ErrForbidden, nil},
	} {
		t.Run(name, func(t *testing.T) {
			files := &kerneltest.Files{}
			f := kerneltest.New(t, kerneltest.WithFiles(files))
			if test.before != nil {
				test.before(files, f)
			}
			before := len(kerneltest.All(t, f, kernel.Artifacts))
			receipt, err := f.DoWithFiles(t.Context(), []kernel.FileContents{receiptFile("a", "one"), receiptFile("b", "two")}, keep("a", "b"))
			if !errors.Is(err, test.want) || (err == nil) != receipt.Changed() {
				t.Fatalf("got %+v, %v, want %v", receipt, err, test.want)
			}
			if records := len(kerneltest.All(t, f, kernel.Artifacts)) - before; (err == nil) != (records == 2) || err != nil && records != 0 {
				t.Errorf("%d records written", records)
			}
			wantFiles(t, files, test.kept...)
		})
	}
}

func TestNoRoomSaysHowMuch(t *testing.T) {
	files := &kerneltest.Files{}
	files.Allow(5)
	f := kerneltest.New(t, kerneltest.WithFiles(files))
	_, err := f.DoWithFiles(t.Context(), []kernel.FileContents{receiptFile("a", "12345678")}, keep("a"))
	var room *kernel.NoRoomError
	if !errors.As(err, &room) || room.Missing != 3 {
		t.Errorf("got %v", err)
	}
	if room != nil && room.Error() != "kernel: there is no room for the file: 3 bytes missing" {
		t.Errorf("got %q", room.Error())
	}
}

// A command with files is only finished when it is on the disk.
func TestDoWithFilesWaitsForTheDisk(t *testing.T) {
	full := errors.New("the disk is full")
	var saving func(context.Context) error
	f := kerneltest.New(t, kerneltest.WithFiles(&kerneltest.Files{}), func(cfg *kernel.Config) {
		cfg.Save = func(ctx context.Context) error { return saving(ctx) }
	})
	saved := 0
	saving = func(context.Context) error {
		saved = len(kerneltest.All(t, f, kernel.Artifacts))
		return nil
	}
	if _, err := f.DoWithFiles(t.Context(), []kernel.FileContents{receiptFile("a", "one")}, keep("a")); err != nil || saved != 1 {
		t.Errorf("got %v, and %d records were saved", err, saved)
	}
	saving = func(context.Context) error { return full }
	receipt, err := f.DoWithFiles(t.Context(), []kernel.FileContents{receiptFile("b", "two")}, keep("b"))
	if !errors.Is(err, kernel.ErrNotSaved) || !errors.Is(err, full) || !receipt.Changed() {
		t.Errorf("got %+v, %v", receipt, err)
	}
}

func TestDoWithFilesNeedsItsOwnCommand(t *testing.T) {
	without := kerneltest.New(t)
	if _, err := without.DoWithFiles(t.Context(), nil, keep()); !errors.Is(err, kernel.ErrNoFiles) || without.Files() != nil {
		t.Errorf("without a store: got %v", err)
	}
	if _, err := without.TidyFiles(t.Context(), nothingElse); !errors.Is(err, kernel.ErrNoFiles) {
		t.Errorf("tidying without a store: got %v", err)
	}
	if _, err := without.StrayFiles(t.Context(), nothingElse); !errors.Is(err, kernel.ErrNoFiles) {
		t.Errorf("looking without a store: got %v", err)
	}
	f := kerneltest.New(t, kerneltest.WithFiles(&kerneltest.Files{}))
	if _, err := f.DoWithFiles(t.Context(), nil, kernel.Command{Name: "test.none", Needs: kernel.EditRecords}); !errors.Is(err, kernel.ErrInternal) || f.Files() == nil {
		t.Errorf("without a plan: got %v", err)
	}
	inside := func(ctx context.Context) error {
		_, err := f.DoWithFiles(ctx, nil, keep("a"))
		if !errors.Is(err, kernel.ErrInternal) {
			t.Errorf("inside another command: got %v", err)
		}
		return nil
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.outer", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error { return inside(tx.Context()) }}); err != nil {
		t.Error(err)
	}
	if _, err := f.Together(t.Context(), kernel.Command{Name: "test.series", Needs: kernel.EditRecords}, func(ctx context.Context, _ *kernel.Tx) error { return inside(ctx) }); err != nil {
		t.Error(err)
	}
}

// untidy is a store with every reason to keep contents, and the names of those that nothing names.
func untidy(t *testing.T) (*kerneltest.Files, *kerneltest.Fixture, func(kernel.Reader) (map[string]bool, error)) {
	t.Helper()
	files := &kerneltest.Files{}
	f := kerneltest.New(t, kerneltest.WithFiles(files))
	for _, id := range []string{"recorded", "removed"} {
		if _, err := f.DoWithFiles(t.Context(), []kernel.FileContents{receiptFile(id, id)}, keep(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.Do(t.Context(), fileRemoval("removed")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"copied", "linked", "stray"} {
		if err := files.Put(t.Context(), receiptFile(id, id)); err != nil {
			t.Fatal(err)
		}
	}
	files.NameElsewhere("copied", true)
	files.KeepEarlier("earlier", "text/plain", []byte("earlier"))
	return files, f, func(kernel.Reader) (map[string]bool, error) { return map[string]bool{"linked": true}, nil }
}

// Only contents of this version go by themselves, and only when nothing can name them again.
func TestTidyFiles(t *testing.T) {
	files, f, named := untidy(t)
	tidy := func(want int) {
		t.Helper()
		if n, err := f.TidyFiles(t.Context(), named); err != nil || n != want {
			t.Fatalf("got %d, %v, want %d", n, err, want)
		}
	}
	tidy(1)
	wantFiles(t, files, "copied", "earlier", "linked", "recorded", "removed")
	tidy(0)
	f.Clock.Set(kerneltest.Now.AddDate(0, 0, 91)) // the removal can no longer be undone
	files.NameElsewhere("copied", false)
	tidy(2)
	wantFiles(t, files, "earlier", "linked", "recorded")
}

// When one of the places that can name a file cannot be read, nothing is deleted.
func TestTidyFilesStopsWhenItCannotTell(t *testing.T) {
	broken := errors.New("broken")
	all := []string{"copied", "earlier", "linked", "recorded", "removed", "stray"}
	for _, method := range []string{"NamedElsewhere", "Held", "Alone", "Drop"} {
		files, f, named := untidy(t)
		files.Fail(method, broken)
		if n, err := f.TidyFiles(t.Context(), named); n != 0 || !errors.Is(err, broken) {
			t.Errorf("%s: got %d, %v", method, n, err)
		}
		wantFiles(t, files, all...)
	}
	files, f, named := untidy(t)
	if _, err := f.TidyFiles(t.Context(), func(kernel.Reader) (map[string]bool, error) { return nil, broken }); !errors.Is(err, broken) {
		t.Errorf("the records: got %v", err)
	}
	files.OpenOther(true)
	if _, err := f.TidyFiles(t.Context(), named); !errors.Is(err, kernel.ErrOpenElsewhere) {
		t.Errorf("another window: got %v", err)
	}
	files.OpenOther(false)
	for _, table := range []string{kernel.Artifacts.Table(), kernel.History.Table()} {
		_, f, _ := untidy(t)
		f.Unreadable("a table that cannot be read")
		f.Store.Write(t, table, "bad", "not a record")
		if _, err := f.TidyFiles(t.Context(), named); err == nil {
			t.Errorf("an unreadable table %s is no reason to stop", table)
		}
	}
	wantFiles(t, files, all...)
}

// A removal can be undone for 90 days, and then the contents are back too.
func TestUndoneRemovalHasItsContents(t *testing.T) {
	files, f, named := untidy(t)
	removed, err := f.Do(t.Context(), fileRemoval("recorded"))
	if err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(kerneltest.Now.AddDate(0, 0, 89))
	if _, err := f.TidyFiles(t.Context(), named); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), removed); err != nil {
		t.Fatal(err)
	}
	if got, err := files.Get(t.Context(), "recorded"); err != nil || string(got.Data) != "recorded" {
		t.Errorf("got %q, %v", got.Data, err)
	}
}

// slow is a store that starts to tidy as soon as contents are in it, before their record is.
type slow struct {
	*kerneltest.Files
	stored func()
}

func (s slow) Put(ctx context.Context, contents kernel.FileContents) error {
	err := s.Files.Put(ctx, contents)
	s.stored()
	return err
}

func TestTidyFilesWaitsForTheRecord(t *testing.T) {
	files := slow{Files: &kerneltest.Files{}}
	var f *kerneltest.Fixture
	done := make(chan error, 1)
	files.stored = func() {
		go func() {
			_, err := f.TidyFiles(t.Context(), nothingElse)
			done <- err
		}()
		time.Sleep(20 * time.Millisecond) // enough for it to delete, if nothing holds it up
	}
	f = kerneltest.New(t, func(cfg *kernel.Config) { cfg.Files = files })
	if _, err := f.DoWithFiles(t.Context(), []kernel.FileContents{receiptFile("a", "one")}, keep("a")); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	wantFiles(t, files.Files, "a")
}

// Contents of earlier versions, or of unknown origin, go only when a person says so.
func TestStrayFiles(t *testing.T) {
	files, f, named := untidy(t)
	stray, err := f.StrayFiles(t.Context(), named)
	if err != nil || len(stray) != 2 || stray[0].ID != "earlier" || stray[0].Ours || stray[0].Bytes != 7 || !stray[0].Written.IsZero() || !stray[1].Ours {
		t.Fatalf("got %+v, %v", stray, err)
	}
	f.Identity.Become(domain.RoleViewer)
	if err := f.DropStray(t.Context(), stray, named); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: got %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	if _, err := f.DoWithFiles(t.Context(), []kernel.FileContents{receiptFile("stray", "stray")}, keep("stray")); err != nil {
		t.Fatal(err)
	}
	files.OpenOther(true)
	if err := f.DropStray(t.Context(), stray, named); !errors.Is(err, kernel.ErrOpenElsewhere) {
		t.Errorf("another window: got %v", err)
	}
	files.OpenOther(false)
	if err := f.DropStray(t.Context(), stray, named); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("one of them has a record by now: got %v", err)
	}
	wantFiles(t, files, "copied", "earlier", "linked", "recorded", "removed", "stray")
	if err := f.DropStray(t.Context(), stray[:1], named); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, files, "copied", "linked", "recorded", "removed", "stray")
}
