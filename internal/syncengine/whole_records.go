// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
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
		for _, c := range flatten(sides[0]) {
			if c.Table == accountTable && c.After == nil {
				deleted[c.ID] = true
			}
		}
		if len(deleted) == 0 {
			continue
		}
		other := flatten(sides[1])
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
	budgets      map[string]domain.Budget
	recurring    map[string]domain.Recurring
	groups       map[string][]string // the transactions of a transfer
}

func sideOf(ds store.Dataset) side {
	s := side{
		accounts:     map[string]domain.Account{},
		transactions: map[string]domain.Transaction{},
		budgets:      map[string]domain.Budget{},
		recurring:    map[string]domain.Recurring{},
		groups:       map[string][]string{},
	}
	for _, a := range ds.Accounts {
		s.accounts[a.ID] = a
	}
	for _, t := range ds.Transactions {
		s.transactions[t.ID] = t
		if t.TransferGroupID != "" {
			s.groups[t.TransferGroupID] = append(s.groups[t.TransferGroupID], t.ID)
		}
	}
	for _, b := range ds.Budgets {
		s.budgets[b.ID] = b
	}
	for _, r := range ds.Recurring {
		s.recurring[r.ID] = r
	}
	return s
}

func serverChangedSince(s side, k RecordKey, before json.RawMessage) bool {
	switch k.Table {
	case transactionTable:
		t, there := s.transactions[k.ID]
		return there == (before == nil) || (there && !sameRecordVal(before, t))
	case budgetTable:
		b, there := s.budgets[k.ID]
		return there == (before == nil) || (there && !sameRecordVal(before, b))
	case accountTable:
		a, there := s.accounts[k.ID]
		return there == (before == nil) || (there && !sameRecordVal(before, a))
	case "recurring":
		r, there := s.recurring[k.ID]
		return there == (before == nil) || (there && !sameRecordVal(before, r))
	default:
		return false
	}
}

func sameRecordVal[T any](raw json.RawMessage, v T) bool {
	var before T
	if raw == nil || json.Unmarshal(raw, &before) != nil {
		return false
	}
	a, errA := json.Marshal(before)
	b, errB := json.Marshal(v)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// cannotTakeBack reports whether e cannot be rolled back cleanly because its field values were
// pruned (Dropped/Whole) or a saved-list transition inside e could not be reconstructed.
func cannotTakeBack(e auditlog.Entry, trans map[RecordKey][2]string) bool {
	return e.Dropped || e.Whole || missesListTransition(e, trans)
}

// missesListTransition reports whether e changed a saved list and trans does not say how.
func missesListTransition(e auditlog.Entry, trans map[RecordKey][2]string) bool {
	for _, c := range e.Changes {
		if isSavedListKey(c.Table, c.ID) {
			if _, ok := trans[RecordKey{Table: c.Table, ID: c.ID}]; !ok {
				return true
			}
		}
	}
	return false
}

// componentLocks reports whether either side of a colliding component holds a command that cannot
// be taken back cleanly (pruned values, missing saved-list delta, or a trimmed-away audit entry).
func componentLocks(
	keys []RecordKey,
	localByID, serverByID map[string]auditlog.Entry,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
	hasAnyLocalCoupled, hasAnyServerCoupled bool,
) (localLocked, serverLocked bool) {
	hasLocalEntry, hasServerEntry := false, false
	for _, k := range keys {
		if k.Table != auditLogTable {
			continue
		}
		if e, ok := localByID[k.ID]; ok {
			hasLocalEntry = true
			if cannotTakeBack(e, localTrans[e.ID]) {
				localLocked = true
			}
		}
		if e, ok := serverByID[k.ID]; ok {
			hasServerEntry = true
			if cannotTakeBack(e, serverTrans[e.ID]) {
				serverLocked = true
			}
		}
	}
	if hasLocalEntry && !hasServerEntry && hasAnyLocalCoupled {
		serverLocked = true
	}
	if hasServerEntry && !hasLocalEntry && hasAnyServerCoupled {
		localLocked = true
	}
	return localLocked, serverLocked
}

// recordReader lazily loads a Dataset into an in-memory SQLiteStore so any table's record can be
// fetched in the exact canonical JSON format expected by ReplayFrom.
type recordReader struct {
	ds store.Dataset
	db *store.SQLiteStore
}

func (r *recordReader) get(key RecordKey) (json.RawMessage, error) {
	if r.db == nil {
		db, err := store.NewMemory()
		if err != nil {
			return nil, fmt.Errorf("syncengine: open record store: %w", err)
		}
		if err := db.Load(r.ds); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("syncengine: load record store: %w", err)
		}
		r.db = db
	}
	raw, _, err := r.db.GetRecord(context.Background(), key.Table, key.ID)
	if err != nil {
		return nil, fmt.Errorf("syncengine: read %s: %w", key, err)
	}
	return raw.Data, nil
}

