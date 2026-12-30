// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"errors"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func newHost(t *testing.T, options Options) (*appstate.App, *Host) {
	t.Helper()
	app, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	host, err := New(app, options)
	if err != nil {
		t.Fatal(err)
	}
	return app, host
}

func TestNewNeedsADataset(t *testing.T) {
	if _, err := New(nil, Options{}); err == nil {
		t.Fatal("a host without an app was accepted")
	}
}

// sameRecords checks that a kernel collection reads the same records as the App, and that
// writing them back unchanged is recognised as no change: the ids and the encoding agree.
func sameRecords[T any](t *testing.T, h *Host, c kernel.Collection[T], want []T) {
	t.Helper()
	got, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) ([]T, error) { return kernel.List(r, c) })
	if err != nil {
		t.Errorf("%s: %v", c.Table(), err)
		return
	}
	if len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
		t.Errorf("%s: the kernel and the app disagree", c.Table())
	}
	receipt, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.rewrite", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, record := range got {
			if err := kernel.Put(tx, c, record); err != nil {
				return err
			}
		}
		return nil
	}})
	if err != nil || receipt.Changed() {
		t.Errorf("%s: rewriting changed %d records, %v", c.Table(), len(receipt.Changes), err)
	}
}

func stored[T any](t *testing.T, list func() ([]T, error)) []T {
	t.Helper()
	records, err := list()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func TestCollectionsMatchTheStore(t *testing.T) {
	app, h := newHost(t, Options{})
	sameRecords(t, h, kernel.Members, app.Members())
	sameRecords(t, h, kernel.Accounts, app.Accounts())
	sameRecords(t, h, kernel.Categories, stored(t, app.Store().ListCategories))
	sameRecords(t, h, kernel.Transactions, app.Transactions())
	sameRecords(t, h, kernel.Budgets, app.Budgets())
	sameRecords(t, h, kernel.Goals, app.Goals())
	sameRecords(t, h, kernel.Tasks, app.Tasks())
	sameRecords(t, h, kernel.Recurring, app.Recurring())
	sameRecords(t, h, kernel.Rules, app.Rules())
	sameRecords(t, h, kernel.Molecules, stored(t, app.Store().ListMolecules))
	sameRecords(t, h, kernel.CustomPages, app.CustomPages())
	sameRecords(t, h, kernel.TxnLinks, app.TxnLinks())
	sameRecords(t, h, kernel.Events, app.Events())
	sameRecords(t, h, kernel.DebtPayments, nil)
	sameRecords(t, h, kernel.Placements, stored(t, app.Store().ListPlacements))
}

func TestTheCredentialStaysInTheStore(t *testing.T) {
	app, h := newHost(t, Options{})
	saved := app.Settings()
	saved.OpenAIKey = "secret"
	if err := app.PutSettings(saved); err != nil {
		t.Fatal(err)
	}
	seen, err := kernel.Query(t.Context(), h.Kernel, kernel.Settings)
	if err != nil || seen.OpenAIKey != "" {
		t.Fatalf("the kernel saw the credential (%v)", err)
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR", OpenAIKey: "other"})
	}}); err != nil {
		t.Fatal(err)
	}
	if got := app.Settings(); got.BaseCurrency != "EUR" || got.OpenAIKey != "secret" {
		t.Fatalf("got base %q, credential kept: %v", got.BaseCurrency, got.OpenAIKey == "secret")
	}
}

func TestWritesFromBothSidesMeet(t *testing.T) {
	app, h := newHost(t, Options{})
	account := app.Accounts()[0]
	observed := 0
	app.OnTxnMutated(func() { observed++ })
	add := func(id string, before func()) error {
		_, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			if before != nil {
				before()
				before = nil
			}
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: id, AccountID: account.ID, Date: tx.Today(), Amount: money.New(-100, account.Currency)})
		}})
		return err
	}
	if err := add("kernel-1", nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := app.TransactionByID("kernel-1"); !ok || observed == 0 {
		t.Fatalf("the app did not see the kernel's write (observers ran %d times)", observed)
	}
	outside := domain.Transaction{ID: "app-1", AccountID: account.ID, Desc: "Coffee", Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-5, account.Currency)}
	if err := add("kernel-2", func() {
		if err := app.PutTransaction(outside); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatalf("a command was not redone after an outside write: %v", err)
	}
	for _, id := range []string{"app-1", "kernel-2"} {
		if _, ok := app.TransactionByID(id); !ok {
			t.Errorf("%s was lost", id)
		}
	}
}

