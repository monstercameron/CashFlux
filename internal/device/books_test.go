// SPDX-License-Identifier: MIT

package device_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

func TestWorkspaces(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.AddBook(ctx, "boat", " Boat "))
	fill(t, f.app, "boat-loan")
	if got := f.names(t); got != "Boat, Household" {
		t.Errorf("workspaces %s", got)
	}
	const badName = "name: " + settings.ProblemName
	refused(t, f.AddBook(ctx, "b2", "boat"), badName)
	refused(t, f.AddBook(ctx, "b2", " "), badName)
	long := strings.Repeat("ä", 101)
	refused(t, f.AddBook(ctx, "b2", long), "name: "+settings.ProblemTooLong)
	refused(t, f.RenameBook(ctx, "boat", long), "name: "+settings.ProblemTooLong)
	refused(t, f.AddBook(ctx, "b2", "\u200b"), badName)
	refused(t, f.RenameBook(ctx, "boat", "\u200b"), badName)
	refused(t, f.RenameBook(ctx, "boat", "HOUSEHOLD"), badName)
	ok(t, f.RenameBook(ctx, "boat", "Sailing boat"))
	ok(t, f.OpenBook(ctx, "default"))
	ok(t, f.OpenBook(ctx, "default"))
	if f.accounts() != "checking savings" {
		t.Errorf("open %s", f.accounts())
	}
	f.keepsSecrets(t)
	if safety := must(t, f.Safety); safety.Here != (settings.Amounts{Workspaces: 2, Accounts: 3, Transactions: 2}) || safety.Household != "Household" {
		t.Errorf("safety %+v", safety)
	}
	ok(t, f.StartWith(ctx, "boat"))
	if books := must(t, f.Books); books.StartWith != "boat" {
		t.Errorf("starts with %q", books.StartWith)
	}

	refused(t, failed(f.RemoveBook(ctx, "default")), ": "+settings.ProblemOpen)
	file := must(t, with(f.BookFile, "boat"))
	kept := must(t, with(f.RemoveBook, "boat"))
	if kept.Why != settings.CopyRemoved || kept.Workspace != "Sailing boat" || f.names(t) != "Household" {
		t.Errorf("removed %+v, left %s", kept, f.names(t))
	}
	if back := must(t, with(f.GoBack, kept.ID)); back != (settings.Copy{}) || f.names(t) != "Household, Sailing boat" {
		t.Errorf("back %+v, %s", back, f.names(t))
	}
	in := f.read(t, file.Data, "")
	if in.Kind != settings.IncomingWorkspace || len(in.Added) != 1 {
		t.Errorf("read %+v", in)
	}
	if copied := must(t, with(f.Accept, in.ID)); copied != nil || f.names(t) != "Sailing boat 2, Household, Sailing boat" || f.accounts() != "boat-loan" {
		t.Errorf("%+v, %s, %s", copied, f.names(t), f.accounts())
	}

	for name, err := range map[string]error{
		"open": f.OpenBook(ctx, "x"), "rename": f.RenameBook(ctx, "x", "y"), "start": f.StartWith(ctx, "x"), "remove copy": f.RemoveCopy(ctx, "x"),
		"remove": failed(f.RemoveBook(ctx, "x")), "file": failed(f.BookFile(ctx, "x")), "back": failed(f.GoBack(ctx, "x")), "copy": failed(f.CopyFile(ctx, "x")),
		"accept": failed(f.Accept(ctx, "x")), "handed": f.Handed(ctx, "x"),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := f.AddBook(ctx, "boat", "Another"); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("added twice: %v", err)
	}
}

func TestCopies(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	// An earlier version wrote the first one.
	f.drawer.values["cashflux:checkpoints"] = `[{"id":"old","at":"2026-01-02T03:04:05Z","label":"Import","size":2}]`
	f.drawer.values["cashflux:checkpoint-data:old"] = `{`
	var ids []string
	for range 4 {
		ids = append(ids, must(t, f.StartSample).ID)
	}
	safety := must(t, f.Safety)
	copies := safety.Copies
	if len(copies) != 5 || copies[4].ID != "old" || copies[4].Why != settings.CopyBulk || copies[4].Workspace != "Household" || copies[3].ID != ids[0] || !safety.Sample {
		t.Fatalf("copies %+v", copies)
	}
	refused(t, failed(f.GoBack(ctx, "old")), ": "+settings.ProblemDamaged)
	must(t, f.StartSample)
	if err := failed(f.GoBack(ctx, "old")); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("the oldest copy is still there: %v", err)
	}
	for _, each := range must(t, f.Safety).Copies {
		ok(t, f.RemoveCopy(ctx, each.ID))
	}
	for name := range f.drawer.values {
		if strings.HasPrefix(name, "cashflux:checkpoint") {
			t.Errorf("%s is left", name)
		}
	}
}

