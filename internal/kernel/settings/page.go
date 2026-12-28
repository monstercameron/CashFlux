// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/neededrates"
)

const sampleKey = "cashflux:sampleActive"

// mostAlerts is how many alerts the page shows.
const mostAlerts = 3

// known is what the page needs from the household's records.
type known struct {
	sample     bool
	records    bool // there are some that a backup would save
	currencies Currencies
	needed     []string // the currencies whose rate somebody has to say
	backup     time.Time
	due        bool // a reminder for a backup is on and its time is over
	weekStart  WeekStart
	fields     int
	alertsOn   int
	assumed    int // how many older amounts do not say their currency
}

func openKnown(r kernel.Reader, now time.Time) (known, error) {
	var out known
	sample, _, err := kernel.Value(r, kernel.Values, sampleKey)
	if err != nil {
		return out, err
	}
	out.sample = sample == "1"
	b, err := openBook(r, now)
	if err != nil {
		return out, err
	}
	inUse, err := accountsInUse(r)
	if err != nil {
		return out, err
	}
	if out.needed, err = neededrates.Of(r, now); err != nil {
		return out, err
	}
	out.currencies = b.page(inUse, out.needed)
	hasTxns, err := kernel.HasAny(r, kernel.Transactions)
	if err != nil {
		return out, err
	}
	out.records = len(inUse) > 0 || hasTxns
	p, err := kernelread.Preferences(r)
	if err != nil {
		return out, err
	}
	out.weekStart = p.WeekStart
	assumed, err := assumptions(r)
	if err != nil {
		return out, err
	}
	out.assumed = len(assumed)
	defs, err := kernel.List(r, kernel.CustomFields)
	if err != nil {
		return out, err
	}
	for _, def := range defs {
		if holders[def.EntityType] != nil {
			out.fields++
		}
	}
	a, err := openAlarm(r)
	if err != nil {
		return out, err
	}
	reminded := false
	for _, each := range alertKinds {
		if a.rule(each.kind, each.asks).On {
			out.alertsOn++
			reminded = reminded || each.kind == AlertBackup
		}
	}
	out.backup, err = lastBackup(r)
	out.due = reminded && backup.Due(a.reminder, out.backup, now)
	return out, err
}

// HasBooks checks whether workspace metadata can be read without sizing the open ledger.
func (s service) HasBooks(ctx context.Context) error {
	if counter, ok := s.Host.(interface {
		BookCount(context.Context) (int, error)
	}); ok {
		_, err := counter.BookCount(ctx)
		return err
	}
	_, err := s.Host.Books(ctx)
	return err
}

func (s service) Page(ctx context.Context) (Page, error) {
	now := s.k.Now()
	here, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (known, error) { return openKnown(r, now) })
	if err != nil {
		return Page{}, err
	}
	ai, err := s.Host.Service(ctx)
	if err != nil {
		return Page{}, err
	}
	sync, err := s.SyncStatus(ctx)
	if err != nil && !NotHere(err) {
		return Page{}, err
	}
	lock, err := s.LockStatus(ctx)
	if err != nil && !NotHere(err) {
		return Page{}, err
	}
	var workspaces int
	if counter, ok := s.Host.(interface {
		BookCount(context.Context) (int, error)
	}); ok {
		workspaces, err = counter.BookCount(ctx)
	} else {
		var books Books
		books, err = s.Books(ctx)
		workspaces = len(books.List)
	}
	if err != nil {
		return Page{}, err
	}
	taken := dateutil.RecordedDay(here.backup, now)
	out := Page{
		Today:   dateutil.DayStart(now),
		CanEdit: s.canEdit(),
		Opening: Opening{Sample: here.sample},
		Summary: Summary{
			Currency: here.currencies.Base, WeekStart: here.weekStart, Fields: here.fields,
			AlertsOn: here.alertsOn, AlertsAll: len(alertKinds),
			AI: ai.Mode, Backup: taken, Sync: sync.State, Locked: lock.On, Workspaces: workspaces,
		},
	}
	for _, rate := range here.currencies.Rates {
		if rate.Worth != nil {
			out.Summary.Rates++
		}
	}
	if !here.sample {
		out.Opening = Opening{Synced: works(sync.State), Backup: taken}
		out.Alerts = here.alerts(sync.State, now)
	}
	return out, nil
}

// works reports whether sync is on and nothing is wrong with it. Without a network the changes wait.
func works(state SyncState) bool {
	return slices.Contains([]SyncState{SyncDone, SyncRunning, SyncOffline}, state)
}

// alerts returns what needs attention, worst first.
func (n known) alerts(sync SyncState, now time.Time) []Alert {
	var out []Alert
	if sync.Waits() {
		out = append(out, Alert{Kind: AboutSync, Sync: sync})
	}
	if n.assumed > 0 {
		out = append(out, Alert{Kind: AboutAssumed, Count: n.assumed})
	}
	old := 0
	missing := Alert{Kind: AboutMissingRate}
	for _, rate := range n.currencies.Rates {
		switch {
		case rate.Worth == nil && missing.Currency == "" && slices.Contains(n.needed, rate.Code):
			missing.Currency, missing.Count = rate.Code, rate.Accounts
		case rate.Accounts > 0 && rate.Old:
			old++
		}
	}
	if missing.Currency != "" {
		out = append(out, missing)
	}
	switch {
	case n.backup.IsZero():
		if n.records && sync == SyncOff {
			out = append(out, Alert{Kind: AboutBackup})
		}
	case n.due:
		out = append(out, Alert{Kind: AboutBackup, Count: dateutil.DaysBetween(dateutil.RecordedDay(n.backup, now), dateutil.DayStart(now))})
	}
	if old > 0 {
		out = append(out, Alert{Kind: AboutOldRates, Count: old})
	}
	return out[:min(len(out), mostAlerts)]
}
