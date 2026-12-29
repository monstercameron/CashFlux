// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"io"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

type storageSnapshot struct {
	tables []tableDump
	raw    []byte
}

type tableDump struct {
	name    string
	records []store.RawRecord
}

// dumpStorage reads every stored record of every table in canonical order and packs it into
// a single deterministic byte slice for exact byte-for-byte comparisons.
func dumpStorage(ctx context.Context, app *appstate.App, includeAudit bool) (storageSnapshot, error) {
	tables := slices.Clone(store.RecordTables())
	slices.Sort(tables)

	var buf bytes.Buffer
	var out []tableDump
	var lenBuf [8]byte
	writeBytes := func(b []byte) {
		binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(b)))
		buf.Write(lenBuf[:])
		buf.Write(b)
	}
	for _, table := range tables {
		if !includeAudit && table == "audit_log" {
			continue
		}
		rows, _, err := app.Store().ListRecords(ctx, table)
		if err != nil {
			return storageSnapshot{}, fmt.Errorf("list %s: %w", table, err)
		}
		out = append(out, tableDump{name: table, records: rows})
		writeBytes([]byte(table))
		binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(rows)))
		buf.Write(lenBuf[:])
		for _, r := range rows {
			writeBytes([]byte(r.ID))
			writeBytes(r.Data)
		}
	}
	return storageSnapshot{tables: out, raw: buf.Bytes()}, nil
}

// withoutWorkflowRunMarks returns a copy of s omitting only the appkv keys ("workflow-bills" and
// "workflow-handled:*") that workflows.RunDue intentionally keeps out of its Undo receipt (#775) so
// an undone automatic run does not re-execute on the next app start. Every other record in every
// table stays byte-for-byte intact.
func withoutWorkflowRunMarks(s storageSnapshot) storageSnapshot {
	var buf bytes.Buffer
	var lenBuf [8]byte
	writeBytes := func(b []byte) {
		binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(b)))
		buf.Write(lenBuf[:])
		buf.Write(b)
	}
	out := make([]tableDump, 0, len(s.tables))
	for _, td := range s.tables {
		rows := td.records
		if td.name == "appkv" {
			filtered := make([]store.RawRecord, 0, len(rows))
			for _, r := range rows {
				if r.ID == "workflow-bills" || strings.HasPrefix(r.ID, "workflow-handled:") {
					continue
				}
				filtered = append(filtered, r)
			}
			rows = filtered
		}
		out = append(out, tableDump{name: td.name, records: rows})
		writeBytes([]byte(td.name))
		binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(rows)))
		buf.Write(lenBuf[:])
		for _, r := range rows {
			writeBytes([]byte(r.ID))
			writeBytes(r.Data)
		}
	}
	return storageSnapshot{tables: out, raw: buf.Bytes()}
}

// diffStorage returns a concise human-readable description of the first differences between two dumps.
func diffStorage(a, b storageSnapshot) string {
	if bytes.Equal(a.raw, b.raw) {
		return ""
	}
	byTableA := make(map[string][]store.RawRecord, len(a.tables))
	for _, td := range a.tables {
		byTableA[td.name] = td.records
	}
	byTableB := make(map[string][]store.RawRecord, len(b.tables))
	for _, td := range b.tables {
		byTableB[td.name] = td.records
	}
	seen := make(map[string]bool)
	var names []string
	for k := range byTableA {
		seen[k] = true
		names = append(names, k)
	}
	for k := range byTableB {
		if !seen[k] {
			names = append(names, k)
		}
	}
	slices.Sort(names)

	var diffs []string
	for _, name := range names {
		ra, rb := byTableA[name], byTableB[name]
		ma := make(map[string][]byte, len(ra))
		for _, r := range ra {
			ma[r.ID] = r.Data
		}
		mb := make(map[string][]byte, len(rb))
		for _, r := range rb {
			mb[r.ID] = r.Data
		}
		idSet := make(map[string]bool)
		var ids []string
		for id := range ma {
			idSet[id] = true
			ids = append(ids, id)
		}
		for id := range mb {
			if !idSet[id] {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		for _, id := range ids {
			va, oka := ma[id]
			vb, okb := mb[id]
			switch {
			case oka && !okb:
				diffs = append(diffs, fmt.Sprintf("%s[%s]: missing after (was %s)", name, id, truncateJSON(va)))
			case !oka && okb:
				diffs = append(diffs, fmt.Sprintf("%s[%s]: added after (%s)", name, id, truncateJSON(vb)))
			case !bytes.Equal(va, vb):
				diffs = append(diffs, fmt.Sprintf("%s[%s]: bytes differ\n  before: %s\n  after:  %s", name, id, truncateJSON(va), truncateJSON(vb)))
			}
			if len(diffs) >= 5 {
				return strings.Join(diffs, "\n") + "\n(...more differences omitted)"
			}
		}
	}
	if len(diffs) == 0 {
		return "raw bytes differed without record mismatch"
	}
	return strings.Join(diffs, "\n")
}

func truncateJSON(b []byte) string {
	s := string(b)
	if len(s) > 220 {
		return s[:220] + "..."
	}
	return s
}

type accountBal struct {
	account  domain.Account
	allSum   int64 // opening + all transactions (including future)
	todaySum int64 // opening + transactions on or before today
}

// snapshotAccountBalances reads accounts and transactions directly from the kernel and computes
// every account's exact balance from opening balance + entries.
func snapshotAccountBalances(ctx context.Context, k *kernel.Kernel, today time.Time) (map[string]accountBal, []domain.Transaction, error) {
	type res struct {
		accts []domain.Account
		txns  []domain.Transaction
	}
	got, err := kernel.Query(ctx, k, func(r kernel.Reader) (res, error) {
		accts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return res{}, err
		}
		txns, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return res{}, err
		}
		return res{accts: accts, txns: txns}, nil
	})
	if err != nil {
		return nil, nil, err
	}
	tomorrow := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	out := make(map[string]accountBal, len(got.accts))
	for _, a := range got.accts {
		out[a.ID] = accountBal{
			account:  a,
			allSum:   a.OpeningBalance.Amount,
			todaySum: a.OpeningBalance.Amount,
		}
	}
	for _, tx := range got.txns {
		ab, ok := out[tx.AccountID]
		if !ok {
			continue
		}
		ab.allSum += tx.Amount.Amount
		if tx.Date.Before(tomorrow) {
			ab.todaySum += tx.Amount.Amount
		}
		out[tx.AccountID] = ab
	}
	return out, got.txns, nil
}

