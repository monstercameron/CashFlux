// SPDX-License-Identifier: MIT

// Package apphost runs the kernel on the app's real dataset. It is the only package that knows
// both internal/kernel and the storage behind it.
package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/search"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/memberrole"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Host is the kernel with every area on top of it. Pages receive the area interfaces they need
// from here and nothing else.
type Host struct {
	Kernel *kernel.Kernel

	Accounts   accounts.API
	Activity   activity.API
	Admin      admin.API
	Allocation allocation.API
	// OldAllocation serves the screen that the new page replaces, and goes away with it.
	OldAllocation allocation.OldAPI
	Artifacts     artifacts.API
	Assistant     assistant.API
	Budgets       budgets.API
	Categories    categories.API
	Credit        credit.API
	Dashboard     dashboard.API
	// OldDashboard serves the screen that the new dashboard replaces, and goes away with it.
	OldDashboard dashboard.OldAPI
	Debt         debt.API
	Documents    documents.API
	Duplicates   duplicates.API
	Events       events.API
	FixPlan      fixplan.API
	Goals        goals.API
	// OldGoals serves the screen that the new page replaces, and goes away with it.
	OldGoals    goals.OldAPI
	Health      health.API
	Help        help.API
	Household   household.API
	Investments investments.API
	Loans       loans.API
	Menu        menu.API
	NetWorth    networth.API
	// OldNetWorth serves the screen that the new page replaces, and goes away with it.
	OldNetWorth   networth.OldAPI
	Notifications notifications.API
	Pages         pages.API
	Planning      planning.API
	Recurring     recurring.API
	Reports       reports.API
	Rules         rules.API
	Search        search.API
	Settings      settings.API
	Setup         setup.API
	Studio        studio.API
	Tasks         tasks.API
	Transactions  transactions.API
	Workflows     workflows.API
	// OldWorkflows serves the screen that Studio replaces, and goes away with it.
	OldWorkflows workflows.OldAPI

	// OldDebt serves the screen that the new page replaces, and goes away with it.
	OldDebt debt.OldAPI

	// OldInvestments serves the screen that the new page replaces, and goes away with it.
	OldInvestments investments.OldAPI
}

// Options are the parts of the host that depend on the platform.
type Options struct {
	// AI reaches the AI services for every area that asks one. Nil is none.
	AI aidesk.Service
	// Keep is assistant.Outside.Keep.
	Keep func(ctx context.Context) error
	// Device is where PINs and the person using the app are kept. Without one they are forgotten when
	// the app ends.
	Device household.Device
	// Server reaches the server the app is connected to, for its owners. Nil is an app without one.
	Server admin.Server
	// Settings is what the settings page can do with the device. Without it there are no settings.
	Settings settings.Host
	// Observers are told about each commit after the App itself.
	Observers []kernel.Observer
	// Files keeps the contents of files. Without it none can be added or opened.
	Files kernel.Files
	// Save writes the dataset to the disk and returns when it is there. Without it a commit counts as
	// saved.
	Save func(ctx context.Context) error
	// GiveTurn returns after the browser had time to draw and to answer a tap; see kernel.Config.
	GiveTurn func(ctx context.Context) error
}

