// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/store"
)

// RecordChange aliases store.RecordChange so kernel model tests can drive ReconcileBatches and
// MergeDatasets directly without importing internal/store.
type RecordChange = store.RecordChange

// ExportTables serializes a table-keyed record map (as held by kerneltest.Store) into a canonical
// exported dataset JSON byte slice.
func ExportTables(tables map[string]map[string]json.RawMessage) ([]byte, error) {
	db, err := store.NewMemory()
	if err != nil {
		return nil, fmt.Errorf("syncengine: open table export store: %w", err)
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
			return nil, fmt.Errorf("syncengine: replay tables for export: %w", err)
		}
	}
	return exportJSONFromStore(db)
}

// ImportTables parses an exported dataset JSON byte slice into a table-keyed record map matching
// store.RecordTables.
func ImportTables(raw []byte) (map[string]map[string]json.RawMessage, error) {
	db, err := store.NewMemory()
	if err != nil {
		return nil, fmt.Errorf("syncengine: open table import store: %w", err)
	}
	defer db.Close()
	if err := loadJSONIntoStore(db, raw); err != nil {
		return nil, fmt.Errorf("syncengine: load tables for import: %w", err)
	}
	out := make(map[string]map[string]json.RawMessage)
	ctx := context.Background()
	for _, table := range store.RecordTables() {
		rows, _, err := db.ListRecords(ctx, table)
		if err != nil {
			return nil, fmt.Errorf("syncengine: list %s: %w", table, err)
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
