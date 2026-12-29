// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestClearedByAgeMatchesTrimHistoryBoundary(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	entry := func(id, recID string, at time.Time) auditlog.Entry {
		return auditlog.Entry{
			ID:      id,
			At:      at,
			Command: "transactions.edit",
			Action:  "updated",
			Changes: auditlog.Changes{{Table: "transactions", ID: recID, Before: "a", After: "b"}},
		}
	}

	serverRecent := []auditlog.Entry{entry("srv-recent", "x1", now.AddDate(0, 0, -20))}

	// Just past 12 calendar months before now, even though newest entry is 20 days before now:
	// TrimHistory running at now deletes this entry, so it must be recognized as cleared by age.
	justTrimmed := entry("old-12m1d", "x-old", now.AddDate(0, -12, -1))
	if !ClearedByAge(justTrimmed, serverRecent, now) {
		t.Fatalf("entry 12m+1d before refTime was not recognized as cleared by age")
	}

	// Within 1-day clock skew of 12 months before now (e.g. another timezone trimmed it today).
	clockSkew := entry("old-skew", "x-skew", now.AddDate(0, -12, 0).Add(6*time.Hour))
	if !ClearedByAge(clockSkew, serverRecent, now) {
		t.Fatalf("entry within 1-day clock skew of 12-month boundary was not recognized as cleared by age")
	}

	// 11 months old: too recent for TrimHistory, must count as genuinely dropped.
	recentDrop := entry("recent-11m", "x2", now.AddDate(0, -11, 0))
	if ClearedByAge(recentDrop, serverRecent, now) {
		t.Fatalf("11-month-old entry wrongly marked as cleared by age")
	}

	// Zero timestamp: TrimHistory explicitly skips zero-time entries, so never cleared by age.
	zeroTime := entry("zero", "x-zero", time.Time{})
	if ClearedByAge(zeroTime, serverRecent, now) {
		t.Fatalf("zero-timestamp entry wrongly marked as cleared by age")
	}

	// Older entry still present on server: proves server did not run TrimHistory past e.At.
	serverWithOlder := []auditlog.Entry{
		entry("srv-ancient", "x-anc", now.AddDate(0, -14, 0)),
		entry("srv-recent", "x1", now),
	}
	olderDropped := entry("dropped-13m", "x-13m", now.AddDate(0, -13, 0))
	if ClearedByAge(olderDropped, serverWithOlder, now) {
		t.Fatalf("entry newer than oldest server entry wrongly marked as cleared by age")
	}

	// Identical command on server (different entry ID, server-only) must be excluded, while a
	// shared entry already on both devices must not mask a distinct repeated command.
	identicalOnServer := entry("local-same-as-srv", "x-ident", now.AddDate(0, 0, -20))
	serverIdent := entry("srv-ident", "x-ident", now.AddDate(0, 0, -19))
	serverEntries := append(append([]auditlog.Entry(nil), serverRecent...), serverIdent)

	// droppedElsewhere must exclude the 12m+1d trimmed entry and identical command, keeping only recentDrop.
	localAll := []auditlog.Entry{justTrimmed, recentDrop, identicalOnServer, serverRecent[0]}
	stale := droppedElsewhere(localAll, nil, serverEntries, nil, true, store.Dataset{}, store.Dataset{}, nil, now)
	if len(stale) != 1 || stale[0].ID != recentDrop.ID {
		t.Fatalf("droppedElsewhere = %+v, want only [%s]", stale, recentDrop.ID)
	}
}