// checkIntegrity runs internal/integrity.Run over the whole household and fails on any
// warning-severity finding (including transfer-extras, split-category, category-direction,
// and money-back-category).
func checkIntegrity(ctx context.Context, k *kernel.Kernel, today time.Time) error {
	books, err := kernel.Query(ctx, k, func(r kernel.Reader) (integrity.Input, error) {
		return kernelread.Books(r, today)
	})
	if err != nil {
		return fmt.Errorf("integrity: read books: %w", err)
	}
	for _, finding := range integrity.Run(books) {
		if finding.Severity == integrity.SevWarning {
			return fmt.Errorf("integrity warning: %v", finding)
		}
	}
	return nil
}

// checkBalancesAndTransfers verifies:
//  1. internal/integrity.Run produces zero warning-severity findings.
//  2. Every account's reported Accounts.Balance equals opening + sum(entries <= today).
//  3. Every transaction matches its account's currency and belongs to an existing account.
//  4. Every transfer group has exactly 2 legs on 2 distinct accounts, pointing at each other,
//     going in opposite directions, and summing to 0 when in the same currency.
func checkBalancesAndTransfers(ctx context.Context, h *apphost.Host, today time.Time) error {
	if err := checkIntegrity(ctx, h.Kernel, today); err != nil {
		return err
	}

	bals, txns, err := snapshotAccountBalances(ctx, h.Kernel, today)
	if err != nil {
		return fmt.Errorf("balances: read: %w", err)
	}
	// Check every account's Accounts.Balance against opening + sum(entries <= today).
	for id, ab := range bals {
		got, err := h.Accounts.Balance(ctx, id)
		if err != nil {
			return fmt.Errorf("balances: Accounts.Balance(%s): %w", id, err)
		}
		want := money.New(reconcile.Stated(ab.todaySum, reconcile.ConventionFor(ab.account)), ab.account.Currency)
		if got.Now != want {
			return fmt.Errorf("balances: account %s (%s): Accounts.Balance=%v, opening+entries=%v", id, ab.account.Type, got.Now, want)
		}
	}

	// Independent transfer cancellation and currency check.
	byGroup := map[string][]domain.Transaction{}
	for _, tx := range txns {
		ab, ok := bals[tx.AccountID]
		if !ok {
			return fmt.Errorf("balances: orphan transaction %s points to missing account %s", tx.ID, tx.AccountID)
		}
		if tx.Amount.Currency != ab.account.Currency {
			return fmt.Errorf("balances: transaction %s currency %q != account %s currency %q", tx.ID, tx.Amount.Currency, ab.account.ID, ab.account.Currency)
		}
		if tx.TransferGroupID != "" || tx.TransferAccountID != "" {
			if tx.TransferGroupID == "" || tx.TransferAccountID == "" {
				return fmt.Errorf("transfers: half-linked transfer txn %s (group=%q peerAcct=%q)", tx.ID, tx.TransferGroupID, tx.TransferAccountID)
			}
			byGroup[tx.TransferGroupID] = append(byGroup[tx.TransferGroupID], tx)
		}
	}
	for gid, legs := range byGroup {
		if len(legs) != 2 {
			return fmt.Errorf("transfers: group %s has %d legs, want 2", gid, len(legs))
		}
		a, b := legs[0], legs[1]
		if a.TransferAccountID != b.AccountID || b.TransferAccountID != a.AccountID {
			return fmt.Errorf("transfers: group %s legs do not point at each other's accounts (%s->%s vs %s, %s->%s vs %s)",
				gid, a.ID, a.TransferAccountID, b.AccountID, b.ID, b.TransferAccountID, a.AccountID)
		}
		if a.AccountID == b.AccountID {
			return fmt.Errorf("transfers: group %s both legs on same account %s", gid, a.AccountID)
		}
		if (a.Amount.Amount >= 0 && b.Amount.Amount >= 0) || (a.Amount.Amount <= 0 && b.Amount.Amount <= 0) {
			return fmt.Errorf("transfers: group %s legs do not oppose (%v and %v)", gid, a.Amount, b.Amount)
		}
		if a.Amount.Currency == b.Amount.Currency && a.Amount.Amount+b.Amount.Amount != 0 {
			return fmt.Errorf("transfers: group %s same-currency legs do not cancel: %v + %v != 0", gid, a.Amount, b.Amount)
		}
	}
	return nil
}

type moneyExpectation int

const (
	moneyNone                  moneyExpectation = iota // command must not change any account's opening+entries
	moneyDeclared                                      // every account balance delta must be explained by receipt.Changes
	moneySameCurrencyTransfer                          // total across currency changes only by explicit fee (0 without fee)
	moneyCrossCurrencyTransfer                         // only from and to accounts may change
	moneyWholeHousehold                                // sample load / start own replaces whole dataset
)

