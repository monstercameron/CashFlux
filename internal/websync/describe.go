// SPDX-License-Identifier: MIT

package websync

import (
	"cmp"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// conflictOrigin tells whether a record missing from one side of a conflict was added on the other
// side or genuinely deleted since the common ancestor.
type conflictOrigin struct {
	deletedLocal map[syncengine.RecordKey]bool
	addedLocal   map[syncengine.RecordKey]bool
}

func newConflictOrigin(pending []store.RecordChange, localEntries, serverEntries []auditlog.Entry) conflictOrigin {
	o := conflictOrigin{
		deletedLocal: map[syncengine.RecordKey]bool{},
		addedLocal:   map[syncengine.RecordKey]bool{},
	}
	for _, c := range store.CoalesceChanges(pending) {
		k := syncengine.RecordKey{Table: c.Table, ID: c.ID}
		if c.After == nil && c.Before != nil {
			o.deletedLocal[k] = true
		} else if c.Before == nil && c.After != nil {
			o.addedLocal[k] = true
		}
	}
	serverIDs := make(map[string]bool, len(serverEntries))
	for _, e := range serverEntries {
		serverIDs[e.ID] = true
	}
	for _, e := range localEntries {
		if serverIDs[e.ID] || e.Whole {
			continue
		}
		for _, c := range e.Changes {
			k := syncengine.RecordKey{Table: c.Table, ID: c.ID}
			if c.Removed() {
				o.deletedLocal[k] = true
			} else if c.Added() {
				o.addedLocal[k] = true
			}
		}
	}
	return o
}

func (o conflictOrigin) deletedHere(table, id string) bool {
	return o.deletedLocal[syncengine.RecordKey{Table: table, ID: id}]
}

func (o conflictOrigin) addedHere(table, id string) bool {
	return o.addedLocal[syncengine.RecordKey{Table: table, ID: id}]
}

func describeDroppedEntries(entries []auditlog.Entry, datasets ...store.Dataset) []settings.DroppedChange {
	if len(entries) == 0 {
		return nil
	}
	sorted := slices.Clone(entries)
	auditlog.Sort(sorted)
	out := make([]settings.DroppedChange, 0, len(sorted))
	for _, e := range sorted {
		transfers, all := droppedTransfers(e, datasets...)
		if out = append(out, transfers...); all {
			continue
		}
		dc := describeDroppedEntry(e, datasets...)
		if dc.Kind == "" && dc.Name == "" {
			continue
		}
		out = append(append(out, dc), droppedPayments(e, datasets...)...)
	}
	return out
}

// droppedTransfers describes the transfers that a command made, each with its amount and its day: somebody may have made
// it at the bank as well. all says that it added no other payments, apart from the interest of a loan that goes with them.
func droppedTransfers(e auditlog.Entry, datasets ...store.Dataset) (out []settings.DroppedChange, all bool) {
	if len(e.Undoes) > 0 || e.Command == "recurring.pay" || e.Command == "recurring.postDue" || e.Command == importCommand {
		return nil, false // these name a bill or a file
	}
	all = true
	for _, c := range e.Changes {
		if c.Table != "transactions" || !c.Added() {
			continue
		}
		for _, ds := range datasets {
			at := slices.IndexFunc(ds.Transactions, func(t domain.Transaction) bool { return t.ID == c.ID })
			if at < 0 {
				continue
			}
			t := ds.Transactions[at]
			if all = all && (t.IsTransfer() || repay.IsShare(t.AccountID, t.ID)); t.IsTransfer() && t.Amount.IsNegative() {
				out = append(out, settings.DroppedChange{Kind: "transfer", Name: lookupRecordName("accounts", t.TransferAccountID, datasets...),
					Amount: t.Amount.Abs(), Day: t.Date})
			}
			break
		}
	}
	return out, all && len(out) > 0
}

func describeDroppedEntry(e auditlog.Entry, datasets ...store.Dataset) settings.DroppedChange {
	name := primaryEntryName(e, datasets...)
	owner := ""
	if name == "" { // told as a change without a name when nothing is found, never by the name of a table
		owner = nameOfOwner(e.Changes, datasets...)
		name = owner
	}
	nonKV := 0
	var kvKey string
	allKV := len(e.Changes) > 0
	for _, c := range e.Changes {
		if c.Table == "appkv" || c.Table == "settingskv" {
			if kvKey == "" {
				kvKey = c.ID
			}
			continue
		}
		allKV = false
		nonKV++
	}
	switch {
	case allKV && len(e.Undoes) > 0: // a saved value has no name of its own to say that it was undone
		return settings.DroppedChange{Kind: classifySavedKey(kvKey).record}
	case len(e.Undoes) > 0:
		return namingPayments(settings.DroppedChange{Kind: cmp.Or(e.Action, "undone"), Name: name}, e, datasets...)
	case e.Command == "recurring.pay":
		return settings.DroppedChange{Kind: "paid", Name: cmp.Or(findRecurringName(e, datasets...), name)}
	case e.Command == "recurring.postDue":
		if first, count := postedBillSummary(e, datasets...); first != "" {
			return settings.DroppedChange{Kind: "posted-bills", Name: first, Count: count}
		}
		return settings.DroppedChange{Kind: "bulk", Name: name, Count: max(nonKV, len(e.Changes))}
	case e.Command == importCommand:
		if docName := findDocumentName(e, datasets...); docName != "" {
			return settings.DroppedChange{Kind: "imported", Name: docName}
		}
		return settings.DroppedChange{Kind: "bulk", Name: name, Count: max(nonKV, len(e.Changes))}
	case e.Command == "budgets.cover" || e.Command == "budgets.move":
		return settings.DroppedChange{Kind: "moved", Name: name}
	}
	if dc := namingPayments(settings.DroppedChange{Kind: cmp.Or(e.Action, "updated"), Name: name}, e, datasets...); len(dc.Payments) > 0 {
		return dc
	}
	switch {
	case strings.Contains(strings.ToLower(e.Command), "bulk") || nonKV > 3:
		return settings.DroppedChange{Kind: "bulk", Name: name, Count: max(nonKV, len(e.Changes))}
	case allKV && kvKey != "":
		return settings.DroppedChange{Kind: classifySavedKey(kvKey).record}
	default:
		if accName, ok := keptAccountDueToUse(e, datasets...); ok {
			return settings.DroppedChange{Kind: "kept-account", Name: cmp.Or(accName, name)}
		}
		kind := cmp.Or(e.Action, "updated")
		if owner != "" {
			kind = "updated" // to a person the payment or the account changed, and Activity says so of a payment too
		}
		return settings.DroppedChange{Kind: kind, Name: name}
	}
}

// keptAccountDueToUse reports whether a dropped entry deleted an account that survived because the
// other device still had a transaction referencing it.
func keptAccountDueToUse(e auditlog.Entry, datasets ...store.Dataset) (string, bool) {
	for _, c := range e.Changes {
		if c.Table != "accounts" || !c.Removed() {
			continue
		}
		for _, ds := range datasets {
			hasAcc := false
			accName := c.Name
			for _, a := range ds.Accounts {
				if a.ID == c.ID {
					hasAcc = true
					if accName == "" {
						accName = a.Name
					}
					break
				}
			}
			if !hasAcc {
				continue
			}
			for _, tx := range ds.Transactions {
				if tx.AccountID == c.ID || tx.TransferAccountID == c.ID {
					return accName, true
				}
			}
		}
	}
	return "", false
}

func primaryEntryName(e auditlog.Entry, datasets ...store.Dataset) string {
	for _, c := range e.Changes {
		if c.Table == "recurring" {
			if n := lookupRecordName(c.Table, c.ID, datasets...); n != "" {
				return n
			}
		}
		if c.Name != "" {
			return c.Name
		}
		if n := lookupRecordName(c.Table, c.ID, datasets...); n != "" {
			return n
		}
	}
	if e.Summary != "" {
		return e.Summary
	}
	if e.EntityType != "" && e.EntityID != "" {
		return lookupRecordName(e.EntityType, e.EntityID, datasets...)
	}
	return ""
}

// ownerParts are the parts of a record without a name of its own that say what it belongs to, the one
// that a person thinks of first.
var ownerParts = []struct{ part, table string }{
	{"txnIds", "transactions"}, {"transactionIds", "transactions"}, {"transactionId", "transactions"},
	{"destinationId", "goals"}, {"destinationId", "budgets"}, {"destinationId", "accounts"},
	{"accountId", "accounts"}, {"sourceAccountId", "accounts"}, {"debtAccountId", "accounts"},
	{"toId", "members"},
}

// nameOfOwner names records without a name of their own by what they belong to: the link that puts a
// payment into an event by the payment, a saved balance by its account.
func nameOfOwner(changes []auditlog.RecordChange, datasets ...store.Dataset) string {
	for _, c := range changes {
		if n := changeOwner(c, datasets...); n != "" {
			return n
		}
	}
	return ""
}

func changeOwner(c auditlog.RecordChange, datasets ...store.Dataset) string {
	recorded := map[string]json.RawMessage{}
	for _, f := range c.Fields {
		recorded[f.Key] = f.After
		if len(f.After) == 0 {
			recorded[f.Key] = f.Before
		}
	}
	sources := []map[string]json.RawMessage{recorded, partsOf(c.Record)}
	for _, ds := range datasets { // an edit records only the parts that it changed
		if parts := namelessRecord(c.Table, c.ID, ds); parts != nil {
			sources = append(sources, parts)
		}
	}
	for _, ds := range datasets { // an entry that adds a record says nothing about it, the one that removed it does
		for _, e := range ds.AuditEntries {
			for _, later := range e.Changes {
				if later.Table == c.Table && later.ID == c.ID && len(later.Record) > 0 {
					sources = append(sources, partsOf(later.Record))
				}
			}
		}
	}
	for _, parts := range sources {
		if n := partsOwner(parts, datasets...); n != "" {
			return n
		}
	}
	return ""
}

func partsOwner(parts map[string]json.RawMessage, datasets ...store.Dataset) string {
	for _, owner := range ownerParts {
		for _, id := range idsIn(parts[owner.part]) {
			if n := cmp.Or(lookupRecordName(owner.table, id, datasets...), nameInHistory(owner.table, id, datasets...)); n != "" {
				return n
			}
		}
	}
	return ""
}

// nameInHistory is what a record was called last that is gone on both devices.
func nameInHistory(table, id string, datasets ...store.Dataset) string {
	var name string
	var at time.Time
	for _, ds := range datasets {
		for _, e := range ds.AuditEntries {
			for _, c := range e.Changes {
				if c.Table == table && c.ID == id && c.Name != "" && !e.At.Before(at) {
					name, at = c.Name, e.At
				}
			}
		}
	}
	return name
}

// idsIn reads one id or a list of them.
func idsIn(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	_ = json.Unmarshal(raw, &many) // anything else names nothing
	return many
}

func namelessRecord(table, id string, ds store.Dataset) map[string]json.RawMessage {
	switch table {
	case "txnlinks":
		return partsWithID(ds.TxnLinks, id, func(v domain.TxnLink) string { return v.ID })
	case "balance_snapshots":
		return partsWithID(ds.BalanceSnapshots, id, func(v domain.BalanceSnapshot) string { return v.ID })
	case "earmarks":
		return partsWithID(ds.Earmarks, id, func(v domain.Earmark) string { return v.ID })
	case "sweeprules":
		return partsWithID(ds.SweepRules, id, func(v domain.SweepRule) string { return v.ID })
	case "debt_payment_links":
		return partsWithID(ds.DebtPaymentLinks, id, func(v domain.DebtPaymentLink) string { return v.ID })
	case "sharedexpenses":
		return partsWithID(ds.SharedExpenses, id, func(v domain.SharedExpense) string { return v.ID })
	case "settlements":
		return partsWithID(ds.Settlements, id, func(v domain.Settlement) string { return v.ID })
	}
	return nil
}

func partsWithID[T any](all []T, id string, idOf func(T) string) map[string]json.RawMessage {
	at := slices.IndexFunc(all, func(v T) bool { return idOf(v) == id })
	if at < 0 {
		return nil
	}
	raw, err := json.Marshal(all[at])
	if err != nil {
		return nil
	}
	return partsOf(raw)
}

// partsOf reads the parts of a record. What is not one has none.
func partsOf(raw json.RawMessage) map[string]json.RawMessage {
	var parts map[string]json.RawMessage
	_ = json.Unmarshal(raw, &parts)
	return parts
}

func findRecurringName(e auditlog.Entry, datasets ...store.Dataset) string {
	for _, c := range e.Changes {
		if c.Table == "recurring" {
			if n := lookupRecordName("recurring", c.ID, datasets...); n != "" {
				return n
			}
			if c.Name != "" {
				return c.Name
			}
		}
	}
	return ""
}

func findDocumentName(e auditlog.Entry, datasets ...store.Dataset) string {
	for _, c := range e.Changes {
		if c.Table == "documents" {
			if n := lookupRecordName("documents", c.ID, datasets...); n != "" {
				return n
			}
			if c.Name != "" {
				return c.Name
			}
		}
	}
	return ""
}

func postedBillSummary(e auditlog.Entry, datasets ...store.Dataset) (first string, count int) {
	seen := map[string]bool{}
	var names []string
	for _, c := range e.Changes {
		if c.Table != "recurring" || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		n := cmp.Or(lookupRecordName("recurring", c.ID, datasets...), c.Name)
		if n != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		for _, c := range e.Changes {
			if c.Table != "transactions" || seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			if n := cmp.Or(lookupRecordName("transactions", c.ID, datasets...), c.Name); n != "" {
				names = append(names, n)
			}
		}
	}
	if len(names) == 0 {
		return "", 0
	}
	return names[0], len(names)
}

func lookupRecordName(table, id string, datasets ...store.Dataset) string {
	for _, ds := range datasets {
		if n := lookupRecordNameIn(table, id, ds); n != "" {
			return n
		}
	}
	return ""
}

func lookupRecordNameIn(table, id string, ds store.Dataset) string {
	switch table {
	case "recurring", "recurring item":
		for _, r := range ds.Recurring {
			if r.ID == id {
				return r.Label
			}
		}
	case "transactions", "transaction":
		for _, tx := range ds.Transactions {
			if tx.ID == id {
				return cmp.Or(tx.Payee, tx.Desc)
			}
		}
	case "budgets", "budget":
		for _, b := range ds.Budgets {
			if b.ID == id {
				if b.Name != "" {
					return b.Name
				}
				for _, cat := range ds.Categories {
					if cat.ID == b.CategoryID {
						return cat.Name
					}
				}
			}
		}
	case "accounts", "account":
		for _, a := range ds.Accounts {
			if a.ID == id {
				return a.Name
			}
		}
	case "goals", "goal":
		for _, g := range ds.Goals {
			if g.ID == id {
				return g.Name
			}
		}
	case "tasks", "task":
		for _, t := range ds.Tasks {
			if t.ID == id {
				return t.Title
			}
		}
	case "documents", "document":
		for _, d := range ds.Documents {
			if d.ID == id {
				return d.Filename
			}
		}
	case "members":
		for _, m := range ds.Members {
			if m.ID == id {
				return m.Name
			}
		}
	}
	return insightText(table, id, ds)
}

// insightText names a saved insight, which has no name of its own, by how it begins.
func insightText(table, id string, ds store.Dataset) string {
	if table != "savedinsights" {
		return ""
	}
	for _, x := range ds.SavedInsights {
		if x.ID == id {
			return firstWords(x.Text)
		}
	}
	return ""
}

// firstWords shortens a text that stands for its record in a list.
func firstWords(text string) string {
	const most = 60
	text = strings.Join(strings.Fields(text), " ")
	letters := []rune(text)
	if len(letters) <= most {
		return text
	}
	short := string(letters[:most])
	if at := strings.LastIndex(short, " "); at > most/2 {
		short = short[:at]
	}
	return short + "…"
}

// arrived notes what a whole household from another device did here, and returns what droppedBySnapshot finds.
func (s *Sync) arrived(beforeRaw, afterRaw []byte, choice *syncengine.Choice) (dropped []settings.DroppedChange, explainedByNewer bool) {
	before, err := store.Import(beforeRaw)
	if err != nil {
		return nil, false
	}
	after, err := store.Import(afterRaw)
	if err != nil {
		return nil, false
	}
	known := make(map[string]bool, len(before.AuditEntries))
	for _, e := range before.AuditEntries {
		known[e.ID] = true
	}
	news := slices.DeleteFunc(slices.Clone(after.AuditEntries), func(e auditlog.Entry) bool { return known[e.ID] })
	s.notePaidTwice(syncengine.ToldIn(news, &after))
	return droppedBySnapshot(before, after, choice, s.o.Now())
}

// notePaidTwice keeps which bills were paid twice until the sync that found them is done.
func (s *Sync) notePaidTwice(found []syncengine.PaidTwice) {
	if len(found) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, one := range found {
		told := settings.PaidTwice{Name: one.Name, Due: one.Due, What: settings.Twice(one.What), Amount: one.Amount}
		if !slices.Contains(s.foundPaidTwice, told) {
			s.foundPaidTwice = append(s.foundPaidTwice, told)
		}
	}
}

// droppedBySnapshot identifies which commands and un-audited household values from beforeDS were
// dropped when afterDS took effect on a device, excluding age-trimmed history and commands that
// survived under another device's identical entry ID. explainedByNewer is true when nothing was
// dropped and afterDS contains newer audit entries that explain why records changed (so normal
// later edits arriving via a snapshot never trigger a false "another choice replaced" warning).
// choice is what the snapshot says about the choice that made it, and nil when it says nothing.
func droppedBySnapshot(beforeDS, afterDS store.Dataset, choice *syncengine.Choice, now time.Time) (dropped []settings.DroppedChange, explainedByNewer bool) {
	missing, identicalAfterIDs := syncengine.DroppedAuditEntries(beforeDS, afterDS, now)
	out := describeDroppedEntries(missing, beforeDS, afterDS)
	out = append(out, replacedValueKindDrops(beforeDS, afterDS, missing, identicalAfterIDs)...)
	if out = withDrops(out, unrecordedByOthers(beforeDS, afterDS, choice, missing)); len(out) > 0 {
		return out, false
	}
	beforeIDs := make(map[string]bool, len(beforeDS.AuditEntries))
	for _, e := range beforeDS.AuditEntries {
		beforeIDs[e.ID] = true
	}
	for _, e := range afterDS.AuditEntries {
		if !beforeIDs[e.ID] && !e.Whole && len(e.Changes) > 0 && e.Command != "history.trim" && !syncengine.IsUpkeep(e.Command) {
			return nil, true
		}
	}
	return nil, false
}

func coveredKVKeys(entries []auditlog.Entry) map[syncengine.RecordKey]bool {
	covered := make(map[syncengine.RecordKey]bool)
	for _, e := range entries {
		for _, c := range e.Changes {
			if c.Table == "appkv" || c.Table == "settingskv" {
				covered[syncengine.RecordKey{Table: c.Table, ID: c.ID}] = true
			}
		}
	}
	return covered
}

func replacedValueKindDrops(beforeDS, afterDS store.Dataset, droppedEntries []auditlog.Entry, identicalAfterIDs map[string]bool) []settings.DroppedChange {
	covered := coveredKVKeys(droppedEntries)
	beforeIDs := make(map[string]bool, len(beforeDS.AuditEntries))
	for _, e := range beforeDS.AuditEntries {
		beforeIDs[e.ID] = true
	}
	// Keys changed by a new non-identical audit entry in afterDS were updated later rather than
	// silently dropped; identical counterparts are skipped so an overwritten view field (e.g.
	// theme inside prefs) is still reported.
	for _, e := range afterDS.AuditEntries {
		if beforeIDs[e.ID] || identicalAfterIDs[e.ID] || e.Whole {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == "appkv" || c.Table == "settingskv" {
				covered[syncengine.RecordKey{Table: c.Table, ID: c.ID}] = true
			}
		}
	}
	seen := map[string]bool{}
	var out []settings.DroppedChange
	checkMap := func(table string, bm, am map[string]string) {
		for k, bv := range bm {
			if appstate.OfDevice(k) || syncengine.IsAlertKey(table, k) || settings.IsRestored(k) || k == "cashflux:category-merges" {
				continue
			}
			if covered[syncengine.RecordKey{Table: table, ID: k}] {
				continue
			}
			av := am[k]
			if k == prefs.StorageKey {
				bv = prefs.WithConnectionOf(bv, "{}")
				av = prefs.WithConnectionOf(av, "{}")
			}
			if bv == "" || bv == "{}" || bv == av {
				continue
			}
			if isList, lost := syncengine.SavedListLostAnyItem(table, k, bv, av); isList && !lost {
				continue
			}
			vk := classifySavedKey(k)
			if !seen[vk.record] {
				seen[vk.record] = true
				out = append(out, settings.DroppedChange{Kind: vk.record})
			}
		}
	}
	checkMap("appkv", beforeDS.KV, afterDS.KV)
	checkMap("settingskv", beforeDS.SettingsKV, afterDS.SettingsKV)
	slices.SortFunc(out, func(a, b settings.DroppedChange) int { return cmp.Compare(a.Kind, b.Kind) })
	return out
}

func unauditedValueDrops(
	colliding []syncengine.RecordKey,
	pending []store.RecordChange,
	localDS, serverDS store.Dataset,
	droppedEntries []auditlog.Entry,
) []settings.DroppedChange {
	covered := coveredKVKeys(droppedEntries)
	keys := colliding
	if len(keys) == 0 && len(pending) == 0 {
		for k := range serverDS.KV {
			keys = append(keys, syncengine.RecordKey{Table: "appkv", ID: k})
		}
		for k := range serverDS.SettingsKV {
			keys = append(keys, syncengine.RecordKey{Table: "settingskv", ID: k})
		}
	}
	seen := map[string]bool{}
	var out []settings.DroppedChange
	for _, k := range keys {
		if k.Table != "appkv" && k.Table != "settingskv" {
			continue
		}
		if appstate.OfDevice(k.ID) || covered[k] {
			continue
		}
		if syncengine.IsJoinedWithoutLoss(k.Table, k.ID, pending, localDS, serverDS) {
			continue
		}
		var lv, rv string
		if k.Table == "appkv" {
			lv, rv = localDS.KV[k.ID], serverDS.KV[k.ID]
		} else {
			lv, rv = localDS.SettingsKV[k.ID], serverDS.SettingsKV[k.ID]
		}
		if k.ID == prefs.StorageKey {
			lv = prefs.WithConnectionOf(lv, "{}")
			rv = prefs.WithConnectionOf(rv, "{}")
		}
		if rv == "" || rv == "{}" || lv == rv {
			continue
		}
		vk := classifySavedKey(k.ID)
		if !seen[vk.record] {
			seen[vk.record] = true
			out = append(out, settings.DroppedChange{Kind: vk.record})
		}
	}
	if !seen["layout"] {
		out = append(out, movedTileDrops(colliding, pending, localDS, serverDS)...)
	}
	slices.SortFunc(out, func(a, b settings.DroppedChange) int { return cmp.Compare(a.Kind, b.Kind) })
	return out
}

type combinePreviewState struct {
	drops    []settings.DroppedChange
	entryIDs []string
	blocked  bool
}

func combinePreviewOfStored(stored syncengine.StoredConflict, now time.Time) (combinePreviewState, error) {
	localDS, err := store.Import(stored.LocalJSON)
	if err != nil {
		return combinePreviewState{}, err
	}
	serverDS, err := store.Import(stored.ServerJSON)
	if err != nil {
		return combinePreviewState{}, err
	}
	preview := syncengine.PreviewCombineDatasetsAt(localDS, serverDS, stored.PendingChanges, stored.CollidingKeys, syncengine.PreferLocal, now)
	if preview.Blocked {
		return combinePreviewState{blocked: true}, nil
	}
	drops := describeDroppedEntries(preview.Dropped, serverDS, localDS)
	drops = append(drops, unauditedValueDrops(stored.CollidingKeys, stored.PendingChanges, localDS, serverDS, preview.Dropped)...)
	ids := make([]string, len(preview.Dropped))
	for i, e := range preview.Dropped {
		ids[i] = e.ID
	}
	return combinePreviewState{drops: drops, entryIDs: ids}, nil
}

func sameCombinePreviewState(a, b combinePreviewState) bool {
	return a.blocked == b.blocked &&
		slices.EqualFunc(a.drops, b.drops, sameDrop) &&
		slices.Equal(a.entryIDs, b.entryIDs)
}

func combineDropsPreview(stored syncengine.StoredConflict, localDS, serverDS store.Dataset, now time.Time) ([]settings.DroppedChange, bool) {
	preview := syncengine.PreviewCombineDatasetsAt(localDS, serverDS, stored.PendingChanges, stored.CollidingKeys, syncengine.PreferLocal, now)
	if preview.Blocked {
		return nil, true
	}
	out := describeDroppedEntries(preview.Dropped, serverDS, localDS)
	out = append(out, unauditedValueDrops(stored.CollidingKeys, stored.PendingChanges, localDS, serverDS, preview.Dropped)...)
	return out, false
}

func settledSummaryCombine(summary syncengine.MergeSummary, stored syncengine.StoredConflict, localJSON, serverJSON []byte) *settings.SyncSettled {
	// The names come from the same two sides as in the list before the choice, so that both read the same.
	var localDS, serverDS store.Dataset
	if len(summary.Dropped) > 0 || hasCollidingKV(stored.CollidingKeys, stored.PendingChanges) {
		serverDS, _ = store.Import(serverJSON)
		localDS, _ = store.Import(localJSON)
	}
	extraDrops := unauditedValueDrops(stored.CollidingKeys, stored.PendingChanges, localDS, serverDS, summary.Dropped)
	dropped := append(describeDroppedEntries(summary.Dropped, serverDS, localDS), extraDrops...)
	kept := summary.KeptCommands
	if kept == 0 && len(extraDrops) > 0 {
		kept = len(extraDrops)
	}
	return &settings.SyncSettled{
		How:     settings.ResolveCombine,
		Kept:    kept,
		Dropped: dropped,
	}
}

func hasCollidingKV(colliding []syncengine.RecordKey, pending []store.RecordChange) bool {
	if len(pending) == 0 {
		return true
	}
	for _, k := range colliding {
		if k.Table == "appkv" || k.Table == "settingskv" || k.Table == placementTable {
			return true
		}
	}
	return false
}

func settledSummaryWholeSide(how settings.Resolution, keptJSON, droppedJSON []byte, conflict syncengine.StoredConflict, now time.Time) *settings.SyncSettled {
	keptDS, _ := store.Import(keptJSON)
	droppedDS, _ := store.Import(droppedJSON)
	lost, identicalKeptIDs := syncengine.DroppedAuditEntries(droppedDS, keptDS, now)
	keptOnly, _ := syncengine.DroppedAuditEntries(keptDS, droppedDS, now)
	dropped := describeDroppedEntries(lost, droppedDS, keptDS)
	dropped = append(dropped, replacedValueKindDrops(droppedDS, keptDS, lost, identicalKeptIDs)...)
	unrecorded, err := unrecordedDrops(how, keptDS, droppedDS, conflict)
	if err != nil {
		slog.Warn("what goes with a choice could not all be named", "error", err)
	}
	return &settings.SyncSettled{
		How:     how,
		Kept:    len(keptOnly) + len(identicalKeptIDs),
		Dropped: withDrops(dropped, unrecorded),
	}
}