// New returns a Host over app.
func New(app *appstate.App, options Options) (*Host, error) {
	if app == nil || app.Store() == nil {
		return nil, errors.New("apphost: there is no dataset to run on")
	}
	device := options.Device
	if device == nil {
		device = new(household.Memory)
	}
	host := &Host{}
	k, err := kernel.New(kernel.Config{
		Storage:    storage{app.Store()},
		Files:      options.Files,
		Save:       options.Save,
		GiveTurn:   options.GiveTurn,
		Clock:      clock{app},
		Identity:   identity{app: app, device: device},
		Log:        app.Log(),
		Reactions:  reactions(),
		Invariants: invariants(),
		Observers:  append([]kernel.Observer{follower{app}, kernel.AfterEdit(courier{app, host})}, options.Observers...),
	})
	if err != nil {
		return nil, err
	}
	desk := aidesk.New(k, options.AI)
	if options.Settings != nil {
		options.Settings.Guard(replacing(k, app.Log(), device))
	}
	asks := assistantOutside(k, options.AI)
	asks.Keep = options.Keep
	*host = Host{
		Kernel:        k,
		Accounts:      accounts.New(k),
		Activity:      activity.NewWithIndex(k, newStoreHistoryIndex(app.Store())),
		Admin:         admin.New(k, options.Server),
		Allocation:    allocation.New(k),
		OldAllocation: allocation.NewOld(k),
		Artifacts:     artifacts.New(k),
		Assistant:     assistant.NewWith(k, asks),
		Budgets:       budgets.New(k),
		Categories:    categories.NewWithDesk(k, desk),
		Credit:        credit.New(k),
		Dashboard:     dashboard.New(k),
		OldDashboard:  dashboard.NewOld(k),
		Debt:          debt.New(k),
		Documents:     documents.NewWithDesk(k, desk),
		Duplicates:    duplicates.New(k),
		Events:        events.New(k),
		FixPlan:       fixplan.New(k),
		Goals:         goals.New(k),
		OldGoals:      goals.NewOld(k),
		Health:        health.New(k),
		Help:          help.New(k),
		Household:     household.New(k, device, tell(options.Observers)),
		Investments:   investments.New(k),
		Loans:         loans.New(k),
		Menu:          menu.New(k),
		NetWorth:      networth.New(k),
		OldNetWorth:   networth.NewOld(k),
		Notifications: notifications.New(k),
		Pages:         pages.New(k),
		Planning:      planning.New(k),
		Recurring:     recurring.New(k),
		Reports:       reports.New(k),
		Rules:         rules.New(k),
		Search:        search.New(k),
		Settings:      settings.NewWithHostAndDesk(k, options.Settings, desk),
		Setup:         setup.New(k, sampleHousehold),
		Studio:        studio.New(k, studioDeeds(k)),
		Tasks:         tasks.New(k),
		Transactions:  transactions.NewWithDesk(k, desk),
		Workflows:     workflows.New(k, recurring.BookDue),
		OldWorkflows:  workflows.NewOld(k, recurring.BookDue),

		OldDebt: debt.NewOld(k),

		OldInvestments: investments.NewOld(k),
	}
	return host, nil
}

type clock struct{ app *appstate.App }

func (c clock) Now() time.Time { return c.app.ClockNow() }

type identity struct {
	app    *appstate.App
	device household.Device
}

// Actor is who was chosen on this device. A role set on the App counts as well when it allows less.
func (i identity) Actor() kernel.Actor {
	actor := Acting(i.app, i.device)
	if role := i.app.ActiveRole(); !memberrole.CanEditEntities(role) || memberrole.CanManageMembers(actor.Role) && !memberrole.CanManageMembers(role) {
		actor.Role = role
	}
	return actor
}

// Acting returns who is using app on a device and what they may do. When that cannot be read, nothing
// can be changed, and the Actor says that this is the reason.
func Acting(app *appstate.App, device household.Device) kernel.Actor {
	nobody := kernel.Actor{Role: domain.RoleViewer, Unread: true}
	if app == nil || app.Store() == nil {
		return nobody
	}
	members, err := app.Store().ListMembers()
	if err != nil {
		app.Log().Error("who is using the app cannot be read", "err", err)
		return nobody
	}
	return among(members, device, app.Log())
}

// among is Acting in a household with these members.
func among(members []domain.Member, device household.Device, log *slog.Logger) kernel.Actor {
	nobody := kernel.Actor{Role: domain.RoleViewer, Unread: true}
	pins, err := device.PINs()
	if err != nil {
		log.Error("PINs cannot be read", "err", err)
		return nobody
	}
	chosen, err := device.Chosen()
	if err != nil {
		log.Error("who is using the app cannot be read", "err", err)
		return nobody
	}
	id, role := memberrole.Acting(members, chosen, func(id string) bool { _, ok := pins[id]; return ok })
	return kernel.Actor{MemberID: id, Role: role}
}

// replacing is the rule for putting another household in place of one on the device.
func replacing(k *kernel.Kernel, log *slog.Logger, device household.Device) settings.Guard {
	return func(open bool, before, after []domain.Member) (bool, error) {
		who := k.Actor()
		if !open {
			who = among(before, device, log)
		}
		if !memberrole.CanEditEntities(who.Role) {
			return false, who.Refusal()
		}
		return memberrole.MayReplace(who.Role, before, after), nil
	}
}

// tell returns a function that tells observers of a change that is not a record, such as who is using
// the app.
func tell(observers []kernel.Observer) func(context.Context, string) {
	return func(ctx context.Context, command string) {
		for _, observer := range observers {
			observer.Committed(ctx, kernel.Receipt{Command: command})
		}
	}
}

// follower keeps the App's remaining caches and follow-up work in step with kernel commits.
type follower struct{ app *appstate.App }