// checkMoneyConservation verifies that no money appeared or vanished without an explanation in the
// command that just ran.
func checkMoneyConservation(
	before, after map[string]accountBal,
	expect moneyExpectation,
	receipt kernel.Receipt,
	fromAcct, toAcct string,
	explicitFee int64,
) error {
	if expect == moneyWholeHousehold {
		return nil
	}

	// Collect all account IDs present before or after.
	ids := make(map[string]bool, len(before)+len(after))
	for id := range before {
		ids[id] = true
	}
	for id := range after {
		ids[id] = true
	}

	deltas := make(map[string]int64)
	for id := range ids {
		b, okB := before[id]
		a, okA := after[id]
		switch {
		case !okB && okA:
			deltas[id] = a.allSum
		case okB && !okA:
			deltas[id] = -b.allSum
		default:
			if b.account.Currency != a.account.Currency && (b.allSum != 0 || a.allSum != 0) {
				// Changing currency of a non-zero account is only allowed if opening was edited cleanly;
				// verify receipt recorded the account change.
				deltas[id] = a.allSum - b.allSum
			} else if d := a.allSum - b.allSum; d != 0 {
				deltas[id] = d
			}
		}
	}

	if expect == moneyNone {
		if len(deltas) > 0 {
			return fmt.Errorf("money conservation: non-monetary command %q changed account balances: %v", receipt.Command, deltas)
		}
		return nil
	}

	if expect == moneySameCurrencyTransfer {
		for id, d := range deltas {
			if id != fromAcct && id != toAcct {
				return fmt.Errorf("money conservation: same-currency transfer (%s->%s) unexpectedly changed account %s by %d", fromAcct, toAcct, id, d)
			}
		}
		// Fall through to exact receipt.Changes verification below, plus check transfer legs cancel
		// and non-transfer debit on fromAcct equals -explicitFee (a loan payment transfer may also
		// trigger loans.bookShares interest on toAcct inside the same atomic commit).
	}

	if expect == moneyCrossCurrencyTransfer {
		for id, d := range deltas {
			if id != fromAcct && id != toAcct {
				return fmt.Errorf("money conservation: cross-currency transfer (%s->%s) unexpectedly changed account %s by %d", fromAcct, toAcct, id, d)
			}
		}
	}

	// Recompute the exact per-account delta implied by receipt.Changes on "accounts"
	// (OpeningBalance) and "transactions" (Amount), and verify it equals deltas exactly.
	// Also verify any same-currency transfer legs touched in receipt.Changes cancel out.
	expected := make(map[string]int64)
	nonTransferDelta := make(map[string]int64)
	type txDelta struct {
		group string
		cur   string
		delta int64
	}
	var transferDeltas []txDelta
	// A day before the last month of a loan changes the interest that was booked since. It is no part of
	// the transfer, and what it does to the balance is compared with the receipt like all the rest.
	interest := func(id string) bool { return strings.HasPrefix(id, "loan-interest-") }
	for _, ch := range receipt.Changes {
		switch ch.Table {
		case "accounts":
			var oldA, newA domain.Account
			if len(ch.Before) > 0 {
				if err := json.Unmarshal(ch.Before, &oldA); err != nil {
					return fmt.Errorf("money conservation: decode account before %s: %w", ch.ID, err)
				}
				expected[oldA.ID] -= oldA.OpeningBalance.Amount
			}
			if len(ch.After) > 0 {
				if err := json.Unmarshal(ch.After, &newA); err != nil {
					return fmt.Errorf("money conservation: decode account after %s: %w", ch.ID, err)
				}
				expected[newA.ID] += newA.OpeningBalance.Amount
			}
		case "transactions":
			var oldT, newT domain.Transaction
			if len(ch.Before) > 0 {
				if err := json.Unmarshal(ch.Before, &oldT); err != nil {
					return fmt.Errorf("money conservation: decode txn before %s: %w", ch.ID, err)
				}
				expected[oldT.AccountID] -= oldT.Amount.Amount
				if oldT.TransferGroupID != "" {
					transferDeltas = append(transferDeltas, txDelta{group: oldT.TransferGroupID, cur: oldT.Amount.Currency, delta: -oldT.Amount.Amount})
				} else if !interest(oldT.ID) {
					nonTransferDelta[oldT.AccountID] -= oldT.Amount.Amount
				}
			}
			if len(ch.After) > 0 {
				if err := json.Unmarshal(ch.After, &newT); err != nil {
					return fmt.Errorf("money conservation: decode txn after %s: %w", ch.ID, err)
				}
				expected[newT.AccountID] += newT.Amount.Amount
				if newT.TransferGroupID != "" {
					transferDeltas = append(transferDeltas, txDelta{group: newT.TransferGroupID, cur: newT.Amount.Currency, delta: newT.Amount.Amount})
				} else if !interest(newT.ID) {
					nonTransferDelta[newT.AccountID] += newT.Amount.Amount
				}
			}
		}
	}

	// Clean zero entries in expected.
	for id, v := range expected {
		if v == 0 {
			delete(expected, id)
		}
	}
	if !reflect.DeepEqual(deltas, expected) {
		return fmt.Errorf("money conservation: command %q balance deltas=%v, receipt accounts for %v", receipt.Command, deltas, expected)
	}
	if expect == moneySameCurrencyTransfer && nonTransferDelta[fromAcct] != -explicitFee {
		return fmt.Errorf("money conservation: same-currency transfer (%s->%s) non-transfer delta on source=%d, want %d (explicit fee=%d)",
			fromAcct, toAcct, nonTransferDelta[fromAcct], -explicitFee, explicitFee)
	}

	// Check same-currency transfer groups touched by this command cancel out to 0.
	groupCurs := map[string]map[string]int64{}
	for _, td := range transferDeltas {
		if groupCurs[td.group] == nil {
			groupCurs[td.group] = map[string]int64{}
		}
		groupCurs[td.group][td.cur] += td.delta
	}
	for gid, byCur := range groupCurs {
		if len(byCur) == 1 {
			for cur, sum := range byCur {
				if sum != 0 {
					return fmt.Errorf("money conservation: command %q transfer group %s (%s) net delta=%d, want 0", receipt.Command, gid, cur, sum)
				}
			}
		}
	}
	return nil
}

