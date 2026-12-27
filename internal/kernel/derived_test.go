// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// sameVersionStore lets a test keep or reset the storage version across a Whole command so the
// test proves cached answers are cleared even when the version number stays the same.
type sameVersionStore struct {
	mu      sync.Mutex
	ver     kernel.Version
	tables  map[string]map[string]json.RawMessage
	pinNext bool
	failErr error
}

func newSameVersionStore() *sameVersionStore {
	return &sameVersionStore{ver: 1, tables: map[string]map[string]json.RawMessage{}}
}

func (s *sameVersionStore) Version(context.Context) (kernel.Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ver, nil
}

func (s *sameVersionStore) List(_ context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at != s.ver {
		return nil, kernel.ErrStale
	}
	rows := s.tables[table]
	out := make([]kernel.Record, 0, len(rows))
	for _, id := range slices.Sorted(maps.Keys(rows)) {
		out = append(out, kernel.Record{ID: id, Data: bytesClone(rows[id])})
	}
	return out, nil
}

func (s *sameVersionStore) Get(_ context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at != s.ver {
		return nil, kernel.ErrStale
	}
	return bytesClone(s.tables[table][id]), nil
}

func (s *sameVersionStore) Commit(_ context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if base != s.ver {
		return 0, kernel.ErrStale
	}
	if s.failErr != nil {
		err := s.failErr
		s.failErr = nil
		return 0, err
	}
	for _, ch := range changes {
		if s.tables[ch.Table] == nil {
			s.tables[ch.Table] = map[string]json.RawMessage{}
		}
		if ch.After == nil {
			delete(s.tables[ch.Table], ch.ID)
		} else {
			s.tables[ch.Table][ch.ID] = bytesClone(ch.After)
		}
	}
	if s.pinNext {
		s.pinNext = false
		return s.ver, nil // intentionally return the exact same version number
	}
	s.ver++
	return s.ver, nil
}

func bytesClone(b json.RawMessage) json.RawMessage {
	if b == nil {
		return nil
	}
	return slices.Clone(b)
}

