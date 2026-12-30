// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// legacyStorage exposes only the pre-streaming Storage methods (List, Get, Commit, Version)
// so tests can compare streaming SQLite statement scans against the old record-buffer path.
type legacyStorage struct{ base storage }

func (s legacyStorage) Version(ctx context.Context) (kernel.Version, error) {
	return s.base.Version(ctx)
}
func (s legacyStorage) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	return s.base.List(ctx, at, table)
}
func (s legacyStorage) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	return s.base.Get(ctx, at, table, id)
}
func (s legacyStorage) Commit(ctx context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	return s.base.Commit(ctx, base, changes)
}

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

type editorIdentity struct{}

func (editorIdentity) Actor() kernel.Actor {
	return kernel.Actor{MemberID: "m1", Role: domain.RoleOwner}
}

func newParityKernel(t *testing.T, st kernel.Storage, verify bool) *kernel.Kernel {
	t.Helper()
	k, err := kernel.New(kernel.Config{
		Storage:     st,
		Clock:       fixedClock(time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)),
		Identity:    editorIdentity{},
		VerifyReads: verify,
	})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func randomDataset(rng *rand.Rand, seed, nTxns int) store.Dataset {
	ds := store.Dataset{
		SchemaVersion: store.SchemaVersion,
		Settings: store.Settings{
			BaseCurrency: "USD",
			OpenAIKey:    "sk-secret-device-key",
		},
	}
	nAccts := 1 + rng.IntN(5)
	for i := range nAccts {
		ds.Accounts = append(ds.Accounts, domain.Account{
			ID:             fmt.Sprintf("a-%d-%02d", seed, i),
			Name:           fmt.Sprintf("Acct %d & Café", i),
			Type:           domain.TypeChecking,
			Currency:       []string{"USD", "EUR", "JPY"}[rng.IntN(3)],
			OpeningBalance: money.New(rng.Int64N(50000), "USD"),
		})
	}
	ds.Categories = []domain.Category{
		{ID: "cat-1", Name: "Food & Drink", Kind: domain.KindExpense},
		{ID: "cat-2", Name: "Salary", Kind: domain.KindIncome},
	}
	payees := []string{"Coffee & Co", "Café Müller", "🍣 Sushi", "Shop \"A\" \\ B", ""}
	baseDay := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range nTxns {
		acct := ds.Accounts[rng.IntN(len(ds.Accounts))]
		tx := domain.Transaction{
			ID:         fmt.Sprintf("t-%d-%04d", seed, i),
			AccountID:  acct.ID,
			Date:       baseDay.AddDate(0, 0, rng.IntN(365)),
			Payee:      payees[rng.IntN(len(payees))],
			Desc:       fmt.Sprintf("Line %d — %s", i, payees[rng.IntN(len(payees))]),
			CategoryID: ds.Categories[rng.IntN(len(ds.Categories))].ID,
			Amount:     money.New(rng.Int64N(200000)-100000, acct.Currency),
			Cleared:    rng.IntN(2) == 0,
			Reviewed:   rng.IntN(2) == 0,
			Source:     []domain.TxnSource{domain.TxnSourceManual, domain.TxnSourceImported, ""}[rng.IntN(3)],
		}
		if rng.IntN(3) == 0 {
			tx.Tags = []string{"tag-a", payees[rng.IntN(len(payees))]}
		}
		if rng.IntN(3) == 0 {
			tx.MemberIDs = []string{"m1", "m2"}[:1+rng.IntN(2)]
		}
		if rng.IntN(4) == 0 {
			tx.Splits = []domain.CategorySplit{
				{CategoryID: "cat-1", Amount: money.New(tx.Amount.Amount/2, acct.Currency)},
				{CategoryID: "cat-2", Amount: money.New(tx.Amount.Amount-tx.Amount.Amount/2, acct.Currency), MemberID: "m1"},
			}
		}
		ds.Transactions = append(ds.Transactions, tx)
	}
	ds.Workflows = []workflow.Workflow{{ID: fmt.Sprintf("wf-%d", seed), Name: "Auto"}}
	return ds
}

type paritySnap struct {
	txns  []domain.Transaction
	accts []domain.Account
	cats  []domain.Category
	wfs   []workflow.Workflow
	set   store.Settings
}

func readParitySnap(ctx context.Context, k *kernel.Kernel) (paritySnap, error) {
	return kernel.Query(ctx, k, func(r kernel.Reader) (paritySnap, error) {
		var out paritySnap
		var err error
		if out.txns, err = kernel.List(r, kernel.Transactions); err != nil {
			return out, err
		}
		if out.accts, err = kernel.List(r, kernel.Accounts); err != nil {
			return out, err
		}
		if out.cats, err = kernel.List(r, kernel.Categories); err != nil {
			return out, err
		}
		if out.wfs, err = kernel.List(r, kernel.Workflows); err != nil {
			return out, err
		}
		out.set, err = kernel.Settings(r)
		return out, err
	})
}