// checkSaveLoadRoundTrip verifies that exporting the household (both JSON and SQLite) and loading
// it into a fresh App yields the exact same stored dataset and identical page totals.
func checkSaveLoadRoundTrip(ctx context.Context, app *appstate.App, h *apphost.Host, now func() time.Time) error {
	origDump, err := dumpStorage(ctx, app, false)
	if err != nil {
		return fmt.Errorf("save/load: dump original: %w", err)
	}
	origHome, err := h.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		return fmt.Errorf("save/load: original dashboard: %w", err)
	}
	origNW, err := h.NetWorth.Page(ctx, networth.View{Months: 1, Adjustment: corrected})
	if err != nil {
		return fmt.Errorf("save/load: original networth: %w", err)
	}

	// 1. JSON round-trip.
	rawJSON, err := app.ExportJSON()
	if err != nil {
		return fmt.Errorf("save/load: ExportJSON: %w", err)
	}
	jsonApp, err := appstate.New(io.Discard, false)
	if err != nil {
		return fmt.Errorf("save/load: new json app: %w", err)
	}
	jsonApp.SetClock(now)
	if err := jsonApp.ImportJSON(rawJSON); err != nil {
		return fmt.Errorf("save/load: ImportJSON: %w", err)
	}
	jsonHost, err := apphost.New(jsonApp, apphost.Options{Settings: &testSettingsHost{}})
	if err != nil {
		return fmt.Errorf("save/load: new json host: %w", err)
	}
	jsonDump, err := dumpStorage(ctx, jsonApp, false)
	if err != nil {
		return fmt.Errorf("save/load: dump json app: %w", err)
	}
	if diff := diffStorageNormalized(origDump, jsonDump, true); diff != "" {
		return fmt.Errorf("save/load (JSON): loaded household differs from saved:\n%s", diff)
	}
	jsonHome, err := jsonHost.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		return fmt.Errorf("save/load (JSON): loaded dashboard: %w", err)
	}
	if !reflect.DeepEqual(origHome.Spendable, jsonHome.Spendable) {
		return fmt.Errorf("save/load (JSON): Spendable differs: before=%+v after=%+v", origHome.Spendable, jsonHome.Spendable)
	}
	jsonNW, err := jsonHost.NetWorth.Page(ctx, networth.View{Months: 1, Adjustment: corrected})
	if err != nil {
		return fmt.Errorf("save/load (JSON): loaded networth: %w", err)
	}
	if !reflect.DeepEqual(origNW.Net, jsonNW.Net) || !reflect.DeepEqual(origNW.Own.Total, jsonNW.Own.Total) || !reflect.DeepEqual(origNW.Owe.Total, jsonNW.Owe.Total) {
		return fmt.Errorf("save/load (JSON): NetWorth differs: before=(%v,%v,%v) after=(%v,%v,%v)",
			origNW.Net, origNW.Own.Total, origNW.Owe.Total, jsonNW.Net, jsonNW.Own.Total, jsonNW.Owe.Total)
	}

	// 2. SQLite round-trip.
	rawSQL, err := app.ExportSQLite()
	if err != nil {
		return fmt.Errorf("save/load: ExportSQLite: %w", err)
	}
	sqlApp, err := appstate.New(io.Discard, false)
	if err != nil {
		return fmt.Errorf("save/load: new sqlite app: %w", err)
	}
	sqlApp.SetClock(now)
	if err := sqlApp.ImportSQLite(rawSQL); err != nil {
		return fmt.Errorf("save/load: ImportSQLite: %w", err)
	}
	sqlHost, err := apphost.New(sqlApp, apphost.Options{Settings: &testSettingsHost{}})
	if err != nil {
		return fmt.Errorf("save/load: new sqlite host: %w", err)
	}
	sqlDump, err := dumpStorage(ctx, sqlApp, false)
	if err != nil {
		return fmt.Errorf("save/load: dump sqlite app: %w", err)
	}
	if diff := diffStorageNormalized(origDump, sqlDump, true); diff != "" {
		return fmt.Errorf("save/load (SQLite): loaded household differs from saved:\n%s", diff)
	}
	sqlHome, err := sqlHost.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		return fmt.Errorf("save/load (SQLite): loaded dashboard: %w", err)
	}
	if !reflect.DeepEqual(origHome.Spendable, sqlHome.Spendable) {
		return fmt.Errorf("save/load (SQLite): Spendable differs: before=%+v after=%+v", origHome.Spendable, sqlHome.Spendable)
	}
	return nil
}