func TestNothingHappensWhenSavingFails(t *testing.T) {
	f := home(t)
	ok(t, f.AddBook(t.Context(), "boat", "Boat"))
	ok(t, f.OpenBook(t.Context(), "default"))
	kept := must(t, f.StartSample)
	must(t, with(f.GoBack, kept.ID))
	ok(t, f.SetKey(t.Context(), settings.KeyDraft{Key: rightKey, Remember: true}))
	file := must(t, with(f.Backup, ""))
	in := f.read(t, file.Data, "")
	before, told := fmt.Sprint(f.drawer.values), len(f.told.receipts)
	commands := map[string]func(context.Context) error{
		"accept": func(ctx context.Context) error { return failed(f.Accept(ctx, in.ID)) },
		"back":   func(ctx context.Context) error { return failed(f.GoBack(ctx, kept.ID)) },
		"sample": func(ctx context.Context) error { return failed(f.StartSample(ctx)) },
		"open":   func(ctx context.Context) error { return f.OpenBook(ctx, "boat") },
		"add":    func(ctx context.Context) error { return f.AddBook(ctx, "new", "New") },
		"rename": func(ctx context.Context) error { return f.RenameBook(ctx, "boat", "New") },
		"remove": func(ctx context.Context) error { return failed(f.RemoveBook(ctx, "boat")) },
		"handed": func(ctx context.Context) error { return f.Handed(ctx, file.ID) },
		"erase":  func(ctx context.Context) error { return failed(f.Erase(ctx, "household")) },
		"key":    func(ctx context.Context) error { return f.SetKey(ctx, settings.KeyDraft{Key: rightKey}) },
		"on":     func(ctx context.Context) error { return f.SetAIMode(ctx, settings.AIKey) },
		"forget": func(ctx context.Context) error { return f.RememberKey(ctx, false) },
		"no key": func(ctx context.Context) error { return f.RemoveKey(ctx) },
	}
	broken := errors.New("broken")
	for name, command := range commands {
		t.Run(name, func(t *testing.T) {
			f.drawer.fails = device.ErrNoRoom
			refused(t, command(t.Context()), ": "+settings.ProblemNoRoom)
			f.drawer.fails = broken
			if err := command(t.Context()); !errors.Is(err, broken) {
				t.Errorf("got %v", err)
			}
		})
	}
	if f.accounts() != "checking savings" || fmt.Sprint(f.drawer.values) != before || len(f.told.receipts) != told {
		t.Errorf("something changed: %s, %d receipts", f.accounts(), len(f.told.receipts)-told)
	}
}

