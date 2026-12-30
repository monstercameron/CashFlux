// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func speedApp3300(tb testing.TB, allLarge bool) (*appstate.App, *apphost.Host, []domain.Transaction) {
	tb.Helper()
	a, err := appstate.New(io.Discard, false)
	if err != nil {
		tb.Fatal(err)
	}
	ds := store.SampleDataset()
	ds.Transactions = make([]domain.Transaction, 3300)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for i := range ds.Transactions {
		amt := money.New(-1200, "USD")
		day := today.AddDate(0, 0, -(i % 365))
		if allLarge {
			amt = money.New(-50000, "USD")
			day = today
		}
		ds.Transactions[i] = domain.Transaction{
			ID:         fmt.Sprintf("solp1-%04d", i),
			AccountID:  ds.Accounts[0].ID,
			CategoryID: ds.Categories[0].ID,
			Payee:      "Market",
			Desc:       "Weekly shopping",
			Date:       day,
			Amount:     amt,
		}
	}
	if err := a.Store().Load(ds); err != nil {
		tb.Fatal(err)
	}
	host, err := apphost.New(a, apphost.Options{})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = a.Store().Close() })
	return a, host, ds.Transactions
}

func readTime(tb testing.TB, rows []domain.Transaction) time.Duration {
	tb.Helper()
	stored, err := json.Marshal(rows)
	if err != nil {
		tb.Fatal(err)
	}
	const times = 5
	start := time.Now()
	for range times {
		var read []domain.Transaction
		if err := json.Unmarshal(stored, &read); err != nil {
			tb.Fatal(err)
		}
	}
	return time.Since(start) / times
}

func TestMeasureNotificationCheck3300(t *testing.T) {
	for _, tc := range []struct {
		name     string
		allLarge bool
	}{
		{"all_large_3300", true},
		{"mixed_3300", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, host, rows := speedApp3300(t, tc.allLarge)
			ctx := context.Background()

			start := time.Now()
			if _, err := host.Notifications.Check(ctx); err != nil {
				t.Fatal(err)
			}
			first := time.Since(start)

			checked := a.Rev()
			start = time.Now()
			if _, err := host.Notifications.Check(ctx); err != nil {
				t.Fatal(err)
			}
			unchanged := time.Since(start)
			if a.Rev() != checked {
				t.Error("unchanged check wrote something")
			}

			rows[0].Desc = "Changed"
			if err := a.PutTransaction(rows[0]); err != nil {
				t.Fatal(err)
			}
			start = time.Now()
			if _, err := host.Notifications.Check(ctx); err != nil {
				t.Fatal(err)
			}
			afterEdit := time.Since(start)

			read := readTime(t, rows)
			t.Logf("%s: first=%s unchanged=%s afterEdit=%s readOnce=%s (afterEdit/read=%.2fx)",
				tc.name, first, unchanged, afterEdit, read, float64(afterEdit)/float64(read))
		})
	}
}