// diffStorageNormalized compares two storage snapshots by canonicalized JSON per record
// (ignoring insignificant JSON whitespace differences across export/import, while catching
// any dropped/altered record, table, or field). When omitDevice is true (JSON backup round-trip),
// device-local keys excluded by appstate.OfDevice are skipped.
func diffStorageNormalized(a, b storageSnapshot, omitDevice bool) string {
	if bytes.Equal(a.raw, b.raw) {
		return ""
	}
	norm := func(s storageSnapshot) map[string]map[string]string {
		out := make(map[string]map[string]string, len(s.tables))
		for _, td := range s.tables {
			if len(td.records) == 0 {
				continue
			}
			m := make(map[string]string, len(td.records))
			for _, r := range td.records {
				if omitDevice && (td.name == "appkv" || td.name == "settingskv") && appstate.OfDevice(r.ID) {
					continue
				}
				val := canonicalJSON(r.Data)
				// A brand-new empty DB has no settings[app] row until SQLiteStore.Load inserts
				// the zero-value settings struct ({"baseCurrency":""}); both decode identically.
				if td.name == "settings" && r.ID == "app" && val == `{"baseCurrency":""}` {
					continue
				}
				m[r.ID] = val
			}
			if len(m) == 0 {
				continue
			}
			out[td.name] = m
		}
		return out
	}
	na, nb := norm(a), norm(b)
	tableSet := make(map[string]bool)
	var tables []string
	for k := range na {
		tableSet[k] = true
		tables = append(tables, k)
	}
	for k := range nb {
		if !tableSet[k] {
			tables = append(tables, k)
		}
	}
	slices.Sort(tables)
	var diffs []string
	for _, t := range tables {
		ma, mb := na[t], nb[t]
		idSet := make(map[string]bool)
		var ids []string
		for id := range ma {
			idSet[id] = true
			ids = append(ids, id)
		}
		for id := range mb {
			if !idSet[id] {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		for _, id := range ids {
			va, oka := ma[id]
			vb, okb := mb[id]
			switch {
			case oka && !okb:
				diffs = append(diffs, fmt.Sprintf("%s[%s]: missing after load (was %s)", t, id, truncateJSON([]byte(va))))
			case !oka && okb:
				diffs = append(diffs, fmt.Sprintf("%s[%s]: added after load (%s)", t, id, truncateJSON([]byte(vb))))
			case va != vb:
				diffs = append(diffs, fmt.Sprintf("%s[%s]: differs\n  before: %s\n  after:  %s", t, id, truncateJSON([]byte(va)), truncateJSON([]byte(vb))))
			}
			if len(diffs) >= 5 {
				return strings.Join(diffs, "\n") + "\n(...more differences omitted)"
			}
		}
	}
	return strings.Join(diffs, "\n")
}

func canonicalJSON(raw []byte) string {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return string(raw)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(b)
}

// checkMoneyBack reports a payment that is money back and has a category for income, whole or in its split.
func checkMoneyBack(ctx context.Context, k *kernel.Kernel) error {
	_, err := kernel.Query(ctx, k, func(r kernel.Reader) (struct{}, error) {
		list, err := kernel.List(r, kernel.Categories)
		if err != nil {
			return struct{}{}, err
		}
		income := map[string]bool{}
		for _, c := range list {
			income[c.ID] = c.Kind == domain.KindIncome
		}
		payments, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return struct{}{}, err
		}
		for _, t := range payments {
			filed := []string{t.CategoryID}
			for _, line := range t.Splits {
				filed = append(filed, line.CategoryID)
			}
			if t.IsMoneyBack() && slices.ContainsFunc(filed, func(id string) bool { return income[id] }) {
				return struct{}{}, fmt.Errorf("%s is money back under a category for income: %q", t.ID, filed)
			}
		}
		return struct{}{}, nil
	})
	return err
}

// checkCrossPageAgreement verifies that every page that displays the same figure agrees with Home
// and with each other, extending agree_test.go, agree_spendable_test.go, agree_debt_test.go, and
// agree_needs_test.go across arbitrary live states.
func checkCrossPageAgreement(ctx context.Context, h *apphost.Host, today time.Time) error {
	everything := widgetcfg.Config{"count": "200", "rows": "200"}
	allTiles := map[string]widgetcfg.Config{
		dashboard.TileAccounts:  everything,
		dashboard.TileBills:     everything,
		dashboard.TileBreakdown: everything,
		dashboard.TileBudgets:   everything,
		dashboard.TileGoals:     everything,
		dashboard.TileMonth:     nil,
		dashboard.TileRecent:    everything,
		dashboard.TileTasks:     everything,
		dashboard.TileWorth:     nil,
	}

	// Check for whole household, plus the first member if any exist.
	memberIDs := []string{""}
	hhPage, err := h.Household.Page(ctx, household.View{})
	if err != nil {
		return fmt.Errorf("cross-page: Household.Page: %w", err)
	}
	if len(hhPage.People) > 0 {
		memberIDs = append(memberIDs, hhPage.People[0].ID)
	}

	for _, member := range memberIDs {
		home, err := h.Dashboard.Page(ctx, dashboard.View{MemberID: member, Tiles: allTiles})
		if err != nil {
			return fmt.Errorf("cross-page (%q): Dashboard.Page: %w", member, err)
		}
		if len(home.Tiles.Failed) > 0 {
			return fmt.Errorf("cross-page (%q): Dashboard tiles failed: %v", member, home.Tiles.Failed)
		}

		// 1. Accounts vs Home.
		acctPage, err := h.Accounts.Page(ctx, accounts.View{MemberID: member})
		if err != nil {
			return fmt.Errorf("cross-page (%q): Accounts.Page: %w", member, err)
		}
		acctBalances := map[string]money.Money{}
		for _, side := range acctPage.Sides {
			for _, group := range side.Groups {
				for _, row := range group.Rows {
					if row.Amount == nil {
						continue
					}
					bal := *row.Amount
					if side.Kind == accounts.YouOwe {
						bal = bal.Neg()
					}
					acctBalances[row.AccountID] = bal
				}
			}
		}
		if home.Tiles.Accounts != nil {
			if home.Tiles.Accounts.Total != len(acctBalances) {
				return fmt.Errorf("cross-page (%q): account count Home=%d, Accounts=%d", member, home.Tiles.Accounts.Total, len(acctBalances))
			}
			for _, row := range home.Tiles.Accounts.Rows {
				if want, ok := acctBalances[row.ID]; !ok || row.Balance != want {
					return fmt.Errorf("cross-page (%q): account %s balance Home=%v, Accounts=%v (present=%v)", member, row.ID, row.Balance, want, ok)
				}
			}
		}

		// 2. Budgets vs Home.
		budPage, err := h.Budgets.Page(ctx, budgets.View{MemberID: member})
		if err != nil {
			return fmt.Errorf("cross-page (%q): Budgets.Page: %w", member, err)
		}
		budLines := map[string]budgets.Line{}
		for _, line := range budPage.Budgets {
			budLines[line.ID] = line
		}
		if home.Tiles.Budgets != nil && budPage.Pool != nil {
			if err := sameEveryday(home.Tiles.Budgets, budPage.Pool); err != nil {
				return fmt.Errorf("cross-page (%q): %w", member, err)
			}
		}
		if home.Tiles.Budgets != nil && budPage.Pool == nil {
			if home.Tiles.Budgets.Total != len(budLines) {
				return fmt.Errorf("cross-page (%q): budget count Home=%d, Budgets=%d", member, home.Tiles.Budgets.Total, len(budLines))
			}
			for _, row := range home.Tiles.Budgets.Rows {
				line, ok := budLines[row.ID]
				if !ok {
					return fmt.Errorf("cross-page (%q): budget %s on Home missing from Budgets.Page", member, row.ID)
				}
				// Home has room for one figure, so it counts bills paid by transfer in what is spent. Budgets names them apart.
				spent := line.Spent
				if !line.Saving && line.PaidByTransfer.IsPositive() {
					if spent, err = spent.Add(line.PaidByTransfer); err != nil {
						return fmt.Errorf("cross-page (%q): budget %s: %w", member, row.ID, err)
					}
				}
				if row.Spent != spent || row.Limit != line.Limit {
					return fmt.Errorf("cross-page (%q): budget %s Home=(spent %v, limit %v), Budgets=(spent and paid by transfer %v, limit %v)",
						member, row.ID, row.Spent, row.Limit, spent, line.Limit)
				}
				wantState := homeWord(line)
				if string(row.State) != wantState || row.Percent != line.Percent {
					return fmt.Errorf("cross-page (%q): budget %s state Home=(%s %d%%), Budgets=(%s %d%%)",
						member, row.ID, row.State, row.Percent, wantState, line.Percent)
				}
			}
		}

		// 3. Tasks vs Home.
		taskPage, err := h.Tasks.Page(ctx, tasks.View{MemberID: member})
		if err != nil {
			return fmt.Errorf("cross-page (%q): Tasks.Page: %w", member, err)
		}
		if home.Tiles.Tasks != nil {
			if home.Tiles.Tasks.Open != taskPage.Counts.Open || home.Tiles.Tasks.Late != taskPage.Counts.Overdue {
				return fmt.Errorf("cross-page (%q): tasks Home=(open %d, late %d), Tasks=(open %d, overdue %d)",
					member, home.Tiles.Tasks.Open, home.Tiles.Tasks.Late, taskPage.Counts.Open, taskPage.Counts.Overdue)
			}
		}

		if member != "" {
			continue
		}

		// Whole-household cross-page checks below.
		// 4. NetWorth vs Home + Household.
		nwPage, err := h.NetWorth.Page(ctx, networth.View{Months: 1, Adjustment: corrected})
		if err != nil {
			return fmt.Errorf("cross-page: NetWorth.Page: %w", err)
		}
		if nwPage.Empty {
			if home.Tiles.Worth != nil && home.Tiles.Worth.Net.Amount.Amount != 0 {
				return fmt.Errorf("cross-page: empty NetWorth but Home net worth=%+v", home.Tiles.Worth.Net)
			}
			if hhPage.Worth.Amount.Amount != 0 {
				return fmt.Errorf("cross-page: empty NetWorth but Household worth=%+v", hhPage.Worth)
			}
		} else {
			if home.Tiles.Worth != nil {
				if !reflect.DeepEqual(home.Tiles.Worth.Net, nwPage.Net) {
					return fmt.Errorf("cross-page: net worth Home=%+v, NetWorth=%+v", home.Tiles.Worth.Net, nwPage.Net)
				}
				if !reflect.DeepEqual(home.Tiles.Worth.Own, nwPage.Own.Total) {
					return fmt.Errorf("cross-page: owned Home=%+v, NetWorth=%+v", home.Tiles.Worth.Own, nwPage.Own.Total)
				}
				if !reflect.DeepEqual(home.Tiles.Worth.Owe, nwPage.Owe.Total) {
					return fmt.Errorf("cross-page: owed Home=%+v, NetWorth=%+v", home.Tiles.Worth.Owe, nwPage.Owe.Total)
				}
				if home.Spendable.Cash.Amount != nwPage.Reserve.Cash {
					return fmt.Errorf("cross-page: cash Home=%v, NetWorth=%v", home.Spendable.Cash.Amount, nwPage.Reserve.Cash)
				}
			}
			if !reflect.DeepEqual(hhPage.Worth, nwPage.Net) {
				return fmt.Errorf("cross-page: net worth Household=%+v, NetWorth=%+v", hhPage.Worth, nwPage.Net)
			}
		}
		if hhPage.Worth.Complete() && hhPage.Shared.Complete() {
			allComplete := true
			sum := hhPage.Shared.Amount.Amount
			for _, p := range hhPage.People {
				if !p.Worth.Complete() {
					allComplete = false
					break
				}
				sum += p.Worth.Amount.Amount
			}
			if allComplete && sum != hhPage.Worth.Amount.Amount {
				return fmt.Errorf("cross-page: Household people+shared net worth=%d, Household.Worth=%d", sum, hhPage.Worth.Amount.Amount)
			}
		}

		// 5. Reports (this month) vs Home Month & Breakdown.
		repPage, err := h.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: home.Today}})
		if err != nil {
			return fmt.Errorf("cross-page: Reports.Page: %w", err)
		}
		if repPage.Empty {
			if home.Tiles.Month != nil && (home.Tiles.Month.Income.Amount.Amount != 0 || home.Tiles.Month.Spending.Amount.Amount != 0) {
				return fmt.Errorf("cross-page: empty Reports but Home month=(in %+v, out %+v)", home.Tiles.Month.Income, home.Tiles.Month.Spending)
			}
			if home.Tiles.Breakdown != nil && home.Tiles.Breakdown.Total.Amount.Amount != 0 {
				return fmt.Errorf("cross-page: empty Reports but Home breakdown=%+v", home.Tiles.Breakdown.Total)
			}
		} else {
			if home.Tiles.Month != nil {
				if !reflect.DeepEqual(home.Tiles.Month.Income, repPage.In) {
					return fmt.Errorf("cross-page: month income Home=%+v, Reports=%+v", home.Tiles.Month.Income, repPage.In)
				}
				if !reflect.DeepEqual(home.Tiles.Month.Spending, repPage.Out) {
					return fmt.Errorf("cross-page: month spending Home=%+v, Reports=%+v", home.Tiles.Month.Spending, repPage.Out)
				}
			}
			if home.Tiles.Breakdown != nil {
				if !reflect.DeepEqual(home.Tiles.Breakdown.Total, repPage.Out) {
					return fmt.Errorf("cross-page: breakdown total Home=%+v, Reports=%+v", home.Tiles.Breakdown.Total, repPage.Out)
				}
				went := map[string]money.Money{}
				for _, line := range repPage.Went.Lines {
					if line.Kind == reports.NoRate {
						continue
					}
					went[line.Name] = line.Amount
				}
				for _, slice := range home.Tiles.Breakdown.Slices {
					if !slice.Rest {
						if want, ok := went[slice.Name]; !ok || slice.Amount != want {
							return fmt.Errorf("cross-page: breakdown category %q Home=%v, Reports=%v (present=%v)", slice.Name, slice.Amount, want, ok)
						}
					}
				}
			}
		}

		// Transactions says the same of this month as Reports.
		month, err := h.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
		if err != nil {
			return fmt.Errorf("cross-page: Transactions.Page this month: %w", err)
		}
		if !repPage.Empty {
			spent := month.Answer.Spent.Amount.Amount - month.Answer.Back.Amount.Amount
			if month.Answer.In.Amount.Amount != repPage.In.Amount.Amount || spent != repPage.Out.Amount.Amount {
				return fmt.Errorf("cross-page: this month Transactions=(in %v, spent %d), Reports=(in %v, out %v)", month.Answer.In.Amount, spent, repPage.In.Amount, repPage.Out.Amount)
			}
		}

		// 6. Recurring vs Home Bills & Forecast Start.
		var recPage recurring.Page
		var recLoaded bool
		if home.Tiles.Bills != nil {
			recPage, err = h.Recurring.Page(ctx, recurring.View{From: home.Today, To: home.Tiles.Bills.Until})
			if err != nil {
				return fmt.Errorf("cross-page: Recurring.Page: %w", err)
			}
			recLoaded = true
			due, entered := map[string]money.Money{}, map[string]int{}
			addDue := func(d recurring.Due) {
				if d.BillID != "" {
					due[d.BillID+day(d.Day)] = d.Amount
				}
				// One line stands for a bill whose payment is entered for a later day: the payment, on its own
				// day. It names the bill only when the due date is among the days shown.
				if d.State == recurring.Entered && d.ItemID != "" {
					due["recurring:"+d.ItemID+day(d.Day)] = d.Amount
				} else if d.State == recurring.Entered {
					entered[day(d.Day)+d.Amount.Abs().String()]++
				}
			}
			for _, open := range recPage.Agenda.Dues {
				addDue(open)
			}
			for _, stretch := range recPage.Ahead {
				for _, open := range stretch.Dues {
					addDue(open)
				}
			}
			for _, late := range recPage.Overdue {
				addDue(late)
			}
			for _, bill := range home.Tiles.Bills.Rows {
				key := bill.ID + day(bill.Due)
				if same := day(bill.Due) + bill.Amount.Abs().String(); due[key].IsZero() && entered[same] > 0 {
					entered[same]--
					continue
				}
				if want, ok := due[key]; !ok || bill.Amount.Abs() != want.Abs() {
					return fmt.Errorf("cross-page: bill %s on %s Home=%v, Recurring=%v (present=%v)", bill.ID, day(bill.Due), bill.Amount.Abs(), want.Abs(), ok)
				}
			}
			if home.Spendable.State != dashboard.Unknown && !reflect.DeepEqual(recPage.Forecast.Start, home.Spendable.Cash) {
				return fmt.Errorf("cross-page: cash Recurring.Forecast.Start=%+v, Home.Spendable.Cash=%+v", recPage.Forecast.Start, home.Spendable.Cash)
			}
		}

		// 7. Transactions vs Home Recent.
		txPage, err := h.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, Limit: 500})
		if err != nil {
			return fmt.Errorf("cross-page: Transactions.Page: %w", err)
		}
		booked := map[string]money.Money{}
		for _, g := range txPage.Groups {
			for _, row := range g.Rows {
				booked[row.ID] = row.Amount
			}
		}
		for _, row := range home.Tiles.Recent {
			want, ok := booked[row.ID]
			if !ok {
				continue
			}
			got := row.Amount
			if row.Transfer {
				// All-accounts Transactions.Page intentionally displays transfers unsigned.
				got = got.Abs()
			}
			if got != want {
				return fmt.Errorf("cross-page: recent txn %s (transfer=%v) Home=%v, Transactions=%v", row.ID, row.Transfer, row.Amount, want)
			}
		}

		// 8. Goals vs Home + Allocate + Assistant.
		goalPage, err := h.Goals.Page(ctx, goals.View{Finished: true})
		if err != nil {
			return fmt.Errorf("cross-page: Goals.Page: %w", err)
		}
		goalRows := map[string]goals.Row{}
		for _, g := range goalPage.Groups {
			for _, row := range g.Rows {
				goalRows[row.ID] = row
			}
		}
		if home.Tiles.Goals != nil {
			for _, row := range home.Tiles.Goals.Rows {
				gr, ok := goalRows[row.ID]
				if !ok {
					return fmt.Errorf("cross-page: goal %s on Home missing from Goals.Page", row.ID)
				}
				if gr.Have != nil && gr.Target != nil {
					if row.Saved != *gr.Have || row.Target != *gr.Target || row.Percent != gr.Percent {
						return fmt.Errorf("cross-page: goal %s Home=(%v/%v %d%%), Goals=(%v/%v %d%%)",
							row.ID, row.Saved, row.Target, row.Percent, *gr.Have, *gr.Target, gr.Percent)
					}
				}
			}
		}

		// Spendable agreement: Home vs Goals vs Allocate vs Assistant.
		spend := home.Spendable
		allocPlan, err := h.Allocation.Plan(ctx, allocation.Ask{})
		if err != nil {
			return fmt.Errorf("cross-page: Allocation.Plan: %w", err)
		}
		if o := goalPage.Opening; o != nil && slices.Contains([]goals.Case{goals.Open, goals.Partly, goals.Lacking, goals.Done}, o.Case) {
			wantSpendable := max(spend.Left.Amount.Amount, 0)
			if o.Spendable.Amount != wantSpendable {
				return fmt.Errorf("cross-page: spendable Home=%v, Goals.Opening=%v (state=%s)", spend.Left.Amount, o.Spendable, spend.State)
			}
		}
		if spend.State != dashboard.Unknown {
			if kind, short := missingFor[spend.State]; short {
				if allocPlan.Short == nil || *allocPlan.Short != (allocation.Short{Kind: kind, Amount: spend.Lacking}) || !allocPlan.Spendable.IsZero() || !allocPlan.Available.IsZero() {
					return fmt.Errorf("cross-page: spendable Home=(%s lacking %v), Allocate=(short=%+v spendable=%v available=%v)",
						spend.State, spend.Lacking, allocPlan.Short, allocPlan.Spendable, allocPlan.Available)
				}
			} else if allocPlan.Short != nil || allocPlan.Spendable != spend.Left.Amount {
				return fmt.Errorf("cross-page: spendable Home=(%s left %v), Allocate=(short=%+v spendable=%v)",
					spend.State, spend.Left.Amount, allocPlan.Short, allocPlan.Spendable)
			}
			// Assistant agreement on "what can we spend".
			said, err := h.Assistant.Answer(ctx, "what can we spend")
			if err != nil {
				return fmt.Errorf("cross-page: Assistant.Answer: %w", err)
			}
			if len(said) > 0 {
				says := said[0]
				if says.Kind == assistant.SaySpendable && says.Amount != spend.Left.Amount {
					return fmt.Errorf("cross-page: Assistant SaySpendable=%v, Home=%v (state=%s)", says.Amount, spend.Left.Amount, spend.State)
				}
				if says.Kind == assistant.SayShort && says.Amount != spend.Lacking {
					return fmt.Errorf("cross-page: Assistant SayShort=%v, Home lacking=%v (state=%s)", says.Amount, spend.Lacking, spend.State)
				}
			}
		}

		// 9. Debt vs Accounts + debt-linked Goals.
		debtPage, err := h.Debt.Page(ctx, debt.View{})
		if err != nil {
			return fmt.Errorf("cross-page: Debt.Page: %w", err)
		}
		for _, gr := range goalRows {
			if gr.Pays != nil && gr.Pays.AccountID != "" {
				det, err := h.Debt.Detail(ctx, gr.Pays.AccountID, debt.View{})
				if err != nil {
					return fmt.Errorf("cross-page: Debt.Detail(%s): %w", gr.Pays.AccountID, err)
				}
				if det.Owed != nil && *det.Owed != gr.Pays.Owed {
					return fmt.Errorf("cross-page: debt-linked goal %s (%s): Goals.Pays.Owed=%v, Debt.Detail.Owed=%v",
						gr.ID, gr.Pays.AccountID, gr.Pays.Owed, *det.Owed)
				}
			}
		}
		_ = debtPage

		// 10. Planning vs Recurring/Home Cash (Planning.Cash.Start = Forecast.Start - Forecast.Overdrawn).
		cashPlan, err := h.Planning.Cash(ctx, 60)
		if err != nil {
			return fmt.Errorf("cross-page: Planning.Cash: %w", err)
		}
		if cashPlan.State != planning.CashNoAccount && recLoaded {
			netStart, err := recPage.Forecast.Start.Amount.Sub(recPage.Forecast.Overdrawn.Amount)
			if err != nil {
				return fmt.Errorf("cross-page: subtract overdrawn: %w", err)
			}
			if cashPlan.Start.Amount != netStart {
				return fmt.Errorf("cross-page: cash Planning.Cash.Start=%v, Recurring(Start %v - Overdrawn %v = %v)",
					cashPlan.Start.Amount, recPage.Forecast.Start.Amount, recPage.Forecast.Overdrawn.Amount, netStart)
			}
		}
		if _, err := h.Planning.Purchase(ctx, planning.PurchaseTry{}); err != nil {
			return fmt.Errorf("cross-page: Planning.Purchase: %w", err)
		}

		// 11. Read-smoke all remaining areas to catch panics or broken queries.
		if err := smokeOtherPages(ctx, h); err != nil {
			return err
		}
	}
	return nil
}

