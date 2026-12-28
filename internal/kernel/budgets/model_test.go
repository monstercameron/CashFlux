// SPDX-License-Identifier: MIT

package budgets_test

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/monthclose"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncengine/synctest"
)

// These tests wire Slice 2's PaidByTransfer/Accounts follow-ups and walk
// formal/budgets/Budgets.tla alongside internal/kernel/budgets and
// internal/monthclose across one and two devices. They verify all 15
// specification invariants and all 14 single-guard broken configurations:
//   - CheckPaidByTransfer        (Budgets.no-paid-by-transfer.broken.cfg)
//   - CheckRequired              (Budgets.no-bills-holdback.broken.cfg)
//   - CheckPositiveFloor         (Budgets.no-positive-floor.broken.cfg)
//   - CheckBalancedMove          (Budgets.unbalanced-move.broken.cfg)
//   - CheckStamp                 (Budgets.no-stamp-check.broken.cfg)
//   - CheckRolloverNoStack       (Budgets.rollover-stacks.broken.cfg)
//   - CheckRolloverOnlyTopups    (Budgets.rollover-copies-moves.broken.cfg)
//   - CheckUndoGuard             (Budgets.no-undo-check.broken.cfg)
//   - CheckAtomicSync            (Budgets.per-budget-sync.broken.cfg)
//   - CheckCarryPaidByTransfer   (Budgets.carry-keeps-transfer-paid.broken.cfg)
//   - CheckCarrySkipSaving       (Budgets.carry-includes-saving.broken.cfg)
//   - CheckCarrySkipTracking     (Budgets.carry-includes-tracking.broken.cfg)
//   - CheckCarryNoUnfundedTopups (Budgets.carry-includes-unfunded-topups.broken.cfg)
//   - CheckCarryNetsOver         (Budgets.carry-forgets-over.broken.cfg)

// TestWholePerDayAndPaceRespectPaidByTransfer verifies the whole.go Slice 2
// follow-up: Whole.PerDay subtracts PaidByTransfer, Whole pace includes
// PaidByTransfer in scheduledRecurring, and Whole.RunsOut counts PaidByTransfer
// as already paid rather than spreading it across remaining days.
func TestWholePerDayAndPaceRespectPaidByTransfer(t *testing.T) {
	dec := budgets.View{
		From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
	}
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		domain.Category{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "car-m", Name: "Marcus Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "car-p", Name: "Priya Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
		domain.Recurring{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan", Autopost: true},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-cm-out", AccountID: "chk", TransferAccountID: "car-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cm-in", AccountID: "car-m", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cp-out", AccountID: "chk", TransferAccountID: "car-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-cp-in", AccountID: "car-p", TransferAccountID: "chk", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(48000), Source: domain.TxnSourceRecurring},
	)
	billsPaid(t, f)

	page, err := api.Page(t.Context(), dec)
	if err != nil {
		t.Fatal(err)
	}
	if page.Whole == nil {
		t.Fatal("expected non-nil Whole on current month")
	}
	w := *page.Whole
	if w.Bills.Amount != usd(0) {
		t.Errorf("Whole.Bills = %v, want $0", w.Bills.Amount)
	}
	// $1,300 limit - $1,100 PaidByTransfer = $200 genuinely free across 6 remaining days (Dec 26..31).
	if want := usd(20000 / 6); w.PerDay != want {
		t.Errorf("Whole.PerDay = %v, want %v (must deduct PaidByTransfer)", w.PerDay, want)
	}
	if !w.Lasts || w.EndsWith != usd(20000) {
		t.Errorf("Whole pace = lasts:%v endsWith:%v, want lasts:true endsWith:$200 (PaidByTransfer must count in projected spend)", w.Lasts, w.EndsWith)
	}

	// Add an unpaid $300 recurring bill due Dec 28 plus a smoothed annual bill:
	// $1,100 paid by transfer + $300 due = $1,400 > $1,300 -> Lasts=false, PerDay=$0, RunsOut=Dec 28.
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-ins", Label: "Auto insurance", Amount: usd(-30000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 28, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-transport"},
		domain.Recurring{ID: "rec-reg", Label: "Registration", Amount: usd(-12000), Cadence: domain.CadenceYearly, NextDue: time.Date(2027, time.June, 1, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-transport", SmoothIntoBudgets: true},
	)
	page, err = api.Page(t.Context(), dec)
	if err != nil {
		t.Fatal(err)
	}
	w = *page.Whole
	if w.Lasts || w.EndsWith != usd(-11000) || w.PerDay != usd(0) {
		t.Errorf("Whole with extra $300 bill + $10 smoothed = lasts:%v endsWith:%v perDay:%v, want false/-$110/$0", w.Lasts, w.EndsWith, w.PerDay)
	}
	wantRunsOut := time.Date(2026, time.December, 28, 0, 0, 0, 0, time.UTC)
	if !w.RunsOut.Equal(wantRunsOut) {
		t.Errorf("Whole.RunsOut = %v, want %v", w.RunsOut, wantRunsOut)
	}
}

// TestSavingsTransferNamedCarPaymentDoesNotClearBill verifies the calendar.go
// and whole.go Slice 2 follow-ups: because ViewInput.Accounts is populated and
// whole.go uses CommittedWithAccounts, a transfer to a non-liability Savings
// account with the exact bill label "Car payment (Marcus)" does NOT clear the bill.
func TestSavingsTransferNamedCarPaymentDoesNotClearBill(t *testing.T) {
	dec := budgets.View{
		From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
	}
	_, api := seedCarPaymentHousehold(t, []domain.Transaction{
		{ID: "tx-sav-out", AccountID: "chk", TransferAccountID: "sav", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000)},
		{ID: "tx-sav-in", AccountID: "sav", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000)},
	})
	page, err := api.Page(t.Context(), dec)
	if err != nil {
		t.Fatal(err)
	}
	var transport budgets.Line
	for _, l := range page.Budgets {
		if l.ID == "bud-transport" {
			transport = l
		}
	}
	if transport.BillsDue.Amount != usd(110000) || len(transport.Bills) != 2 || transport.Free != usd(20000) {
		t.Fatalf("savings transfer named 'Car payment (Marcus)' cleared bill: BillsDue=%v Free=%v Bills=%+v",
			transport.BillsDue.Amount, transport.Free, transport.Bills)
	}
	if page.Whole == nil || page.Whole.Bills.Amount != usd(110000) {
		t.Fatalf("Whole.Bills = %+v, want $1,100 (savings transfer must not clear Whole bills)", page.Whole)
	}
}