func (f follower) Committed(ctx context.Context, receipt kernel.Receipt) {
	follow := func() error { return f.app.AfterKernelCommit(recordChanges(receipt.Changes)) }
	if !receipt.MayFollowUp() { // nothing of what is in another household has just happened
		follow = f.app.AfterReversal
	}
	if err := follow(); err != nil {
		f.app.Log().ErrorContext(ctx, "follow-up after a command failed", "command", receipt.Command, "err", err)
	}
}

// storage adapts the SQLite store to kernel.Storage.
type storage struct{ db *store.SQLiteStore }

func (s storage) Version(context.Context) (kernel.Version, error) {
	cursor, err := s.db.ChangeCursor()
	return kernel.Version(cursor), err
}

func (s storage) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	rows, cursor, err := s.db.ListRecords(ctx, table)
	if err != nil {
		return nil, err
	}
	if kernel.Version(cursor) != at {
		return nil, kernel.ErrStale
	}
	records := make([]kernel.Record, len(rows))
	for i, row := range rows {
		records[i] = kernel.Record{ID: row.ID, Data: row.Data}
	}
	return records, nil
}

func (s storage) ListPage(ctx context.Context, at kernel.Version, table, afterID string, limit int) ([]kernel.Record, bool, error) {
	rows, cursor, more, err := s.db.ListRecordsPage(ctx, table, afterID, limit)
	if err != nil {
		return nil, false, err
	}
	if kernel.Version(cursor) != at {
		return nil, false, kernel.ErrStale
	}
	records := make([]kernel.Record, len(rows))
	for i, row := range rows {
		records[i] = kernel.Record{ID: row.ID, Data: row.Data}
	}
	return records, more, nil
}

func (s storage) Count(ctx context.Context, at kernel.Version, table string) (int, error) {
	n, cursor, err := s.db.CountRecords(ctx, table)
	if err != nil {
		return 0, err
	}
	if kernel.Version(cursor) != at {
		return 0, kernel.ErrStale
	}
	return n, nil
}

func (s storage) Scan(ctx context.Context, at kernel.Version, table string, visit func(id string, data []byte) error) error {
	cursor, err := s.db.ScanRecords(ctx, table, visit)
	if err != nil {
		return err
	}
	if kernel.Version(cursor) != at {
		return kernel.ErrStale
	}
	return nil
}

func (s storage) ScanPage(ctx context.Context, at kernel.Version, table, afterID string, limit int, visit func(id string, data []byte) error) (string, bool, error) {
	lastID, cursor, more, err := s.db.ScanRecordsPage(ctx, table, afterID, limit, visit)
	if err != nil {
		return "", false, err
	}
	if kernel.Version(cursor) != at {
		return "", false, kernel.ErrStale
	}
	return lastID, more, nil
}

func (s storage) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	row, cursor, err := s.db.GetRecord(ctx, table, id)
	if err != nil {
		return nil, err
	}
	if kernel.Version(cursor) != at {
		return nil, kernel.ErrStale
	}
	return row.Data, nil
}

func (s storage) GetMany(ctx context.Context, at kernel.Version, table string, ids []string) (map[string]json.RawMessage, error) {
	rows, cursor, err := s.db.GetRecords(ctx, table, ids)
	if err != nil {
		return nil, err
	}
	if kernel.Version(cursor) != at {
		return nil, kernel.ErrStale
	}
	out := make(map[string]json.RawMessage, len(rows))
	for _, row := range rows {
		out[row.ID] = row.Data
	}
	return out, nil
}

func (s storage) Commit(ctx context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	next, err := s.db.CommitAt(ctx, uint64(base), recordChanges(changes))
	if errors.Is(err, store.ErrStaleCommit) {
		return 0, kernel.ErrStale
	}
	return kernel.Version(next), err
}

func (s storage) Changes(ctx context.Context, from, at kernel.Version, limit int) ([]kernel.Change, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if at <= from {
		return nil, false, nil
	}
	page, err := s.db.CaptureChanges(uint64(from), uint64(at), limit)
	if errors.Is(err, store.ErrCaptureExpired) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if page.Through != uint64(at) {
		return nil, false, nil
	}
	out := make([]kernel.Change, len(page.Changes))
	for i, c := range page.Changes {
		out[i] = kernel.Change{Table: c.Table, ID: c.ID, Before: c.Before, After: c.After}
	}
	return out, true, nil
}

func recordChanges(changes []kernel.Change) []store.RecordChange {
	out := make([]store.RecordChange, len(changes))
	for i, c := range changes {
		out[i] = store.RecordChange{Table: c.Table, ID: c.ID, Before: c.Before, After: c.After}
	}
	return out
}