type recorder struct{ commands []string }

func (r *recorder) Committed(_ context.Context, receipt kernel.Receipt) {
	r.commands = append(r.commands, receipt.Command)
}

func TestIdentityObserversAndAreas(t *testing.T) {
	t.Parallel()
	seen := &recorder{}
	app, h := newHost(t, Options{Observers: []kernel.Observer{seen}})
	if got := h.Kernel.Actor(); got != (kernel.Actor{Role: domain.RoleOwner}) {
		t.Fatalf("got %+v", got)
	}
	draft := events.Draft{ID: "e", Name: "All of it", FirstDay: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}
	tagged, err := h.Events.Add(t.Context(), draft)
	if err != nil || tagged.Proposed == 0 || len(app.Events()) != 1 || len(seen.commands) != 1 {
		t.Fatalf("proposed %d, %d events, observed %v: %v", tagged.Proposed, len(app.Events()), seen.commands, err)
	}
	all, err := h.Events.Choosing(t.Context(), draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	choice := events.Choice{EventID: draft.ID}
	for _, payment := range all.Payments {
		choice.Take = append(choice.Take, payment.Ref)
	}
	if done, err := h.Events.Choose(t.Context(), choice); err != nil || done.Transactions != tagged.Proposed || len(app.TxnLinks()) == 0 {
		t.Fatalf("took %d of %d: %v", done.Transactions, tagged.Proposed, err)
	}
	before, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := h.Events.Remove(t.Context(), "e")
	if err != nil || len(app.TxnLinks()) != 0 {
		t.Fatalf("%d links are left: %v", len(app.TxnLinks()), err)
	}
	if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	after, err := app.Store().Snapshot()
	if len(after.AuditEntries) != len(before.AuditEntries)+2 { // removing and undoing are both in the history
		t.Errorf("%d entries became %d", len(before.AuditEntries), len(after.AuditEntries))
	}
	before.AuditEntries, after.AuditEntries = nil, nil
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("undo did not restore the dataset: %v", err)
	}
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleViewer })
	if _, err := h.Events.Remove(t.Context(), "e"); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("got %v, want ErrForbidden", err)
	}
}

// brokenDevice cannot be read.
type brokenDevice struct {
	household.Memory
	pins, chosen error
}

func (d *brokenDevice) PINs() (map[string]household.PIN, error) { return nil, d.pins }
func (d *brokenDevice) Chosen() (string, error)                 { return "", d.chosen }

// The kernel asks the device who is using the app each time, and a role allows no more than the App's.
func TestWhoIsUsingTheApp(t *testing.T) {
	seen := &recorder{}
	device := new(household.Memory)
	app, h := newHost(t, Options{Device: device, Observers: []kernel.Observer{seen}})
	for _, m := range []domain.Member{{ID: "ana", Name: "Ana", Role: domain.RoleOwner}, {ID: "ben", Name: "Ben", Role: domain.RoleViewer}} {
		if err := app.PutMember(m); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Household.SetPIN(t.Context(), "ana", "", "4711"); err != nil {
		t.Fatal(err)
	}
	if got := h.Kernel.Actor(); got != (kernel.Actor{Role: domain.RoleViewer}) {
		t.Errorf("nobody chosen: %+v", got)
	}
	if err := h.Household.Use(t.Context(), "ana", "4711"); err != nil {
		t.Fatal(err)
	}
	if got := h.Kernel.Actor(); got != (kernel.Actor{MemberID: "ana", Role: domain.RoleOwner}) {
		t.Errorf("ana: %+v", got)
	}
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleAdmin })
	if got := h.Kernel.Actor().Role; got != domain.RoleAdmin {
		t.Errorf("the App allows less: %s", got)
	}
	app.SetActiveRoleFunc(nil)
	if err := h.Household.Use(t.Context(), "ben", ""); err != nil {
		t.Fatal(err)
	}
	if got := h.Kernel.Actor(); got != (kernel.Actor{MemberID: "ben", Role: domain.RoleViewer}) {
		t.Errorf("ben: %+v", got)
	}
	if want := []string{"household.setPIN", "household.use", "household.use"}; !reflect.DeepEqual(seen.commands, want) {
		t.Errorf("observers were told %v, want %v", seen.commands, want)
	}
	for _, device := range []household.Device{&brokenDevice{pins: errors.New("locked")}, &brokenDevice{chosen: errors.New("locked")}} {
		if got := Acting(app, device); got != (kernel.Actor{Role: domain.RoleViewer, Unread: true}) {
			t.Errorf("a device that cannot be read: %+v", got)
		}
	}
	if got := Acting(nil, device); got != (kernel.Actor{Role: domain.RoleViewer, Unread: true}) {
		t.Errorf("no app: %+v", got)
	}
}