func (r *recordReader) close() {
	if r.db != nil {
		_ = r.db.Close()
	}
}

type disjointSet struct {
	parent map[RecordKey]RecordKey
}

func newDisjointSet() *disjointSet {
	return &disjointSet{parent: map[RecordKey]RecordKey{}}
}

func (d *disjointSet) add(k RecordKey) {
	if _, ok := d.parent[k]; !ok {
		d.parent[k] = k
	}
}

func (d *disjointSet) find(k RecordKey) RecordKey {
	p, ok := d.parent[k]
	if !ok {
		return k
	}
	for p != d.parent[p] {
		d.parent[p] = d.parent[d.parent[p]]
		p = d.parent[p]
	}
	d.parent[k] = p
	return p
}

func (d *disjointSet) union(a, b RecordKey) {
	d.add(a)
	d.add(b)
	ra, rb := d.find(a), d.find(b)
	if ra != rb {
		d.parent[rb] = ra
	}
}

// forcedAccounts computes structural account protection: an account that one device deleted and the
// other still used stays, together with its transactions and any linked transfer legs. Transfers
// and multi-record commands are coupled via buildConflictGraph so resolveComponentChoices can
// honor unrecoverable-command locks (M2c) alongside preference.
func forcedAccounts(local, server side, pending []store.RecordChange) map[RecordKey]MergePreference {
	from := map[string]MergePreference{}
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
			account[id] = PreferLocal
		case there && changed && change.After == nil && usedSince(server, pending, id),
			there && !changed && empties(pending, id):
			account[id] = PreferServer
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
	out := make(map[RecordKey]MergePreference, len(account)+len(from))
	for id, pref := range account {
		out[RecordKey{Table: accountTable, ID: id}] = pref
	}
	for id, pref := range from {
		out[RecordKey{Table: transactionTable, ID: id}] = pref
	}
	return out
}

// keepUsedAccounts guarantees that an account present on one side only stays whenever any
// surviving transaction, or record that lives in it (see livesIn), in the merged result still references it — even when
// whole copies are compared without a pending change list (e.g. after a rollback or initial join).
func keepUsedAccounts(
	choice, forced map[RecordKey]MergePreference,
	localSide, serverSide side,
	localDS, serverDS store.Dataset,
	pending []store.RecordChange,
	prefer MergePreference,
) {
	oneSided := map[string]MergePreference{}
	for id := range unionOfKeys(localSide.accounts, serverSide.accounts) {
		_, here := localSide.accounts[id]
		_, there := serverSide.accounts[id]
		if here != there {
			if here {
				oneSided[id] = PreferLocal
			} else {
				oneSided[id] = PreferServer
			}
		}
	}
	if len(oneSided) == 0 {
		return
	}
	pendingMap := make(map[RecordKey]store.RecordChange, len(pending))
	for _, c := range flatten(pending) {
		pendingMap[RecordKey{Table: c.Table, ID: c.ID}] = c
	}
	protect := func(acctID string) {
		keepSide, ok := oneSided[acctID]
		if !ok {
			return
		}
		k := RecordKey{Table: accountTable, ID: acctID}
		forced[k] = keepSide
		choice[k] = keepSide
	}
	for id := range unionOfKeys(localSide.transactions, serverSide.transactions) {
		tx, ok := survivingTransaction(id, localSide, serverSide, choice, pendingMap, prefer)
		if !ok {
			continue
		}
		protect(tx.AccountID)
		if tx.TransferAccountID != "" {
			protect(tx.TransferAccountID)
		}
	}
	here, there := livingIn(&localDS), livingIn(&serverDS)
	for k := range unionOfKeys(here, there) {
		ids, _ := survivingRecord(k, k, here, there, choice, pendingMap, prefer)
		for _, id := range ids {
			protect(id)
		}
	}
}

