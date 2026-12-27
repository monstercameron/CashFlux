// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine/synctest"
)

func accountOf(id string) domain.Account {
	return domain.Account{ID: id, Name: id, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100000, "USD")}
}

func transfer(id, from, to string, minor int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: from, TransferAccountID: to, TransferGroupID: "move", Desc: "To savings",
		Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(minor, "USD")}
}

func household(transactions ...domain.Transaction) store.Dataset {
	return store.Dataset{Accounts: []domain.Account{accountOf("checking"), accountOf("savings")}, Transactions: transactions,
		Settings: store.Settings{BaseCurrency: "USD"}}
}

// changesBetween are the changes that turn one dataset into another, as the store records them.
func changesBetween(t *testing.T, before, after store.Dataset) []store.RecordChange {
	t.Helper()
	raw := func(v any) json.RawMessage {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	rows := func(ds store.Dataset) map[RecordKey]json.RawMessage {
		out := map[RecordKey]json.RawMessage{}
		for _, a := range ds.Accounts {
			out[RecordKey{accountTable, a.ID}] = raw(a)
		}
		for _, x := range ds.Transactions {
			out[RecordKey{transactionTable, x.ID}] = raw(x)
		}
		for _, b := range ds.Budgets {
			out[RecordKey{budgetTable, b.ID}] = raw(b)
		}
		return out
	}
	was, is := rows(before), rows(after)
	var out []store.RecordChange
	for k := range unionOfKeys(asStrings(was), asStrings(is)) {
		key := keyOf(k)
		if string(was[key]) != string(is[key]) {
			out = append(out, store.RecordChange{Table: key.Table, ID: key.ID, Before: was[key], After: is[key]})
		}
	}
	return out
}

func asStrings(rows map[RecordKey]json.RawMessage) map[string]bool {
	out := map[string]bool{}
	for k := range rows {
		out[k.Table+" "+k.ID] = true
	}
	return out
}

func keyOf(s string) RecordKey {
	for i := range s {
		if s[i] == ' ' {
			return RecordKey{s[:i], s[i+1:]}
		}
	}
	return RecordKey{}
}

func merge(t *testing.T, base, local, server store.Dataset, prefer MergePreference) store.Dataset {
	t.Helper()
	export := func(ds store.Dataset) []byte {
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	raw, _, err := MergeDatasets(export(local), export(server), changesBetween(t, base, local), nil, prefer)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range integrity.Run(integrity.Input{Accounts: ds.Accounts, Transactions: ds.Transactions}) {
		t.Errorf("the merged books: %+v", f)
	}
	return ds
}

func amountsOf(ds store.Dataset) map[string]int64 {
	out := map[string]int64{}
	for _, x := range ds.Transactions {
		out[x.ID] = x.Amount.Amount
	}
	return out
}

// The phone changes a transfer from $100 to $150 while the laptop, offline, ticks its side in Checking.
// The merge used to keep that side at $100 and the other at $150: $50 out of nothing (#666).
func TestAMergeNeverTakesATransferInParts(t *testing.T) {
	base := household(transfer("out", "checking", "savings", -10000), transfer("in", "savings", "checking", 10000))
	phone := household(transfer("out", "checking", "savings", -15000), transfer("in", "savings", "checking", 15000))
	ticked := transfer("out", "checking", "savings", -10000)
	ticked.Cleared = true
	laptop := household(ticked, transfer("in", "savings", "checking", 10000))

	for name, tc := range map[string]struct {
		local, server store.Dataset
		prefer        MergePreference
		want          map[string]int64
	}{
		"laptop, own copy":     {laptop, phone, PreferLocal, map[string]int64{"out": -10000, "in": 10000}},
		"laptop, other copy":   {laptop, phone, PreferServer, map[string]int64{"out": -15000, "in": 15000}},
		"phone, own copy":      {phone, laptop, PreferLocal, map[string]int64{"out": -15000, "in": 15000}},
		"phone, other copy":    {phone, laptop, PreferServer, map[string]int64{"out": -10000, "in": 10000}},
		"deleted, own copy":    {household(), phone, PreferLocal, map[string]int64{}},
		"deleted, other copy":  {household(), phone, PreferServer, map[string]int64{"out": -15000, "in": 15000}},
		"deleted there, own":   {laptop, household(), PreferLocal, map[string]int64{"out": -10000, "in": 10000}},
		"deleted there, other": {laptop, household(), PreferServer, map[string]int64{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := amountsOf(merge(t, base, tc.local, tc.server, tc.prefer)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// One device deletes an account and the other books a payment in it. The payment used to stay without
// its account, so its money was in no balance.
func TestAnAccountThatIsStillUsedStaysWhole(t *testing.T) {
	coffee := domain.Transaction{ID: "coffee", AccountID: "savings", Desc: "Coffee", Date: time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC), Amount: money.New(-500, "USD")}
	moved := []domain.Transaction{transfer("out", "checking", "savings", -10000), transfer("in", "savings", "checking", 10000)}
	base := household(moved...)
	deleted := store.Dataset{Accounts: []domain.Account{accountOf("checking")}, Settings: base.Settings}
	used := household(append(slices.Clone(moved), coffee)...)
	want := map[string]int64{"out": -10000, "in": 10000, "coffee": -500}
	for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
		for name, sides := range map[string][2]store.Dataset{"deleted there": {used, deleted}, "deleted here": {deleted, used}} {
			t.Run(name+", "+string(prefer), func(t *testing.T) {
				ds := merge(t, base, sides[0], sides[1], prefer)
				if got := amountsOf(ds); !reflect.DeepEqual(got, want) || len(ds.Accounts) != 2 {
					t.Errorf("got %v in %d accounts, want %v in 2", got, len(ds.Accounts), want)
				}
			})
		}
	}

	// Without a merge by a person, it is a conflict and not applied.
	remote := []ChangeBatch{{Kind: BatchKindRecords, Changes: changesBetween(t, base, deleted)}}
	added := changesBetween(t, base, household(append(slices.Clone(moved), coffee)...))
	if got := ReconcileBatches(added, false, remote); !got.HasConflict || !slices.Contains(got.CollidingKeys, RecordKey{accountTable, "savings"}) {
		t.Errorf("a payment in a deleted account was applied: %+v", got)
	}
	gone := store.Dataset{Accounts: []domain.Account{accountOf("checking")}, Transactions: base.Transactions[:0], Settings: base.Settings}
	if got := merge(t, base, gone, base, PreferLocal); len(got.Accounts) != 1 || len(got.Transactions) != 0 {
		t.Errorf("an account that nobody used since was not deleted: %+v", got)
	}
}

// A rate that only one device has is kept, or every account in that currency leaves the totals.
func TestAMergeKeepsTheRatesOfBothDevices(t *testing.T) {
	local, server := household(), household()
	local.Settings.FXRates = currency.Quotes(map[string]float64{"EUR": 1.08})
	server.Settings.FXRates = currency.Quotes(map[string]float64{"EUR": 1.10, "CHF": 1.12})
	got := merge(t, local, local, server, PreferLocal).Settings.FXRates
	if want := currency.Quotes(map[string]float64{"EUR": 1.08, "CHF": 1.12}); !reflect.DeepEqual(got, want) {
		t.Errorf("rates = %v, want %v", got, want)
	}
	server.Settings.BaseCurrency = "EUR"
	got = merge(t, local, local, server, PreferLocal).Settings.FXRates
	if want := currency.Quotes(map[string]float64{"EUR": 1.08}); !reflect.DeepEqual(got, want) {
		t.Errorf("rates against another currency were mixed in: %v", got)
	}
}

// A rate that one device can't read gives way to one that the other has.
func TestAMergeKeepsAnUnreadableRateUntilThereIsABetterOne(t *testing.T) {
	local, server := household(), household()
	raw := func(text string) json.RawMessage { return json.RawMessage(`"` + text + `"`) }
	local.Settings.UnreadRates = map[string]json.RawMessage{"EUR": raw("a"), "CHF": raw("b")}
	server.Settings.UnreadRates = map[string]json.RawMessage{"CHF": raw("c"), "SEK": raw("d")}
	server.Settings.FXRates = currency.Quotes(map[string]float64{"EUR": 1.1})
	got := merge(t, local, local, server, PreferLocal).Settings
	want := map[string]json.RawMessage{"CHF": raw("b"), "SEK": raw("d")}
	if !reflect.DeepEqual(got.UnreadRates, want) || got.FXRates["EUR"].String() != "1.1" {
		t.Errorf("got %s and %v", got.UnreadRates, got.FXRates)
	}
}

func TestExportAndImportTablesRoundTrip(t *testing.T) {
	base := household(transfer("out", "checking", "savings", -10000), transfer("in", "savings", "checking", 10000))
	raw, err := store.Export(base)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := synctest.ImportTables(raw)
	if err != nil {
		t.Fatal(err)
	}
	back, err := synctest.ExportTables(tables)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.Import(back)
	if err != nil {
		t.Fatal(err)
	}
	if got := amountsOf(ds); !reflect.DeepEqual(got, map[string]int64{"out": -10000, "in": 10000}) {
		t.Fatalf("round-trip amounts = %v, want out=-10000 in=10000", got)
	}
}

func TestMergeDoesNotPinCollidingTransactionAheadOfUnrecoverableLock(t *testing.T) {
	t0 := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	baseTx := domain.Transaction{
		ID: "tx1", AccountID: "checking", Date: t0, Amount: money.New(-2500, "USD"), Payee: "Market",
	}
	serverTx := baseTx
	serverTx.Note = "pruned-on-server"
	localTx := baseTx
	localTx.Note = "recoverable-on-local"

	serverEntry := auditlog.Entry{
		ID: "e-srv-pruned", At: t0.AddDate(0, -4, 0), Actor: "user", Action: "updated", Command: "transactions.edit",
		Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h0", After: "hs"}},
		Dropped: true,
	}
	localEntry := auditlog.Entry{
		ID: "e-loc-full", At: t0, Actor: "user", Action: "updated", Command: "transactions.edit",
		Changes: auditlog.Changes{{Table: "transactions", ID: "tx1", Before: "h0", After: "hl",
			Fields: []auditlog.FieldValues{{Key: "note", Before: json.RawMessage(`""`), After: json.RawMessage(`"recoverable-on-local"`)}}}},
	}
	baseDS := household(baseTx)
	serverDS := household(serverTx)
	serverDS.AuditEntries = []auditlog.Entry{serverEntry}
	localDS := household(localTx)
	localDS.AuditEntries = []auditlog.Entry{localEntry}

	localRaw, err := store.Export(localDS)
	if err != nil {
		t.Fatal(err)
	}
	serverRaw, err := store.Export(serverDS)
	if err != nil {
		t.Fatal(err)
	}
	pending := changesBetween(t, baseDS, localDS)
	entryRaw, err := json.Marshal(localEntry)
	if err != nil {
		t.Fatal(err)
	}
	pending = append(pending, store.RecordChange{Table: auditLogTable, ID: localEntry.ID, After: entryRaw})

	mergedRaw, summary, err := MergeDatasets(localRaw, serverRaw, pending, []RecordKey{{Table: transactionTable, ID: "tx1"}}, PreferLocal)
	if err != nil {
		t.Fatal(err)
	}
	mergedDS, err := store.Import(mergedRaw)
	if err != nil {
		t.Fatal(err)
	}
	if len(mergedDS.Transactions) != 1 || mergedDS.Transactions[0].Note != "pruned-on-server" {
		t.Fatalf("merged tx = %+v, want note=%q so unrecoverable server edit is not dropped", mergedDS.Transactions, "pruned-on-server")
	}
	if len(summary.Dropped) != 1 || summary.Dropped[0].ID != localEntry.ID {
		t.Fatalf("dropped = %+v, want [%s]", summary.Dropped, localEntry.ID)
	}
}

// Both devices posted a bill, the laptop later and so for one more date. The phone's waiting paid list
// was sent again after a sync and starts from the laptop's list. When the phone's posting wins, its
// payment keeps its paid mark.
func TestAWinningBillKeepsItsMarkWhenTheListWasSentAgain(t *testing.T) {
	at := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	quoted := func(s string) json.RawMessage {
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	payment := func(id string) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", Date: at, Amount: money.New(-1200, "USD"), Payee: "Rent"}
	}
	posting := func(id, list string, payments ...string) auditlog.Entry {
		e := auditlog.Entry{ID: id, At: at, Action: "added", Command: "recurring.postDue", Changes: auditlog.Changes{{
			Table: valueTable, ID: bills.PaidKey, Before: "none", After: id,
			Fields: []auditlog.FieldValues{{Before: quoted("{}"), After: quoted(list)}},
		}}}
		for _, p := range payments {
			e.Changes = append(e.Changes, auditlog.RecordChange{Table: transactionTable, ID: p, After: p})
		}
		return e
	}
	const phoneList, laptopList = `{"recurring:rent|2026-06-01":1}`, `{"recurring:rent|2026-06-01":2,"recurring:rent|2026-06-08":2}`
	phone, laptop := household(payment("june1")), household(payment("june1"), payment("june8"))
	phone.KV = map[string]string{bills.PaidKey: phoneList}
	laptop.KV = map[string]string{bills.PaidKey: laptopList}
	phone.AuditEntries = []auditlog.Entry{posting("by-phone", phoneList, "june1")}
	laptop.AuditEntries = []auditlog.Entry{posting("by-laptop", laptopList, "june1", "june8")}

	entry, err := json.Marshal(phone.AuditEntries[0])
	if err != nil {
		t.Fatal(err)
	}
	waiting := append(changesBetween(t, household(), phone),
		store.RecordChange{Table: auditLogTable, ID: "by-phone", After: entry},
		store.RecordChange{Table: valueTable, ID: bills.PaidKey, Before: quoted(laptopList), After: quoted(phoneList)})
	export := func(ds store.Dataset) []byte {
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	raw, _, err := MergeDatasets(export(phone), export(laptop), waiting, []RecordKey{{Table: transactionTable, ID: "june1"}}, PreferLocal)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := amountsOf(merged); !reflect.DeepEqual(got, map[string]int64{"june1": -1200}) {
		t.Fatalf("payments = %v, want only the one of June 1", got)
	}
	if got := merged.KV[bills.PaidKey]; got != phoneList {
		t.Errorf("paid list = %s, want %s", got, phoneList)
	}
}
