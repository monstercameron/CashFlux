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
	"sync"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Two devices change records, but some records only make sense together. The sides of a transfer have
// the same amount, a transaction needs its account, and commands such as budget moves, saved plans,
// allocations, loan payments with interest, and batch undos change several records in one commit to
// keep a sum or invariant intact. A merge that takes part of such a commit from one device and part
// from the other invents or drops money, so connected diverged commits are taken as a whole from one
// device. Purely descriptive budget edits (such as renaming a budget) are preserved alongside money
// moves when the other device did not change the same descriptive field.

const (
	accountTable     = "accounts"
	transactionTable = "transactions"
	budgetTable      = "budgets"
	auditLogTable    = "audit_log"
)

// budgetDescriptiveFields are budget fields that carry labels or notes only and cannot affect any
// money limit, boost, total, period boundary, or accounting invariant.
var budgetDescriptiveFields = map[string]bool{
	"name":               true,
	"notes":              true,
	"periodNotes":        true,
	"varName":            true,
	"targetSnoozedUntil": true,
}

// nonCoupledCommand reports commands whose records are independent convenience additions rather than
// an atomic sum or referential unit (for example, adding the starter category set on two devices).
func nonCoupledCommand(cmd string) bool {
	return cmd == "setup.addCategories" || cmd == "sync.join"
}

var knownRecordTables = sync.OnceValue(func() map[string]bool {
	names := store.RecordTables()
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
})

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
	groups       map[string][]string // the transactions of a transfer
}

