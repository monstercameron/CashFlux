// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestVerifiedChainExcludesStrayRecordsAndChecksGuards(t *testing.T) {
	ds := store.SampleDataset()
	ds.Transactions = ds.Transactions[:1]
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	const ws = "ws-verify"
	ckpt := Checkpoint(raw, "gen-1")
	base, err := BaseOf(ws, map[string]string{
		DatasetKey:    ckpt,
		GenerationKey: "gen-1",
		OwnerKey:      "owner-1",
	}, func(string) (string, bool, error) { return "", false, nil })
	if err != nil {
		t.Fatal(err)
	}
	row := ds.Transactions[0]
	row.Desc = "updated"
	after, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	save, err := base.Changes([]store.RecordChange{{Table: "transactions", ID: row.ID, After: after}}, "gen-2", func() {})
	if err != nil {
		t.Fatal(err)
	}
	strayKey := WorkspacePrefix(ws) + "stray:0"
	values := map[string]string{
		DatasetKey:    ckpt,
		HeadKey:       save.Values[HeadKey],
		GenerationKey: "gen-2",
		OwnerKey:      "owner-1",
		strayKey:      `{"table":"appkv","id":"stray","after":"kept"}`,
	}
	for k, v := range save.Values {
		values[k] = v
	}
	snap := Snapshot{Values: values, Errors: map[string]error{}, Workspace: ws}

	keys, expected, err := snap.VerifiedChain("gen-2")
	if err != nil {
		t.Fatalf("VerifiedChain: %v", err)
	}
	if len(keys) != 2 {
		t.Fatalf("got %d keys (%v), want 2 (record + batch)", len(keys), keys)
	}
	for _, k := range keys {
		if k == strayKey {
			t.Fatal("VerifiedChain returned stray record outside causal chain")
		}
	}
	if expected[GenerationKey] != "gen-2" || expected[HeadKey] != save.Values[HeadKey] || expected[DatasetKey] != ckpt || expected[OwnerKey] != "owner-1" {
		t.Fatalf("unexpected CAS preconditions: %+v", expected)
	}

	if _, _, err := snap.VerifiedChain("gen-1"); !errors.Is(err, atrest.ErrRecordChanged) {
		t.Fatalf("mismatched generation err = %v, want ErrRecordChanged", err)
	}

	badHead, _ := json.Marshal(Head{Version: 1, Workspace: ws, BaseHash: "other-hash", Generation: "gen-other", Tail: "none"})
	badSnap := Snapshot{
		Values: map[string]string{DatasetKey: ckpt, HeadKey: string(badHead), GenerationKey: "gen-2", OwnerKey: "owner-1"},
		Errors: map[string]error{}, Workspace: ws,
	}
	if _, _, err := badSnap.VerifiedChain("gen-2"); err == nil {
		t.Fatal("expected error for mismatched head generation/base hash")
	}

	errSnap := Snapshot{Values: values, Errors: map[string]error{HeadKey: errors.New("boom")}, Workspace: ws}
	if _, _, err := errSnap.VerifiedChain("gen-2"); err == nil {
		t.Fatal("expected error when metadata key has read error")
	}

	emptySnap := Snapshot{Values: map[string]string{DatasetKey: ckpt, GenerationKey: "gen-1", OwnerKey: "owner-1"}, Errors: map[string]error{}, Workspace: ws}
	keys, expected, err = emptySnap.VerifiedChain("gen-1")
	if err != nil || len(keys) != 0 || expected[GenerationKey] != "gen-1" {
		t.Fatalf("empty head = (%v, %v, %v)", keys, expected, err)
	}

	merged, err := snap.WithPrefs(string(raw), `{"weekStart":"monday"}`)
	if err != nil {
		t.Fatalf("WithPrefs: %v", err)
	}
	gotDS, err := store.Import(merged)
	if err != nil {
		t.Fatal(err)
	}
	if gotDS.SettingsKV["cashflux:prefs"] != `{"weekStart":"monday"}` || len(gotDS.Transactions) != 1 {
		t.Fatalf("WithPrefs produced unexpected dataset: prefs=%q txns=%d", gotDS.SettingsKV["cashflux:prefs"], len(gotDS.Transactions))
	}
}