// N11: Comparing 5,000 old 20-record audit entries against 500 fresh 20-record server entries
// (both shared and unshared/stale cases) must stay linear via key-indexed lookup: four times the
// history takes about four times as long, and sixteen times when every entry meets every other one.
// It compares two runs on the same computer, because a fixed limit fails on a slow one.
func TestHistoryComparisonStaysLinearWithLargeHistory(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = "USD"
	ds.Accounts = []domain.Account{{ID: "chk", Name: "Checking", Currency: "USD", OpeningBalance: money.New(100000, "USD")}}
	for i := range 500 {
		ds.Transactions = append(ds.Transactions, domain.Transaction{
			ID: fmt.Sprintf("x%05d", i), AccountID: "chk", Date: now.AddDate(0, 0, -(i % 30)),
			Payee: "Shop", Amount: money.New(-1000, "USD"),
		})
	}
	makeEntry := func(who string, i, each int) auditlog.Entry {
		e := auditlog.Entry{
			ID: fmt.Sprintf("%s-%05d", who, i), At: now.Add(time.Duration(i-100000) * time.Second),
			Actor: "user", Action: "updated", Command: "transactions.change", Needs: "records",
		}
		for k := range each {
			e.Changes = append(e.Changes, auditlog.RecordChange{
				Table: "transactions", ID: ds.Transactions[(i+k)%len(ds.Transactions)].ID,
				Before: "aa", After: who,
			})
		}
		return e
	}

	for _, unsharedOld := range []bool{false, true} {
		label := "shared-old"
		if unsharedOld {
			label = "unshared-old"
		}
		measure := func(old int) time.Duration {
			local := ds
			local.AuditEntries = make([]auditlog.Entry, 0, old+1)
			for i := range old {
				local.AuditEntries = append(local.AuditEntries, makeEntry("old", i, 20))
			}
			server := ds
			server.AuditEntries = make([]auditlog.Entry, 0, old+old/10)
			if !unsharedOld {
				server.AuditEntries = append(server.AuditEntries, local.AuditEntries...)
			} else {
				for i := range old {
					server.AuditEntries = append(server.AuditEntries, makeEntry("srvold", i, 20))
				}
			}
			for i := range old / 10 {
				server.AuditEntries = append(server.AuditEntries, makeEntry("srv", i, 20))
			}
			tx := ds.Transactions[0]
			before, _ := json.Marshal(tx)
			tx.Note = "mine"
			after, _ := json.Marshal(tx)
			mine := makeEntry("mine", 0, 20)
			local.AuditEntries = append(local.AuditEntries, mine)
			rawMine, _ := json.Marshal(mine)
			pending := []store.RecordChange{
				{Table: "transactions", ID: tx.ID, Before: before, After: after},
				{Table: "audit_log", ID: mine.ID, After: rawMine},
			}

			best := time.Hour
			for range 3 {
				start := time.Now()
				PreviewCombineDatasetsAt(local, server, pending, []RecordKey{{Table: "transactions", ID: tx.ID}}, PreferLocal, now)
				if d := time.Since(start); d < best {
					best = d
				}
			}
			return best
		}
		t.Run(label, func(t *testing.T) {
			small, large := measure(1250), measure(5000)
			// A machine that is busy for a moment slows one of the two; only what stays slow counts.
			for tries := 0; tries < 4 && large > 10*small; tries++ {
				small, large = min(small, measure(1250)), min(large, measure(5000))
			}
			t.Logf("1,250 old entries took %v and 5,000 took %v", small, large)
			if large > 10*small {
				t.Fatalf("four times the history took %.1f times as long: %v and %v", float64(large)/float64(small), small, large)
			}
		})
	}
}

func TestIdenticalCommandsMatchAcrossIndentedAndCompactJSON(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	entry := func(id string, before, after string) auditlog.Entry {
		return auditlog.Entry{
			ID:      id,
			At:      now,
			Command: "budgets.cover",
			Action:  "updated",
			Changes: auditlog.Changes{
				{
					Table:  "budgets",
					ID:     "bc6",
					Before: "h1",
					After:  "h2",
					Fields: []auditlog.FieldValues{
						{Key: "periodBoosts", Before: json.RawMessage(before), After: json.RawMessage(after)},
					},
				},
			},
		}
	}
	beforeDS := store.Dataset{
		AuditEntries: []auditlog.Entry{
			entry("e-local", "{\n  \"2026-12-01\": -2000\n}", "{\n  \"2026-12-01\": -3000\n}"),
		},
	}
	afterDS := store.Dataset{
		AuditEntries: []auditlog.Entry{
			entry("e-server", `{"2026-12-01":-2000}`, `{"2026-12-01":-3000}`),
		},
	}
	dropped, ident := DroppedAuditEntries(beforeDS, afterDS, now)
	if len(dropped) != 0 {
		t.Fatalf("indented vs compact identical command reported as dropped: %+v", dropped)
	}
	if !ident["e-server"] {
		t.Fatalf("expected e-server to be recorded as identical match, got %v", ident)
	}
}