// TestCoverForGoodRebuildsLimitHistoryAndProtectsBaseFloor verifies the two
// covers.go fixes: (1) ForGood covers compare against the viewed period's base
// (not standing Limit) so future LimitHistory overrides are cleanly replaced;
// (2) ForGood covers clamp source room to standing base - 1 and report
// ProblemSourceShort (never ProblemNextShort).
func TestCoverForGoodRebuildsLimitHistoryAndProtectsBaseFloor(t *testing.T) {
	t.Run("ForGood replaces future limit history even when new March limit equals old May standing limit", func(t *testing.T) {
		f, api := household(t)
		// Groceries starts at $400 in March; set April=$300 and May=$500 (so standing Limit is $500).
		for _, step := range []struct {
			month time.Month
			amt   int64
		}{{time.April, 30000}, {time.May, 50000}} {
			cur := form(t, api, "groceries-budget", date(step.month, 1))
			cur.Amount = usd(step.amt)
			if _, err := api.Edit(t.Context(), budgets.Edit{Draft: cur.Draft, Stamp: cur.Stamp}); err != nil {
				t.Fatal(err)
			}
		}
		// Give Fun enough room ($200) and move $100 from Fun to Groceries ForGood in March.
		funForm := form(t, api, "fun-budget", date(time.March, 1))
		funForm.Amount = usd(20000)
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: funForm.Draft, Stamp: funForm.Stamp}); err != nil {
			t.Fatal(err)
		}
		grocStamp := form(t, api, "groceries-budget", date(time.March, 1)).Stamp
		if _, err := api.Cover(t.Context(), budgets.Cover{
			Day:     date(time.March, 18),
			ForGood: true,
			Moves:   []budgets.Move{{ToID: "groceries-budget", Stamp: grocStamp, From: map[string]money.Money{"fun-budget": usd(10000)}}},
		}); err != nil {
			t.Fatal(err)
		}
		// Groceries is now $500 from March onwards, so April must be $500 (not stale $300).
		if got := amount(t, api, "groceries-budget", time.April); got != 50000 {
			t.Fatalf("April groceries limit = %d, want 50000 (LimitFrom skipped when new limit equaled standing limit)", got)
		}
		// Untouched dining budget stays at its original $200.
		if got := amount(t, api, "dining-budget", time.March); got != 20000 {
			t.Fatalf("March dining limit = %d, want 20000", got)
		}
		_ = f
	})

	t.Run("ForGood with one-time boost rejects draining standing base below 1 cent with ProblemSourceShort", func(t *testing.T) {
		f, api := household(t)
		funForm := form(t, api, "fun-budget", date(time.March, 18))
		if _, err := api.Raise(t.Context(), budgets.Raise{ID: "fun-budget", Stamp: funForm.Stamp, Day: date(time.March, 18), Amount: usd(5000)}); err != nil {
			t.Fatal(err)
		}
		// Fun has standing base $100 + one-time boost $50 = $150 effective ($149.99 free this month),
		// but permanent cover can move at most $99.99 so standing base stays >= 1 cent.
		before := f.Store.Dump()
		diningStamp := form(t, api, "dining-budget", date(time.March, 18)).Stamp
		_, err := api.Cover(t.Context(), budgets.Cover{
			Day:     date(time.March, 18),
			ForGood: true,
			Moves:   []budgets.Move{{ToID: "dining-budget", Stamp: diningStamp, From: map[string]money.Money{"fun-budget": usd(12000)}}},
		})
		if !slices.Equal(codes(err), []string{budgets.ProblemSourceShort}) {
			t.Fatalf("got %v, want %s", err, budgets.ProblemSourceShort)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatal("refused ForGood cover mutated store")
		}
	})

	t.Run("ForGood canceling moves preserve standing base without drifting LimitHistory", func(t *testing.T) {
		f, api := household(t)
		st := stamps(t, api)
		// Move $10 from Fun to Groceries, then $10 back from Groceries to Fun in one ForGood cover.
		if _, err := api.Cover(t.Context(), budgets.Cover{
			Day:     date(time.March, 18),
			ForGood: true,
			Moves: []budgets.Move{
				{ToID: "groceries-budget", Stamp: st["groceries-budget"], From: map[string]money.Money{"fun-budget": usd(1000)}},
				{ToID: "fun-budget", Stamp: st["fun-budget"], From: map[string]money.Money{"groceries-budget": usd(1000)}},
			},
		}); err != nil {
			t.Fatal(err)
		}
		if got := amount(t, api, "groceries-budget", time.March); got != 40000 {
			t.Fatalf("March groceries limit = %d, want 40000", got)
		}
		if got := amount(t, api, "fun-budget", time.March); got != 10000 {
			t.Fatalf("March fun limit = %d, want 10000", got)
		}
		_ = f
	})

	t.Run("Cover rejects source budget with unrated transaction using ProblemUnavailable", func(t *testing.T) {
		f, api := household(t)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "zloty", Name: "Zloty", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "PLN"})
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID: "tx-pln", AccountID: "zloty", CategoryID: "fun",
			Date: date(time.March, 5), Amount: money.New(-500, "PLN"),
		})
		st := stamps(t, api)
		_, err := api.Cover(t.Context(), budgets.Cover{
			Day:   date(time.March, 18),
			Moves: []budgets.Move{{ToID: "dining-budget", Stamp: st["dining-budget"], From: map[string]money.Money{"fun-budget": usd(100)}}},
		})
		if !slices.Equal(codes(err), []string{budgets.ProblemUnavailable}) {
			t.Fatalf("got %v, want %s", err, budgets.ProblemUnavailable)
		}
	})
}

// ============================================================================
// Model-walking tests tying formal/budgets/Budgets.tla to internal/kernel/budgets
// and internal/monthclose.
// ============================================================================

const (
	modelBudgetA = "a" // Transport: base $4 (400), PaidByTransfer $2 (200), Required $0
	modelBudgetB = "b" // Utilities: base $3 (300) + top-up $1 (100) = $4 (400), Required $2 (200)
	modelBudgetC = "c" // Dining:    base $2 (200), PaidByTransfer $0, Required $0
)

var (
	modelBudgetIDs      = []string{modelBudgetA, modelBudgetB, modelBudgetC}
	modelBaseLimit      = map[string]int64{modelBudgetA: 400, modelBudgetB: 300, modelBudgetC: 200}
	modelInitTopup      = map[string]int64{modelBudgetA: 0, modelBudgetB: 100, modelBudgetC: 0}
	modelRequired       = map[string]int64{modelBudgetA: 0, modelBudgetB: 200, modelBudgetC: 0}
	modelPaidByTransfer = map[string]int64{modelBudgetA: 200, modelBudgetB: 0, modelBudgetC: 0}
	modelInitTotal      = int64(1000)
	modelMonth0         = time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	modelMonth1         = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	modelToday          = time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC)
)

type budgetDevice struct {
	*kerneltest.Fixture
	api        budgets.API
	appliedSeq int
	pending    []syncengine.RecordChange
	conflict   bool
	colliding  []syncengine.RecordKey
}

type budgetSyncServer struct {
	snapshot []byte
	batches  []syncengine.ChangeBatch
}

func newBudgetSyncServer(t *testing.T, seed *budgetDevice) *budgetSyncServer {
	t.Helper()
	return &budgetSyncServer{snapshot: exportBudgetDevice(t, seed)}
}

