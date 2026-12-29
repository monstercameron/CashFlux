// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// sidesOf returns the accounts, categories, transactions, links and goals as each side had them before changes met without a
// conflict: here with what this device did and there with what the others did. ds is after both.
func sidesOf(ds store.Dataset, own, others []store.RecordChange) (here, there store.Dataset, err error) {
	mine, theirs := lastChanges(own), lastChanges(others)
	side := func(did, did2 map[RecordKey]store.RecordChange) (store.Dataset, error) {
		out := store.Dataset{Settings: ds.Settings, Accounts: slices.Clone(ds.Accounts), Categories: slices.Clone(ds.Categories), Transactions: slices.Clone(ds.Transactions),
			TxnLinks: slices.Clone(ds.TxnLinks), Goals: slices.Clone(ds.Goals)}
		for _, k := range sortedKeys(did) {
			if err := putRecord(&out, k, did[k].After); err != nil {
				return out, err
			}
		}
		for _, k := range sortedKeys(did2) {
			if _, both := did[k]; !both {
				if err := putRecord(&out, k, did2[k].Before); err != nil {
					return out, err
				}
			}
		}
		return out, nil
	}
	if here, err = side(mine, theirs); err != nil {
		return here, there, err
	}
	there, err = side(theirs, mine)
	return here, there, err
}

// putRecord makes a record of ds what raw says, or takes it out without raw. Tables that no repair works out anew
// are left alone.
func putRecord(ds *store.Dataset, k RecordKey, raw json.RawMessage) (err error) {
	switch k.Table {
	case accountTable:
		ds.Accounts, err = putRow(ds.Accounts, k, raw, func(v domain.Account) string { return v.ID })
	case categoryTable:
		ds.Categories, err = putRow(ds.Categories, k, raw, func(v domain.Category) string { return v.ID })
	case transactionTable:
		ds.Transactions, err = putRow(ds.Transactions, k, raw, func(v domain.Transaction) string { return v.ID })
	case kernel.TxnLinks.Table():
		ds.TxnLinks, err = putRow(ds.TxnLinks, k, raw, func(v domain.TxnLink) string { return v.ID })
	case goalTable:
		ds.Goals, err = putRow(ds.Goals, k, raw, func(v domain.Goal) string { return v.ID })
	}
	return err
}

func putRow[T any](rows []T, k RecordKey, raw json.RawMessage, id func(T) string) ([]T, error) {
	at := slices.IndexFunc(rows, func(v T) bool { return id(v) == k.ID })
	if raw == nil {
		if at < 0 {
			return rows, nil
		}
		return slices.Delete(rows, at, at+1), nil
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("syncengine: read %s: %w", k, err)
	}
	if at < 0 {
		return append(rows, v), nil
	}
	rows[at] = v
	return rows, nil
}
