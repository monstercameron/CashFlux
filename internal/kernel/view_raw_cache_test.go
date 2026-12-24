// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/settings"
)

type spyRecordStorage struct {
	kernel.Storage
	gets  atomic.Int64
	lists atomic.Int64
}

func (s *spyRecordStorage) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	s.gets.Add(1)
	return s.Storage.Get(ctx, at, table, id)
}

func (s *spyRecordStorage) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	s.lists.Add(1)
	return s.Storage.List(ctx, at, table)
}

func TestSmallRecordTablesAndViewMemoAvoidRepeatedGets(t *testing.T) {
	f := kerneltest.New(t)
	spy := &spyRecordStorage{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: spy, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR"}); err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, "k1", "v1"); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, "sk1", "sv1")
	}}); err != nil {
		t.Fatal(err)
	}
	spy.gets.Store(0)
	spy.lists.Store(0)

	// k.Do("test.seed") already preloaded settings, appkv, and settingskv via tx.stage -> record()
	// and advance() kept them warm at the new version, so the query needs 0 Gets and 0 Lists.
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		for range 10 {
			s, err := kernel.Settings(r)
			if err != nil || s.BaseCurrency != "EUR" {
				t.Fatalf("Settings = %+v, %v", s, err)
			}
			v, ok, err := kernel.Value(r, kernel.Values, "k1")
			if err != nil || !ok || v != "v1" {
				t.Fatalf("k1 = %q, %v, %v", v, ok, err)
			}
			if _, ok, err := kernel.Value(r, kernel.Values, "missing"); err != nil || ok {
				t.Fatalf("missing = %v, %v", ok, err)
			}
			sv, ok, err := kernel.Value(r, kernel.SettingValues, "sk1")
			if err != nil || !ok || sv != "sv1" {
				t.Fatalf("sk1 = %q, %v, %v", sv, ok, err)
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if spy.gets.Load() != 0 || spy.lists.Load() != 0 {
		t.Fatalf("warm query after seed: gets=%d lists=%d, want 0, 0", spy.gets.Load(), spy.lists.Load())
	}

	// Updates and deletes via k.Do are immediately visible (no stale cache).
	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.update", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "GBP"}); err != nil {
			return err
		}
		if err := kernel.ClearValue(tx, kernel.Values, "k1"); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, "k2", "v2")
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		if s, err := kernel.Settings(r); err != nil || s.BaseCurrency != "GBP" {
			t.Fatalf("after update Settings = %+v, %v", s, err)
		}
		if _, ok, err := kernel.Value(r, kernel.Values, "k1"); err != nil || ok {
			t.Fatalf("after delete k1 = %v, %v", ok, err)
		}
		if v, ok, err := kernel.Value(r, kernel.Values, "k2"); err != nil || !ok || v != "v2" {
			t.Fatalf("after add k2 = %q, %v, %v", v, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	// External write (sync / import / restore) outside k.Do invalidates the cached raw map.
	f.Store.Write(t, "appkv", "k2", "external")
	f.Store.Write(t, "appkv", "bad", 42)
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		if v, ok, err := kernel.Value(r, kernel.Values, "k2"); err != nil || !ok || v != "external" {
			t.Fatalf("after external write k2 = %q, %v, %v", v, ok, err)
		}
		if _, _, err := kernel.Value(r, kernel.Values, "bad"); err == nil {
			t.Fatal("expected decode error for damaged appkv record")
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestLargeAppKVMemoizesTooLargeAcrossKeysAndCommits(t *testing.T) {
	f := kerneltest.New(t)
	spy := &spyRecordStorage{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: spy, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}
	// Seed 80 small keys and one oversized value directly in the store (cold kernel cache).
	f.Store.Write(t, "appkv", "huge", strings.Repeat("x", 300<<10))
	for i := range 80 {
		f.Store.Write(t, "appkv", fmt.Sprintf("k%02d", i), fmt.Sprintf("v%02d", i))
	}

	readAll80 := func(r kernel.Reader) error {
		// Pass 1: 80 distinct keys plus one missing key.
		for i := range 80 {
			want := fmt.Sprintf("v%02d", i)
			got, ok, err := kernel.Value(r, kernel.Values, fmt.Sprintf("k%02d", i))
			if err != nil || !ok || got != want {
				return fmt.Errorf("k%02d = %q, %v, %v; want %q", i, got, ok, err, want)
			}
		}
		if _, ok, err := kernel.Value(r, kernel.Values, "missing"); err != nil || ok {
			return fmt.Errorf("missing = %v, %v; want false, nil", ok, err)
		}
		// Pass 2: re-reading every key (and missing) inside the same View hits the per-View memo.
		for i := range 80 {
			if _, _, err := kernel.Value(r, kernel.Values, fmt.Sprintf("k%02d", i)); err != nil {
				return err
			}
		}
		if _, ok, err := kernel.Value(r, kernel.Values, "missing"); err != nil || ok {
			return fmt.Errorf("second missing = %v, %v", ok, err)
		}
		return nil
	}

	spy.lists.Store(0)
	spy.gets.Store(0)
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, readAll80(r)
	}); err != nil {
		t.Fatal(err)
	}
	if lists := spy.lists.Load(); lists != 1 {
		t.Fatalf("first query over 80 keys + missing: lists=%d, want 1", lists)
	}
	// First key used the already-listed rawMap; remaining 79 keys + 1 missing used single Gets;
	// pass 2 used the per-View memo (0 extra Gets).
	if gets := spy.gets.Load(); gets != 80 {
		t.Fatalf("first query over 80 keys + missing: gets=%d, want 80", gets)
	}

	// An unrelated commit keeps the tooLarge mark across versions (0 Lists on next query).
	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.other", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, "other", "1")
	}}); err != nil {
		t.Fatal(err)
	}
	spy.lists.Store(0)
	spy.gets.Store(0)
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, readAll80(r)
	}); err != nil {
		t.Fatal(err)
	}
	if lists := spy.lists.Load(); lists != 0 {
		t.Fatalf("after unrelated commit: lists=%d, want 0", lists)
	}
	if gets := spy.gets.Load(); gets != 81 {
		t.Fatalf("after unrelated commit: gets=%d, want 81", gets)
	}

	// Adding another value (no delete/shrink) keeps tooLarge marked (still 0 Lists).
	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, "extra", "more")
	}}); err != nil {
		t.Fatal(err)
	}
	spy.lists.Store(0)
	spy.gets.Store(0)
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		v, ok, err := kernel.Value(r, kernel.Values, "extra")
		if err != nil || !ok || v != "more" {
			return struct{}{}, fmt.Errorf("extra = %q, %v, %v", v, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if lists := spy.lists.Load(); lists != 0 {
		t.Fatalf("after add on tooLarge table: lists=%d, want 0", lists)
	}

	// Deleting "huge" drops the tooLarge mark so the table shrinks back into the raw cache.
	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.shrink", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.ClearValue(tx, kernel.Values, "huge")
	}}); err != nil {
		t.Fatal(err)
	}
	spy.lists.Store(0)
	spy.gets.Store(0)
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, readAll80(r)
	}); err != nil {
		t.Fatal(err)
	}
	if lists := spy.lists.Load(); lists != 1 {
		t.Fatalf("first query after shrink: lists=%d, want 1", lists)
	}
	if gets := spy.gets.Load(); gets != 0 {
		t.Fatalf("first query after shrink: gets=%d, want 0", gets)
	}
	// Subsequent query is fully cached again (0 Lists, 0 Gets).
	spy.lists.Store(0)
	spy.gets.Store(0)
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, readAll80(r)
	}); err != nil {
		t.Fatal(err)
	}
	if spy.lists.Load() != 0 || spy.gets.Load() != 0 {
		t.Fatalf("after re-cache: lists=%d gets=%d, want 0, 0", spy.lists.Load(), spy.gets.Load())
	}

	// Growing back over the limit by a commit marks tooLarge immediately without re-listing.
	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.grow", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, "huge2", strings.Repeat("y", 300<<10))
	}}); err != nil {
		t.Fatal(err)
	}
	spy.lists.Store(0)
	spy.gets.Store(0)
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, readAll80(r)
	}); err != nil {
		t.Fatal(err)
	}
	if lists := spy.lists.Load(); lists != 0 {
		t.Fatalf("after growing over limit by commit: lists=%d, want 0", lists)
	}
	if gets := spy.gets.Load(); gets != 81 {
		t.Fatalf("after growing over limit by commit: gets=%d, want 81", gets)
	}
}

