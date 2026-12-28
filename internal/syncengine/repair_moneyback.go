// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/store"
)

// repairMoneyBack takes income categories off money back, as every command does (package moneyback): one
// device marked a payment while another one filed it, or made its category one for income.
func repairMoneyBack(ds *store.Dataset) ([]store.RecordChange, error) {
	next, ids := store.MendMoneyBack(*ds)
	if len(ids) == 0 {
		return nil, nil
	}
	var out []store.RecordChange
	for i, now := range next.Transactions {
		was := ds.Transactions[i]
		if moneyback.Same(was, now) {
			continue
		}
		payment, err := changeOf(transactionTable, now.ID, was, now)
		if err != nil {
			return nil, err
		}
		out = append(out, payment)
		key := moneyback.Key(now.ID)
		if ds.KV[key] == next.KV[key] {
			continue
		}
		var before, after any
		if text, ok := ds.KV[key]; ok {
			before = text
		}
		if text, ok := next.KV[key]; ok {
			after = text
		}
		value, err := changeOf(valueTable, key, before, after)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	*ds = next
	touched := recordTimes(ds.AuditEntries)
	return addRepairEntries(ds, sortedChanges(out), func(k RecordKey) time.Time { return touched[k] })
}

// changeOf returns the change of a record from one value to another. Nil means that there is none.
func changeOf(table, id string, before, after any) (store.RecordChange, error) {
	out := store.RecordChange{Table: table, ID: id}
	for _, side := range []struct {
		value any
		to    *json.RawMessage
	}{{before, &out.Before}, {after, &out.After}} {
		if side.value == nil {
			continue
		}
		raw, err := json.Marshal(side.value)
		if err != nil {
			return store.RecordChange{}, fmt.Errorf("syncengine: write %s %s: %w", table, id, err)
		}
		*side.to = raw
	}
	return out, nil
}

// moneyBackAsStored puts back what reading a household mended in its money back, so that repairMoneyBack
// finds it and the stored records are changed as well. raw is the household as it is stored. A payment that got its
// category back has nothing put aside any more, so only raw says that there was something.
func moneyBackAsStored(raw []byte, ds *store.Dataset) error {
	aside := func(t domain.Transaction) bool { return t.IsMoneyBack() && ds.KV[moneyback.Key(t.ID)] != "" }
	if !moneyback.Kept(raw) && !slices.ContainsFunc(ds.Transactions, aside) {
		return nil
	}
	var stored struct {
		Transactions []domain.Transaction `json:"transactions"`
		KV           map[string]string    `json:"appState"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return fmt.Errorf("syncengine: read stored payments: %w", err)
	}
	was := make(map[string]domain.Transaction)
	for _, t := range stored.Transactions {
		if t.MoneyBack {
			was[t.ID] = t
		}
	}
	for i, t := range ds.Transactions {
		before, ok := was[t.ID]
		if !ok || !t.IsMoneyBack() || moneyback.Same(before, t) {
			continue
		}
		ds.Transactions[i].CategoryID, ds.Transactions[i].Splits = before.CategoryID, before.Splits
		if text, ok := stored.KV[moneyback.Key(t.ID)]; ok {
			ds.KV[moneyback.Key(t.ID)] = text
		} else {
			delete(ds.KV, moneyback.Key(t.ID))
		}
	}
	return nil
}