func sideOf(ds store.Dataset) side {
	s := side{
		accounts:     map[string]domain.Account{},
		transactions: map[string]domain.Transaction{},
		budgets:      map[string]domain.Budget{},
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
	return s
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

// divergedInfo summarizes the diverged kernel commands of one device since the common ancestor.
type divergedInfo struct {
	coupled        []auditlog.Entry
	descriptive    []auditlog.Entry
	coupledKeys    map[RecordKey]bool
	descKeys       map[RecordKey]bool
	budgetFields   map[string]map[string]bool // budget ID -> field keys touched by any diverged entry
	budgetDescOnly map[string]bool            // budget ID touched ONLY by purely descriptive diverged entries
}

func analyzeDiverged(own, other []auditlog.Entry) divergedInfo {
	otherIDs := make(map[string]bool, len(other))
	for _, e := range other {
		otherIDs[e.ID] = true
	}
	info := divergedInfo{
		coupledKeys:    map[RecordKey]bool{},
		descKeys:       map[RecordKey]bool{},
		budgetFields:   map[string]map[string]bool{},
		budgetDescOnly: map[string]bool{},
	}
	known := knownRecordTables()
	for _, e := range own {
		if otherIDs[e.ID] || e.Whole || len(e.Changes) == 0 || nonCoupledCommand(e.Command) {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == budgetTable {
				recordBudgetFields(info.budgetFields, c)
			}
		}
		if isDescriptiveBudgetEntry(e) {
			info.descriptive = append(info.descriptive, e)
			for _, c := range e.Changes {
				info.descKeys[RecordKey{Table: c.Table, ID: c.ID}] = true
			}
			continue
		}
		info.coupled = append(info.coupled, e)
		info.coupledKeys[RecordKey{Table: auditLogTable, ID: e.ID}] = true
		for _, c := range e.Changes {
			if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
				info.coupledKeys[RecordKey{Table: c.Table, ID: c.ID}] = true
			}
		}
	}
	for k := range info.descKeys {
		if k.Table == budgetTable && !info.coupledKeys[k] {
			info.budgetDescOnly[k.ID] = true
		}
	}
	return info
}

func recordBudgetFields(byID map[string]map[string]bool, c auditlog.RecordChange) {
	fields := byID[c.ID]
	if fields == nil {
		fields = map[string]bool{}
		byID[c.ID] = fields
	}
	if c.Added() || c.Removed() || len(c.Fields) == 0 || len(c.Hidden) > 0 {
		for k := range budgetDescriptiveFields {
			fields[k] = true
		}
		return
	}
	for _, f := range c.Fields {
		fields[f.Key] = true
	}
}

func isDescriptiveBudgetEntry(e auditlog.Entry) bool {
	if len(e.Changes) == 0 {
		return false
	}
	for _, c := range e.Changes {
		if c.Table != budgetTable || c.Added() || c.Removed() || len(c.Fields) == 0 || len(c.Hidden) > 0 {
			return false
		}
		for _, f := range c.Fields {
			if !budgetDescriptiveFields[f.Key] {
				return false
			}
		}
	}
	return true
}

// wholePlan holds the whole-unit decisions computed from both datasets and diverged commands.
type wholePlan struct {
	choice        map[RecordKey]MergePreference
	budgetPatch   map[string]map[string]bool // budget ID -> descriptive fields to copy from the other side
	patchSource   map[string]MergePreference // which side provides budgetPatch[id]
	adjLocal      store.Dataset              // localDS with losing commands' saved-list changes rolled back
	adjServer     store.Dataset              // serverDS with losing commands' saved-list changes rolled back
	adjustedLists map[RecordKey]bool         // saved lists touched by at least one losing command
	kept          int                        // diverged commands kept by this plan
	dropped       []auditlog.Entry           // diverged commands dropped by this plan, newest first
}

// CombinePreview summarizes which commands Combine both will keep and drop before a person chooses.
type CombinePreview struct {
	Kept    int
	Dropped []auditlog.Entry
}

// PreviewCombine computes what MergeDatasets will keep and drop for the given conflict without
// modifying any store.
func PreviewCombine(localJSON, serverJSON []byte, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference) (CombinePreview, error) {
	localDS, err := store.Import(localJSON)
	if err != nil {
		return CombinePreview{}, fmt.Errorf("syncengine: import local dataset for preview: %w", err)
	}
	serverDS, err := store.Import(serverJSON)
	if err != nil {
		return CombinePreview{}, fmt.Errorf("syncengine: import server dataset for preview: %w", err)
	}
	return PreviewCombineDatasets(localDS, serverDS, localPending, colliding, prefer), nil
}

// PreviewCombineDatasets computes what MergeDatasets will keep and drop from already-decoded
// local and server datasets without re-decoding their JSON snapshots.
func PreviewCombineDatasets(localDS, serverDS store.Dataset, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference) CombinePreview {
	if prefer != PreferLocal && prefer != PreferServer {
		prefer = PreferLocal
	}
	plan := buildWholePlan(localDS, serverDS, localPending, colliding, prefer)
	return CombinePreview{Kept: plan.kept, Dropped: plan.dropped}
}

// pendingAuditPartition narrows local and server audit histories when localPending is known:
// only audit entries added by localPending count as new on this device, and entries deleted by
// localPending (for example via TrimHistory) do not count as new work on the server.
func pendingAuditPartition(localEntries, serverEntries []auditlog.Entry, localPending []store.RecordChange) (localNew, serverNew []auditlog.Entry) {
	if len(localPending) == 0 {
		return localEntries, serverEntries
	}
	added := make(map[string]bool)
	cleared := make(map[string]bool)
	for _, c := range flatten(localPending) {
		if c.Table != auditLogTable {
			continue
		}
		if c.Before == nil && c.After != nil {
			added[c.ID] = true
		} else if c.After == nil {
			cleared[c.ID] = true
		}
	}
	localNew = make([]auditlog.Entry, 0, len(added))
	for _, e := range localEntries {
		if added[e.ID] {
			localNew = append(localNew, e)
		}
	}
	serverNew = make([]auditlog.Entry, 0, len(serverEntries))
	for _, e := range serverEntries {
		if !cleared[e.ID] {
			serverNew = append(serverNew, e)
		}
	}
	return localNew, serverNew
}

func entryTouchesSavedList(e auditlog.Entry) bool {
	for _, c := range e.Changes {
		if isSavedListKey(c.Table, c.ID) {
			return true
		}
	}
	return false
}

// excludeAlreadyOnLocal drops server audit entries that are not new diverged work because an
// identical command already existed in localDS prior to localPending (for example when another
// device kept its own entry ID for an identical concurrent Pay or PostDue command).
func excludeAlreadyOnLocal(
	serverEntries, allLocalEntries, localPendingEntries []auditlog.Entry,
	localTrans, serverTrans map[string]map[RecordKey][2]string,
) []auditlog.Entry {
	wantCmds := make(map[string]bool, len(serverEntries))
	for _, se := range serverEntries {
		if !se.Whole && len(se.Changes) > 0 {
			wantCmds[se.Command] = true
		}
	}
	if len(wantCmds) == 0 {
		return serverEntries
	}
	pendingIDs := make(map[string]bool, len(localPendingEntries))
	for _, e := range localPendingEntries {
		pendingIDs[e.ID] = true
	}
	priorLocalByCmd := make(map[string][]auditlog.Entry)
	priorLocalIDs := make(map[string]bool, len(allLocalEntries))
	for _, e := range allLocalEntries {
		if pendingIDs[e.ID] || e.Whole || len(e.Changes) == 0 {
			continue
		}
		priorLocalIDs[e.ID] = true
		if wantCmds[e.Command] {
			priorLocalByCmd[e.Command] = append(priorLocalByCmd[e.Command], e)
		}
	}
	if len(priorLocalByCmd) == 0 {
		return serverEntries
	}
	out := make([]auditlog.Entry, 0, len(serverEntries))
	for _, se := range serverEntries {
		if priorLocalIDs[se.ID] || se.Whole || len(se.Changes) == 0 {
			out = append(out, se)
			continue
		}
		matched := false
		for _, le := range priorLocalByCmd[se.Command] {
			if sameCommandChanges(le, se, localTrans[le.ID], serverTrans[se.ID]) {
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, se)
		}
	}
	return out
}

// isTimestampSavedList reports saved-list keys whose values carry per-device wall-clock timestamps
// (so two devices performing the exact same command at slightly different seconds still have
// identical added/removed keys).
func isTimestampSavedList(table, id string) bool {
	if table != valueTable {
		return false
	}
	return id == bills.PaidKey || id == taskSuggestDismissKey || id == ruleSuggestDismissKey
}

// sameCommandChanges reports whether two diverged audit entries represent the exact same command
// making the exact same changes (ignoring audit entry IDs, timestamps, and timestamp-valued list
// entries).
func sameCommandChanges(a, b auditlog.Entry, aTrans, bTrans map[RecordKey][2]string) bool {
	if a.Command != b.Command || a.Action != b.Action || a.Whole != b.Whole ||
		!slices.Equal(a.Undoes, b.Undoes) || len(a.Changes) != len(b.Changes) {
		return false
	}
	sortChanges := func(in auditlog.Changes) auditlog.Changes {
		out := slices.Clone(in)
		slices.SortFunc(out, func(x, y auditlog.RecordChange) int {
			return cmp.Or(cmp.Compare(x.Table, y.Table), cmp.Compare(x.ID, y.ID))
		})
		return out
	}
	ca, cb := sortChanges(a.Changes), sortChanges(b.Changes)
	for i := range ca {
		xa, xb := ca[i], cb[i]
		if xa.Table != xb.Table || xa.ID != xb.ID || !slices.Equal(xa.Hidden, xb.Hidden) {
			return false
		}
		if isTimestampSavedList(xa.Table, xa.ID) {
			rk := RecordKey{Table: xa.Table, ID: xa.ID}
			da, okA := aTrans[rk]
			db, okB := bTrans[rk]
			if okA && okB {
				if !sameListKeyDelta(da[0], da[1], db[0], db[1]) {
					return false
				}
				continue
			}
			if !sameListKeyDelta(xa.Before, xa.After, xb.Before, xb.After) {
				return false
			}
			continue
		}
		if xa.Before != xb.Before || xa.After != xb.After || !sameFieldValues(xa.Fields, xb.Fields) {
			return false
		}
	}
	return true
}

func sameFieldValues(a, b []auditlog.FieldValues) bool {
	return slices.EqualFunc(a, b, func(x, y auditlog.FieldValues) bool {
		return x.Key == y.Key && bytes.Equal(x.Before, y.Before) && bytes.Equal(x.After, y.After)
	})
}

func sameListKeyDelta(aBefore, aAfter, bBefore, bAfter string) bool {
	delta := func(before, after string) (added, removed []string, ok bool) {
		bm, okB := parseJSONObject(before)
		am, okA := parseJSONObject(after)
		if !okB || !okA {
			return nil, nil, false
		}
		for k := range am {
			if _, existed := bm[k]; !existed {
				added = append(added, k)
			}
		}
		for k := range bm {
			if _, exists := am[k]; !exists {
				removed = append(removed, k)
			}
		}
		slices.Sort(added)
		slices.Sort(removed)
		return added, removed, true
	}
	aAdd, aRem, okA := delta(aBefore, aAfter)
	bAdd, bRem, okB := delta(bBefore, bAfter)
	if !okA || !okB {
		return aBefore == bBefore && aAfter == bAfter
	}
	return slices.Equal(aAdd, bAdd) && slices.Equal(aRem, bRem)
}

// filterIdenticalCommands removes pairs of diverged commands that both devices executed identically
// so they do not act as collisions or hub nodes tying unrelated follow-up edits together.
func filterIdenticalCommands(localInfo, serverInfo *divergedInfo, localTrans, serverTrans map[string]map[RecordKey][2]string) (pairs [][2]auditlog.Entry, localOnlyKeys, serverOnlyKeys map[RecordKey]bool) {
	if len(localInfo.coupled) == 0 || len(serverInfo.coupled) == 0 {
		return nil, nil, nil
	}
	matchedServer := make([]bool, len(serverInfo.coupled))
	matchedLocal := make([]bool, len(localInfo.coupled))
	for i, le := range localInfo.coupled {
		for j, se := range serverInfo.coupled {
			if matchedServer[j] {
				continue
			}
			if sameCommandChanges(le, se, localTrans[le.ID], serverTrans[se.ID]) {
				matchedLocal[i] = true
				matchedServer[j] = true
				pairs = append(pairs, [2]auditlog.Entry{le, se})
				break
			}
		}
	}
	if len(pairs) == 0 {
		return nil, nil, nil
	}
	known := knownRecordTables()
	rebuild := func(info *divergedInfo, matched []bool) map[RecordKey]bool {
		kept := make([]auditlog.Entry, 0, len(info.coupled))
		keys := make(map[RecordKey]bool, len(info.coupledKeys))
		identKeys := make(map[RecordKey]bool)
		for i, e := range info.coupled {
			if matched[i] {
				for _, c := range e.Changes {
					if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
						identKeys[RecordKey{Table: c.Table, ID: c.ID}] = true
					}
				}
				continue
			}
			kept = append(kept, e)
			keys[RecordKey{Table: auditLogTable, ID: e.ID}] = true
			for _, c := range e.Changes {
				if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
					keys[RecordKey{Table: c.Table, ID: c.ID}] = true
				}
			}
		}
		info.coupled = kept
		info.coupledKeys = keys
		for k := range identKeys {
			if keys[k] || info.descKeys[k] {
				delete(identKeys, k)
			}
		}
		return identKeys
	}
	localOnlyKeys = rebuild(localInfo, matchedLocal)
	serverOnlyKeys = rebuild(serverInfo, matchedServer)
	return pairs, localOnlyKeys, serverOnlyKeys
}

