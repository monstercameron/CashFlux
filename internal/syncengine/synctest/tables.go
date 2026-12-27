// SPDX-License-Identifier: MIT

// Package synctest provides test helpers for translating table-keyed in-memory kernel test stores
// to and from exported dataset JSON snapshots when driving syncengine directly in model tests.
package synctest

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/store"
)

// ExportTables serializes a table-keyed record map (as held by kerneltest.Store) into a canonical
// exported dataset JSON byte slice.
func ExportTables(tables map[string]map[string]json.RawMessage) ([]byte, error) {
	db, err := store.NewMemory()
	if err != nil {
		return nil, fmt.Errorf("synctest: open table export store: %w", err)
	}
	defer db.Close()
	var changes []store.RecordChange
	for _, table := range slices.Sorted(maps.Keys(tables)) {
		rows := tables[table]
		for _, id := range slices.Sorted(maps.Keys(rows)) {
			if len(rows[id]) == 0 {
				continue
			}
			changes = append(changes, store.RecordChange{Table: table, ID: id, After: rows[id]})
		}
	}
	if len(changes) > 0 {
		if err := db.ReplayChanges(changes); err != nil {
			return nil, fmt.Errorf("synctest: replay tables for export: %w", err)
		}
	}
	ds, err := db.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("synctest: snapshot exported tables: %w", err)
	}
	return store.Export(ds)
}

// ImportTables parses an exported dataset JSON byte slice into a table-keyed record map matching
// store.RecordTables.
func ImportTables(raw []byte) (map[string]map[string]json.RawMessage, error) {
	db, err := store.NewMemory()
	if err != nil {
		return nil, fmt.Errorf("synctest: open table import store: %w", err)
	}
	defer db.Close()
	ds, err := store.Import(raw)
	if err != nil {
		return nil, fmt.Errorf("synctest: decode tables for import: %w", err)
	}
	if err := db.Load(ds); err != nil {
		return nil, fmt.Errorf("synctest: load tables for import: %w", err)
	}
	out := make(map[string]map[string]json.RawMessage)
	ctx := context.Background()
	for _, table := range store.RecordTables() {
		rows, _, err := db.ListRecords(ctx, table)
		if err != nil {
			return nil, fmt.Errorf("synctest: list %s: %w", table, err)
		}
		if len(rows) == 0 {
			continue
		}
		m := make(map[string]json.RawMessage, len(rows))
		for _, row := range rows {
			m[row.ID] = row.Data
		}
		out[table] = m
	}
	return out, nil
}