func TestDroppedAuditEntriesNeverMatchesSharedEarlierRepeat(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	mkMove := func(id string, at time.Time) auditlog.Entry {
		return auditlog.Entry{
			ID:      id,
			At:      at,
			Command: "budgets.cover",
			Action:  "updated",
			Changes: auditlog.Changes{
				{Table: "budgets", ID: "bc6", Before: "h1", After: "h2"},
				{Table: "budgets", ID: "bc7", Before: "h3", After: "h4"},
			},
		}
	}
	shared := mkMove("move-1", now.Add(-10*time.Minute))
	repeated := mkMove("move-2", now)
	beforeDS := store.Dataset{AuditEntries: []auditlog.Entry{shared, repeated}}
	afterDS := store.Dataset{AuditEntries: []auditlog.Entry{shared}}

	dropped, _ := DroppedAuditEntries(beforeDS, afterDS, now)
	if len(dropped) != 1 || dropped[0].ID != "move-2" {
		t.Fatalf("DroppedAuditEntries = %+v, want [move-2] (shared move-1 must not mask dropped repeat)", dropped)
	}
}

// Two devices posted the same bill, and one of them has cleared the values of that command. The bill is
// still there, so nobody is told that it is lost. Merging does not take the two for the same command,
// because the paid marks of the cleared one are not known.
func TestAClearedPostingIsNotNamedAsLostWhenItsBillsAreThere(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	posting := func(id, payment, stamp string) auditlog.Entry {
		quoted := func(s string) json.RawMessage { raw, _ := json.Marshal(s); return raw }
		return auditlog.Entry{ID: id, At: now.AddDate(0, -4, 0), Command: "recurring.postDue", Action: "added", Changes: auditlog.Changes{
			{Table: transactionTable, ID: payment, After: "the payment"},
			{Table: valueTable, ID: bills.PaidKey, Before: "none", After: stamp, Fields: []auditlog.FieldValues{
				{Before: quoted("{}"), After: quoted(`{"recurring:rent|2026-08-27":` + stamp + `}`)}}},
		}}
	}
	with := func(entries ...auditlog.Entry) store.Dataset { return store.Dataset{AuditEntries: entries} }
	mine := posting("mine", "rent-aug", "1").WithoutValues()
	theirs := with(posting("theirs", "rent-aug", "2"))
	if lost, _ := DroppedAuditEntries(with(mine), theirs, now); len(lost) != 0 {
		t.Errorf("named as lost: %+v", lost)
	}
	if stale := droppedElsewhere([]auditlog.Entry{mine}, nil, theirs.AuditEntries, nil, true, with(mine), theirs, nil, now); len(stale) != 1 {
		t.Errorf("merging takes the cleared command for the other one: %+v", stale)
	}
	other := with(posting("theirs", "rent-sep", "2"))
	if lost, _ := DroppedAuditEntries(with(mine), other, now); len(lost) != 1 {
		t.Errorf("another payment stands for the lost one: %+v", lost)
	}
}

// Two devices paid the same bill. One of them undid it and put it back. When only the payment of the other
// one stays, nothing is missing, so nobody is told of an undo that is lost.
func TestAnUndoThatWasPutBackIsNotNamedAsLost(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	entry := func(id, command, before, after string, undoes ...string) auditlog.Entry {
		return auditlog.Entry{ID: id, At: now, Command: command, Action: "updated", Undoes: undoes, Changes: auditlog.Changes{
			{Table: transactionTable, ID: "rent", Before: before, After: after}}}
	}
	mine := []auditlog.Entry{
		entry("mine", "recurring.pay", "", "paid"),
		entry("undo", "recurring.pay.undo", "paid", "", "mine"),
		entry("back", "recurring.pay.undo.undo", "", "paid", "undo"),
	}
	lostTo := func(theirs ...auditlog.Entry) (ids []string) {
		lost, _ := DroppedAuditEntries(store.Dataset{AuditEntries: mine}, store.Dataset{AuditEntries: theirs}, now)
		for _, e := range lost {
			ids = append(ids, e.ID)
		}
		slices.Sort(ids)
		return ids
	}
	if ids := lostTo(entry("theirs", "recurring.pay", "", "paid")); len(ids) != 0 {
		t.Errorf("named as lost: %v", ids)
	}
	if ids := lostTo(entry("theirs", "recurring.pay", "", "another")); !slices.Equal(ids, []string{"back", "mine", "undo"}) {
		t.Errorf("the payment is gone, and named are only %v", ids)
	}
}
