// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// journalFor records real captured transitions (edit, delete, add, app and
// settings key-values, a new account) against data, as boot later replays them.
func journalFor(t *testing.T, data []byte) []RecordChange {
	t.Helper()
	base, err := Import(data)
	if err != nil {
		t.Fatal(err)
	}
	st, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Load(base); err != nil {
		t.Fatal(err)
	}
	from, err := st.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	txns, err := st.ListTransactions()
	if err != nil || len(txns) == 0 {
		t.Fatalf("fixture transactions = %d, %v", len(txns), err)
	}
	edited := txns[0]
	edited.Desc += " (edited)"
	edited.Amount = money.New(edited.Amount.Amount-125, edited.Amount.Currency)
	if err := st.PutTransaction(edited); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"journal-added", "journal-removed"} {
		added := txns[0]
		added.ID, added.Desc = id, "Added after the checkpoint"
		if err := st.PutTransaction(added); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.DeleteTransaction("journal-removed"); err != nil {
		t.Fatal(err)
	}
	if len(txns) > 1 {
		if _, err := st.DeleteTransaction(txns[1].ID); err != nil {
			t.Fatal(err)
		}
	}
	account := domain.Account{ID: "journal-account", Name: "Journal savings", OwnerID: base.Members[0].ID, Scope: domain.ScopeIndividual,
		Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(5000, "USD")}
	if err := st.PutAccount(account); err != nil {
		t.Fatal(err)
	}
	if err := st.SetKV("cashflux:journal-test", "1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSettingKV("journal:setting", "on"); err != nil {
		t.Fatal(err)
	}
	through, err := st.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	page, err := st.CaptureChanges(from, through, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if page.Through != through || len(page.Changes) == 0 {
		t.Fatalf("captured through %d of %d, %d changes", page.Through, through, len(page.Changes))
	}
	return CoalesceChanges(page.Changes)
}

// freshStoreReplay is the original boot path: decode the checkpoint again,
// load a scratch store, replay, snapshot and export.
func freshStoreReplay(t *testing.T, data []byte, records []RecordChange) ([]byte, error) {
	t.Helper()
	ds, err := Import(data)
	if err != nil {
		return nil, err
	}
	st, err := NewMemory()
	if err != nil {
		return nil, err
	}
	defer st.Close()
	if err := st.Load(ds); err != nil {
		return nil, err
	}
	if err := st.ReplayChanges(records); err != nil {
		return nil, err
	}
	out, err := st.Snapshot()
	if err != nil {
		return nil, err
	}
	return Export(out)
}

// legacyCheckpoint is marshalled directly rather than exported, so decoding it
// runs the legacy migration, drops a transfer receipt with no live
// transactions and carries this device's AI keys, as an old local checkpoint
// would: the places where two decoders could disagree.
func legacyCheckpoint(t *testing.T) []byte {
	t.Helper()
	ds := sampleDataset()
	ds.SchemaVersion = 0
	ds.Settings.OpenAIKey = "device-openai"
	ds.TransferOperations = append(ds.TransferOperations, TransferOperationReceipt{ID: "orphan-receipt"})
	data, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestReplayExportMatchesFreshStoreReplay(t *testing.T) {
	fixtures := map[string]func(t *testing.T) []byte{
		"sample": func(t *testing.T) []byte {
			data, err := Export(SampleDatasetAt(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)))
			if err != nil {
				t.Fatal(err)
			}
			return data
		},
		"minimal": func(t *testing.T) []byte {
			data, err := Export(sampleDataset())
			if err != nil {
				t.Fatal(err)
			}
			return data
		},
		"legacy checkpoint with device keys": legacyCheckpoint,
	}
	for name, checkpoint := range fixtures {
		t.Run(name, func(t *testing.T) {
			data := checkpoint(t)
			records := journalFor(t, data)
			want, err := freshStoreReplay(t, data, records)
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareDataset(data)
			if err != nil {
				t.Fatal(err)
			}
			got, err := prepared.ReplayExport(records)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("ReplayExport differs from a fresh-store replay (%d vs %d bytes)", len(got), len(want))
			}
			if bytes.Equal(got, data) || !bytes.Contains(got, []byte("journal-added")) || !bytes.Contains(got, []byte("(edited)")) || bytes.Contains(got, []byte("journal-removed")) {
				t.Fatalf("replayed export does not carry the journal")
			}
			if bytes.Contains(data, []byte("device-openai")) && !bytes.Contains(got, []byte("device-openai")) {
				t.Fatal("replayed export dropped this device's AI key")
			}
		})
	}
}

func TestReplayExportConsumesThePreparedDataset(t *testing.T) {
	data, err := Export(sampleDataset())
	if err != nil {
		t.Fatal(err)
	}
	records := journalFor(t, data)
	prepared, err := PrepareDataset(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prepared.ReplayExport(records); err != nil {
		t.Fatal(err)
	}
	if _, err := prepared.ReplayExport(records); err == nil {
		t.Fatal("a consumed preparation replayed again")
	}
	st, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.LoadPrepared(prepared, ""); err == nil {
		t.Fatal("a consumed preparation loaded as if it were the base")
	}
}

func TestReplayExportRejectsWhatAFreshReplayRejects(t *testing.T) {
	data, err := Export(sampleDataset())
	if err != nil {
		t.Fatal(err)
	}
	bad := []RecordChange{{Table: "no_such_table", ID: "x", After: []byte(`{}`)}}
	if _, err := freshStoreReplay(t, data, bad); err == nil {
		t.Fatal("fresh replay accepted an invalid record")
	}
	prepared, err := PrepareDataset(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prepared.ReplayExport(bad); err == nil {
		t.Fatal("ReplayExport accepted an invalid record")
	}
}
