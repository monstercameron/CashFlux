// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Two devices change records, but some records only make sense together. The sides of a transfer have
// the same amount, and a transaction needs its account. A merge that takes one side of a transfer from
// one device and the other side from the other invents money, so such records are taken as a whole.

const (
	accountTable     = "accounts"
	transactionTable = "transactions"
)

// touched is what a record of an account or a transaction refers to.
type touched struct {
	AccountID         string `json:"accountId"`
	TransferAccountID string `json:"transferAccountId"`
}

// lostAccounts returns the accounts that one set of changes deletes while the other adds or changes a
// transaction in them. Neither set alone says what should happen to that transaction.
func lostAccounts(a, b []store.RecordChange) []RecordKey {
	found := map[string]bool{}
	for _, sides := range [2][2][]store.RecordChange{{a, b}, {b, a}} {
		deleted := map[string]bool{}
		for _, c := range store.CoalesceChanges(sides[0]) {
			if c.Table == accountTable && c.After == nil {
				deleted[c.ID] = true
			}
		}
		if len(deleted) == 0 {
			continue
		}
		other := store.CoalesceChanges(sides[1])
		for id := range deleted {
			found[id] = found[id] || uses(other, id)
		}
	}
	maps.DeleteFunc(found, func(_ string, lost bool) bool { return !lost })
	var out []RecordKey
	for _, id := range slices.Sorted(maps.Keys(found)) {
		out = append(out, RecordKey{Table: accountTable, ID: id})
	}
	return out
}

// side is what one device has.
type side struct {
	accounts     map[string]domain.Account
	transactions map[string]domain.Transaction
	groups       map[string][]string // the transactions of a transfer
}

func sideOf(ds store.Dataset) side {
	s := side{accounts: map[string]domain.Account{}, transactions: map[string]domain.Transaction{}, groups: map[string][]string{}}
	for _, a := range ds.Accounts {
		s.accounts[a.ID] = a
	}
	for _, t := range ds.Transactions {
		s.transactions[t.ID] = t
		if t.TransferGroupID != "" {
			s.groups[t.TransferGroupID] = append(s.groups[t.TransferGroupID], t.ID)
		}
	}
	return s
}

// keepWhole returns the changes to replay on the server's records so that transfers and accounts stay
// whole. pending are the changes of this device that the merge would replay.
//
//   - A transfer that both devices changed is taken from the preferred one, with every side of it.
//   - An account that one device deleted and that the other still used stays, as the other has it.
func keepWhole(local, server side, pending []store.RecordChange, prefer MergePreference) ([]store.RecordChange, error) {
	from := map[string]MergePreference{} // where a transaction is taken from
	account := map[string]MergePreference{}
	take := func(id string, whole MergePreference) {
		if _, done := from[id]; done {
			return
		}
		from[id] = whole
		for _, group := range []string{local.transactions[id].TransferGroupID, server.transactions[id].TransferGroupID} {
			if group != "" {
				for _, other := range slices.Concat(local.groups[group], server.groups[group]) {
					from[other] = whole
				}
			}
		}
	}

	for id := range unionOfKeys(local.accounts, server.accounts) {
		_, here := local.accounts[id]
		_, there := server.accounts[id]
		if here == there {
			continue
		}
		change, changed := find(pending, accountTable, id)
		switch {
		case here && (!changed && uses(pending, id) || changed && change.Before != nil):
			account[id] = PreferLocal // the server deleted it, and this device used or changed it since
		case there && changed && change.After == nil && usedSince(server, pending, id),
			there && !changed && empties(pending, id):
			account[id] = PreferServer // this device deleted it, and the server used or changed it since
		}
	}
	for id := range unionOfKeys(local.transactions, server.transactions) {
		for _, t := range []domain.Transaction{local.transactions[id], server.transactions[id]} {
			for _, a := range []string{t.AccountID, t.TransferAccountID} {
				if whole, ok := account[a]; ok {
					take(id, whole)
				}
			}
		}
	}
	for _, c := range pending {
		if c.Table != transactionTable {
			continue
		}
		t, there := server.transactions[c.ID]
		if there == (c.Before == nil) || there && !sameRecord(c.Before, t) {
			take(c.ID, prefer)
		}
	}

	out := slices.DeleteFunc(slices.Clone(pending), func(c store.RecordChange) bool {
		_, whole := from[c.ID]
		_, kept := account[c.ID]
		return c.Table == transactionTable && whole || c.Table == accountTable && kept
	})
	for _, id := range slices.Sorted(maps.Keys(account)) {
		if account[id] == PreferLocal {
			change, err := put(accountTable, id, local.accounts[id])
			if err != nil {
				return nil, err
			}
			out = append(out, change)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(from)) {
		if from[id] != PreferLocal {
			continue
		}
		t, ok := local.transactions[id]
		if !ok {
			out = append(out, store.RecordChange{Table: transactionTable, ID: id})
			continue
		}
		change, err := put(transactionTable, id, t)
		if err != nil {
			return nil, err
		}
		out = append(out, change)
	}
	return out, nil
}

func put(table, id string, record any) (store.RecordChange, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return store.RecordChange{}, fmt.Errorf("syncengine: encode %s/%s: %w", table, id, err)
	}
	return store.RecordChange{Table: table, ID: id, After: raw}, nil
}