// TestCheckAfterASaveCopiesTheLedgerOnce counts what looking for alerts takes after one saved payment. It
// runs in the background about a second after each save, and nothing else can happen meanwhile.
func TestCheckAfterASaveCopiesTheLedgerOnce(t *testing.T) {
	a, host, rows := speedApp3300(t, false)
	ctx := t.Context()
	taken := func(do func() error) uint64 {
		t.Helper()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if err := do(); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	check := func() error { _, err := host.Notifications.Check(ctx); return err }
	if err := check(); err != nil {
		t.Fatal(err)
	}
	// The least of five: with the race detector, memory that could be used again is thrown away at random.
	checked := uint64(math.MaxUint64)
	for i := range 5 {
		rows[0].Desc = fmt.Sprint("Changed ", i)
		if err := a.PutTransaction(rows[0]); err != nil {
			t.Fatal(err)
		}
		checked = min(checked, taken(check))
	}
	copied := taken(func() error {
		_, err := kernel.Query(ctx, host.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
		return err
	})
	if times := float64(checked) / float64(copied); times > 6 {
		t.Errorf("a check after a save took as much memory as %.1f copies of the ledger, want at most 6", times)
	} else {
		t.Logf("as much as %.1f copies of the ledger", times)
	}
}

func BenchmarkNotificationCheck3300AfterEdit(b *testing.B) {
	a, host, rows := speedApp3300(b, true)
	ctx := context.Background()
	if _, err := host.Notifications.Check(ctx); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		rows[0].Desc = fmt.Sprintf("Changed %d", i)
		b.StopTimer()
		if err := a.PutTransaction(rows[0]); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if _, err := host.Notifications.Check(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

// TestRandomHouseholdCheckMatchesFreshKernel proves that incremental table patching and check
// optimizations produce identical alerts and pages to a cold uncached kernel across random
// households and external edits.
func TestRandomHouseholdCheckMatchesFreshKernel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for seed := range uint64(15) {
		rng := rand.New(rand.NewPCG(seed+1, 746))
		a, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		ds := store.SampleDataset()
		today := time.Now().UTC().Truncate(24 * time.Hour)
		txns := make([]domain.Transaction, 40)
		for i := range txns {
			acct := ds.Accounts[rng.IntN(len(ds.Accounts))]
			cur := acct.Currency
			if cur == "" {
				cur = "USD"
			}
			amt := int64(rng.IntN(15)-10) * 15000
			txns[i] = domain.Transaction{
				ID:         fmt.Sprintf("rnd-%02d-%03d", seed, i),
				AccountID:  acct.ID,
				CategoryID: ds.Categories[rng.IntN(len(ds.Categories))].ID,
				Payee:      fmt.Sprintf("Shop %d", rng.IntN(5)),
				Desc:       fmt.Sprintf("Item %d", i),
				Date:       today.AddDate(0, 0, -rng.IntN(60)),
				Amount:     money.New(amt, cur),
			}
		}
		ds.Transactions = txns
		if err := a.Store().Load(ds); err != nil {
			_ = a.Store().Close()
			t.Fatal(err)
		}
		cachedHost, err := apphost.New(a, apphost.Options{})
		if err != nil {
			_ = a.Store().Close()
			t.Fatal(err)
		}
		if _, err := cachedHost.Notifications.Check(ctx); err != nil {
			_ = a.Store().Close()
			t.Fatal(err)
		}
		for step := range 12 {
			switch rng.IntN(4) {
			case 0, 1:
				idx := rng.IntN(len(txns))
				txns[idx].Desc = fmt.Sprintf("Edited %d", step)
				txns[idx].Amount = money.New(int64(rng.IntN(12)-8)*20000, txns[idx].Amount.Currency)
				if err := a.PutTransaction(txns[idx]); err != nil {
					_ = a.Store().Close()
					t.Fatal(err)
				}
			case 2:
				acct := ds.Accounts[rng.IntN(len(ds.Accounts))]
				cur := acct.Currency
				if cur == "" {
					cur = "USD"
				}
				newTxn := domain.Transaction{
					ID:         fmt.Sprintf("rnd-%02d-add-%02d", seed, step),
					AccountID:  acct.ID,
					CategoryID: ds.Categories[rng.IntN(len(ds.Categories))].ID,
					Payee:      fmt.Sprintf("Shop %d", rng.IntN(5)),
					Desc:       "Added",
					Date:       today.AddDate(0, 0, -rng.IntN(10)),
					Amount:     money.New(-75000, cur),
				}
				txns = append(txns, newTxn)
				if err := a.PutTransaction(newTxn); err != nil {
					_ = a.Store().Close()
					t.Fatal(err)
				}
			default:
				if len(txns) > 5 {
					idx := rng.IntN(len(txns))
					id := txns[idx].ID
					txns = append(txns[:idx], txns[idx+1:]...)
					if err := a.DeleteTransaction(id); err != nil {
						_ = a.Store().Close()
						t.Fatal(err)
					}
				}
			}
			// Run Check on cachedHost (uses incremental cache refresh via CaptureChanges).
			if _, err := cachedHost.Notifications.Check(ctx); err != nil {
				_ = a.Store().Close()
				t.Fatal(err)
			}
			gotPage, err := cachedHost.Notifications.Page(ctx, notifications.Lens{})
			if err != nil {
				_ = a.Store().Close()
				t.Fatal(err)
			}
			// Build a fresh cold host on the same store and compare its Page/Bell.
			freshHost, err := apphost.New(a, apphost.Options{})
			if err != nil {
				_ = a.Store().Close()
				t.Fatal(err)
			}
			wantPage, err := freshHost.Notifications.Page(ctx, notifications.Lens{})
			if err != nil {
				_ = a.Store().Close()
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotPage, wantPage) {
				_ = a.Store().Close()
				t.Fatalf("seed %d step %d: cached Page differs from cold Page", seed, step)
			}
			// Also compare what a cold Check raises (should be empty after cachedHost.Check!).
			coldRaised, err := freshHost.Notifications.Check(ctx)
			if err != nil {
				_ = a.Store().Close()
				t.Fatal(err)
			}
			if len(coldRaised.New) != 0 {
				_ = a.Store().Close()
				t.Fatalf("seed %d step %d: cold Check raised %d new alerts after cached Check", seed, step, len(coldRaised.New))
			}
		}
		_ = a.Store().Close()
	}
}
