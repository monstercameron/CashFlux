// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

type failingTableStorage struct {
	kernel.Storage
	failTable string
	failErr   error
}

func (s failingTableStorage) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if table == s.failTable {
		return nil, s.failErr
	}
	return s.Storage.List(ctx, at, table)
}

func (s failingTableStorage) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	return s.Storage.Get(ctx, at, table, id)
}

// TestCachedLookupErrorsReachCallers verifies that errors inside
// transactions.sides (books.go), transactions.pairs (pairs.go), and
// transactions.paid (rows.go) propagate instead of silently turning into
// empty or wrong results.
func TestCachedLookupErrorsReachCallers(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)

	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	sav := domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"}
	kerneltest.Seed(t, f, kernel.Accounts, chk, sav)

	trOut := domain.Transaction{
		ID: "tr-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1",
		Payee: "Savings", Date: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-5000, "USD"),
	}
	trIn := domain.Transaction{
		ID: "tr-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1",
		Payee: "Checking", Date: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(5000, "USD"),
	}
	cafe4 := domain.Transaction{
		ID: "cafe-4", AccountID: "chk", Payee: "Cafe",
		Date: time.Date(2026, time.April, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-3500, "USD"),
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		trOut, trIn,
		domain.Transaction{ID: "cafe-1", AccountID: "chk", Payee: "Cafe", Date: time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-1000, "USD")},
		domain.Transaction{ID: "cafe-2", AccountID: "chk", Payee: "Cafe", Date: time.Date(2026, time.February, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-1000, "USD")},
		domain.Transaction{ID: "cafe-3", AccountID: "chk", Payee: "Cafe", Date: time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-1000, "USD")},
		cafe4,
	)

	errBoom := errors.New("injected table read error")

	newFailingBooks := func(t *testing.T, r kernel.Reader) *books {
		t.Helper()
		return &books{
			r:        r,
			now:      now,
			today:    dateutil.CalendarDayUTC(now),
			accounts: []domain.Account{chk, sav},
			account:  map[string]domain.Account{chk.ID: chk, sav.ID: sav},
			names:    payeealias.NewResolver(nil),
		}
	}

	t.Run("transactions.paid error reaches spentAt, times, and usual", func(t *testing.T) {
		k, err := kernel.New(kernel.Config{
			Storage:  failingTableStorage{Storage: f.Store, failTable: kernel.Transactions.Table(), failErr: errBoom},
			Clock:    f.Clock,
			Identity: f.Identity,
		})
		if err != nil {
			t.Fatalf("kernel.New: %v", err)
		}
		_, err = kernel.Query(ctx, k, func(r kernel.Reader) (*Usual, error) {
			b := newFailingBooks(t, r)
			if _, err := b.spentAt("cafe", "USD", ""); !errors.Is(err, errBoom) {
				t.Fatalf("spentAt error = %v, want %v", err, errBoom)
			}
			if _, err := b.times(cafe4); !errors.Is(err, errBoom) {
				t.Fatalf("times error = %v, want %v", err, errBoom)
			}
			return b.usual(cafe4)
		})
		if !errors.Is(err, errBoom) {
			t.Fatalf("usual error = %v, want %v", err, errBoom)
		}
	})

	t.Run("transactions.sides error reaches otherSideID, otherSide, canPair, matchedOn, withSides, and unpaired", func(t *testing.T) {
		k, err := kernel.New(kernel.Config{
			Storage:  failingTableStorage{Storage: f.Store, failTable: kernel.Transactions.Table(), failErr: errBoom},
			Clock:    f.Clock,
			Identity: f.Identity,
		})
		if err != nil {
			t.Fatalf("kernel.New: %v", err)
		}
		_, err = kernel.Query(ctx, k, func(r kernel.Reader) (bool, error) {
			b := newFailingBooks(t, r)
			if _, _, err := b.otherSideID(trOut.ID); !errors.Is(err, errBoom) {
				t.Fatalf("otherSideID error = %v, want %v", err, errBoom)
			}
			if _, _, err := b.otherSide(trOut.ID); !errors.Is(err, errBoom) {
				t.Fatalf("otherSide error = %v, want %v", err, errBoom)
			}
			if _, err := b.canPair(trOut); !errors.Is(err, errBoom) {
				t.Fatalf("canPair error = %v, want %v", err, errBoom)
			}
			if _, err := b.matchedOn(trOut); !errors.Is(err, errBoom) {
				t.Fatalf("matchedOn error = %v, want %v", err, errBoom)
			}
			if _, err := b.withSides([]domain.Transaction{trOut}); !errors.Is(err, errBoom) {
				t.Fatalf("withSides error = %v, want %v", err, errBoom)
			}
			return b.unpaired(trOut)
		})
		if !errors.Is(err, errBoom) {
			t.Fatalf("unpaired error = %v, want %v", err, errBoom)
		}
	})

	t.Run("transactions.pairs error reaches unlinked and unpaired", func(t *testing.T) {
		k, err := kernel.New(kernel.Config{
			Storage:  failingTableStorage{Storage: f.Store, failTable: kernel.Transactions.Table(), failErr: errBoom},
			Clock:    f.Clock,
			Identity: f.Identity,
		})
		if err != nil {
			t.Fatalf("kernel.New: %v", err)
		}
		_, err = kernel.Query(ctx, k, func(r kernel.Reader) (bool, error) {
			b := newFailingBooks(t, r)
			if _, err := b.unlinked(); !errors.Is(err, errBoom) {
				t.Fatalf("unlinked error = %v, want %v", err, errBoom)
			}
			// Pre-populate b.other so unpaired() moves past transactions.sides to transactions.pairs.
			b.other = map[string]string{}
			return b.unpaired(trOut)
		})
		if !errors.Is(err, errBoom) {
			t.Fatalf("unpaired via pairs error = %v, want %v", err, errBoom)
		}
	})
}