func exportBudgetDevice(t *testing.T, d *budgetDevice) []byte {
	t.Helper()
	tables := map[string]map[string]json.RawMessage{}
	for table, rows := range d.Store.Dump() {
		m := make(map[string]json.RawMessage, len(rows))
		for id, raw := range rows {
			m[id] = json.RawMessage(raw)
		}
		tables[table] = m
	}
	if hist := kerneltest.All(t, d.Fixture, kernel.History); len(hist) > 0 {
		m := make(map[string]json.RawMessage, len(hist))
		for _, e := range hist {
			raw, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			m[e.ID] = raw
		}
		tables[kernel.History.Table()] = m
	}
	raw, err := synctest.ExportTables(tables)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func loadBudgetDevice(t *testing.T, d *budgetDevice, raw []byte) {
	t.Helper()
	next, err := synctest.ImportTables(raw)
	if err != nil {
		t.Fatal(err)
	}
	for table, rows := range d.Store.Dump() {
		for id := range rows {
			if _, ok := next[table][id]; !ok {
				d.Store.Write(t, table, id, nil)
			}
		}
	}
	for _, e := range kerneltest.All(t, d.Fixture, kernel.History) {
		if _, ok := next[kernel.History.Table()][e.ID]; !ok {
			d.Store.Write(t, kernel.History.Table(), e.ID, nil)
		}
	}
	for table, rows := range next {
		for id, data := range rows {
			d.Store.Write(t, table, id, data)
		}
	}
}

func (d *budgetDevice) noteReceipt(rec kernel.Receipt) {
	for _, c := range rec.Changes {
		d.pending = append(d.pending, syncengine.RecordChange{
			Table: c.Table, ID: c.ID, Before: c.Before, After: c.After,
		})
	}
	if rec.EntryID != "" {
		if entry, err := kernel.Query(context.Background(), d.Kernel, func(r kernel.Reader) (json.RawMessage, error) {
			e, ok, err := kernel.Get(r, kernel.History, rec.EntryID)
			if err != nil || !ok {
				return nil, err
			}
			return json.Marshal(e)
		}); err == nil && len(entry) > 0 {
			d.pending = append(d.pending, syncengine.RecordChange{
				Table: kernel.History.Table(), ID: rec.EntryID, After: entry,
			})
		}
	}
}

// syncBudgetWithServer runs syncengine.ReconcileBatches against the shared server log.
// Clean disjoint updates auto-merge and push; overlapping edits pause the device in conflict.
func syncBudgetWithServer(t *testing.T, d *budgetDevice, srv *budgetSyncServer) (conflicted bool) {
	t.Helper()
	if d.conflict {
		return true
	}
	remote := srv.batches[d.appliedSeq:]
	if len(remote) == 0 && len(d.pending) == 0 {
		return false
	}
	rec := syncengine.ReconcileBatches(d.pending, false, remote)
	if rec.HasConflict {
		d.conflict = true
		d.colliding = rec.CollidingKeys
		return true
	}
	if len(remote) > 0 {
		if len(d.pending) == 0 {
			loadBudgetDevice(t, d, srv.snapshot)
		} else {
			merged, _, err := syncengine.MergeDatasets(exportBudgetDevice(t, d), srv.snapshot, d.pending, nil, syncengine.PreferLocal)
			if err != nil {
				t.Fatal(err)
			}
			loadBudgetDevice(t, d, merged)
		}
	}
	if len(d.pending) > 0 {
		srv.batches = append(srv.batches, syncengine.ChangeBatch{
			Kind:    syncengine.BatchKindRecords,
			Changes: slices.Clone(d.pending),
		})
		srv.snapshot = exportBudgetDevice(t, d)
		d.pending = nil
	}
	d.appliedSeq = len(srv.batches)
	return false
}

// resolveBudgetConflict settles a paused conflict via the real resolution path:
// "here" (keep local), "server" (use server), "combine_local", or "combine_server"
// (syncengine.MergeDatasets with keepWhole).
func resolveBudgetConflict(t *testing.T, d *budgetDevice, srv *budgetSyncServer, choice string) {
	t.Helper()
	if !d.conflict {
		return
	}
	var resolved []byte
	var err error
	publishes := true
	switch choice {
	case "here":
		resolved = exportBudgetDevice(t, d)
	case "server":
		resolved = srv.snapshot
		publishes = false
	case "combine_local":
		resolved, _, err = syncengine.MergeDatasets(exportBudgetDevice(t, d), srv.snapshot, d.pending, d.colliding, syncengine.PreferLocal)
	case "combine_server":
		resolved, _, err = syncengine.MergeDatasets(exportBudgetDevice(t, d), srv.snapshot, d.pending, d.colliding, syncengine.PreferServer)
	default:
		t.Fatalf("unknown conflict choice %q", choice)
	}
	if err != nil {
		t.Fatal(err)
	}
	loadBudgetDevice(t, d, resolved)
	d.pending = nil
	d.conflict = false
	d.colliding = nil
	if publishes {
		srv.batches = append(srv.batches, syncengine.ChangeBatch{
			Kind:         syncengine.BatchKindSnapshot,
			SnapshotJSON: resolved,
		})
		srv.snapshot = resolved
	}
	d.appliedSeq = len(srv.batches)
}

func openBudgetModelDevice(t *testing.T) *budgetDevice {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(modelToday)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-a", Name: "Transport", Kind: domain.KindExpense},
		domain.Category{ID: "cat-b", Name: "Utilities", Kind: domain.KindExpense},
		domain.Category{ID: "cat-c", Name: "Dining", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "loan-a", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: budgets.Shared},
	)
	bB, err := domain.Budget{
		ID: modelBudgetB, Name: "Utilities", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		CategoryID: "cat-b", Period: domain.PeriodMonthly, Limit: usd(modelBaseLimit[modelBudgetB]),
		EffectiveFrom: modelMonth0, RolloverStart: modelMonth0,
		LimitHistory: map[string]int64{"2026-12-01": modelBaseLimit[modelBudgetB]},
	}.WithPeriodBoostChecked(modelMonth0, modelInitTopup[modelBudgetB])
	if err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{
			ID: modelBudgetA, Name: "Transport", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			CategoryID: "cat-a", Period: domain.PeriodMonthly, Limit: usd(modelBaseLimit[modelBudgetA]),
			EffectiveFrom: modelMonth0, RolloverStart: modelMonth0,
			LimitHistory: map[string]int64{"2026-12-01": modelBaseLimit[modelBudgetA]},
		},
		bB,
		domain.Budget{
			ID: modelBudgetC, Name: "Dining", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
			CategoryID: "cat-c", Period: domain.PeriodMonthly, Limit: usd(modelBaseLimit[modelBudgetC]),
			EffectiveFrom: modelMonth0, RolloverStart: modelMonth0,
			LimitHistory: map[string]int64{"2026-12-01": modelBaseLimit[modelBudgetC]},
		},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rec-a", Label: "Car payment", Amount: usd(-modelPaidByTransfer[modelBudgetA]), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-a", Autopost: true},
		domain.Recurring{ID: "rec-b", Label: "Electric bill", Amount: usd(-modelRequired[modelBudgetB]), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-b"},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-a-out", AccountID: "chk", TransferAccountID: "loan-a", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-modelPaidByTransfer[modelBudgetA]), Source: domain.TxnSourceRecurring},
		domain.Transaction{ID: "tx-a-in", AccountID: "loan-a", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(modelPaidByTransfer[modelBudgetA]), Source: domain.TxnSourceRecurring},
	)
	billsPaid(t, f)
	return &budgetDevice{Fixture: f, api: api}
}

func (d *budgetDevice) stamps(t *testing.T) map[string]kernel.Stamp {
	t.Helper()
	forms, err := d.api.Forms(t.Context(), modelToday)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]kernel.Stamp, len(forms))
	for _, f := range forms {
		out[f.ID] = f.Stamp
	}
	return out
}