// While nobody can say who is using the app, every way to change the household is refused with that
// reason, also for the owner, and the same household can be changed again once it can be read.
func TestNothingCanBeChangedWhileWhoIsUsingTheAppIsUnread(t *testing.T) {
	broken := new(brokenDevice)
	app, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(app, Options{Device: broken, Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutMember(domain.Member{ID: "ana", Name: "Ana", Role: domain.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	draft := events.Draft{ID: "trip", Name: "Trip", FirstDay: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	tries := map[string]func(ctx context.Context) error{
		"a record": func(ctx context.Context) error { _, err := h.Events.Add(ctx, draft); return err },
		"a member": func(ctx context.Context) error {
			_, err := h.Household.AddPerson(ctx, household.PersonDraft{ID: "ben", Name: "Ben"})
			return err
		},
		"a backup":    func(ctx context.Context) error { _, err := h.Settings.GoBack(ctx, "copy"); return err },
		"the sample":  func(ctx context.Context) error { _, err := h.Settings.StartSample(ctx); return err },
		"another one": func(ctx context.Context) error { _, err := h.Settings.Accept(ctx, "incoming"); return err },
	}
	before, err := app.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	for part, reading := range map[string]*error{"PINs": &broken.pins, "who was chosen": &broken.chosen} {
		*reading = errors.New("locked")
		for what, try := range tries {
			if err := try(t.Context()); !errors.Is(err, kernel.ErrUnread) {
				t.Errorf("%s unread, %s: got %v, want ErrUnread", part, what, err)
			}
		}
		*reading = nil
	}
	if after, err := app.Store().ChangeCursor(); err != nil || after != before {
		t.Errorf("something was written: %v to %v, %v", before, after, err)
	}
	if err := tries["a record"](t.Context()); err != nil {
		t.Errorf("it can be read again: %v", err)
	}
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	if err := tries["a record"](t.Context()); !errors.Is(err, kernel.ErrUnread) {
		t.Errorf("a household that cannot be read: got %v, want ErrUnread", err)
	}
}

func TestStorageErrors(t *testing.T) {
	app, h := newHost(t, Options{})
	s := storage{app.Store()}
	at, err := s.Version(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(t.Context(), at+1, "accounts"); !errors.Is(err, kernel.ErrStale) {
		t.Errorf("list: got %v, want ErrStale", err)
	}
	if _, err := s.Get(t.Context(), at+1, "accounts", "x"); !errors.Is(err, kernel.ErrStale) {
		t.Errorf("get: got %v, want ErrStale", err)
	}
	if _, err := s.List(t.Context(), at, "no such table"); err == nil {
		t.Error("an unknown table was read")
	}
	if _, err := s.Get(t.Context(), at, "no such table", "x"); err == nil {
		t.Error("an unknown table was read")
	}
	if next, err := s.Commit(t.Context(), at, nil); err != nil || next != at {
		t.Errorf("an empty commit: %d, %v", next, err)
	}
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Events.Page(t.Context()); err == nil {
		t.Error("a closed dataset was read")
	}
}
