// SPDX-License-Identifier: MIT

package accounts_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

var errDisk = errors.New("the disk does not answer")

// failing is a storage of which one read fails: the one after left others.
type failing struct {
	kernel.Storage
	left   int
	failed string
}

func (s *failing) read(table string) error {
	if s.left--; s.left != -1 {
		return nil
	}
	s.failed = table
	return errDisk
}

// List implements kernel.Storage.
func (s *failing) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if err := s.read(table); err != nil {
		return nil, err
	}
	return s.Storage.List(ctx, at, table)
}

// Get implements kernel.Storage.
func (s *failing) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	if err := s.read(table); err != nil {
		return nil, err
	}
	return s.Storage.Get(ctx, at, table, id)
}

// questions are the ways to look at accounts.
func questions() map[string]func(context.Context, accounts.API) error {
	return map[string]func(context.Context, accounts.API) error{
		"page": func(ctx context.Context, a accounts.API) error { _, err := a.Page(ctx, accounts.View{}); return err },
		"page of a member": func(ctx context.Context, a accounts.API) error {
			_, err := a.Page(ctx, accounts.View{MemberID: "ana"})
			return err
		},
		"details":           func(ctx context.Context, a accounts.API) error { _, err := a.Details(ctx, "checking", 90); return err },
		"details of a debt": func(ctx context.Context, a accounts.API) error { _, err := a.Details(ctx, "card", 0); return err },
		"checks":            func(ctx context.Context, a accounts.API) error { _, err := a.Checks(ctx); return err },
		"form":              func(ctx context.Context, a accounts.API) error { _, err := a.Form(ctx, "card"); return err },
		"new form":          func(ctx context.Context, a accounts.API) error { _, err := a.Form(ctx, ""); return err },
		"balance":           func(ctx context.Context, a accounts.API) error { _, err := a.Balance(ctx, "checking"); return err },
		"another balance": func(ctx context.Context, a accounts.API) error {
			_, err := a.PreviewBalance(ctx, "checking", accounts.BalanceUpdate{Target: usd(1)})
			return err
		},
		"match": func(ctx context.Context, a accounts.API) error {
			_, err := a.Reconciliation(ctx, "savings", nil)
			return err
		},
		"transfer form": func(ctx context.Context, a accounts.API) error {
			_, err := a.TransferForm(ctx, "checking", "card")
			return err
		},
		"transfer": func(ctx context.Context, a accounts.API) error {
			_, err := a.PreviewTransfer(ctx, payCard())
			return err
		},
		"sweeps":     func(ctx context.Context, a accounts.API) error { _, err := a.Sweeps(ctx); return err },
		"sweep form": func(ctx context.Context, a accounts.API) error { _, err := a.SweepForm(ctx); return err },
		"documents":  func(ctx context.Context, a accounts.API) error { _, err := a.Documents(ctx, "held"); return err },
		"debts": func(ctx context.Context, a accounts.API) error {
			_, err := a.DebtRepairs(ctx, accounts.DebtQuery{})
			return err
		},
		"groups":       func(ctx context.Context, a accounts.API) error { _, err := a.Groups(ctx); return err },
		"group form":   func(ctx context.Context, a accounts.API) error { _, err := a.GroupForm(ctx, "daily"); return err },
		"institutions": func(ctx context.Context, a accounts.API) error { _, err := a.Institutions(ctx); return err },
	}
}

// TestAReadThatFailsIsNeverAnEmptyHousehold lets each read of each question and command fail in turn. A table that
// does not answer has to be an error: taken for an empty one it would show a wrong balance or book one.
func TestAReadThatFailsIsNeverAnEmptyHousehold(t *testing.T) {
	f, api := busy(t)
	ask := questions()
	for i, c := range calls(t, api) {
		ask[fmt.Sprint(i, " ", c.command)] = func(ctx context.Context, a accounts.API) error {
			_, err := c.send(t, a, c.values())
			return err
		}
	}
	for name, run := range ask {
		before := f.Store.Dump()
		for n := 0; ; n++ {
			storage := &failing{Storage: f.Store, left: n}
			k, err := kernel.New(kernel.Config{Storage: storage, Clock: f.Clock, Identity: f.Identity, Reactions: accounts.Reactions(), Invariants: accounts.Invariants()})
			if err != nil {
				t.Fatal(err)
			}
			err = run(t.Context(), accounts.New(k))
			if storage.failed == "" {
				break // it reads no more than this
			}
			if err == nil && (storage.failed == kernel.Members.Table() || storage.failed == kernel.History.Table()) && !reflect.DeepEqual(before, f.Store.Dump()) {
				restore(t, f, before) // only the history does without the name of who did it, or without its order
				continue
			}
			if err == nil {
				t.Errorf("%s: read %d, of %s, failed and nobody was told", name, n, storage.failed)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Fatalf("%s: read %d, of %s, failed and something was saved", name, n, storage.failed)
			}
		}
		restore(t, f, before)
	}
}

// restore puts everything back to what a Dump had.
func restore(t *testing.T, f *kerneltest.Fixture, want map[string]map[string]string) {
	t.Helper()
	for table, rows := range f.Store.Dump() {
		for id := range rows {
			if _, there := want[table][id]; !there {
				f.Store.Write(t, table, id, nil)
			}
		}
	}
	for table, rows := range want {
		for id, raw := range rows {
			f.Store.Write(t, table, id, json.RawMessage(raw))
		}
	}
}