// What cannot be read is never taken for empty: whichever read fails, the command says so and changes
// nothing, and it still works afterwards.
func TestNothingIsTakenForEmpty(t *testing.T) {
	for name, command := range map[string]func(ctx context.Context, f *fixture, copyID, boatCopy, incoming string) error{
		"accept":       func(ctx context.Context, f *fixture, _, _, in string) error { return failed(f.Accept(ctx, in)) },
		"access":       func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.Access(ctx)) },
		"add":          func(ctx context.Context, f *fixture, _, _, _ string) error { return f.AddBook(ctx, "new", "New") },
		"ask":          func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.Ask(ctx, "q")) },
		"back":         func(ctx context.Context, f *fixture, id, _, _ string) error { return failed(f.GoBack(ctx, id)) },
		"back to boat": func(ctx context.Context, f *fixture, _, id, _ string) error { return failed(f.GoBack(ctx, id)) },
		"backup":       func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.Backup(ctx, "")) },
		"books":        func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.Books(ctx)) },
		"copy":         func(ctx context.Context, f *fixture, id, _, _ string) error { return failed(f.CopyFile(ctx, id)) },
		"erase":        func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.Erase(ctx, "Household")) },
		"file":         func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.BookFile(ctx, "boat")) },
		"key": func(ctx context.Context, f *fixture, _, _, _ string) error {
			return f.SetKey(ctx, settings.KeyDraft{Key: rightKey})
		},
		"model":       func(ctx context.Context, f *fixture, _, _, _ string) error { return f.SetModel(ctx, "large") },
		"old key":     func(ctx context.Context, f *fixture, _, _, _ string) error { return f.RemoveOldWebKey(ctx) },
		"on":          func(ctx context.Context, f *fixture, _, _, _ string) error { return f.SetAIMode(ctx, settings.AIKey) },
		"open":        func(ctx context.Context, f *fixture, _, _, _ string) error { return f.OpenBook(ctx, "boat") },
		"remove":      func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.RemoveBook(ctx, "boat")) },
		"remove copy": func(ctx context.Context, f *fixture, id, _, _ string) error { return f.RemoveCopy(ctx, id) },
		"remove key":  func(ctx context.Context, f *fixture, _, _, _ string) error { return f.RemoveKey(ctx) },
		"remember":    func(ctx context.Context, f *fixture, _, _, _ string) error { return f.RememberKey(ctx, false) },
		"rename":      func(ctx context.Context, f *fixture, _, _, _ string) error { return f.RenameBook(ctx, "boat", "New") },
		"safety":      func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.Safety(ctx)) },
		"sample":      func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.StartSample(ctx)) },
		"service":     func(ctx context.Context, f *fixture, _, _, _ string) error { return failed(f.Service(ctx)) },
		"start":       func(ctx context.Context, f *fixture, _, _, _ string) error { return f.StartWith(ctx, "boat") },
	} {
		t.Run(name, func(t *testing.T) {
			f, ctx := home(t), t.Context()
			ok(t, f.SetKey(ctx, settings.KeyDraft{Key: rightKey, Remember: true}))
			ok(t, f.SetAIMode(ctx, settings.AIKey))
			ok(t, f.AddBook(ctx, "boat", "Boat"))
			fill(t, f.app, "boat-loan")
			boatCopy := must(t, f.StartSample).ID
			ok(t, f.OpenBook(ctx, "default"))
			copyID := must(t, f.StartSample).ID
			in := f.read(t, must(t, with(f.Backup, "")).Data, "")
			before, open := fmt.Sprint(f.drawer.values), f.accounts()
			f.drawer.unread = errors.New("broken")
			for at := 1; ; at++ {
				f.drawer.failsAt = at
				err := command(ctx, f, copyID, boatCopy, in.ID)
				if f.drawer.failsAt > 0 { // all reads went well
					ok(t, err)
					if at == 1 {
						t.Error("it reads nothing")
					}
					return
				}
				if !errors.Is(err, f.drawer.unread) || fmt.Sprint(f.drawer.values) != before || f.accounts() != open {
					t.Fatalf("read %d fails: got %v", at, err)
				}
			}
		})
	}
}

func TestLastBackup(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	refused(t, failed(f.Backup(ctx, "short")), "passphrase: "+settings.ProblemPassphrase)
	refused(t, failed(f.Backup(ctx, "123456789012")), "passphrase: "+settings.ProblemPassphraseEasy)
	ok(t, f.app.SetSettingKV("cashflux:lastBackupAt", "2020-01-02T03:04:05Z"))
	if s := must(t, f.Safety); s.Backup.At.Year() != 2020 || s.Synced {
		t.Errorf("backup %+v", s.Backup)
	}
	file := must(t, with(f.Backup, "correct horse battery"))
	if s := must(t, f.Safety); s.Backup.At.Year() != 2020 {
		t.Error("it counts before the browser took it")
	}
	ok(t, f.Handed(ctx, file.ID))
	s := must(t, f.Safety)
	raw, _ := f.app.GetSettingKV("cashflux:lastBackupAt")
	if at, err := time.Parse(time.RFC3339, raw); err != nil || !s.Backup.Encrypted || s.Backup.At.Year() == 2020 || at.Unix() != s.Backup.At.Unix() {
		t.Errorf("backup %+v, in the household %q", s.Backup, raw)
	}
	if last := f.told.receipts[len(f.told.receipts)-1]; last.Command != "device.handed" {
		t.Errorf("told %+v", last)
	}
}