type mutatingObserver struct {
	seen atomic.Int64
}

func (o *mutatingObserver) Committed(_ context.Context, receipt kernel.Receipt) {
	o.seen.Add(1)
	for i := range receipt.Changes {
		for j := range receipt.Changes[i].Before {
			receipt.Changes[i].Before[j] = 'X'
		}
		for j := range receipt.Changes[i].After {
			receipt.Changes[i].After[j] = 'Y'
		}
	}
}

func TestMutatingReturnedRawAndReceiptBytesDoesNotCorruptCache(t *testing.T) {
	f := kerneltest.New(t)
	obs := &mutatingObserver{}
	k, err := kernel.New(kernel.Config{
		Storage:   f.Store,
		Clock:     f.Clock,
		Identity:  f.Identity,
		Observers: []kernel.Observer{obs},
	})
	if err != nil {
		t.Fatal(err)
	}

	seedReceipt, err := k.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, "k1", "v1")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if obs.seen.Load() != 1 {
		t.Fatalf("observer seen=%d, want 1", obs.seen.Load())
	}
	// Mutate receipt slices returned to caller too.
	for i := range seedReceipt.Changes {
		for j := range seedReceipt.Changes[i].Before {
			seedReceipt.Changes[i].Before[j] = 'Z'
		}
		for j := range seedReceipt.Changes[i].After {
			seedReceipt.Changes[i].After[j] = 'W'
		}
	}

	// Verify cache remained intact and mutate slices returned by kernel.Recorded.
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		rawS, _, err := kernel.Recorded(r, auditlog.RecordChange{Table: "settings", ID: "app"})
		if err != nil || len(rawS) == 0 || string(rawS) == "null" {
			return struct{}{}, fmt.Errorf("Recorded(settings/app) = %q, %v", rawS, err)
		}
		for i := range rawS {
			rawS[i] = '!'
		}
		rawK, _, err := kernel.Recorded(r, auditlog.RecordChange{Table: "appkv", ID: "k1"})
		if err != nil || len(rawK) == 0 || string(rawK) == "null" {
			return struct{}{}, fmt.Errorf("Recorded(appkv/k1) = %q, %v", rawK, err)
		}
		for i := range rawK {
			rawK[i] = '?'
		}

		// Re-read inside the same View.
		if s, err := kernel.Settings(r); err != nil || s.BaseCurrency != "EUR" {
			return struct{}{}, fmt.Errorf("same view Settings = %+v, %v; want EUR", s, err)
		}
		if v, ok, err := kernel.Value(r, kernel.Values, "k1"); err != nil || !ok || v != "v1" {
			return struct{}{}, fmt.Errorf("same view k1 = %q, %v, %v; want v1", v, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Update and verify again (Before and After both populated and mutated by observer & caller).
	updReceipt, err := k.Do(t.Context(), kernel.Command{Name: "test.update", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "GBP"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, "k1", "v2")
	}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range updReceipt.Changes {
		for j := range updReceipt.Changes[i].Before {
			updReceipt.Changes[i].Before[j] = 'A'
		}
		for j := range updReceipt.Changes[i].After {
			updReceipt.Changes[i].After[j] = 'B'
		}
	}

	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		if s, err := kernel.Settings(r); err != nil || s.BaseCurrency != "GBP" {
			return struct{}{}, fmt.Errorf("after update Settings = %+v, %v; want GBP", s, err)
		}
		if v, ok, err := kernel.Value(r, kernel.Values, "k1"); err != nil || !ok || v != "v2" {
			return struct{}{}, fmt.Errorf("after update k1 = %q, %v, %v; want v2", v, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTxStagedReadsAndAbortLeaveRawCacheConsistent(t *testing.T) {
	f := kerneltest.New(t)
	k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, "k1", "initial")
	}}); err != nil {
		t.Fatal(err)
	}

	// Warm the cache.
	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		if s, err := kernel.Settings(r); err != nil || s.BaseCurrency != "EUR" {
			return struct{}{}, fmt.Errorf("warm Settings = %+v, %v", s, err)
		}
		if v, ok, err := kernel.Value(r, kernel.Values, "k1"); err != nil || !ok || v != "initial" {
			return struct{}{}, fmt.Errorf("warm k1 = %q, %v, %v", v, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	sentinel := errors.New("abort tx")
	_, err = k.Do(t.Context(), kernel.Command{Name: "test.abort", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.SetValue(tx, kernel.Values, "k1", "staged"); err != nil {
			return err
		}
		if v, ok, err := kernel.Value(tx, kernel.Values, "k1"); err != nil || !ok || v != "staged" {
			return fmt.Errorf("after SetValue k1 = %q, %v, %v; want staged", v, ok, err)
		}
		if err := kernel.ClearValue(tx, kernel.Values, "k1"); err != nil {
			return err
		}
		if v, ok, err := kernel.Value(tx, kernel.Values, "k1"); err != nil || ok {
			return fmt.Errorf("after ClearValue k1 = %q, %v, %v; want absent", v, ok, err)
		}
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "JPY"}); err != nil {
			return err
		}
		if s, err := kernel.Settings(tx); err != nil || s.BaseCurrency != "JPY" {
			return fmt.Errorf("after PutSettings Settings = %+v, %v; want JPY", s, err)
		}
		return sentinel
	}})
	if !errors.Is(err, sentinel) {
		t.Fatalf("abort err = %v, want %v", err, sentinel)
	}

	if _, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		if s, err := kernel.Settings(r); err != nil || s.BaseCurrency != "EUR" {
			return struct{}{}, fmt.Errorf("after abort Settings = %+v, %v; want EUR", s, err)
		}
		if v, ok, err := kernel.Value(r, kernel.Values, "k1"); err != nil || !ok || v != "initial" {
			return struct{}{}, fmt.Errorf("after abort k1 = %q, %v, %v; want initial", v, ok, err)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentViewsAtDifferentVersions(t *testing.T) {
	f := kerneltest.New(t)
	k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.v1", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, "k1", "v1")
	}}); err != nil {
		t.Fatal(err)
	}

	v1Open := make(chan struct{})
	v2Ready := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)

	// Hold V1 open (warmed on V1's snapshot) while V2 commits and runs concurrently.
	go func() {
		defer wg.Done()
		var once sync.Once
		_, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
			if s, err := kernel.Settings(r); err != nil || s.BaseCurrency != "EUR" {
				return struct{}{}, fmt.Errorf("v1 warm Settings = %+v, %v; want EUR", s, err)
			}
			if v, ok, err := kernel.Value(r, kernel.Values, "k1"); err != nil || !ok || v != "v1" {
				return struct{}{}, fmt.Errorf("v1 warm k1 = %q, %v, %v; want v1", v, ok, err)
			}
			once.Do(func() { close(v1Open) })
			<-v2Ready
			for range 50 {
				if s, err := kernel.Settings(r); err != nil || s.BaseCurrency != "EUR" {
					return struct{}{}, fmt.Errorf("v1 Settings = %+v, %v; want EUR", s, err)
				}
				if v, ok, err := kernel.Value(r, kernel.Values, "k1"); err != nil || !ok || v != "v1" {
					return struct{}{}, fmt.Errorf("v1 k1 = %q, %v, %v; want v1", v, ok, err)
				}
			}
			return struct{}{}, nil
		})
		if err != nil {
			errs <- err
		}
	}()

	<-v1Open
	if _, err := k.Do(t.Context(), kernel.Command{Name: "test.v2", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, "k1", "v2")
	}}); err != nil {
		close(v2Ready)
		wg.Wait()
		t.Fatal(err)
	}

	go func() {
		defer wg.Done()
		_, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
			close(v2Ready)
			for range 50 {
				if s, err := kernel.Settings(r); err != nil || s.BaseCurrency != "USD" {
					return struct{}{}, fmt.Errorf("v2 Settings = %+v, %v; want USD", s, err)
				}
				if v, ok, err := kernel.Value(r, kernel.Values, "k1"); err != nil || !ok || v != "v2" {
					return struct{}{}, fmt.Errorf("v2 k1 = %q, %v, %v; want v2", v, ok, err)
				}
			}
			return struct{}{}, nil
		})
		if err != nil {
			errs <- err
		}
	}()

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