func (d *budgetDevice) month0Page(t *testing.T) budgets.Page {
	t.Helper()
	p, err := d.api.Page(t.Context(), budgets.View{
		From: modelMonth0,
		To:   time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (d *budgetDevice) byID(t *testing.T) map[string]domain.Budget {
	t.Helper()
	out := make(map[string]domain.Budget, 3)
	for _, b := range kerneltest.All(t, d.Fixture, kernel.Budgets) {
		out[b.ID] = b
	}
	return out
}

// assertDeviceInvariants checks all Budgets.tla safety invariants and Slice 2's
// meter partition + monthclose.Build invariants against the real kernel store.
func assertDeviceInvariants(t *testing.T, label string, dev *budgetDevice) {
	t.Helper()
	p := dev.month0Page(t)
	byID := dev.byID(t)
	month1Key := modelMonth1.Format(time.DateOnly)
	var totalLimit int64
	statuses := make([]budgeting.Status, 0, len(p.Budgets))
	for _, l := range p.Budgets {
		id := l.ID
		totalLimit += l.Limit.Amount
		// PositiveLimits: every budget keeps limit >= 1 cent.
		if l.Limit.Amount < 1 {
			t.Fatalf("%s: PositiveLimits violated on %s: limit=%d", label, id, l.Limit.Amount)
		}
		// PaidByTransferProtected: Remaining >= PaidByTransfer.
		pbt := modelPaidByTransfer[id]
		if l.Left.Amount < pbt {
			t.Fatalf("%s: PaidByTransferProtected violated on %s: left=%d < pbt=%d", label, id, l.Left.Amount, pbt)
		}
		// BillsProtected: Required > 0 => Remaining - PaidByTransfer >= Required.
		req := modelRequired[id]
		if req > 0 && l.Left.Amount-pbt < req {
			t.Fatalf("%s: BillsProtected violated on %s: left-pbt=%d < req=%d", label, id, l.Left.Amount-pbt, req)
		}
		// PartitionReconciles: Committed + PaidByTransfer + Free == Remaining and Spent + ... == Limit.
		com, freeMeter, freeSigned, err := budgeting.PartitionCommitted(l.Left.Amount, req, pbt)
		if err != nil {
			t.Fatalf("%s: PartitionCommitted(%s): %v", label, id, err)
		}
		if com+pbt+freeMeter != l.Left.Amount || l.Spent.Amount+com+pbt+freeMeter != l.Limit.Amount {
			t.Fatalf("%s: PartitionReconciles violated on %s: limit=%d spent=%d left=%d com=%d pbt=%d free=%d",
				label, id, l.Limit.Amount, l.Spent.Amount, l.Left.Amount, com, pbt, freeMeter)
		}
		if l.Free.Amount != freeSigned {
			t.Fatalf("%s: kernel Line.Free(%s)=%d != PartitionCommitted freeSigned=%d", label, id, l.Free.Amount, freeSigned)
		}
		// RolloverExact / RolloverNoStack / RolloverNoMoves on month 1.
		b := byID[id]
		m1Top := b.PeriodTopups[month1Key]
		m1Boost := b.PeriodBoost(modelMonth1)
		if m1Top != m1Boost {
			t.Fatalf("%s: month 1 boost mismatch on %s: topup=%d boost=%d", label, id, m1Top, m1Boost)
		}
		if m1Top != 0 && m1Top != modelInitTopup[id] {
			t.Fatalf("%s: RolloverExact violated on %s: month1 topup=%d, want 0 or %d", label, id, m1Top, modelInitTopup[id])
		}
		statuses = append(statuses, budgeting.Status{
			Budget:             b,
			Limit:              l.Limit,
			Spent:              l.Spent,
			Remaining:          l.Left,
			Committed:          budgeting.CommittedResult{Required: money.New(req, "USD"), PaidByTransfer: money.New(pbt, "USD"), Committed: money.New(com, "USD"), Free: money.New(freeMeter, "USD")},
			FreeAfterCommitted: l.Free,
		})
	}
	// TotalConserved: household month-0 total limit stays exact.
	if totalLimit != modelInitTotal {
		t.Fatalf("%s: TotalConserved violated: sum=%d, want %d", label, totalLimit, modelInitTotal)
	}
	// Verify monthclose.Build respects PaidByTransfer on every leftover item.
	mc := monthclose.Build(statuses, nil, 0, 0, 0, false)
	if mc.Error != nil {
		t.Fatalf("%s: monthclose.Build error: %v", label, mc.Error)
	}
	for _, it := range mc.Leftovers {
		wantFree := max(it.Minor-modelPaidByTransfer[it.BudgetID]-modelRequired[it.BudgetID], 0)
		if it.FreeMinor != wantFree {
			t.Fatalf("%s: monthclose Leftover[%s].FreeMinor=%d, want %d", label, it.BudgetID, it.FreeMinor, wantFree)
		}
	}
}

// TestBudgetsSingleDeviceModelWalk walks Look, Cover (one-time and via
// CoverOffer), Rollover (CopyRaises), and Undo on a single device over
// randomized interleavings and verifies every Budgets.tla invariant and
// monthclose.Build reconciliation after each step.
func TestBudgetsSingleDeviceModelWalk(t *testing.T) {
	seen := map[string]int{}
	for run := range uint64(30) {
		rng := rand.New(rand.NewPCG(90125, run))
		dev := openBudgetModelDevice(t)
		shown := dev.stamps(t)
		var lastRec kernel.Receipt
		hasRec := false

		for step := range 24 {
			switch rng.IntN(6) {
			case 0: // Look
				shown = dev.stamps(t)
				seen["look"]++

			case 1, 2: // Cover (direct move)
				src := modelBudgetIDs[rng.IntN(len(modelBudgetIDs))]
				dst := modelBudgetIDs[rng.IntN(len(modelBudgetIDs))]
				if src == dst {
					dst = modelBudgetIDs[(slices.Index(modelBudgetIDs, src)+1)%len(modelBudgetIDs)]
				}
				amt := int64(1+rng.IntN(3)) * 100
				before := dev.Store.Dump()
				rec, err := dev.api.Cover(t.Context(), budgets.Cover{
					Day: modelToday,
					Moves: []budgets.Move{{
						ToID:  dst,
						Stamp: shown[dst],
						From:  map[string]money.Money{src: usd(amt)},
					}},
				})
				if err != nil {
					if !reflect.DeepEqual(before, dev.Store.Dump()) {
						t.Fatalf("run %d step %d: refused single-device Cover mutated store: %v", run, step, err)
					}
					if errors.Is(err, kernel.ErrConflict) {
						seen["cover-stale"]++
					} else {
						seen["cover-short"]++
					}
				} else {
					lastRec, hasRec = rec, true
					seen["cover-ok"]++
				}

			case 3: // CoverOffer -> Cover (validates offer respects PaidByTransfer & Bills)
				dst := modelBudgetIDs[rng.IntN(len(modelBudgetIDs))]
				askAmt := int64(1+rng.IntN(3)) * 100
				offer, err := dev.api.CoverOffer(t.Context(), budgets.CoverAsk{
					Day: modelToday,
					To:  map[string]money.Money{dst: usd(askAmt)},
				})
				if err != nil {
					t.Fatalf("run %d step %d: CoverOffer failed: %v", run, step, err)
				}
				if len(offer.Moves) > 0 {
					rec, err := dev.api.Cover(t.Context(), budgets.Cover{Day: modelToday, Moves: offer.Moves})
					if err != nil {
						t.Fatalf("run %d step %d: Cover from CoverOffer failed: %v", run, step, err)
					}
					lastRec, hasRec = rec, true
					shown = dev.stamps(t)
					seen["offer-cover"]++
				}

			case 4: // Rollover (CopyRaises)
				rec, err := dev.api.CopyRaises(t.Context(), modelToday, modelBudgetIDs)
				if err != nil {
					t.Fatalf("run %d step %d: single-device CopyRaises failed: %v", run, step, err)
				}
				if rec.Changed() {
					seen["rollover-applied"]++
				} else {
					seen["rollover-idempotent"]++
				}

			case 5: // Undo
				if !hasRec {
					continue
				}
				if _, err := dev.Undo(t.Context(), lastRec); err != nil {
					if !errors.Is(err, kernel.ErrConflict) {
						t.Fatalf("run %d step %d: unexpected Undo error: %v", run, step, err)
					}
					seen["undo-conflict"]++
				} else {
					hasRec = false
					seen["undo-ok"]++
				}
			}

			assertDeviceInvariants(t, "single-device walk", dev)
		}
	}

	for _, kind := range []string{"look", "cover-ok", "cover-short", "cover-stale", "offer-cover", "rollover-applied", "rollover-idempotent", "undo-ok"} {
		if seen[kind] < 5 {
			t.Errorf("single-device %q happened %d times, want at least 5", kind, seen[kind])
		}
	}
}

// TestBudgetsTwoDeviceModelWalk walks Look, Cover, Rollover (CopyRaises), Undo,
// SyncClean, SyncConflict, and Resolve of formal/budgets/Budgets.tla across two
// independent kernel devices through the real syncengine.ReconcileBatches and
// syncengine.MergeDatasets path, verifying every safety invariant at every step.
func TestBudgetsTwoDeviceModelWalk(t *testing.T) {
	seen := map[string]int{}
	choices := []string{"here", "server", "combine_local", "combine_server"}
	for run := range uint64(30) {
		rng := rand.New(rand.NewPCG(20261226, run))
		devs := [2]*budgetDevice{openBudgetModelDevice(t), openBudgetModelDevice(t)}
		srv := newBudgetSyncServer(t, devs[0])
		shown := [2]map[string]kernel.Stamp{devs[0].stamps(t), devs[1].stamps(t)}
		type pendingReceipt struct {
			has bool
			rec kernel.Receipt
		}
		receipts := [2]pendingReceipt{}

		for step := range 24 {
			d := rng.IntN(2)
			if devs[d].conflict {
				choice := choices[rng.IntN(len(choices))]
				resolveBudgetConflict(t, devs[d], srv, choice)
				seen["resolve-"+choice]++
				for i := range 2 {
					assertDeviceInvariants(t, "two-device walk", devs[i])
				}
				continue
			}
			switch rng.IntN(7) {
			case 0: // Look(d)
				shown[d] = devs[d].stamps(t)
				seen["look"]++

			case 1, 2, 3: // Cover(d, src, dst, amt)
				src := modelBudgetIDs[rng.IntN(len(modelBudgetIDs))]
				dst := modelBudgetIDs[rng.IntN(len(modelBudgetIDs))]
				if src == dst {
					dst = modelBudgetIDs[(slices.Index(modelBudgetIDs, src)+1)%len(modelBudgetIDs)]
				}
				amt := int64(1+rng.IntN(3)) * 100
				beforeDump := devs[d].Store.Dump()
				rec, err := devs[d].api.Cover(t.Context(), budgets.Cover{
					Day: modelToday,
					Moves: []budgets.Move{{
						ToID:  dst,
						Stamp: shown[d][dst],
						From:  map[string]money.Money{src: usd(amt)},
					}},
				})
				if err != nil {
					if !reflect.DeepEqual(beforeDump, devs[d].Store.Dump()) {
						t.Fatalf("run %d step %d: refused Cover mutated store on d%d: %v", run, step, d+1, err)
					}
					if errors.Is(err, kernel.ErrConflict) {
						seen["cover-stale"]++
					} else {
						seen["cover-short"]++
					}
				} else {
					devs[d].noteReceipt(rec)
					receipts[d] = pendingReceipt{has: true, rec: rec}
					seen["cover-ok"]++
				}

			case 4: // Rollover(d) -> CopyRaises
				rec, err := devs[d].api.CopyRaises(t.Context(), modelToday, modelBudgetIDs)
				if err != nil {
					t.Fatalf("run %d step %d: CopyRaises on d%d failed: %v", run, step, d+1, err)
				}
				if rec.Changed() {
					devs[d].noteReceipt(rec)
					seen["rollover-applied"]++
				} else {
					seen["rollover-idempotent"]++
				}

			case 5: // Undo(d)
				if !receipts[d].has {
					continue
				}
				beforeDump := devs[d].Store.Dump()
				undoRec, err := devs[d].Undo(t.Context(), receipts[d].rec)
				if err != nil {
					if !errors.Is(err, kernel.ErrConflict) {
						t.Fatalf("run %d step %d: unexpected Undo error on d%d: %v", run, step, d+1, err)
					}
					if !reflect.DeepEqual(beforeDump, devs[d].Store.Dump()) {
						t.Fatalf("run %d step %d: refused Undo mutated store on d%d", run, step, d+1)
					}
					seen["undo-conflict"]++
				} else {
					devs[d].noteReceipt(undoRec)
					receipts[d] = pendingReceipt{}
					seen["undo-ok"]++
				}

			case 6: // Sync(d) against server
				if syncBudgetWithServer(t, devs[d], srv) {
					seen["sync-conflict"]++
				} else {
					seen["sync-clean"]++
				}
			}

			for i := range 2 {
				assertDeviceInvariants(t, "two-device walk", devs[i])
			}
		}

		// Final sync & resolution must converge both devices to identical limits and month-1 top-ups.
		for range 3 {
			for i := range 2 {
				if devs[i].conflict {
					resolveBudgetConflict(t, devs[i], srv, "combine_local")
				}
				if syncBudgetWithServer(t, devs[i], srv) {
					resolveBudgetConflict(t, devs[i], srv, "combine_local")
				}
			}
		}
		b0, b1 := devs[0].byID(t), devs[1].byID(t)
		for _, id := range modelBudgetIDs {
			if b0[id].PeriodBoost(modelMonth0) != b1[id].PeriodBoost(modelMonth0) ||
				b0[id].PeriodTopups[modelMonth1.Format(time.DateOnly)] != b1[id].PeriodTopups[modelMonth1.Format(time.DateOnly)] {
				t.Fatalf("run %d: devices did not converge after sync on %s: d1=%+v d2=%+v", run, id, b0[id], b1[id])
			}
		}
		assertDeviceInvariants(t, "post-sync d1", devs[0])
		assertDeviceInvariants(t, "post-sync d2", devs[1])
	}

	for _, kind := range []string{"look", "cover-ok", "cover-short", "cover-stale", "rollover-applied", "rollover-idempotent", "undo-ok", "sync-clean", "sync-conflict"} {
		if seen[kind] < 3 {
			t.Errorf("%q happened %d times, want at least 3", kind, seen[kind])
		}
	}
}

// TestBudgetsGuardsMatchSpecification deterministically verifies every single
// guard toggled in formal/budgets/Budgets.*.broken.cfg against the real kernel.
func TestBudgetsGuardsMatchSpecification(t *testing.T) {
	t.Run("CheckPaidByTransfer (Budgets.no-paid-by-transfer.broken.cfg)", func(t *testing.T) {
		dev := openBudgetModelDevice(t)
		st := dev.stamps(t)
		before := dev.Store.Dump()
		// A has $4 limit and $2 PaidByTransfer -> max Free is $2; moving $3 must fail.
		_, err := dev.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetC, Stamp: st[modelBudgetC], From: map[string]money.Money{modelBudgetA: usd(300)}}},
		})
		if !slices.Equal(codes(err), []string{budgets.ProblemSourceShort}) || !reflect.DeepEqual(before, dev.Store.Dump()) {
			t.Fatalf("got %v, want %s and no store change", err, budgets.ProblemSourceShort)
		}
		// Moving $2 (exact Free) succeeds.
		if _, err := dev.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetC, Stamp: st[modelBudgetC], From: map[string]money.Money{modelBudgetA: usd(200)}}},
		}); err != nil {
			t.Fatalf("valid $2 move from A failed: %v", err)
		}
		assertDeviceInvariants(t, "after PaidByTransfer cover", dev)
	})

	t.Run("CheckRequired (Budgets.no-bills-holdback.broken.cfg)", func(t *testing.T) {
		dev := openBudgetModelDevice(t)
		st := dev.stamps(t)
		before := dev.Store.Dump()
		// B has $4 effective limit ($3 base + $1 topup) and $2 unpaid Required bill -> Free = $1.99? No: Movable = min(400, 399) = 399, Kept = 200, Free = 199!
		// Moving $2.01 (201) or $3.00 (300) into unpaid bill room must fail.
		_, err := dev.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetC, Stamp: st[modelBudgetC], From: map[string]money.Money{modelBudgetB: usd(300)}}},
		})
		if !slices.Equal(codes(err), []string{budgets.ProblemSourceShort}) || !reflect.DeepEqual(before, dev.Store.Dump()) {
			t.Fatalf("got %v, want %s and no store change", err, budgets.ProblemSourceShort)
		}
	})

	t.Run("CheckPositiveFloor (Budgets.no-positive-floor.broken.cfg)", func(t *testing.T) {
		dev := openBudgetModelDevice(t)
		st := dev.stamps(t)
		before := dev.Store.Dump()
		// C has $2.00 limit -> max Movable is $1.99 (199 cents); draining full $2.00 must fail.
		_, err := dev.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetA, Stamp: st[modelBudgetA], From: map[string]money.Money{modelBudgetC: usd(200)}}},
		})
		if !slices.Equal(codes(err), []string{budgets.ProblemSourceShort}) || !reflect.DeepEqual(before, dev.Store.Dump()) {
			t.Fatalf("got %v, want %s and no store change", err, budgets.ProblemSourceShort)
		}
		// Moving $1.99 leaves C at $0.01 >= 1 cent.
		if _, err := dev.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetA, Stamp: st[modelBudgetA], From: map[string]money.Money{modelBudgetC: usd(199)}}},
		}); err != nil {
			t.Fatalf("moving $1.99 leaving 1 cent failed: %v", err)
		}
		assertDeviceInvariants(t, "after floor cover", dev)
	})

	t.Run("CheckStamp (Budgets.no-stamp-check.broken.cfg)", func(t *testing.T) {
		d1, d2 := openBudgetModelDevice(t), openBudgetModelDevice(t)
		srv := newBudgetSyncServer(t, d1)
		staleStamps := d1.stamps(t)
		// Device 2 moves $1 from C to A, then syncs through the server to Device 1.
		st2 := d2.stamps(t)
		rec2, err := d2.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetA, Stamp: st2[modelBudgetA], From: map[string]money.Money{modelBudgetC: usd(100)}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		d2.noteReceipt(rec2)
		if syncBudgetWithServer(t, d2, srv) || syncBudgetWithServer(t, d1, srv) {
			t.Fatal("unexpected conflict on clean fast-forward sync")
		}
		before := d1.Store.Dump()
		_, err = d1.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetA, Stamp: staleStamps[modelBudgetA], From: map[string]money.Money{modelBudgetB: usd(100)}}},
		})
		if !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(before, d1.Store.Dump()) {
			t.Fatalf("stale cover after sync: got %v, want ErrConflict and unchanged store", err)
		}
	})

	t.Run("CheckUndoGuard (Budgets.no-undo-check.broken.cfg)", func(t *testing.T) {
		d1, d2 := openBudgetModelDevice(t), openBudgetModelDevice(t)
		srv := newBudgetSyncServer(t, d1)
		st1 := d1.stamps(t)
		rec1, err := d1.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetB, Stamp: st1[modelBudgetB], From: map[string]money.Money{modelBudgetA: usd(100)}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		d1.noteReceipt(rec1)
		// Device 2 performs a competing move ($2 from A to B) and pushes to the server;
		// Device 1 conflicts and picks "combine_server", adopting Device 2's move.
		st2 := d2.stamps(t)
		rec2, err := d2.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetB, Stamp: st2[modelBudgetB], From: map[string]money.Money{modelBudgetA: usd(200)}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		d2.noteReceipt(rec2)
		if syncBudgetWithServer(t, d2, srv) {
			t.Fatal("unexpected conflict on Device 2 push")
		}
		if !syncBudgetWithServer(t, d1, srv) {
			t.Fatal("expected conflict on overlapping Device 1 sync")
		}
		resolveBudgetConflict(t, d1, srv, "combine_server")
		before := d1.Store.Dump()
		// Undoing Device 1's superseded receipt must refuse with ErrConflict rather than clobbering Device 2's edit.
		if _, err := d1.Undo(t.Context(), rec1); !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(before, d1.Store.Dump()) {
			t.Fatalf("stale Undo after Device 2 sync: got %v, want ErrConflict and unchanged store", err)
		}
		assertDeviceInvariants(t, "after refused stale undo", d1)
	})

	t.Run("CheckRolloverNoStack and CheckRolloverOnlyTopups", func(t *testing.T) {
		dev := openBudgetModelDevice(t)
		st := dev.stamps(t)
		// Move $1 from C into A (period move leg — NOT an unfunded top-up).
		if _, err := dev.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetA, Stamp: st[modelBudgetA], From: map[string]money.Money{modelBudgetC: usd(100)}}},
		}); err != nil {
			t.Fatal(err)
		}
		// First CopyRaises copies ONLY B's $1 unfunded top-up (never A's $1 move leg).
		rec1, err := dev.api.CopyRaises(t.Context(), modelToday, modelBudgetIDs)
		if err != nil || !rec1.Changed() {
			t.Fatalf("first CopyRaises: changed=%v err=%v", rec1.Changed(), err)
		}
		// Second CopyRaises is a no-op (never stacks onto B's month-1 top-up).
		rec2, err := dev.api.CopyRaises(t.Context(), modelToday, modelBudgetIDs)
		if err != nil || rec2.Changed() {
			t.Fatalf("second CopyRaises stacked: changed=%v err=%v", rec2.Changed(), err)
		}
		m := dev.byID(t)
		m1Key := modelMonth1.Format(time.DateOnly)
		if m[modelBudgetA].PeriodBoost(modelMonth1) != 0 || m[modelBudgetB].PeriodTopups[m1Key] != 100 || m[modelBudgetC].PeriodBoost(modelMonth1) != 0 {
			t.Fatalf("unexpected month-1 boosts: A=%d B=%d C=%d",
				m[modelBudgetA].PeriodBoost(modelMonth1), m[modelBudgetB].PeriodTopups[m1Key], m[modelBudgetC].PeriodBoost(modelMonth1))
		}
		assertDeviceInvariants(t, "after rollover", dev)
	})

	t.Run("CheckBalancedMove and CheckAtomicSync", func(t *testing.T) {
		d1, d2 := openBudgetModelDevice(t), openBudgetModelDevice(t)
		srv := newBudgetSyncServer(t, d1)
		st1, st2 := d1.stamps(t), d2.stamps(t)
		// Device 1: A -> B ($1), Device 2: C -> A ($1) concurrently.
		rec1, err := d1.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetB, Stamp: st1[modelBudgetB], From: map[string]money.Money{modelBudgetA: usd(100)}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		d1.noteReceipt(rec1)
		rec2, err := d2.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetA, Stamp: st2[modelBudgetA], From: map[string]money.Money{modelBudgetC: usd(100)}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		d2.noteReceipt(rec2)
		if syncBudgetWithServer(t, d2, srv) {
			t.Fatal("unexpected conflict pushing Device 2")
		}
		if !syncBudgetWithServer(t, d1, srv) {
			t.Fatal("expected conflict on overlapping budget A")
		}
		resolveBudgetConflict(t, d1, srv, "combine_server")
		assertDeviceInvariants(t, "after concurrent overlapping covers + atomic combine", d1)
		// Verify CoverSourceFunds on direct budgeting.ViewInput agrees with kernel Free.
		rates := currency.Rates{Base: "USD"}
		in := budgeting.ViewInput{
			Transactions: kerneltest.All(t, d1.Fixture, kernel.Transactions),
			Accounts:     kerneltest.All(t, d1.Fixture, kernel.Accounts),
			Categories:   kerneltest.All(t, d1.Fixture, kernel.Categories),
			Recurring:    kerneltest.All(t, d1.Fixture, kernel.Recurring),
			Rates:        rates,
			Base:         "USD",
			Period:       budgeting.ViewPeriod{Anchor: modelToday, Now: modelToday, WeekStart: time.Sunday},
		}
		bA := d1.byID(t)[modelBudgetA]
		funds, err := budgeting.CoverSourceFunds(bA, in)
		if err != nil {
			t.Fatal(err)
		}
		// A is now $5 ($4 + $1 from C) with $2 PaidByTransfer -> Movable = min(300, 499) = 300, Free = 300.
		if funds.Free.Amount != 300 {
			t.Fatalf("CoverSourceFunds(A).Free = %d, want 300", funds.Free.Amount)
		}
	})

	t.Run("CheckCarryoverRules (Budgets.carry-*.broken.cfg)", func(t *testing.T) {
		dev := openBudgetModelDevice(t)
		// Add a saving budget ($2) and a tracking-only budget ($2), matching SavingLimit/TrackingLimit in Budgets.tla.
		kerneltest.Seed(t, dev.Fixture, kernel.Categories,
			domain.Category{ID: "cat-save", Name: "Emergency", Kind: domain.KindExpense},
			domain.Category{ID: "cat-track", Name: "Misc", Kind: domain.KindExpense},
		)
		kerneltest.Seed(t, dev.Fixture, kernel.Budgets,
			domain.Budget{
				ID: "s", Name: "Emergency", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
				CategoryID: "cat-save", Period: domain.PeriodMonthly, Direction: domain.DirectionSave,
				Limit: usd(200), EffectiveFrom: modelMonth0,
				LimitHistory: map[string]int64{"2026-12-01": 200},
			},
			domain.Budget{
				ID: "t", Name: "Misc", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
				CategoryID: "cat-track", Period: domain.PeriodMonthly, TrackingOnly: true,
				Limit: usd(200), EffectiveFrom: modelMonth0,
				LimitHistory: map[string]int64{"2026-12-01": 200},
			},
		)
		savePrefs(t, dev.Fixture, `{"budgetRolloverLeftover":true}`)

		janView := budgets.View{
			From: modelMonth1,
			To:   time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC),
		}
		checkCarry := func(label string, wantTotal int64) {
			t.Helper()
			// Advance clock into month 1 so month 0 is an ended period.
			dev.Clock.Set(time.Date(2027, time.January, 5, 12, 0, 0, 0, time.UTC))
			p, err := dev.api.Page(t.Context(), janView)
			if err != nil {
				t.Fatalf("%s: Page(Jan): %v", label, err)
			}
			if !p.CarriedIn.Complete() || p.CarriedIn.Amount != usd(wantTotal) {
				t.Fatalf("%s: CarriedIn = %+v, want %d complete", label, p.CarriedIn, wantTotal)
			}
		}

		// Initial month 0: A=$4-$2(PaidByTransfer)=$2, B=$3(base, excludes $1 unfunded PeriodTopup)=$3,
		// C=$2, S=saving(skipped), T=tracking-only(skipped) -> total $7.00 (700).
		checkCarry("initial carryover", 700)

		// Move $1 from A to C (funded move) in month 0 and copy B's $1 unfunded raise to month 1.
		dev.Clock.Set(modelToday)
		st := dev.stamps(t)
		if _, err := dev.api.Cover(t.Context(), budgets.Cover{
			Day:   modelToday,
			Moves: []budgets.Move{{ToID: modelBudgetC, Stamp: st[modelBudgetC], From: map[string]money.Money{modelBudgetA: usd(100)}}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := dev.api.CopyRaises(t.Context(), modelToday, modelBudgetIDs); err != nil {
			t.Fatal(err)
		}
		// Funded carry stays conserved: A=$1, B=$3, C=$3, S=$0, T=$0 -> $7.00 (700).
		checkCarry("after funded move and CopyRaises", 700)

		// A budget with a limit of $1 of which $2 are spent, OverLimit and OverSpent in Budgets.tla, takes $1 off.
		dev.Clock.Set(modelToday)
		kerneltest.Seed(t, dev.Fixture, kernel.Categories, domain.Category{ID: "cat-over", Name: "Over", Kind: domain.KindExpense})
		kerneltest.Seed(t, dev.Fixture, kernel.Budgets, domain.Budget{
			ID: "o", Name: "Over", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "cat-over",
			Period: domain.PeriodMonthly, Limit: usd(100), EffectiveFrom: modelMonth0, LimitHistory: map[string]int64{"2026-12-01": 100},
		})
		spent := spend("over", "cat-over", modelToday, 200)
		spent.AccountID = kerneltest.All(t, dev.Fixture, kernel.Accounts)[0].ID
		kerneltest.Seed(t, dev.Fixture, kernel.Transactions, spent)
		checkCarry("with one that is over", 600)
	})
}

// ============================================================================
// Exhaustive BFS check mirroring formal/budgets/Budgets.tla (MaxOps = 3) to
// verify that Budgets.cfg has zero violations and finite state count, and that
// every Budgets.*.broken.cfg violates its exact expected safety invariant first.
// ============================================================================

type tlaGuards struct {
	paidByTransfer        bool
	required              bool
	positiveFloor         bool
	balancedMove          bool
	stamp                 bool
	rolloverNoStack       bool
	rolloverOnlyTopups    bool
	undoGuard             bool
	atomicSync            bool
	carryPaidByTransfer   bool
	carrySkipSaving       bool
	carrySkipTracking     bool
	carryNoUnfundedTopups bool
	carryNetsOver         bool
}

type tlaCarry struct {
	done                    bool
	fromA, fromB, fromC     int
	fromSav, fromTrk, total int
	moveA, moveB            int
}

type tlaReceipt struct {
	has        bool
	src, dst   int
	beforeMove [3]int
	afterRev   [3]int
}

type tlaState struct {
	move            [2][3]int
	nextTopup       [2][3]int
	rev             [2][3]int
	shown           [2][3]int
	receipt         [2]tlaReceipt
	carried         [2]tlaCarry
	pending         [2][3]bool
	conflict        [2]bool
	srvMove         [3]int
	srvTopup        [3]int
	srvRev          [3]int
	baseRev         [2][3]int
	ops             int
	staleCover      bool
	clobbered       bool
	stackedRollover bool
	copiedMove      bool
}

var (
	tlaBaseLimit      = [3]int{4, 3, 2}
	tlaInitTopup      = [3]int{0, 1, 0}
	tlaSpent          = [3]int{0, 0, 0}
	tlaRequired       = [3]int{0, 2, 0}
	tlaPaidByTransfer = [3]int{2, 0, 0}
	tlaOver           = 1 - 2 // OverLimit - OverSpent
)

func tlaLimit0(s tlaState, d, b int) int {
	return tlaBaseLimit[b] + tlaInitTopup[b] + s.move[d][b]
}

func tlaFree(s tlaState, g tlaGuards, d, b int) int {
	lim := tlaLimit0(s, d, b)
	rem := lim - tlaSpent[b]
	afterTransfer := rem
	if g.paidByTransfer {
		afterTransfer = rem - tlaPaidByTransfer[b]
	}
	rawMov := afterTransfer
	if g.positiveFloor {
		rawMov = min(afterTransfer, lim-1)
	}
	mov := max(0, rawMov)
	kept := 0
	if g.required {
		kept = min(tlaRequired[b], mov)
	}
	return mov - kept
}

func tlaFirstViolation(s tlaState) string {
	// Exact invariant order declared in formal/budgets/Budgets.cfg.
	for d := range 2 {
		for b := range 3 {
			if tlaLimit0(s, d, b) < 1 {
				return "PositiveLimits"
			}
		}
	}
	for d := range 2 {
		for b := range 3 {
			if tlaLimit0(s, d, b)-tlaSpent[b] < tlaPaidByTransfer[b] {
				return "PaidByTransferProtected"
			}
		}
	}
	for d := range 2 {
		for b := range 3 {
			if tlaRequired[b] > 0 && tlaLimit0(s, d, b)-tlaSpent[b]-tlaPaidByTransfer[b] < tlaRequired[b] {
				return "BillsProtected"
			}
		}
	}
	if s.staleCover {
		return "CoverMatchesShown"
	}
	if s.clobbered {
		return "UndoNoClobber"
	}
	for d := range 2 {
		if tlaLimit0(s, d, 0)+tlaLimit0(s, d, 1)+tlaLimit0(s, d, 2) != 10 {
			return "TotalConserved"
		}
	}
	if (tlaBaseLimit[0]+tlaInitTopup[0]+s.srvMove[0])+
		(tlaBaseLimit[1]+tlaInitTopup[1]+s.srvMove[1])+
		(tlaBaseLimit[2]+tlaInitTopup[2]+s.srvMove[2]) != 10 {
		return "TotalConserved"
	}
	if s.stackedRollover {
		return "RolloverNoStack"
	}
	if s.copiedMove {
		return "RolloverNoMoves"
	}
	for d := range 2 {
		for b := range 3 {
			if s.nextTopup[d][b] != 0 && s.nextTopup[d][b] != tlaInitTopup[b] {
				return "RolloverExact"
			}
		}
	}
	for d := range 2 {
		for b := range 3 {
			lim := tlaLimit0(s, d, b)
			rem := lim - tlaSpent[b]
			after := rem - tlaPaidByTransfer[b]
			com, fm := 0, after
			if after > 0 {
				com = min(tlaRequired[b], after)
				fm = after - com
			}
			if com+tlaPaidByTransfer[b]+fm != rem || tlaSpent[b]+com+tlaPaidByTransfer[b]+fm != lim {
				return "PartitionReconciles"
			}
		}
	}
	for d := range 2 {
		c := s.carried[d]
		if !c.done {
			continue
		}
		if c.fromA > max(0, tlaBaseLimit[0]+tlaInitTopup[0]+c.moveA-tlaSpent[0]-tlaPaidByTransfer[0]) {
			return "CarrySubtractedTransfer"
		}
		if c.fromSav != 0 {
			return "CarrySkipsSaving"
		}
		if c.fromTrk != 0 {
			return "CarrySkipsTracking"
		}
		if c.fromB > max(0, tlaBaseLimit[1]+c.moveB-tlaSpent[1]) {
			return "CarryNoUnfundedTopups"
		}
		if c.total != 7+tlaOver {
			return "CarryConserved"
		}
	}
	return ""
}

func tlaNextStates(s tlaState, g tlaGuards, maxOps int) []tlaState {
	var out []tlaState
	for d := range 2 {
		if s.conflict[d] {
			// Resolve(d, choice): 0=here, 1=server, 2=combine_local, 3=combine_server
			var srvCh, colliding, whole [3]bool
			for b := range 3 {
				srvCh[b] = s.srvRev[b] != s.baseRev[d][b]
				colliding[b] = s.pending[d][b] && srvCh[b]
				whole[b] = s.pending[d][b] || srvCh[b]
			}
			for choice := range 4 {
				n := s
				var mergedMove, mergedTop, mergedRev [3]int
				for b := range 3 {
					var takeLocal bool
					switch choice {
					case 0:
						takeLocal = true
					case 1:
						takeLocal = false
					case 2:
						if g.atomicSync {
							takeLocal = whole[b]
						} else {
							takeLocal = s.pending[d][b]
						}
					case 3:
						if g.atomicSync {
							takeLocal = false
						} else {
							takeLocal = s.pending[d][b] && !colliding[b]
						}
					}
					if takeLocal {
						mergedMove[b], mergedTop[b], mergedRev[b] = s.move[d][b], s.nextTopup[d][b], s.rev[d][b]
					} else {
						mergedMove[b], mergedTop[b], mergedRev[b] = s.srvMove[b], s.srvTopup[b], s.srvRev[b]
					}
				}
				n.move[d], n.nextTopup[d], n.rev[d] = mergedMove, mergedTop, mergedRev
				n.pending[d] = [3]bool{}
				n.conflict[d] = false
				n.baseRev[d] = mergedRev
				if choice != 1 {
					n.srvMove, n.srvTopup, n.srvRev = mergedMove, mergedTop, mergedRev
				}
				out = append(out, n)
			}
			continue
		}
		// Look(d)
		if s.ops < maxOps && s.shown[d] != s.rev[d] {
			n := s
			n.shown[d] = n.rev[d]
			out = append(out, n)
		}
		// Rollover(d)
		if s.ops < maxOps {
			var nextTop [3]int
			var touched [3]bool
			anyTouched, didStack, didCopyMove := false, false, false
			for b := range 3 {
				carry := tlaInitTopup[b]
				if !g.rolloverOnlyTopups {
					carry = max(0, tlaInitTopup[b]+s.move[d][b])
				}
				eligible := carry > 0 && (!g.rolloverNoStack || s.nextTopup[d][b] == 0)
				if eligible {
					nextTop[b] = s.nextTopup[d][b] + carry
					if nextTop[b] != s.nextTopup[d][b] {
						touched[b], anyTouched = true, true
					}
					if s.nextTopup[d][b] > 0 {
						didStack = true
					}
					if carry != tlaInitTopup[b] {
						didCopyMove = true
					}
				} else {
					nextTop[b] = s.nextTopup[d][b]
				}
			}
			if anyTouched {
				n := s
				n.ops++
				n.nextTopup[d] = nextTop
				for b := range 3 {
					if touched[b] {
						n.rev[d][b] = n.ops
						n.pending[d][b] = true
					}
				}
				n.stackedRollover = n.stackedRollover || didStack
				n.copiedMove = n.copiedMove || didCopyMove
				out = append(out, n)
			}
		}
		// CarryLeftover(d)
		if s.ops < maxOps && !s.carried[d].done {
			carryBudget := func(b int) int {
				funded := tlaBaseLimit[b] + s.move[d][b]
				if !g.carryNoUnfundedTopups {
					funded += tlaInitTopup[b]
				}
				left := funded - tlaSpent[b]
				if g.carryPaidByTransfer {
					left -= tlaPaidByTransfer[b]
				}
				return left
			}
			fA, fB, fC := carryBudget(0), carryBudget(1), carryBudget(2)
			fSav, fTrk := 0, 0
			if !g.carrySkipSaving {
				fSav = 2
			}
			if !g.carrySkipTracking {
				fTrk = 2
			}
			over := tlaOver
			if !g.carryNetsOver {
				over = max(0, tlaOver)
			}
			n := s
			n.ops++
			n.carried[d] = tlaCarry{
				done: true, fromA: fA, fromB: fB, fromC: fC,
				fromSav: fSav, fromTrk: fTrk, total: max(0, fA+fB+fC+over+fSav+fTrk),
				moveA: s.move[d][0], moveB: s.move[d][1],
			}
			out = append(out, n)
		}
		// Undo(d)
		if s.ops < maxOps && s.receipt[d].has {
			r := s.receipt[d]
			changed := s.rev[d][r.src] != r.afterRev[r.src] || s.rev[d][r.dst] != r.afterRev[r.dst]
			if !g.undoGuard || !changed {
				n := s
				n.ops++
				n.move[d][r.src] = r.beforeMove[r.src]
				n.move[d][r.dst] = r.beforeMove[r.dst]
				n.rev[d][r.src] = n.ops
				n.rev[d][r.dst] = n.ops
				n.pending[d][r.src] = true
				n.pending[d][r.dst] = true
				n.receipt[d] = tlaReceipt{src: 0, dst: 1}
				n.clobbered = n.clobbered || changed
				out = append(out, n)
			}
		}
		// Cover(d, src, dst, amt)
		if s.ops < maxOps {
			for src := range 3 {
				free := tlaFree(s, g, d, src)
				for dst := range 3 {
					if src == dst {
						continue
					}
					stale := s.shown[d][dst] != s.rev[d][dst]
					if g.stamp && stale {
						continue
					}
					for amt := 1; amt <= free; amt++ {
						n := s
						n.ops++
						if g.balancedMove {
							n.move[d][src] -= amt
							n.rev[d][src] = n.ops
							n.pending[d][src] = true
						}
						n.move[d][dst] += amt
						n.rev[d][dst] = n.ops
						n.pending[d][dst] = true
						n.receipt[d] = tlaReceipt{
							has:        true,
							src:        src,
							dst:        dst,
							beforeMove: s.move[d],
							afterRev:   n.rev[d],
						}
						n.staleCover = n.staleCover || stale
						out = append(out, n)
					}
				}
			}
		}
		// SyncClean(d) / SyncConflict(d)
		anyLoc, anySrv, overlap := false, false, false
		for b := range 3 {
			sc := s.srvRev[b] != s.baseRev[d][b]
			if s.pending[d][b] {
				anyLoc = true
			}
			if sc {
				anySrv = true
			}
			if s.pending[d][b] && sc {
				overlap = true
			}
		}
		if overlap {
			n := s
			n.conflict[d] = true
			out = append(out, n)
		} else if anyLoc || anySrv {
			n := s
			var mergedMove, mergedTop, mergedRev [3]int
			for b := range 3 {
				if s.pending[d][b] {
					mergedMove[b], mergedTop[b], mergedRev[b] = s.move[d][b], s.nextTopup[d][b], s.rev[d][b]
				} else {
					mergedMove[b], mergedTop[b], mergedRev[b] = s.srvMove[b], s.srvTopup[b], s.srvRev[b]
				}
			}
			n.move[d], n.nextTopup[d], n.rev[d] = mergedMove, mergedTop, mergedRev
			n.pending[d] = [3]bool{}
			n.srvMove, n.srvTopup, n.srvRev = mergedMove, mergedTop, mergedRev
			n.baseRev[d] = mergedRev
			out = append(out, n)
		}
	}
	return out
}

func runTLABFS(g tlaGuards, maxOps int) (states int, violation string) {
	init := tlaState{receipt: [2]tlaReceipt{{src: 0, dst: 1}, {src: 0, dst: 1}}}
	visited := map[tlaState]bool{init: true}
	queue := []tlaState{init}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if v := tlaFirstViolation(cur); v != "" {
			return len(visited), v
		}
		for _, nxt := range tlaNextStates(cur, g, maxOps) {
			if !visited[nxt] {
				visited[nxt] = true
				queue = append(queue, nxt)
			}
		}
	}
	return len(visited), ""
}