func buildWholePlan(localDS, serverDS store.Dataset, localPending []store.RecordChange, colliding []RecordKey, prefer MergePreference) wholePlan {
	localSide, serverSide := sideOf(localDS), sideOf(serverDS)
	localEntries, serverEntries := pendingAuditPartition(localDS.AuditEntries, serverDS.AuditEntries, localPending)
	localInfo := analyzeDiverged(localEntries, serverDS.AuditEntries)
	serverInfo := analyzeDiverged(serverEntries, localDS.AuditEntries)
	localTrans := reconstructSideListTransitions(localInfo.coupled, localDS)
	serverTrans := reconstructSideListTransitions(serverInfo.coupled, serverDS)
	if len(localPending) > 0 && len(serverInfo.coupled) > 0 {
		var allLocalTrans map[string]map[RecordKey][2]string
		if len(serverTrans) > 0 {
			var listEntries []auditlog.Entry
			for _, e := range localDS.AuditEntries {
				if entryTouchesSavedList(e) {
					listEntries = append(listEntries, e)
				}
			}
			allLocalTrans = reconstructSideListTransitions(listEntries, localDS)
		}
		filteredServer := excludeAlreadyOnLocal(serverInfo.coupled, localDS.AuditEntries, localEntries, allLocalTrans, serverTrans)
		if len(filteredServer) != len(serverInfo.coupled) {
			serverEntries = excludeAlreadyOnLocal(serverEntries, localDS.AuditEntries, localEntries, allLocalTrans, serverTrans)
			serverInfo = analyzeDiverged(serverEntries, localDS.AuditEntries)
		}
	}
	identicalPairs, localIdenticalOnlyKeys, serverIdenticalOnlyKeys := filterIdenticalCommands(&localInfo, &serverInfo, localTrans, serverTrans)
	forced := forcedAccountAndTransfers(localSide, serverSide, localPending, localIdenticalOnlyKeys, prefer)

	uf := newDisjointSet()
	known := knownRecordTables()
	unionEntry := func(e auditlog.Entry) {
		root := RecordKey{Table: auditLogTable, ID: e.ID}
		uf.add(root)
		for _, c := range e.Changes {
			if known[c.Table] && !isSavedListKey(c.Table, c.ID) {
				uf.union(root, RecordKey{Table: c.Table, ID: c.ID})
			}
		}
	}
	for _, e := range localInfo.coupled {
		unionEntry(e)
	}
	for _, e := range serverInfo.coupled {
		unionEntry(e)
	}
	for _, s := range []side{localSide, serverSide} {
		for _, ids := range s.groups {
			if len(ids) < 2 {
				continue
			}
			first := RecordKey{Table: transactionTable, ID: ids[0]}
			for _, other := range ids[1:] {
				uf.union(first, RecordKey{Table: transactionTable, ID: other})
			}
		}
	}

	pendingByKey := make(map[RecordKey]store.RecordChange, len(localPending))
	for _, c := range flatten(localPending) {
		pendingByKey[RecordKey{Table: c.Table, ID: c.ID}] = c
	}
	collidingSet := make(map[RecordKey]bool, len(colliding))
	for _, k := range colliding {
		collidingSet[k] = true
	}

	components := map[RecordKey][]RecordKey{}
	for k := range uf.parent {
		root := uf.find(k)
		components[root] = append(components[root], k)
	}

	choice := maps.Clone(forced)
	for _, root := range sortedKeys(components) {
		keys := components[root]
		localTouches, serverTouches := false, false
		for _, k := range keys {
			if localInfo.coupledKeys[k] {
				localTouches = true
			} else if c, ok := pendingByKey[k]; ok && !localIdenticalOnlyKeys[k] && !(k.Table == budgetTable && localInfo.budgetDescOnly[k.ID]) {
				localTouches = true
				if k.Table == transactionTable {
					if t, there := serverSide.transactions[k.ID]; there == (c.Before == nil) || there && !sameRecord(c.Before, t) {
						serverTouches = true
					}
				}
			}
			if serverInfo.coupledKeys[k] {
				serverTouches = true
			} else if collidingSet[k] && !serverIdenticalOnlyKeys[k] && !(k.Table == budgetTable && serverInfo.budgetDescOnly[k.ID]) {
				serverTouches = true
			}
		}
		var winner MergePreference
		switch {
		case localTouches && serverTouches:
			winner = prefer
		case localTouches:
			winner = PreferLocal
		case serverTouches:
			winner = PreferServer
		default:
			continue
		}
		for _, k := range keys {
			if _, isForced := forced[k]; !isForced {
				choice[k] = winner
			}
		}
	}

	// Keep exactly one audit entry for each identical command pair, preferring the side that built
	// follow-up work on its records when only one side did.
	for _, pair := range identicalPairs {
		le, se := pair[0], pair[1]
		localFollowup, serverFollowup := false, false
		for _, c := range le.Changes {
			if !known[c.Table] || isSavedListKey(c.Table, c.ID) {
				continue
			}
			rk := RecordKey{Table: c.Table, ID: c.ID}
			if localInfo.coupledKeys[rk] || localInfo.descKeys[rk] {
				localFollowup = true
			}
			if serverInfo.coupledKeys[rk] || serverInfo.descKeys[rk] {
				serverFollowup = true
			}
		}
		keepSide := prefer
		switch {
		case serverFollowup && !localFollowup:
			keepSide = PreferServer
		case localFollowup && !serverFollowup:
			keepSide = PreferLocal
		}
		choice[RecordKey{Table: auditLogTable, ID: le.ID}] = keepSide
		choice[RecordKey{Table: auditLogTable, ID: se.ID}] = keepSide
	}
	for k := range localIdenticalOnlyKeys {
		if _, decided := choice[k]; !decided && serverIdenticalOnlyKeys[k] {
			choice[k] = PreferServer
		}
	}

	var losingLocal, losingServer []auditlog.Entry
	for _, e := range localInfo.coupled {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] == PreferServer {
			losingLocal = append(losingLocal, e)
		}
	}
	for _, e := range serverInfo.coupled {
		if choice[RecordKey{Table: auditLogTable, ID: e.ID}] == PreferLocal {
			losingServer = append(losingServer, e)
		}
	}
	adjLocal, adjServer, adjustedLists := adjustListsForLosingCommands(localDS, serverDS, losingLocal, losingServer, localTrans, serverTrans)

	plan := wholePlan{
		choice:        choice,
		budgetPatch:   map[string]map[string]bool{},
		patchSource:   map[string]MergePreference{},
		adjLocal:      adjLocal,
		adjServer:     adjServer,
		adjustedLists: adjustedLists,
	}
	applyDescriptivePlan(&plan, localSide, serverSide, localInfo, serverInfo, prefer)
	summarizeWholePlan(&plan, localInfo, serverInfo, len(identicalPairs))
	return plan
}

