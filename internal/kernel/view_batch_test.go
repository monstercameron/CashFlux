// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

type batchSpyStorage struct {
	kernel.Storage
	gets     atomic.Int64
	getManys atomic.Int64
}

func (s *batchSpyStorage) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	s.gets.Add(1)
	return s.Storage.Get(ctx, at, table, id)
}

func (s *batchSpyStorage) GetMany(ctx context.Context, at kernel.Version, table string, ids []string) (map[string]json.RawMessage, error) {
	s.getManys.Add(1)
	out := make(map[string]json.RawMessage, len(ids))
	for _, id := range ids {
		raw, err := s.Storage.Get(ctx, at, table, id)
		if err != nil {
			return nil, err
		}
		if raw != nil {
			out[id] = raw
		}
	}
	return out, nil
}

func TestStampsOfBatchesReadsAndMatchesStampOf(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "t1", Name: "A", Kind: domain.KindExpense},
		domain.Category{ID: "t2", Name: "B", Kind: domain.KindExpense},
	)
	spy := &batchSpyStorage{Storage: f.Store}
	k, err := kernel.New(kernel.Config{Storage: spy, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}
	_, err = kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		got, err := kernel.StampsOf(r, kernel.Categories, []string{"t1", "t2", "t1", "missing"})
		if err != nil {
			return struct{}{}, err
		}
		if spy.getManys.Load() != 1 || spy.gets.Load() != 0 {
			t.Fatalf("expected 1 GetMany and 0 Get, got GetMany=%d Get=%d", spy.getManys.Load(), spy.gets.Load())
		}
		for _, id := range []string{"t1", "t2", "missing"} {
			want, err := kernel.StampOf(r, kernel.Categories, id)
			if err != nil {
				return struct{}{}, err
			}
			if got[id] != want {
				t.Fatalf("stamp mismatch for %s: got %q want %q", id, got[id], want)
			}
		}
		if spy.gets.Load() != 0 {
			t.Fatalf("subsequent StampOf calls hit storage %d times, want 0", spy.gets.Load())
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