func find(changes []store.RecordChange, table, id string) (store.RecordChange, bool) {
	i := slices.IndexFunc(changes, func(c store.RecordChange) bool { return c.Table == table && c.ID == id })
	if i < 0 {
		return store.RecordChange{}, false
	}
	return changes[i], true
}

// uses reports whether changes add or change a transaction in an account, and empties whether they
// delete one.
func uses(changes []store.RecordChange, account string) bool {
	return slices.ContainsFunc(changes, func(c store.RecordChange) bool { return refersTo(c, c.After, account) })
}

func empties(changes []store.RecordChange, account string) bool {
	return slices.ContainsFunc(changes, func(c store.RecordChange) bool {
		return c.After == nil && refersTo(c, c.Before, account)
	})
}

func refersTo(c store.RecordChange, record json.RawMessage, account string) bool {
	var t touched
	return c.Table == transactionTable && record != nil && json.Unmarshal(record, &t) == nil &&
		(t.AccountID == account || t.TransferAccountID == account)
}

// usedSince reports whether the server has a transaction in an account that this device deleted, and
// that this device did not see as it is now when it deleted the account.
func usedSince(server side, pending []store.RecordChange, account string) bool {
	for id, t := range server.transactions {
		if t.AccountID != account && t.TransferAccountID != account {
			continue
		}
		if c, ok := find(pending, transactionTable, id); !ok || !sameRecord(c.Before, t) {
			return true
		}
	}
	return false
}

func sameRecord(raw json.RawMessage, t domain.Transaction) bool {
	var before domain.Transaction
	if raw == nil || json.Unmarshal(raw, &before) != nil {
		return false
	}
	a, errA := json.Marshal(before)
	b, errB := json.Marshal(t)
	return errA == nil && errB == nil && string(a) == string(b)
}

// joined returns the values of both, and first those of b.
func joined[V any](a, b map[string]V) map[string]V {
	if a == nil {
		return maps.Clone(b)
	}
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

func unionOfKeys[V any](a, b map[string]V) map[string]bool {
	out := make(map[string]bool, len(a)+len(b))
	for id := range a {
		out[id] = true
	}
	for id := range b {
		out[id] = true
	}
	return out
}

// addRates gives settings the exchange rates that only the other device has. Without them, accounts in
// those currencies would fall out of every total. Rates against another currency mean something else
// and are left alone.
func addRates(settings *store.Settings, other store.Settings) {
	if settings.BaseCurrency != other.BaseCurrency {
		return
	}
	settings.FXRates = joined(other.FXRates, settings.FXRates)
	settings.UnreadRates = joined(other.UnreadRates, settings.UnreadRates)
	// One that can be read counts, whichever device has it.
	maps.DeleteFunc(settings.UnreadRates, func(code string, _ json.RawMessage) bool {
		_, known := settings.FXRates[code]
		return known
	})
}