func summarizeWholePlan(plan *wholePlan, localInfo, serverInfo divergedInfo, identicalCount int) {
	kept := identicalCount
	var dropped []auditlog.Entry
	classify := func(entries []auditlog.Entry, losing MergePreference) {
		for _, e := range entries {
			if plan.choice[RecordKey{Table: auditLogTable, ID: e.ID}] == losing {
				dropped = append(dropped, e)
			} else {
				kept++
			}
		}
	}
	classify(localInfo.coupled, PreferServer)
	classify(localInfo.descriptive, PreferServer)
	classify(serverInfo.coupled, PreferLocal)
	classify(serverInfo.descriptive, PreferLocal)
	auditlog.Sort(dropped)
	plan.kept = kept
	plan.dropped = dropped
}

// applyDescriptivePlan preserves purely descriptive budget edits (such as renames or notes) when
// they do not collide with the winning side's edits to the same fields, and drops audit entries of
// losing descriptive edits.
func applyDescriptivePlan(plan *wholePlan, localSide, serverSide side, localInfo, serverInfo divergedInfo, prefer MergePreference) {
	descBudgetIDs := map[string]bool{}
	for k := range localInfo.descKeys {
		if k.Table == budgetTable {
			descBudgetIDs[k.ID] = true
		}
	}
	for k := range serverInfo.descKeys {
		if k.Table == budgetTable {
			descBudgetIDs[k.ID] = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(descBudgetIDs)) {
		key := RecordKey{Table: budgetTable, ID: id}
		winner, decided := plan.choice[key]
		if !decided {
			winner = prefer
			plan.choice[key] = winner
		}
		_, inLocal := localSide.budgets[id]
		_, inServer := serverSide.budgets[id]
		if !inLocal || !inServer {
			continue
		}
		other := PreferServer
		otherFields, winnerFields := serverInfo.budgetFields[id], localInfo.budgetFields[id]
		if winner == PreferServer {
			other = PreferLocal
			otherFields, winnerFields = localInfo.budgetFields[id], serverInfo.budgetFields[id]
		}
		// Copy descriptive fields touched only on the non-winning side onto the winning budget.
		for field := range otherFields {
			if !budgetDescriptiveFields[field] || winnerFields[field] {
				continue
			}
			if plan.budgetPatch[id] == nil {
				plan.budgetPatch[id] = map[string]bool{}
			}
			plan.budgetPatch[id][field] = true
			plan.patchSource[id] = other
		}
	}

	resolveDescAudit := func(entries []auditlog.Entry, sidePref MergePreference, otherFieldsByBudget map[string]map[string]bool, otherBudgets map[string]domain.Budget) {
		for _, e := range entries {
			key := RecordKey{Table: auditLogTable, ID: e.ID}
			kept := false
			for _, c := range e.Changes {
				bKey := RecordKey{Table: budgetTable, ID: c.ID}
				winner, decided := plan.choice[bKey]
				if !decided {
					winner = prefer
				}
				if winner == sidePref {
					kept = true
					break
				}
				if _, exists := otherBudgets[c.ID]; !exists {
					continue
				}
				for _, f := range c.Fields {
					if !otherFieldsByBudget[c.ID][f.Key] {
						kept = true
						break
					}
				}
			}
			if kept {
				plan.choice[key] = sidePref
			} else if sidePref == PreferLocal {
				plan.choice[key] = PreferServer
			} else {
				plan.choice[key] = PreferLocal
			}
		}
	}
	resolveDescAudit(localInfo.descriptive, PreferLocal, serverInfo.budgetFields, serverSide.budgets)
	resolveDescAudit(serverInfo.descriptive, PreferServer, localInfo.budgetFields, localSide.budgets)
}

// forcedAccountAndTransfers computes the existing structural protection:
//   - An account that one device deleted and the other still used stays, with its transactions.
//   - A transfer whose legs were modified on both sides (even without audit entries) stays whole.
func forcedAccountAndTransfers(local, server side, pending []store.RecordChange, skipKeys map[RecordKey]bool, prefer MergePreference) map[RecordKey]MergePreference {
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
	for _, c := range pending {
		if c.Table != transactionTable || skipKeys[RecordKey{Table: c.Table, ID: c.ID}] {
			continue
		}
		t, there := server.transactions[c.ID]
		if there == (c.Before == nil) || there && !sameRecord(c.Before, t) {
			take(c.ID, prefer)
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

// keepWhole returns the changes to replay on the server's records so that transfers, accounts, and
// multi-record commands stay whole, along with the wholePlan (including list adjustments for losing
// commands). pending are the local changes the merge would replay.
func keepWhole(localDS, serverDS store.Dataset, localPending, toReplay []store.RecordChange, colliding []RecordKey, prefer MergePreference) ([]store.RecordChange, wholePlan, error) {
	plan := buildWholePlan(localDS, serverDS, localPending, colliding, prefer)
	localReader := &recordReader{ds: localDS}
	defer localReader.close()
	serverReader := &recordReader{ds: serverDS}
	defer serverReader.close()

	out := slices.DeleteFunc(slices.Clone(toReplay), func(c store.RecordChange) bool {
		_, decided := plan.choice[RecordKey{Table: c.Table, ID: c.ID}]
		return decided
	})

	for _, k := range sortedKeys(plan.choice) {
		winner := plan.choice[k]
		patch := plan.budgetPatch[k.ID]
		if k.Table != budgetTable {
			patch = nil
		}
		if winner == PreferServer && len(patch) == 0 {
			continue // serverDB already holds the server's record
		}
		src := localReader
		if winner == PreferServer {
			src = serverReader
		}
		raw, err := src.get(k)
		if err != nil {
			return nil, plan, err
		}
		if len(patch) > 0 && raw != nil {
			raw, err = patchBudgetJSON(raw, localDS, serverDS, k.ID, plan.patchSource[k.ID], patch)
			if err != nil {
				return nil, plan, err
			}
		}
		out = append(out, store.RecordChange{Table: k.Table, ID: k.ID, After: raw})
	}
	return out, plan, nil
}

// keepWholeSnapshot returns the exact record overrides to apply onto a snapshot-vs-snapshot merged
// SQLiteStore so that coupled diverged commands and descriptive budget edits follow the same rules as
// incremental conflict merges.
func keepWholeSnapshot(localDS, serverDS store.Dataset, prefer MergePreference) ([]store.RecordChange, wholePlan, error) {
	plan := buildWholePlan(localDS, serverDS, nil, nil, prefer)
	if len(plan.choice) == 0 {
		return nil, plan, nil
	}
	localReader := &recordReader{ds: localDS}
	defer localReader.close()
	serverReader := &recordReader{ds: serverDS}
	defer serverReader.close()

	out := make([]store.RecordChange, 0, len(plan.choice))
	for _, k := range sortedKeys(plan.choice) {
		winner := plan.choice[k]
		src := localReader
		if winner == PreferServer {
			src = serverReader
		}
		raw, err := src.get(k)
		if err != nil {
			return nil, plan, err
		}
		if k.Table == budgetTable && len(plan.budgetPatch[k.ID]) > 0 && raw != nil {
			raw, err = patchBudgetJSON(raw, localDS, serverDS, k.ID, plan.patchSource[k.ID], plan.budgetPatch[k.ID])
			if err != nil {
				return nil, plan, err
			}
		}
		out = append(out, store.RecordChange{Table: k.Table, ID: k.ID, After: raw})
	}
	return out, plan, nil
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
	return errA == nil && errB == nil && bytes.Equal(a, b)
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
