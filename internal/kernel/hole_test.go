// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// movingStorage fails the next reads of a table as if the data had moved on.
type movingStorage struct {
	kernel.Storage
	table string
	fails int
	with  error
}

func (s *movingStorage) moved(table string) error {
	if table != s.table || s.fails == 0 {
		return nil
	}
	s.fails--
	return s.with
}

func (s *movingStorage) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if err := s.moved(table); err != nil {
		return nil, err
	}
	return s.Storage.List(ctx, at, table)
}

func (s *movingStorage) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	if err := s.moved(table); err != nil {
		return nil, err
	}
	return s.Storage.Get(ctx, at, table, id)
}

// careless takes every member that cannot be read for one that is not there, which is the mistake that this
// guards against: the figures of Studio did so with the bills.
func careless(r kernel.Reader) string {
	members, err := kernel.List(r, kernel.Members)
	if err != nil || len(members) == 0 {
		return "nobody"
	}
	return members[0].Name
}

// An answer that lacks a part is wrong and does not look so. It is asked again when the data moved on.
func TestAnAnswerWithoutAPartIsAskedAgain(t *testing.T) {
	fixture := func(t *testing.T) (*kernel.Kernel, *movingStorage) {
		storage := &movingStorage{table: kernel.Members.Table(), with: kernel.ErrStale}
		k := kerneltest.New(t, func(c *kernel.Config) {
			storage.Storage = c.Storage
			c.Storage = storage
		}).Kernel
		if _, err := k.Do(t.Context(), kernel.Command{Name: "test.member", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Members, domain.Member{ID: "a", Name: "Ana"})
		}}); err != nil {
			t.Fatal(err)
		}
		return k, storage
	}
	read := func(ctx context.Context, k *kernel.Kernel) (string, error) {
		return kernel.Query(ctx, k, func(r kernel.Reader) (string, error) { return careless(r), nil })
	}
	kept := func(ctx context.Context, k *kernel.Kernel) (string, error) {
		return kernel.Query(ctx, k, func(r kernel.Reader) (string, error) {
			return kernel.Cached(r, "test.careless", "", []string{kernel.Members.Table()}, nil, func() (string, error) { return careless(r), nil })
		})
	}
	for name, ask := range map[string]func(context.Context, *kernel.Kernel) (string, error){"query": read, "cached": kept} {
		t.Run(name, func(t *testing.T) {
			k, storage := fixture(t)
			storage.fails = 1
			if got, err := ask(t.Context(), k); err != nil || got != "Ana" {
				t.Errorf("after the data moved once: %q, %v", got, err)
			}
			k, storage = fixture(t)
			storage.fails, storage.with = 1, context.Canceled
			if got, err := ask(t.Context(), k); !errors.Is(err, context.Canceled) {
				t.Errorf("the reader who left got %q, %v", got, err)
			}
			if got, err := ask(t.Context(), k); err != nil || got != "Ana" {
				t.Errorf("the next reader got %q, %v", got, err)
			}
			k, storage = fixture(t)
			storage.fails, storage.with = 1, errors.New("the disk is broken")
			if got, err := ask(t.Context(), k); err != nil || got != "nobody" {
				t.Errorf("a page may still show the rest when a part is broken: %q, %v", got, err)
			}
		})
	}
	write := func(k *kernel.Kernel, ctx context.Context) error {
		_, err := k.Do(ctx, kernel.Command{Name: "test.task", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t", Title: "Call " + careless(tx)})
		}})
		return err
	}
	title := func(t *testing.T, k *kernel.Kernel) string {
		t.Helper()
		task, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (domain.Task, error) { return kernel.Require(r, kernel.Tasks, "t") })
		if err != nil {
			t.Fatal(err)
		}
		return task.Title
	}
	t.Run("command", func(t *testing.T) {
		k, storage := fixture(t)
		storage.fails = 1
		if err := write(k, t.Context()); err != nil || title(t, k) != "Call Ana" {
			t.Errorf("the command stored %q, %v", title(t, k), err)
		}
	})
	t.Run("series", func(t *testing.T) {
		k, storage := fixture(t)
		storage.fails = 1
		if _, err := k.Together(t.Context(), kernel.Command{Name: "test.together", Needs: kernel.EditRecords}, func(ctx context.Context, _ *kernel.Tx) error {
			if got, err := read(ctx, k); err == nil && got != "Ana" {
				t.Errorf("a query of the series got %q", got)
			}
			return write(k, ctx)
		}); err != nil || title(t, k) != "Call Ana" {
			t.Errorf("the series stored %q, %v", title(t, k), err)
		}
	})
}