func TestDerivedCachePromise(t *testing.T) {
	ctx := t.Context()

	t.Run("reuse, deps, undo, and kernel.Do bypass", func(t *testing.T) {
		f := kerneltest.New(t)
		deps := []string{kernel.Recurring.Table()}
		builds := 0
		read := func(key string) int {
			t.Helper()
			got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
				return kernel.Cached(r, "promise.basic", key, deps, nil, func() (int, error) {
					builds++
					return builds, nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}

		if got := read("d1"); got != 1 || builds != 1 {
			t.Fatalf("first read: got=%d builds=%d, want 1, 1", got, builds)
		}
		if got := read("d1"); got != 1 || builds != 1 {
			t.Fatalf("same version: got=%d builds=%d, want 1, 1", got, builds)
		}
		// Unrelated commit keeps the cached entry.
		if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.unrelated", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "unrelated"})
		}}); err != nil {
			t.Fatal(err)
		}
		if got := read("d1"); got != 1 || builds != 1 {
			t.Fatalf("unrelated write: got=%d builds=%d, want 1, 1", got, builds)
		}
		// Dependency change invalidates it.
		receipt, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.dep", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "r1", Label: "Rent"})
		}})
		if err != nil {
			t.Fatal(err)
		}
		if got := read("d1"); got != 2 || builds != 2 {
			t.Fatalf("dep write: got=%d builds=%d, want 2, 2", got, builds)
		}
		// Undo invalidates it and never shows the pre-undo answer.
		if _, err := f.Kernel.Undo(ctx, receipt); err != nil {
			t.Fatal(err)
		}
		if got := read("d1"); got != 3 || builds != 3 {
			t.Fatalf("after undo: got=%d builds=%d, want 3, 3", got, builds)
		}
		// Changing key invalidates it.
		if got := read("d2"); got != 4 || builds != 4 {
			t.Fatalf("key change: got=%d builds=%d, want 4, 4", got, builds)
		}
		// Inside kernel.Do (*Tx) the cache is never read or written.
		var txGot int
		if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.tx", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			var err error
			txGot, err = kernel.Cached(tx, "promise.basic", "d2", deps, nil, func() (int, error) {
				builds++
				return builds, nil
			})
			return err
		}}); err != nil {
			t.Fatal(err)
		}
		if txGot != 5 || builds != 5 {
			t.Fatalf("tx bypass: got=%d builds=%d, want 5, 5", txGot, builds)
		}
		if got := read("d2"); got != 4 || builds != 5 {
			t.Fatalf("after noop tx: got=%d builds=%d, want 4, 5", got, builds)
		}
	})

	t.Run("household change, sample load/end, and backup restore even at same version", func(t *testing.T) {
		for _, op := range []string{"change household", "load sample", "end sample", "restore backup"} {
			t.Run(op, func(t *testing.T) {
				store := newSameVersionStore()
				actor := &kerneltest.Identity{}
				actor.Become(domain.RoleOwner)
				clock := &kerneltest.Clock{}
				k, err := kernel.New(kernel.Config{Storage: store, Clock: clock, Identity: actor})
				if err != nil {
					t.Fatal(err)
				}
				read := func() string {
					t.Helper()
					got, err := kernel.Query(ctx, k, func(r kernel.Reader) (string, error) {
						return kernel.Cached(r, "promise.whole", "k", []string{kernel.Tasks.Table()}, nil, func() (string, error) {
							list, err := kernel.List(r, kernel.Tasks)
							if err != nil || len(list) == 0 {
								return "empty", err
							}
							return list[0].Title, nil
						})
					})
					if err != nil {
						t.Fatal(err)
					}
					return got
				}

				if _, err := k.Do(ctx, kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "before"})
				}}); err != nil {
					t.Fatal(err)
				}
				if got := read(); got != "before" {
					t.Fatalf("initial: got %q, want before", got)
				}

				store.mu.Lock()
				store.pinNext = true // force storage version to stay identical
				store.mu.Unlock()
				if _, err := k.Do(ctx, kernel.Command{Name: op, Needs: kernel.EditRecords, Whole: true, Plan: func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "after"})
				}}); err != nil {
					t.Fatal(err)
				}
				if got := read(); got != "after" {
					t.Fatalf("%s at same version returned stale answer %q, want after", op, got)
				}
			})
		}
	})

	t.Run("changing the person looking never reuses prior actor answer at same version", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Identity.Become(domain.RoleOwner)
		read := func() string {
			t.Helper()
			got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
				return kernel.Cached(r, "promise.actor", "k", []string{kernel.Tasks.Table()}, nil, func() (string, error) {
					return fmt.Sprintf("%s:%s", f.Kernel.Actor().MemberID, f.Kernel.Actor().Role), nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		ownerActor := f.Kernel.Actor()
		ownerWant := fmt.Sprintf("%s:%s", ownerActor.MemberID, ownerActor.Role)
		ownerGot := read()
		if ownerGot != ownerWant {
			t.Fatalf("owner: got %q, want %q", ownerGot, ownerWant)
		}
		f.Identity.Become(domain.RoleViewer)
		viewerActor := f.Kernel.Actor()
		viewerWant := fmt.Sprintf("%s:%s", viewerActor.MemberID, viewerActor.Role)
		if viewerGot := read(); viewerGot != viewerWant || viewerGot == ownerGot {
			t.Fatalf("viewer got %q, want %q (not %q)", viewerGot, viewerWant, ownerGot)
		}
	})

	t.Run("answer computed while a change arrives is not kept", func(t *testing.T) {
		f := kerneltest.New(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		done := make(chan string, 1)

		go func() {
			got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
				return kernel.Cached(r, "promise.race", "k", []string{kernel.Tasks.Table()}, nil, func() (string, error) {
					close(entered)
					<-release
					return "stale-inflight", nil
				})
			})
			if err != nil {
				t.Errorf("concurrent query error: %v", err)
			}
			done <- got
		}()

		<-entered
		if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.concurrent", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "fresh"})
		}}); err != nil {
			t.Fatal(err)
		}
		close(release)
		<-done

		got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
			return kernel.Cached(r, "promise.race", "k", []string{kernel.Tasks.Table()}, nil, func() (string, error) {
				return "fresh", nil
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		if got != "fresh" {
			t.Fatalf("stale in-flight answer was kept: got %q, want fresh", got)
		}
	})

	t.Run("caller mutating returned value cannot change what is kept", func(t *testing.T) {
		f := kerneltest.New(t)
		read := func() []string {
			t.Helper()
			got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) ([]string, error) {
				return kernel.Cached(r, "promise.copy", "k", []string{kernel.Tasks.Table()}, slices.Clone, func() ([]string, error) {
					return []string{"safe"}, nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		first := read()
		first[0] = "MUTATED-FIRST"
		second := read()
		if second[0] != "safe" {
			t.Fatalf("mutation on miss corrupted cache: got %q", second[0])
		}
		second[0] = "MUTATED-SECOND"
		third := read()
		if third[0] != "safe" {
			t.Fatalf("mutation on hit corrupted cache: got %q", third[0])
		}
	})

	t.Run("memory limit evicts least recently used entry", func(t *testing.T) {
		f := kerneltest.New(t)
		built := map[string]int{}
		read := func(name string) {
			t.Helper()
			if _, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
				return kernel.Cached(r, name, "k", []string{kernel.Tasks.Table()}, nil, func() (int, error) {
					built[name]++
					return built[name], nil
				})
			}); err != nil {
				t.Fatal(err)
			}
		}

		// Fill all 64 slots.
		for i := range 64 {
			read(fmt.Sprintf("e%d", i))
		}
		// Touch e0 so it becomes newer than e1.
		read("e0")
		if built["e0"] != 1 {
			t.Fatalf("expected e0 cache hit, built=%d", built["e0"])
		}
		// Adding a 65th entry must evict e1 (the least recently used), not e0.
		read("e64")
		read("e0")
		read("e1")
		if built["e0"] != 1 {
			t.Fatalf("expected e0 to remain cached, built=%d", built["e0"])
		}
		if built["e1"] != 2 {
			t.Fatalf("expected e1 to be evicted and rebuilt, built=%d", built["e1"])
		}
	})

	t.Run("midnight passing and time zone change across midnight invalidate day key", func(t *testing.T) {
		f := kerneltest.New(t)
		builds := 0
		read := func() string {
			t.Helper()
			key := dateutil.CalendarDayUTC(f.Kernel.Now()).Format(time.DateOnly)
			got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
				return kernel.Cached(r, "promise.day", key, []string{kernel.Tasks.Table()}, nil, func() (string, error) {
					builds++
					return fmt.Sprintf("%s#%d", key, builds), nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}

		// Midnight passing: 23:59:59 -> 00:00:00 UTC.
		f.Clock.Set(time.Date(2026, time.March, 18, 23, 59, 59, 0, time.UTC))
		if got := read(); got != "2026-03-18#1" {
			t.Fatalf("before midnight: got %q", got)
		}
		f.Clock.Set(time.Date(2026, time.March, 19, 0, 0, 0, 0, time.UTC))
		if got := read(); got != "2026-03-19#2" {
			t.Fatalf("after midnight: got %q, want 2026-03-19#2", got)
		}

		// Same instant in a different time zone crossing midnight: UTC-5 -> UTC.
		west := time.FixedZone("UTC-5", -5*60*60)
		instant := time.Date(2026, time.March, 18, 22, 30, 0, 0, west)
		f.Clock.Set(instant)
		if got := read(); got != "2026-03-18#3" {
			t.Fatalf("west of UTC: got %q", got)
		}
		f.Clock.Set(instant.UTC()) // exact same Unix instant, now 2026-03-19 03:30 UTC
		if got := read(); got != "2026-03-19#4" {
			t.Fatalf("after time zone shift across midnight: got %q, want 2026-03-19#4", got)
		}
	})

	t.Run("App Lock unread actor never reuses unlocked answer at same version", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Identity.Become(domain.RoleOwner)
		builds := 0
		read := func() string {
			t.Helper()
			got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
				return kernel.Cached(r, "promise.lock", "k", []string{kernel.Tasks.Table()}, nil, func() (string, error) {
					builds++
					return fmt.Sprintf("unread=%v#%d", f.Kernel.Actor().Unread, builds), nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		if got := read(); got != "unread=false#1" {
			t.Fatalf("unlocked: got %q", got)
		}
		f.Identity.BecomeUnread()
		if got := read(); got != "unread=true#2" {
			t.Fatalf("unread/locked actor reused unlocked answer: got %q", got)
		}
	})

	t.Run("hide amounts flag invalidates via SettingValues dep or key", func(t *testing.T) {
		f := kerneltest.New(t)
		// 1. SettingValues-backed flag contract (note: no hide-amounts setting exists in the app yet).
		const hideKey = "test:hide-amounts"
		readPref := func() string {
			t.Helper()
			got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
				return kernel.Cached(r, "promise.hide.pref", "k", []string{kernel.SettingValues.Table()}, nil, func() (string, error) {
					v, _, err := kernel.Value(r, kernel.SettingValues, hideKey)
					if err != nil {
						return "", err
					}
					if v == "1" {
						return "hidden", nil
					}
					return "shown", nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		if got := readPref(); got != "shown" {
			t.Fatalf("initial pref: got %q", got)
		}
		if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.hideOn", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.SetValue(tx, kernel.SettingValues, hideKey, "1")
		}}); err != nil {
			t.Fatal(err)
		}
		if got := readPref(); got != "hidden" {
			t.Fatalf("after turning hide-amounts on via SettingValues: got %q, want hidden", got)
		}

		// 2. Non-table UI flag contract: passing it in key prevents stale reuse.
		readFlag := func(hide bool) string {
			t.Helper()
			key := fmt.Sprintf("hide=%v", hide)
			got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
				return kernel.Cached(r, "promise.hide.flag", key, []string{kernel.Tasks.Table()}, nil, func() (string, error) {
					if hide {
						return "hidden", nil
					}
					return "shown", nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		if got := readFlag(false); got != "shown" {
			t.Fatalf("initial flag: got %q", got)
		}
		if got := readFlag(true); got != "hidden" {
			t.Fatalf("after turning hide-amounts on via key: got %q, want hidden", got)
		}
	})

	// Mirrors SaveFail + CheckDerivedSave in formal/kernel/KernelCommit.tla: a failed
	// storage.Commit never writes uncommitted staged values into kernel.Cached or drops
	// the honest cached answer.
	t.Run("failed save leaves kept answer honest", func(t *testing.T) {
		store := newSameVersionStore()
		actor := &kerneltest.Identity{}
		actor.Become(domain.RoleOwner)
		clock := &kerneltest.Clock{}
		k, err := kernel.New(kernel.Config{Storage: store, Clock: clock, Identity: actor})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := k.Do(ctx, kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "committed"})
		}}); err != nil {
			t.Fatal(err)
		}
		read := func() string {
			t.Helper()
			got, err := kernel.Query(ctx, k, func(r kernel.Reader) (string, error) {
				return kernel.Cached(r, "promise.savefail", "k", []string{kernel.Tasks.Table()}, nil, func() (string, error) {
					list, err := kernel.List(r, kernel.Tasks)
					if err != nil || len(list) == 0 {
						return "empty", err
					}
					return list[0].Title, nil
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		if got := read(); got != "committed" {
			t.Fatalf("before failed save: got %q, want committed", got)
		}
		diskErr := errors.New("disk full")
		store.mu.Lock()
		store.failErr = diskErr
		store.mu.Unlock()
		_, err = k.Do(ctx, kernel.Command{Name: "test.fail", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t1", Title: "uncommitted"})
		}})
		if !errors.Is(err, diskErr) {
			t.Fatalf("expected disk error, got %v", err)
		}
		if got := read(); got != "committed" {
			t.Fatalf("after failed save: got %q, want committed", got)
		}
	})
}