func TestStreamScanMatchesLegacyAcrossRandomStores(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261229, 5))
	ctx := t.Context()

	for seed := range 31 {
		nTxns := rng.IntN(60)
		if seed == 30 {
			nTxns = 650 // exercises multi-page ScanRecordsPage statement reuse
		}
		db, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Load(randomDataset(rng, seed, nTxns)); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
		if seed%2 == 0 {
			legacy := `{"id":"t-legacy","accountId":"` + fmt.Sprintf("a-%d-00", seed) + `","date":"2026-03-01T00:00:00Z","payee":"Old & Co","amount":{"Amount":-500,"Currency":"USD"},"memberId":"m1"}`
			cur, err := db.ChangeCursor()
			if err != nil {
				_ = db.Close()
				t.Fatal(err)
			}
			if _, err := db.CommitAt(ctx, cur, []store.RecordChange{{Table: "transactions", ID: "t-legacy", After: json.RawMessage(legacy)}}); err != nil {
				_ = db.Close()
				t.Fatal(err)
			}
		}
		oldSnap, err := readParitySnap(ctx, newParityKernel(t, legacyStorage{storage{db}}, true))
		if err != nil {
			_ = db.Close()
			t.Fatalf("seed %d old: %v", seed, err)
		}
		newSnap, err := readParitySnap(ctx, newParityKernel(t, storage{db}, true))
		if err != nil {
			_ = db.Close()
			t.Fatalf("seed %d new: %v", seed, err)
		}
		if !reflect.DeepEqual(newSnap, oldSnap) {
			_ = db.Close()
			t.Fatalf("seed %d mismatch between streaming scan and legacy list", seed)
		}
		if newSnap.set.OpenAIKey != "" {
			_ = db.Close()
			t.Fatalf("seed %d leaked OpenAIKey %q", seed, newSnap.set.OpenAIKey)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("seed %d close: %v", seed, err)
		}
	}
}

func TestStreamScanEarlyErrorAndDamagedRecord(t *testing.T) {
	ctx := t.Context()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(77, 99))
	if err := db.Load(randomDataset(rng, 1, 20)); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	stopErr := errors.New("stop early")
	if _, err := db.ScanRecords(ctx, "transactions", func(string, []byte) error { return stopErr }); !errors.Is(err, stopErr) {
		t.Fatalf("ScanRecords early err = %v, want %v", err, stopErr)
	}
	if _, _, _, err := db.ScanRecordsPage(ctx, "transactions", "a", 2, func(string, []byte) error { return stopErr }); !errors.Is(err, stopErr) {
		t.Fatalf("ScanRecordsPage early err = %v, want %v", err, stopErr)
	}
	// Corrupt record must fail both legacy and streaming paths cleanly and leave no statement open.
	cur, err := db.ChangeCursor()
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if _, err := db.CommitAt(ctx, cur, []store.RecordChange{{Table: "transactions", ID: "t-bad", After: json.RawMessage(`{"id":"t-bad","amount":` + `"not-an-object"}`)}}); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if _, err := readParitySnap(ctx, newParityKernel(t, legacyStorage{storage{db}}, false)); err == nil {
		t.Fatal("legacy path accepted damaged transaction JSON")
	}
	if _, err := readParitySnap(ctx, newParityKernel(t, storage{db}, false)); err == nil {
		t.Fatal("streaming path accepted damaged transaction JSON")
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close after early error and damaged record: %v", err)
	}
}

func TestStreamScanConcurrentReadsWithWrites(t *testing.T) {
	ctx := t.Context()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(77, 100))
	ds := randomDataset(rng, 2, 35)
	if err := db.Load(ds); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	k := newParityKernel(t, storage{db}, false)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	done := make(chan struct{})

	for rIdx := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				txns, err := kernel.Query(ctx, k, func(r kernel.Reader) ([]domain.Transaction, error) {
					return kernel.List(r, kernel.Transactions)
				})
				if err != nil {
					errs <- fmt.Errorf("reader %d: %w", id, err)
					return
				}
				for i := 1; i < len(txns); i++ {
					if txns[i-1].ID >= txns[i].ID {
						errs <- fmt.Errorf("reader %d: out of order %q >= %q", id, txns[i-1].ID, txns[i].ID)
						return
					}
				}
				if len(txns) > 0 {
					txns[0].Payee = "mutated-by-caller"
				}
			}
		}(rIdx)
	}

	acctID := ds.Accounts[0].ID
	for i := range 25 {
		_, err := k.Do(ctx, kernel.Command{
			Name:  "test.add",
			Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				return kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID:        fmt.Sprintf("w-%03d", i),
					AccountID: acctID,
					Date:      time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
					Payee:     "Concurrent",
					Desc:      "Write",
					Amount:    money.New(-100-int64(i), ds.Accounts[0].Currency),
				})
			},
		})
		if err != nil {
			close(done)
			wg.Wait()
			_ = db.Close()
			t.Fatalf("write %d: %v", i, err)
		}
	}
	close(done)
	wg.Wait()
	close(errs)
	for err := range errs {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close after concurrent reads/writes: %v", err)
	}
}
