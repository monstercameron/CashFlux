// SPDX-License-Identifier: MIT

// Package kerneltest provides an in-memory dataset and a ready Kernel for tests.
package kerneltest

import (
	"context"
	"encoding/json"
	"maps"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// Now is the time every test kernel starts at: a Wednesday, late in the evening in a zone west of
// UTC, so code that confuses the household's day with the UTC day fails.
var Now = time.Date(2026, time.March, 18, 22, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60))

// Store is an in-memory kernel.Storage.
type Store struct {
	mu      sync.Mutex
	version kernel.Version
	tables  map[string]map[string]json.RawMessage
	failure error
	before  func()
}

var _ kernel.Storage = (*Store)(nil)

// NewStore returns an empty Store.
func NewStore() *Store {
	return &Store{tables: make(map[string]map[string]json.RawMessage)}
}

// FailCommits makes every later commit fail with err. Pass nil to stop.
func (s *Store) FailCommits(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failure = err
}

// BeforeCommit calls fn once, just before the next commit is checked. A test uses it to write
// behind a command's back.
func (s *Store) BeforeCommit(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = fn
}

// Write stores a value the way code outside the kernel would, moving the version forward. A nil
// value deletes the record.
func (s *Store) Write(tb testing.TB, table, id string, value any) {
	tb.Helper()
	var raw json.RawMessage
	if value != nil {
		data, err := json.Marshal(value)
		if err != nil {
			tb.Fatalf("encode %s %q: %v", table, id, err)
		}
		raw = data
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.set(table, id, raw)
	s.version++
}

// Dump returns a copy of the whole dataset, for comparing before and after.
func (s *Store) Dump() map[string]map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]map[string]string)
	for table, rows := range s.tables {
		if len(rows) == 0 {
			continue
		}
		out[table] = make(map[string]string, len(rows))
		for id, raw := range rows {
			out[table][id] = string(raw)
		}
	}
	return out
}

func (s *Store) set(table, id string, raw json.RawMessage) {
	if raw == nil {
		delete(s.tables[table], id)
		return
	}
	if s.tables[table] == nil {
		s.tables[table] = make(map[string]json.RawMessage)
	}
	s.tables[table][id] = slices.Clone(raw)
}

// Version implements kernel.Storage.
func (s *Store) Version(context.Context) (kernel.Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version, nil
}

// List implements kernel.Storage.
func (s *Store) List(_ context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.version != at {
		return nil, kernel.ErrStale
	}
	rows := s.tables[table]
	out := make([]kernel.Record, 0, len(rows))
	for _, id := range slices.Sorted(maps.Keys(rows)) {
		out = append(out, kernel.Record{ID: id, Data: slices.Clone(rows[id])})
	}
	return out, nil
}

// Get implements kernel.Storage.
func (s *Store) Get(_ context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.version != at {
		return nil, kernel.ErrStale
	}
	return slices.Clone(s.tables[table][id]), nil
}

// Commit implements kernel.Storage.
func (s *Store) Commit(_ context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	s.mu.Lock()
	before := s.before
	s.before = nil
	s.mu.Unlock()
	if before != nil {
		before()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != nil {
		return 0, s.failure
	}
	if s.version != base {
		return 0, kernel.ErrStale
	}
	for _, change := range changes {
		s.set(change.Table, change.ID, change.After)
	}
	s.version += kernel.Version(len(changes))
	return s.version, nil
}

// Clock is a settable kernel.Clock.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// Now implements kernel.Clock.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set moves the clock.
func (c *Clock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// Identity is a settable kernel.Identity.
type Identity struct {
	mu    sync.Mutex
	actor kernel.Actor
}

// Actor implements kernel.Identity.
func (i *Identity) Actor() kernel.Actor {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.actor
}

// Become switches to a member with the given role.
func (i *Identity) Become(role domain.MemberRole) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.actor = kernel.Actor{MemberID: "member-" + string(role), Role: role}
}

// Fixture is a Kernel over an in-memory dataset with the parts a test needs to control.
type Fixture struct {
	*kernel.Kernel
	Store    *Store
	Clock    *Clock
	Identity *Identity

	broken map[integrity.Check]string
	unread string
	area   string
}

// New returns a Fixture for the household's owner at Now. Options add hooks and observers.
//
// When the test ends the books of the household are checked, as docs/adr/0002-money.md asks, and what
// does not tie out fails the test, whatever it was looking for. What a household can bring about by
// itself, such as paying a card too much, does not. A test that breaks them on purpose
// says so with Broken or Unreadable.
func New(tb testing.TB, options ...func(*kernel.Config)) *Fixture {
	tb.Helper()
	f := &Fixture{Store: NewStore(), Clock: &Clock{now: Now}, Identity: &Identity{}}
	f.Identity.Become(domain.RoleOwner)
	cfg := kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity, VerifyReads: true}
	for _, option := range options {
		option(&cfg)
	}
	k, err := kernel.New(cfg)
	if err != nil {
		tb.Fatalf("new kernel: %v", err)
	}
	f.Kernel = k
	if _, file, _, ok := runtime.Caller(1); ok {
		folder := path.Dir(file)
		f.area = path.Join(path.Base(path.Dir(folder)), path.Base(folder))
	}
	tb.Cleanup(func() { f.checkBooks(tb) })
	return f
}