// livingIn returns the accounts that every record of accountFields is in.
func livingIn(ds *store.Dataset) map[RecordKey][]string {
	out := map[RecordKey][]string{}
	in := func(table, id string, accounts ...string) {
		out[RecordKey{Table: table, ID: id}] = slices.DeleteFunc(accounts, func(id string) bool { return id == "" })
	}
	for _, v := range ds.Recurring {
		in(recurringTable, v.ID, v.AccountID)
	}
	for _, v := range ds.Holdings {
		in("holdings", v.ID, v.AccountID)
	}
	for _, v := range ds.RealizedSales {
		in("realizedsales", v.ID, v.AccountID)
	}
	for _, v := range ds.SweepRules {
		in("sweeprules", v.ID, v.SourceAccountID, v.DestAccountID)
	}
	for _, v := range ds.DebtPaymentLinks {
		in("debt_payment_links", v.ID, v.DebtAccountID)
	}
	for _, v := range ds.DebtPayeeRules {
		in("debt_payee_rules", v.ID, v.DebtAccountID, v.SourceAccountID)
	}
	for _, v := range ds.Earmarks {
		in("earmarks", v.ID, v.DestinationID, v.FromID)
	}
	return out
}

func survivingTransaction(
	id string,
	localSide, serverSide side,
	choice map[RecordKey]MergePreference,
	pending map[RecordKey]store.RecordChange,
	prefer MergePreference,
) (domain.Transaction, bool) {
	return survivingRecord(RecordKey{Table: transactionTable, ID: id}, id, localSide.transactions, serverSide.transactions, choice, pending, prefer)
}

func survivingRecord[K comparable, T any](
	k RecordKey, id K,
	localMap, serverMap map[K]T,
	choice map[RecordKey]MergePreference,
	pending map[RecordKey]store.RecordChange,
	prefer MergePreference,
) (T, bool) {
	var zero T
	if pref, decided := choice[k]; decided {
		if pref == PreferLocal {
			v, ok := localMap[id]
			return v, ok
		}
		v, ok := serverMap[id]
		return v, ok
	}
	lv, inL := localMap[id]
	rv, inR := serverMap[id]
	switch {
	case inL && inR:
		if prefer == PreferServer {
			return rv, true
		}
		return lv, true
	case inL:
		return lv, true
	case inR:
		if c, ok := pending[k]; ok && c.Before != nil && c.After == nil {
			return zero, false
		}
		return rv, true
	default:
		return zero, false
	}
}