func smokeOtherPages(ctx context.Context, h *apphost.Host) error {
	var errs []error
	if _, err := h.Categories.Page(ctx, categories.View{}); err != nil {
		errs = append(errs, fmt.Errorf("Categories.Page: %w", err))
	}
	if _, err := h.Events.Page(ctx); err != nil {
		errs = append(errs, fmt.Errorf("Events.Page: %w", err))
	}
	if _, err := h.Rules.Page(ctx, rules.View{}); err != nil {
		errs = append(errs, fmt.Errorf("Rules.Page: %w", err))
	}
	if _, err := h.Workflows.Page(ctx); err != nil {
		errs = append(errs, fmt.Errorf("Workflows.Page: %w", err))
	}
	if _, err := h.Investments.Page(ctx, investments.View{}); err != nil {
		errs = append(errs, fmt.Errorf("Investments.Page: %w", err))
	}
	if _, err := h.Loans.Page(ctx, loans.View{}); err != nil {
		errs = append(errs, fmt.Errorf("Loans.Page: %w", err))
	}
	if _, err := h.Duplicates.Page(ctx, duplicates.View{}); err != nil {
		errs = append(errs, fmt.Errorf("Duplicates.Page: %w", err))
	}
	if _, err := h.Settings.Page(ctx); err != nil {
		errs = append(errs, fmt.Errorf("Settings.Page: %w", err))
	}
	if _, err := h.Settings.Currencies(ctx); err != nil {
		errs = append(errs, fmt.Errorf("Settings.Currencies: %w", err))
	}
	if _, err := h.Setup.Page(ctx, setup.View{}); err != nil {
		errs = append(errs, fmt.Errorf("Setup.Page: %w", err))
	}
	if _, err := h.Health.Page(ctx); err != nil {
		errs = append(errs, fmt.Errorf("Health.Page: %w", err))
	}
	if _, err := h.FixPlan.Page(ctx); err != nil {
		errs = append(errs, fmt.Errorf("FixPlan.Page: %w", err))
	}
	if _, err := h.Credit.Page(ctx, credit.View{}); err != nil {
		errs = append(errs, fmt.Errorf("Credit.Page: %w", err))
	}
	if _, err := h.Activity.Page(ctx, activity.View{}); err != nil {
		errs = append(errs, fmt.Errorf("Activity.Page: %w", err))
	}
	if _, err := h.Notifications.Page(ctx, notifications.Lens{}); err != nil {
		errs = append(errs, fmt.Errorf("Notifications.Page: %w", err))
	}
	return errors.Join(errs...)
}

