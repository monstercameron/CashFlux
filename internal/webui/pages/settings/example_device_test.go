// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// whole is the example with everything that the app will be able to do.
type whole struct {
	example
	look    settings.Appearance
	safety  settings.Safety
	service settings.Service
	books   settings.Books
	sync    settings.SyncStatus
	lock    settings.LockStatus
	signIns map[string]settings.SavedSignIn
}

// WholeExample is for the tests: the sections that Example leaves out are built too.
func WholeExample() settings.API {
	made := newExample()
	e := &whole{example: example{cur: made.cur, cal: made.cal, fields: made.fields, rules: made.rules}, look: exampleLook()}
	e.cur.CanLookUp, e.rules.Outside = true, settings.PermissionOff
	last := len(e.rules.Rules) - 1
	e.rules.Rules = slices.Insert(e.rules.Rules, last, settings.AlertRule{Kind: settings.AlertBackup, On: true, Asks: settings.AsksRhythm, Rhythm: settings.Monthly})
	e.onDevice()
	return e
}

// SavingPage is the page of an app that saves the household.
func SavingPage(area settings.API) router.PageFunc { return on(area, true) }

func (e *whole) Page(ctx context.Context) (settings.Page, error) {
	out, err := e.example.Page(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	out.Opening = settings.Opening{Sample: e.safety.Sample, Synced: e.sync.State == settings.SyncDone, Backup: e.safety.Backup.At}
	out.Summary.AI, out.Summary.Backup, out.Summary.Sync = e.service.Mode, e.safety.Backup.At, e.sync.State
	out.Summary.Locked, out.Summary.Workspaces = e.lock.On, len(e.books.List)
	return out, err
}

// onDevice makes up what is on the device: copies, workspaces, a lock and no server.
func (e *whole) onDevice() {
	here := settings.Amounts{Workspaces: 2, Accounts: 9, Transactions: 4112, Budgets: 14, Goals: 5, Files: 62}
	at := func(day, hour, minute int) time.Time {
		return exampleDay(time.December, day).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}
	e.safety = settings.Safety{
		Today: exampleToday, CanEdit: true, Household: "Home", Backup: settings.LastBackup{At: at(14, 18, 5), Encrypted: true}, Findings: 3, Here: here,
		Copies: []settings.Copy{
			{ID: "c1", Workspace: "Home", At: at(20, 9, 41), Why: settings.CopyImport, Count: 214},
			{ID: "c2", Workspace: "Lantern Street Pottery and Workshops", At: at(12, 16, 20), Why: settings.CopyReplace},
			{ID: "c3", Workspace: "Boat", At: at(2, 11, 0), Why: settings.CopyRemoved},
		},
	}
	e.service = settings.Service{
		CanReach: true, CanEdit: true, Mode: settings.AIKey, KeyEnd: "4f2a", Model: "example-large", Models: []string{"example-large", "example-small"},
		Spent: money.New(1240, "USD"), Text: settings.AIText{Instructions: "Keep it short.", Facts: []string{"We are saving for a house.", "Ben is paid every two weeks."}},
	}
	e.books = settings.Books{List: []settings.Book{
		{ID: "home", Name: "Home", Open: true, Amounts: settings.Amounts{Accounts: 7, Transactions: 3980}},
		{ID: "shop", Name: "Lantern Street Pottery and Workshops", Amounts: settings.Amounts{Accounts: 2, Transactions: 132}},
	}}
	e.sync = settings.SyncStatus{Today: exampleToday, Household: "Home", Here: here}
	e.lock = settings.LockStatus{On: true, NeedsOld: true, Minutes: 5, CanDeviceUnlock: true}
	e.signIns = map[string]settings.SavedSignIn{
		"everyday": {AccountID: "everyday", Account: "Everyday Checking", User: "ana.example", Address: "https://bank.example", HasPassword: true},
		"card":     {AccountID: "card", Account: "Travel Card", User: "ben.example"},
	}
}

func (e *whole) SetOutside(_ context.Context, on bool) (settings.Permission, error) {
	state := settings.PermissionOff
	if on {
		state = settings.PermissionOn
	}
	return state, e.change(func() error { e.rules.Outside = state; return nil })
}

// AskLasting is refused the first time, as a browser may do.
func (e *whole) AskLasting(context.Context) (settings.Permission, error) {
	got := settings.PermissionRefused
	if e.safety.Lasting == got {
		got = settings.PermissionOn
	}
	return got, e.change(func() error { e.safety.Lasting = got; return nil })
}

func (e *whole) Safety(context.Context) (settings.Safety, error) { return read(&e.example, &e.safety) }

func exampleFile(name string) (settings.File, error) {
	return settings.File{ID: name, Name: name, Type: "text/plain", Data: []byte("This file is made up. There is no data in it.")}, nil
}

func (e *whole) Backup(_ context.Context, passphrase string) (settings.File, error) {
	if passphrase != "" && len(passphrase) < 12 {
		return settings.File{}, refused("passphrase", settings.ProblemPassphrase)
	}
	return exampleFile("cashflux-example-backup.txt")
}

func (e *whole) Export(_ context.Context, kind settings.ExportKind) (settings.File, error) {
	return exampleFile("cashflux-example-" + string(kind) + ".txt")
}

func (e *whole) Handed(context.Context, string) error {
	return e.change(func() error { e.safety.Backup.At = exampleToday; return nil })
}

// Read takes any file for a backup of two workspaces. One with "locked" in its name wants the
// passphrase "example passphrase", and a CSV is a list of transactions.
func (e *whole) Read(_ context.Context, name string, _ []byte, passphrase string) (settings.Incoming, error) {
	switch {
	case strings.HasSuffix(name, ".csv"):
		return settings.Incoming{ID: name, Kind: settings.IncomingTransactions}, nil
	case !strings.Contains(name, "locked"):
	case passphrase == "":
		return settings.Incoming{}, refused("passphrase", settings.ProblemNeedsPassphrase)
	case passphrase != "example passphrase":
		return settings.Incoming{}, refused("passphrase", settings.ProblemWrongPassphrase)
	}
	return settings.Incoming{ID: name, Kind: settings.IncomingBackup, Made: exampleDay(time.December, 14), Added: []string{"Boat"}, NeedsOwner: strings.Contains(name, "owner"), Compare: []settings.Comparison{{
		Workspace: "Home", Now: settings.Amounts{Accounts: 7, Transactions: 3980, Budgets: 14, Goals: 5}, After: settings.Amounts{Accounts: 7, Transactions: 3848, Budgets: 14, Goals: 4},
		NewestNow: exampleToday, NewestAfter: exampleDay(time.December, 13), Earlier: true, Fewer: 132,
	}}}, nil
}

// keep adds a copy at the top.
func (e *whole) keep(why settings.CopyWhy) settings.Copy {
	kept := settings.Copy{ID: kernel.NewID(), Workspace: e.safety.Household, At: exampleToday, Why: why}
	e.safety.Copies = append([]settings.Copy{kept}, e.safety.Copies...)
	return kept
}

func (e *whole) Accept(context.Context, string) (*settings.Copy, error) {
	var kept settings.Copy
	return &kept, e.change(func() error { kept = e.keep(settings.CopyReplace); return nil })
}

func (e *whole) GoBack(context.Context, string) (settings.Copy, error) {
	var kept settings.Copy
	err := e.change(func() error { kept = e.keep(settings.CopyBack); return nil })
	return kept, err
}

func (e *whole) CopyFile(context.Context, string) (settings.File, error) {
	return exampleFile("cashflux-example-copy.txt")
}

func (e *whole) RemoveCopy(_ context.Context, id string) error {
	return e.change(func() error {
		e.safety.Copies = slices.DeleteFunc(slices.Clone(e.safety.Copies), func(c settings.Copy) bool { return c.ID == id })
		return nil
	})
}

func (e *whole) StartSample(context.Context) (*settings.Copy, error) {
	var kept settings.Copy
	return &kept, e.change(func() error { kept, e.safety.Sample = e.keep(settings.CopySample), true; return nil })
}

func (e *whole) Checks(context.Context) ([]settings.Finding, error) {
	return []settings.Finding{
		{ID: "1", Kind: settings.FindingNoCategory, Name: "Groceries at the old market hall", Count: 12, Href: "/transactions"},
		{ID: "2", Kind: settings.FindingEmptyBudget, Name: "Holidays", Count: 1, Href: "/budgets"},
		{ID: "3", Kind: settings.FindingUnnamed, Count: 1, Href: "/goals"},
	}, nil
}

func (e *whole) LookForUpdate(context.Context) (settings.Update, error) {
	return settings.Update{Version: "example"}, nil
}

// Erase only leads away: there is nothing to delete.
func (e *whole) Erase(_ context.Context, name string) (settings.Erased, error) {
	if !strings.EqualFold(strings.TrimSpace(name), e.safety.Household) {
		return settings.Erased{}, refused("name", settings.ProblemName)
	}
	return settings.Erased{Leave: "/"}, nil
}

func (e *whole) Service(context.Context) (settings.Service, error) {
	return read(&e.example, &e.service)
}

func (e *whole) SetAIMode(_ context.Context, mode settings.AIMode) error {
	return e.change(func() error {
		e.service.Mode, e.cur.CanLookUp = mode, mode != settings.AIOff
		e.service.Untested = e.service.Untested && mode == settings.AIOff
		return nil
	})
}

// SetKey tests a key only while AI is on, as the device does.
func (e *whole) SetKey(_ context.Context, draft settings.KeyDraft) error {
	return e.change(func() error {
		on := e.service.Mode != settings.AIOff
		if on && len(draft.Key) < 8 {
			return refused("key", settings.ProblemKeyRefused)
		}
		e.service.KeyEnd, e.service.Address, e.service.Untested = draft.Key[max(0, len(draft.Key)-4):], draft.Address, !on
		e.service.Remembered = draft.Remember
		return nil
	})
}

func (e *whole) RememberKey(_ context.Context, on bool) error {
	return e.change(func() error { e.service.Remembered = on; return nil })
}

func (e *whole) RemoveOldWebKey(context.Context) error {
	return e.change(func() error { e.service.OldWebKey = false; return nil })
}

func (e *whole) RemoveKey(context.Context) error {
	return e.change(func() error {
		e.service.KeyEnd, e.service.Mode, e.service.Untested, e.service.Remembered = "", settings.AIOff, false, false
		return nil
	})
}

func (e *whole) SetModel(_ context.Context, model string) error {
	return e.change(func() error { e.service.Model = model; return nil })
}

func (e *whole) SetRelay(_ context.Context, on bool) error {
	return e.change(func() error { e.service.Relay = on; return nil })
}

func (e *whole) SetJev(_ context.Context, on bool) error {
	return e.change(func() error { e.service.Jev.On, e.service.Jev.Untested = on, e.service.Jev.Untested && !on; return nil })
}

func (e *whole) SetJevKey(_ context.Context, key string) error {
	return e.change(func() error {
		if len(key) < 8 {
			return refused("key", settings.ProblemKeyRefused)
		}
		e.service.Jev.KeyEnd, e.service.Jev.Untested = key[len(key)-4:], !e.service.Jev.On
		return nil
	})
}

func (e *whole) RemoveJevKey(context.Context) error {
	return e.change(func() error { e.service.Jev = settings.Jev{}; return nil })
}

func (e *whole) SetAILimit(_ context.Context, limit *money.Money) (kernel.Receipt, error) {
	return e.set(func() error { e.service.Limit = limit; return nil })
}

func (e *whole) SetAIText(_ context.Context, text settings.AIText) (kernel.Receipt, error) {
	return e.set(func() error { e.service.Text = text; return nil })
}

func (e *whole) Books(context.Context) (settings.Books, error) { return read(&e.example, &e.books) }

// arrange puts the open workspace first and the others by name.
func (e *whole) arrange(books []settings.Book) {
	slices.SortFunc(books, func(a, b settings.Book) int {
		if a.Open != b.Open {
			if a.Open {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	e.books.List = books
}

func (e *whole) OpenBook(_ context.Context, id string) error {
	return e.change(func() error {
		books := slices.Clone(e.books.List)
		for i := range books {
			books[i].Open = books[i].ID == id
		}
		e.arrange(books)
		return nil
	})
}

func (e *whole) AddBook(ctx context.Context, id, name string) error {
	if strings.TrimSpace(name) == "" {
		return refused("name", settings.ProblemName)
	}
	return cmp.Or(e.change(func() error {
		e.books.List = append(slices.Clone(e.books.List), settings.Book{ID: id, Name: name})
		return nil
	}), e.OpenBook(ctx, id))
}

func (e *whole) RenameBook(_ context.Context, id, name string) error {
	return e.change(func() error {
		books := slices.Clone(e.books.List)
		for i := range books {
			if books[i].ID == id {
				books[i].Name = name
			}
		}
		e.arrange(books)
		return nil
	})
}

func (e *whole) BookFile(context.Context, string) (settings.File, error) {
	return exampleFile("cashflux-example-workspace.txt")
}

func (e *whole) RemoveBook(_ context.Context, id string) (settings.Copy, error) {
	var kept settings.Copy
	return kept, e.change(func() error {
		e.books.List = slices.DeleteFunc(slices.Clone(e.books.List), func(b settings.Book) bool { return b.ID == id })
		kept = e.keep(settings.CopyRemoved)
		return nil
	})
}

func (e *whole) StartWith(_ context.Context, id string) error {
	return e.change(func() error { e.books.StartWith = id; return nil })
}