// dropForcedAccountDeletions ensures that when structural protection keeps an account deleted on
// one device because the other device used it, the deleting command (and its companion deletions
// such as balance snapshots) is marked with the keeping side so it leaves Activity and is named as
// dropped. An undo of the deletion goes with it, because Activity cannot undo what is not in it.
func dropForcedAccountDeletions(choice, forced map[RecordKey]MergePreference, localInfo, serverInfo divergedInfo) {
	known := knownRecordTables()
	dropOn := func(entries []auditlog.Entry, keepSide MergePreference) {
		gone := accountDeletions(entries, forced, keepSide)
		for _, e := range entries {
			if !gone[e.ID] {
				continue
			}
			choice[RecordKey{Table: auditLogTable, ID: e.ID}] = keepSide
			for _, c := range e.Changes {
				if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
					choice[RecordKey{Table: c.Table, ID: c.ID}] = keepSide
				}
			}
		}
	}
	dropOn(localInfo.coupled, PreferServer)
	dropOn(serverInfo.coupled, PreferLocal)
}

// accountDeletions returns the commands that deleted an account which stays because of the other
// device, and the undos of these commands.
func accountDeletions(entries []auditlog.Entry, forced map[RecordKey]MergePreference, keepSide MergePreference) map[string]bool {
	gone := map[string]bool{}
	deletes := func(e auditlog.Entry) bool {
		return slices.ContainsFunc(e.Undoes, func(id string) bool { return gone[id] }) ||
			slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
				side, ok := forced[RecordKey{Table: accountTable, ID: c.ID}]
				return c.Table == accountTable && c.Removed() && ok && side == keepSide
			})
	}
	for found := true; found; {
		found = false
		for _, e := range entries {
			if !gone[e.ID] && deletes(e) {
				gone[e.ID], found = true, true
			}
		}
	}
	return gone
}

// releaseTakenAway takes the payments out of forced that a person moved or removed before deleting
// their account, which the app asks for. The account stays for the payments of the other device, but
// these go where their own command says, or they would come back while Activity has them as removed.
func releaseTakenAway(forced map[RecordKey]MergePreference, localInfo, serverInfo divergedInfo) {
	release := func(entries []auditlog.Entry, keepSide MergePreference) {
		gone := accountDeletions(entries, forced, keepSide)
		if len(gone) == 0 {
			return
		}
		for _, e := range entries {
			if gone[e.ID] {
				continue
			}
			for _, c := range e.Changes {
				if k := (RecordKey{Table: c.Table, ID: c.ID}); c.Table == transactionTable && forced[k] == keepSide {
					delete(forced, k)
				}
			}
		}
	}
	release(localInfo.coupled, PreferServer)
	release(serverInfo.coupled, PreferLocal)
}

func patchBudgetJSON(targetRaw json.RawMessage, localDS, serverDS store.Dataset, id string, from MergePreference, fields map[string]bool) (json.RawMessage, error) {
	var dst domain.Budget
	if err := json.Unmarshal(targetRaw, &dst); err != nil {
		return nil, fmt.Errorf("syncengine: decode budget %s: %w", id, err)
	}
	srcList := localDS.Budgets
	if from == PreferServer {
		srcList = serverDS.Budgets
	}
	i := slices.IndexFunc(srcList, func(b domain.Budget) bool { return b.ID == id })
	if i < 0 {
		return targetRaw, nil
	}
	src := srcList[i]
	if fields["name"] {
		dst.Name = src.Name
	}
	if fields["notes"] {
		dst.Notes = src.Notes
	}
	if fields["periodNotes"] {
		dst.PeriodNotes = maps.Clone(src.PeriodNotes)
	}
	if fields["varName"] {
		dst.VarName = src.VarName
	}
	if fields["targetSnoozedUntil"] {
		dst.TargetSnoozedUntil = src.TargetSnoozedUntil
	}
	raw, err := json.Marshal(dst)
	if err != nil {
		return nil, fmt.Errorf("syncengine: encode budget %s: %w", id, err)
	}
	return raw, nil
}

func sortedKeys[V any](m map[RecordKey]V) []RecordKey {
	keys := make([]RecordKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b RecordKey) int {
		return cmp.Or(cmp.Compare(a.Table, b.Table), cmp.Compare(a.ID, b.ID))
	})
	return keys
}