// Broken says that the household of this test does not tie out, on purpose, in the given ways. Why
// says what the test shows with that. A check that finds nothing in the end fails the test too, so
// that no exception outlives its reason.
func (f *Fixture) Broken(why string, checks ...integrity.Check) {
	if f.broken == nil {
		f.broken = make(map[integrity.Check]string)
	}
	for _, check := range checks {
		f.broken[check] = why
	}
}

// Unreadable says that this test may leave a record behind that cannot be read, on purpose, so that
// the books cannot be checked. Why says what for.
func (f *Fixture) Unreadable(why string) { f.unread = why }

// waiting are tests with a household that is broken on purpose and that do not say so with Broken or
// Unreadable yet, because their files were being changed when this check came. Their findings are
// logged. Whoever changes one of these files next marks its tests and takes them off this list (#539).
var waiting = map[string]bool{
	"TestOpeningPicksWhatToSay":          true, // accounts/page_test.go
	"TestChecksGoBankByBank":             true, // accounts/page_test.go
	"TestWhatChanged":                    true, // dashboard: a yen row on a dollar account
	"TestUnreadableRecordsAreAnError":    true, // dashboard
	"TestAmountsTooLargeToAddAreAnError": true, // dashboard
	"TestWhatCannotBeAddedUpIsAnError":   true, // networth
	"TestDamagedListsStopPayments":       true, // recurring/pay_test.go
	"TestQueriesReportBrokenRecords":     true, // recurring/page_test.go
	"TestTotalsNeverWrapAround":          true, // recurring/page_test.go
}

// waitingAreas are the folders in which every test waits like that.
var waitingAreas = map[string]bool{
	"kernel/budgets": true, // its household has transactions and no accounts
}

func (f *Fixture) checkBooks(tb testing.TB) {
	tb.Helper()
	if tb.Skipped() {
		return
	}
	report := tb.Errorf
	if name, _, _ := strings.Cut(tb.Name(), "/"); waiting[name] || waitingAreas[f.area] {
		report = tb.Logf
	}
	// The context of the test has ended.
	books, err := kernel.Query(context.Background(), f.Kernel, func(r kernel.Reader) (integrity.Input, error) {
		return kernelread.Books(r, f.Today())
	})
	if err != nil {
		if f.unread == "" {
			report("the books cannot be checked: %v", err)
		}
		return
	}
	found := make(map[integrity.Check]bool)
	for _, finding := range integrity.Run(books) {
		found[finding.Check] = true
		if finding.Severity == integrity.SevWarning && f.broken[finding.Check] == "" {
			report("the books do not tie out: %v", finding)
		}
	}
	for check, why := range f.broken {
		if !found[check] {
			report("nothing is wrong with %s, while the test says so: %s", check, why)
		}
	}
}

// Seed stores records as if they had always been there.
func Seed[T any](tb testing.TB, f *Fixture, c kernel.Collection[T], values ...T) {
	tb.Helper()
	for _, value := range values {
		f.Store.Write(tb, c.Table(), c.ID(value), value)
	}
}

// All returns every record of a collection.
func All[T any](tb testing.TB, f *Fixture, c kernel.Collection[T]) []T {
	tb.Helper()
	values, err := kernel.Query(tb.Context(), f.Kernel, func(r kernel.Reader) ([]T, error) {
		return kernel.List(r, c)
	})
	if err != nil {
		tb.Fatalf("list %s: %v", c.Table(), err)
	}
	return values
}