// clampMinor keeps generated money amounts safely away from int64 overflow while still exercising
// small, medium, and large sums across 0-, 2-, and 3-decimal currencies.
func clampMinor(v int64) int64 {
	const limit = math.MaxInt32 / 4
	if v > limit {
		return limit
	}
	if v < -limit {
		return -limit
	}
	return v
}

// homeStates are Home's words for the standings of a budget for spending that Budgets lists under "needs a look".
var homeStates = map[budgets.Standing]string{
	budgets.OverLimit: "over", budgets.ShortForBills: "near", budgets.HeadingOver: "near", budgets.NearlyUsed: "near",
}

// homeWord is what Home calls the standing of a line.
func homeWord(line budgets.Line) string {
	if line.Saving || line.Standing == budgets.Unknown {
		return cmp.Or(map[budgets.State]string{budgets.OnTrack: "ok"}[line.State], string(line.State))
	}
	return cmp.Or(homeStates[line.Standing], "ok")
}

// sameEveryday holds what Home says with the flex method against Budgets: the everyday amount is the only budget.
func sameEveryday(home *dashboard.Budgets, pool *budgets.Pool) error {
	want := 0
	if pool.NoRate != "" || pool.Target.IsPositive() {
		want = 1
	}
	if !home.Everyday || home.Total != want {
		return fmt.Errorf("with flex Home counts %d budgets (everyday %v), want %d for %+v", home.Total, home.Everyday, want, pool)
	}
	for _, row := range home.Rows {
		if row.ID != budgets.EverydayID || row.Spent != pool.Spent || row.Limit != pool.Target || row.Percent != pool.Percent ||
			string(row.State) != cmp.Or(homeStates[pool.Standing], "ok") {
			return fmt.Errorf("everyday amount Home=%+v, Budgets=%+v", row, pool)
		}
	}
	return nil
}