func find(changes []store.RecordChange, table, id string) (store.RecordChange, bool) {
	i := slices.IndexFunc(changes, func(c store.RecordChange) bool { return c.Table == table && c.ID == id })
	if i < 0 {
		return store.RecordChange{}, false
	}
	return changes[i], true
}

func uses(changes []store.RecordChange, account string) bool {
	return slices.ContainsFunc(changes, func(c store.RecordChange) bool { return refersTo(c, c.After, account) })
}

func empties(changes []store.RecordChange, account string) bool {
	return slices.ContainsFunc(changes, func(c store.RecordChange) bool {
		return c.After == nil && refersTo(c, c.Before, account)
	})
}

func refersTo(c store.RecordChange, record json.RawMessage, account string) bool {
	if c.Table != transactionTable {
		return c.After != nil && livesIn(c.Table, c.After, account) && !livesIn(c.Table, c.Before, account)
	}
	var t touched
	return record != nil && json.Unmarshal(record, &t) == nil && (t.AccountID == account || t.TransferAccountID == account)
}

// livesIn reports whether a record means nothing without the account, so that removing the account deletes it:
// a bill booked there, something held there, a rule that moves its money. When the other device has added one,
// the account is in use and stays, as with a payment. What only mentions an account does without it.
func livesIn(table string, record json.RawMessage, account string) bool {
	fields, ok := accountFields[table]
	if !ok || record == nil {
		return false
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(record, &values) != nil {
		return false
	}
	return slices.ContainsFunc(fields, func(field string) bool {
		var id string
		return json.Unmarshal(values[field], &id) == nil && id == account
	})
}

// accountFields are the tables whose records go with an account, see accounts.Forget and the area of allocation, and the fields that name
// it. Balances that the app notes by itself are not among them: they are no use of an account.
var accountFields = map[string][]string{
	recurringTable:       {"accountId"},
	"holdings":           {"accountId"},
	"realizedsales":      {"accountId"},
	"sweeprules":         {"sourceAccountId", "destAccountId"},
	"debt_payment_links": {"debtAccountId"},
	"debt_payee_rules":   {"debtAccountId", "sourceAccountId"},
	"earmarks":           {"destinationId", "fromId"},
}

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
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

func joined[V any](a, b map[string]V) map[string]V {
	if a == nil {
		return maps.Clone(b)
	}
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

func unionOfKeys[K comparable, V any](a, b map[K]V) map[K]bool {
	out := make(map[K]bool, len(a)+len(b))
	for id := range a {
		out[id] = true
	}
	for id := range b {
		out[id] = true
	}
	return out
}

func addRates(settings *store.Settings, other store.Settings) {
	settings.PastRates = joinedPast(settings.PastRates, other.PastRates)
	if settings.BaseCurrency != other.BaseCurrency {
		return
	}
	settings.FXRates = joined(other.FXRates, settings.FXRates)
	settings.UnreadRates = joined(other.UnreadRates, settings.UnreadRates)
	maps.DeleteFunc(settings.UnreadRates, func(code string, _ json.RawMessage) bool {
		_, known := settings.FXRates[code]
		return known
	})
}

// joinedPast puts the exchange rates together that held before on two devices. A change of a rate that both
// know is there once.
func joinedPast(a, b []currency.Past) []currency.Past {
	out := slices.Clone(a)
	for _, past := range b {
		if !slices.ContainsFunc(out, func(other currency.Past) bool { return samePast(past, other) }) {
			out = append(out, past)
		}
	}
	slices.SortStableFunc(out, func(x, y currency.Past) int { return x.Until.Compare(y.Until) })
	return out
}

func samePast(a, b currency.Past) bool {
	return a.Until.Equal(b.Until) && a.Base == b.Base &&
		maps.EqualFunc(a.Rates, b.Rates, func(x, y money.Rate) bool { return x.Cmp(y) == 0 })
}