func TestErase(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	ok(t, f.AddBook(ctx, "boat", "Boat"))
	fill(t, f.app, "boat-loan")
	must(t, f.StartSample)
	refused(t, failed(f.Erase(ctx, "")), "name: "+settings.ProblemOtherName)
	refused(t, failed(f.Erase(ctx, "Household")), "name: "+settings.ProblemOtherName)
	gone := must(t, with(f.Erase, "  BOAT "))
	if gone.Leave != "/" || len(f.drawer.values) != 0 || f.accounts() != "" || f.app.Settings().OpenAIKey != "" {
		t.Errorf("%+v, %d values and %q are left", gone, len(f.drawer.values), f.accounts())
	}
	if _, there := f.app.GetSettingKV("cashflux:websearch-key"); there {
		t.Error("a key is left")
	}
}

// A workspace whose records are gone does not open as an empty one, which would then be saved in its place.
func TestABlankWorkspaceDoesNotOpen(t *testing.T) {
	for _, blank := range []string{"{}", "null", `{"schemaVersion":3}`} {
		f := home(t)
		ok(t, f.AddBook(t.Context(), "boat", "Boat"))
		ok(t, f.OpenBook(t.Context(), saved.DefaultWorkspace))
		bundle := map[string]string{"cashflux:dataset": blank}
		raw, err := json.Marshal(bundle)
		ok(t, err)
		f.drawer.values["cashflux:ws-data:boat"] = string(raw)
		if err := f.OpenBook(t.Context(), "boat"); err == nil {
			t.Errorf("%s opens", blank)
		}
		if got := f.drawer.values["cashflux:ws-data:boat"]; got != string(raw) {
			t.Errorf("%s was written over with %.80s", blank, got)
		}
	}
}

func TestReadBackupSanitizesEmptyAndOverlongWorkspaceNames(t *testing.T) {
	f := home(t)
	ctx := t.Context()
	longName := strings.Repeat("W", 10_000)
	reg := fmt.Sprintf(`{"workspaces":[{"id":"w1","name":"\u200b"},{"id":"w2","name":%q,"color":"url(evil)"}],"activeId":"w1"}`, longName)
	ds := `{"schemaVersion":3,"accounts":[],"transactions":[]}`
	env, err := json.Marshal(map[string]any{
		"schemaVersion":     1,
		"datasets":          []string{ds, ds},
		"workspaceRegistry": reg,
	})
	ok(t, err)

	in, err := f.Read(ctx, "backup.json", env, "")
	ok(t, err)
	if _, err := f.Accept(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	books := must(t, f.Books)
	byID := map[string]settings.Book{}
	for _, b := range books.List {
		byID[b.ID] = b
	}
	if got := byID["w1"].Name; got != "Workspace" {
		t.Errorf("w1 name = %q, want %q", got, "Workspace")
	}
	if got := len([]rune(byID["w2"].Name)); got > 100 {
		t.Errorf("w2 name rune length = %d, want <= 100", got)
	}
	var rawReg struct {
		Workspaces []struct {
			ID    string `json:"id"`
			Color string `json:"color"`
		} `json:"workspaces"`
	}
	ok(t, json.Unmarshal([]byte(f.drawer.values["cashflux:workspaces"]), &rawReg))
	for _, w := range rawReg.Workspaces {
		if w.ID == "w2" && w.Color != "" {
			t.Errorf("w2 invalid color kept: %q", w.Color)
		}
	}

	// Single workspace file also caps name length and drops invalid color.
	bookRaw, err := json.Marshal(map[string]any{
		"version": 1,
		"name":    longName,
		"color":   "not-a-color",
		"bundle":  map[string]string{"cashflux:dataset": ds},
	})
	ok(t, err)
	in2, err := f.Read(ctx, "ws.json", bookRaw, "")
	ok(t, err)
	if len(in2.Added) != 1 || len([]rune(in2.Added[0])) > 100 {
		t.Errorf("workspace file name = %v, want rune len <= 100", in2.Added)
	}
}