func TestBudgetsSpecModelBFS(t *testing.T) {
	allOn := tlaGuards{
		paidByTransfer: true, required: true, positiveFloor: true,
		balancedMove: true, stamp: true, rolloverNoStack: true,
		rolloverOnlyTopups: true, undoGuard: true, atomicSync: true,
		carryPaidByTransfer: true, carrySkipSaving: true,
		carrySkipTracking: true, carryNoUnfundedTopups: true, carryNetsOver: true,
	}
	states, violation := runTLABFS(allOn, 3)
	if violation != "" {
		t.Fatalf("Budgets.cfg model violated %s after %d states", violation, states)
	}
	if states < 100 {
		t.Fatalf("Budgets.cfg explored only %d states, expected non-trivial state space", states)
	}
	t.Logf("Budgets.cfg exact BFS: %d distinct states, 0 violations", states)

	broken := []struct {
		name   string
		mutate func(*tlaGuards)
		expect string
	}{
		{"no-paid-by-transfer", func(g *tlaGuards) { g.paidByTransfer = false }, "PaidByTransferProtected"},
		{"no-bills-holdback", func(g *tlaGuards) { g.required = false }, "BillsProtected"},
		{"no-positive-floor", func(g *tlaGuards) { g.positiveFloor = false }, "PositiveLimits"},
		{"no-stamp-check", func(g *tlaGuards) { g.stamp = false }, "CoverMatchesShown"},
		{"no-undo-check", func(g *tlaGuards) { g.undoGuard = false }, "UndoNoClobber"},
		{"unbalanced-move", func(g *tlaGuards) { g.balancedMove = false }, "TotalConserved"},
		{"per-budget-sync", func(g *tlaGuards) { g.atomicSync = false }, "TotalConserved"},
		{"rollover-stacks", func(g *tlaGuards) { g.rolloverNoStack = false }, "RolloverNoStack"},
		{"rollover-copies-moves", func(g *tlaGuards) { g.rolloverOnlyTopups = false }, "RolloverNoMoves"},
		{"carry-keeps-transfer-paid", func(g *tlaGuards) { g.carryPaidByTransfer = false }, "CarrySubtractedTransfer"},
		{"carry-includes-saving", func(g *tlaGuards) { g.carrySkipSaving = false }, "CarrySkipsSaving"},
		{"carry-includes-tracking", func(g *tlaGuards) { g.carrySkipTracking = false }, "CarrySkipsTracking"},
		{"carry-includes-unfunded-topups", func(g *tlaGuards) { g.carryNoUnfundedTopups = false }, "CarryNoUnfundedTopups"},
		{"carry-forgets-over", func(g *tlaGuards) { g.carryNetsOver = false }, "CarryConserved"},
	}
	for _, tc := range broken {
		t.Run(tc.name, func(t *testing.T) {
			g := allOn
			tc.mutate(&g)
			n, got := runTLABFS(g, 3)
			if got != tc.expect {
				t.Fatalf("Budgets.%s.broken.cfg: violated %q (after %d states), want %q", tc.name, got, n, tc.expect)
			}
		})
	}
}
