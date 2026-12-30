// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func statement(minor int64, on int) accounts.Statement {
	balance := usd(minor)
	return accounts.Statement{Balance: &balance, Day: day(on)}
}

func against(t *testing.T, api accounts.API, id string, s accounts.Statement) accounts.Reconciliation {
	t.Helper()
	got, err := api.Reconciliation(t.Context(), id, &s)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The checking account opens with 100.00 and spends 4.00 on the third and 10.00 on the fourth.

func TestReconciliationListsWhatIsLeftToExplain(t *testing.T) {
	f, api := household(t)
	guess := domain.Transaction{ID: "guess", AccountID: "checking", Date: day(2), Amount: usd(-1_00), Desc: "Correction", BalanceCheckpointAt: day(2)}
	kerneltest.Seed(t, f, kernel.Transactions, guess)

	got := against(t, api, "checking", statement(96_00, 3))
	if got.Cleared != usd(100_00) || got.Difference != usd(-4_00) || got.Matches || !got.Compared {
		t.Fatalf("cleared %v, difference %v, matches %v", got.Cleared, got.Difference, got.Matches)
	}
	if len(got.Open) != 1 || got.Open[0].ID != "coffee" || got.Later != 1 || got.DifferenceIfAll != usd(0) {
		t.Fatalf("open %+v, later %d, difference with all ticked %v", got.Open, got.Later, got.DifferenceIfAll)
	}
	p := got.Period
	if p.Opening != usd(100_00) || p.Out != usd(4_00) || p.Corrections != usd(-1_00) || p.Closing != usd(95_00) || !p.First.IsZero() {
		t.Fatalf("period = %+v", p)
	}

	blank, err := api.Reconciliation(t.Context(), "checking", nil)
	if err != nil {
		t.Fatal(err)
	}
	if blank.Compared || blank.Matches || blank.Resumed || blank.Statement.Balance != nil || len(blank.Open) != 2 || !blank.CanEdit {
		t.Fatalf("without a statement: %+v", blank)
	}
}

func TestReconcilingFromTickToFinish(t *testing.T) {
	f, api := household(t)
	ctx, s := t.Context(), statement(86_00, 4)
	if _, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s}); err == nil {
		t.Fatal("finished with 14.00 unexplained")
	} else if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"balance=accounts.problem.difference"}) {
		t.Fatalf("problems = %v", got)
	}
	receipt, err := api.SetCleared(ctx, "checking", true, "coffee", "out")
	if err != nil || len(receipt.Changes) != 2 {
		t.Fatalf("ticking two rows: %v, %d changes", err, len(receipt.Changes))
	}
	if got := record(t, f, kernel.Transactions, "coffee"); !got.Cleared || !got.ClearedAt.Equal(f.Clock.Now()) {
		t.Fatalf("ticked row = %+v", got)
	}
	if again, err := api.SetCleared(ctx, "checking", true, "coffee", "out"); err != nil || again.Changed() {
		t.Fatalf("ticking again: %v, changed %v", err, again.Changed())
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "guess", AccountID: "checking", Date: day(2), Amount: usd(-1_00), Desc: "Correction", BalanceCheckpointAt: day(2)},
		domain.Transaction{ID: "newer", AccountID: "checking", Date: day(6), Amount: usd(-1_00), Desc: "Correction", BalanceCheckpointAt: day(6)})
	before := f.Store.Dump()
	done, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s})
	if err != nil {
		t.Fatal(err)
	}
	if done.Replaced != 1 || !done.Day.Equal(day(4)) || exists(t, f, kernel.Transactions, "guess") || !exists(t, f, kernel.Transactions, "newer") {
		t.Fatalf("finished = %+v", done)
	}
	account := record(t, f, kernel.Accounts, "checking")
	if len(account.Reconciliations) != 1 || account.Reconciliations[0].Forced || !account.BalanceAsOf.Equal(day(4)) {
		t.Fatalf("history = %+v", account.Reconciliations)
	}
	if again, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s}); err != nil || again.Changed() {
		t.Fatalf("finishing again: %v, changed %v", err, again.Changed())
	}
	if got := against(t, api, "checking", statement(86_00, 5)); !got.Period.First.Equal(day(5)) || len(got.History) != 1 {
		t.Fatalf("the next period starts on %v with %d in the history", got.Period.First, len(got.History))
	}
	if _, err := f.Kernel.Undo(ctx, done.Receipt); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("undo did not bring back the correction and the history")
	}
}

func TestAdjustToStatementExplainsTheRestOnce(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, debt("loan", "Loan", domain.TypeLoan, domain.LiabilityNegativeOwed))
	for id, stored := range map[string]int64{"checking": -120_00, "card": -80_00, "loan": -120_00} {
		s := statement(-20_00, 5)
		seen := against(t, api, id, s)
		adjustment := accounts.Adjustment{EntryID: "adjust-" + id, Statement: s, Difference: seen.Difference, Description: "Adjustment"}
		stale := adjustment
		stale.Difference = usd(1)
		if _, err := api.AdjustToStatement(t.Context(), id, stale); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("%s: a difference that is out of date: %v", id, err)
		}
		if _, err := api.AdjustToStatement(t.Context(), id, adjustment); err != nil {
			t.Fatal(err)
		}
		entry := record(t, f, kernel.Transactions, "reconcile-adjust-adjust-"+id)
		if entry.Amount != usd(stored) || !entry.Cleared || !entry.Date.Equal(day(5)) {
			t.Errorf("%s: adjustment = %+v, want %d", id, entry, stored)
		}
		if got := against(t, api, id, s); !got.Matches {
			t.Errorf("%s: %v is still unexplained", id, got.Difference)
		}
		if again, err := api.AdjustToStatement(t.Context(), id, adjustment); err != nil || again.Changed() {
			t.Errorf("%s: a second submit: %v, changed %v", id, err, again.Changed())
		}
	}
}

func TestCancelPutsTheLedgerBack(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	s := statement(90_00, 5)
	if _, err := api.SetCleared(t.Context(), "checking", true, "coffee"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.AdjustToStatement(t.Context(), "checking", accounts.Adjustment{EntryID: "rest", Statement: s, Difference: usd(-6_00)}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CancelReconciliation(t.Context(), "savings", nil, []string{"rest"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("an entry of another account: %v", err)
	}
	if _, err := api.CancelReconciliation(t.Context(), "checking", []string{"coffee"}, []string{"rest"}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("something is left of the cancelled reconciliation")
	}
}

func TestStaleCancelAfterFinishRefused(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Checking opens at 100.00; coffee is -4.00 (day 3), out is -10.00 (day 4).
	s := statement(80_00, 4)
	if _, err := api.KeepStatement(ctx, "checking", s); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetCleared(ctx, "checking", true, "coffee", "out"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.AdjustToStatement(ctx, "checking", accounts.Adjustment{
		EntryID: "rest", Statement: s, Difference: usd(-6_00), Description: "Adjustment",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s}); err != nil {
		t.Fatal(err)
	}
	afterFinish := f.Store.Dump()

	for _, tc := range []struct {
		name   string
		ticked []string
		booked []string
	}{
		{"ticks and adjustment", []string{"coffee", "out"}, []string{"rest"}},
		{"ticks only", []string{"coffee"}, nil},
		{"adjustment only", nil, []string{"rest"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := api.CancelReconciliation(ctx, "checking", tc.ticked, tc.booked); !errors.Is(err, kernel.ErrConflict) {
				t.Fatalf("stale CancelReconciliation: got %v, want ErrConflict", err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), afterFinish) {
				t.Fatal("stale CancelReconciliation mutated finished reconciliation")
			}
		})
	}

	// A transaction ticked strictly after the finished statement can still be un-cleared outside a draft.
	late := domain.Transaction{ID: "late-check", AccountID: "checking", Date: day(4), Amount: usd(-5_00), Desc: "Late check"}
	kerneltest.Seed(t, f, kernel.Transactions, late)
	f.Clock.Set(f.Clock.Now().Add(time.Hour))
	if _, err := api.SetCleared(ctx, "checking", true, "late-check"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CancelReconciliation(ctx, "checking", []string{"late-check"}, nil); err != nil {
		t.Fatalf("cancelling post-finish tick failed: %v", err)
	}
	if got := record(t, f, kernel.Transactions, "late-check"); got.Cleared {
		t.Fatal("expected post-finish tick to be un-cleared")
	}
}

func TestCancelGuardsPreExistingRowsAndNonAdjustments(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()

	// Pre-existing cleared row and adjustment created before the draft started.
	if _, err := api.SetCleared(ctx, "checking", true, "coffee"); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: reconcile.AdjustmentID("older"), AccountID: "checking", Date: day(2), Amount: usd(-1_00), Desc: "Older adj", Cleared: true},
		domain.Transaction{ID: reconcile.AdjustmentID("checkpoint"), AccountID: "checking", Date: day(2), Amount: usd(-2_00), Desc: "Checkpoint", BalanceCheckpointAt: day(2)},
	)
	if _, err := api.KeepStatement(ctx, "checking", statement(90_00, 5)); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()

	// Draft has no ticks/booked yet: pre-existing cleared row and adjustment cannot be rolled back.
	if _, err := api.CancelReconciliation(ctx, "checking", []string{"coffee"}, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("cancel pre-existing cleared row with empty draft: got %v, want ErrConflict", err)
	}
	if _, err := api.CancelReconciliation(ctx, "checking", nil, []string{"older"}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("cancel pre-existing adjustment with empty draft: got %v, want ErrConflict", err)
	}
	if _, err := api.CancelReconciliation(ctx, "checking", nil, []string{"checkpoint"}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("cancel balance checkpoint as adjustment: got %v, want ErrInvalid", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("refused CancelReconciliation mutated store")
	}

	// Track a new tick in this draft: cancelling the new tick works while the pre-existing row stays protected.
	if _, err := api.SetCleared(ctx, "checking", true, "out"); err != nil {
		t.Fatal(err)
	}
	withOut := f.Store.Dump()
	if _, err := api.CancelReconciliation(ctx, "checking", []string{"coffee"}, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("cancel pre-existing cleared row with tracked draft: got %v, want ErrConflict", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), withOut) {
		t.Fatal("refused CancelReconciliation mutated store")
	}
	if _, err := api.CancelReconciliation(ctx, "checking", []string{"out"}, nil); err != nil {
		t.Fatalf("cancel draft-tracked tick failed: %v", err)
	}
	if !record(t, f, kernel.Transactions, "coffee").Cleared || record(t, f, kernel.Transactions, "out").Cleared {
		t.Fatal("expected coffee to stay cleared and out to be un-cleared")
	}
}

func TestFinishWithADifferenceNeedsTheOneThatWasShown(t *testing.T) {
	f, api := household(t)
	s, shown, other := statement(99_00, 5), usd(-1_00), usd(-2_00)
	if _, err := api.FinishReconciliation(t.Context(), "checking", accounts.Finish{Statement: s, Accepted: &other}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("a difference that is out of date: %v", err)
	}
	if _, err := api.FinishReconciliation(t.Context(), "checking", accounts.Finish{Statement: s, Accepted: &shown}); err != nil {
		t.Fatal(err)
	}
	past := record(t, f, kernel.Accounts, "checking").Reconciliations
	if len(past) != 1 || !past[0].Forced || past[0].DifferenceMinor != -1_00 {
		t.Fatalf("history = %+v", past)
	}
}

// A statement confirms the balance as of its last day, never takes a later confirmation back, and confirms
// nothing while a difference is left.
func TestAStatementConfirmsItsLastDay(t *testing.T) {
	for _, c := range []struct {
		name      string
		confirmed int
		forced    bool
		want      int
	}{{"an older confirmation", 2, false, 4}, {"never confirmed", 0, false, 4}, {"confirmed since", 9, false, 9}, {"with a difference", 2, true, 2}, {"never, with a difference", 0, true, 0}} {
		f, api := household(t)
		account := record(t, f, kernel.Accounts, "checking")
		account.BalanceAsOf = time.Time{}
		if c.confirmed > 0 {
			account.BalanceAsOf = day(c.confirmed)
		}
		kerneltest.Seed(t, f, kernel.Accounts, account)
		seen := against(t, api, "checking", accounts.Statement{Day: day(4)})
		finish := accounts.Finish{Statement: accounts.Statement{Balance: &seen.Cleared, Day: day(4)}}
		if c.forced {
			shown := usd(-1_00)
			finish = accounts.Finish{Statement: statement(seen.Cleared.Amount-1_00, 4), Accepted: &shown}
		}
		if _, err := api.FinishReconciliation(t.Context(), "checking", finish); err != nil {
			t.Fatal(err)
		}
		want := time.Time{}
		if c.want > 0 {
			want = day(c.want)
		}
		if got := record(t, f, kernel.Accounts, "checking").BalanceAsOf; !got.Equal(want) {
			t.Errorf("%s: confirmed as of %v, want %v", c.name, got, want)
		}
	}
}

// Somebody matches, then sets the balance by hand, and then believes the statement after all.
func TestTheSameStatementReplacesACorrectionMadeSince(t *testing.T) {
	f, api := household(t)
	ticked := against(t, api, "checking", accounts.Statement{Day: day(18)}).Cleared
	done := accounts.Finish{Statement: accounts.Statement{Balance: &ticked, Day: day(18)}}
	if _, err := api.FinishReconciliation(t.Context(), "checking", done); err != nil {
		t.Fatal(err)
	}
	matched := f.Store.Dump()
	if _, err := api.SetBalance(t.Context(), "checking", accounts.BalanceUpdate{EntryID: "guess", Target: usd(5_00), Description: "Correction"}); err != nil {
		t.Fatal(err)
	}
	got, err := api.FinishReconciliation(t.Context(), "checking", done)
	if err != nil || got.Replaced != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	if now := f.Store.Dump(); !reflect.DeepEqual(now, matched) {
		t.Errorf("the books are %v, not %v", now, matched)
	}
}

func TestAStatementCanBeKeptAndReopened(t *testing.T) {
	f, api := household(t)
	ctx, s := t.Context(), statement(100_00, 2)
	if _, err := api.KeepStatement(ctx, "checking", s); err != nil {
		t.Fatal(err)
	}
	resume := func() accounts.Reconciliation {
		t.Helper()
		got, err := api.Reconciliation(ctx, "checking", nil)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := resume(); !got.Resumed || *got.Statement.Balance != usd(100_00) || !got.Statement.Day.Equal(day(2)) || !got.Matches {
		t.Fatalf("resumed = %+v", got)
	}
	if _, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s}); err != nil {
		t.Fatal(err)
	}
	if got := resume(); got.Resumed {
		t.Fatal("a finished reconciliation is still kept as unfinished")
	}
	if again, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s}); err != nil || again.Receipt.Changed() {
		t.Fatalf("finishing the same again changed %v, %v", again.Receipt.Changed(), err)
	}
	if _, err := api.KeepStatement(ctx, "checking", s); err != nil {
		t.Fatal(err)
	}
	if _, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s}); err != nil || resume().Resumed || len(resume().History) != 1 {
		t.Fatalf("the same statement, begun and finished again, stays in work: %+v, %v", resume(), err)
	}
	if _, err := api.ReopenReconciliation(ctx, "checking", day(2)); err != nil {
		t.Fatal(err)
	}
	if got := resume(); !got.Resumed || *got.Statement.Balance != usd(100_00) || len(got.History) != 0 {
		t.Fatalf("reopened = %+v", got)
	}
	if _, err := api.ReopenReconciliation(ctx, "checking", day(2)); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("reopening twice: %v", err)
	}
	// Older versions kept whatever was typed.
	f, api = household(t)
	f.Store.Write(t, "appkv", reconcile.DraftKey("checking"), "12,,x|soon")
	if got := resume(); !got.Resumed || got.Statement.Balance != nil {
		t.Fatalf("an unreadable statement = %+v", got)
	}
}

func TestReconcilingRefusals(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "guess", AccountID: "checking", Date: day(2), Amount: usd(-1_00), Desc: "Correction", BalanceCheckpointAt: day(2)})
	before := f.Store.Dump()
	ctx, s := t.Context(), statement(1_00, 5)
	euro := money.New(1, "EUR")
	huge := usd(-1 << 63)
	errs := map[string]error{}
	_, errs["a row of another account"] = api.SetCleared(ctx, "savings", true, "coffee")
	_, errs["a correction"] = api.SetCleared(ctx, "checking", true, "coffee", "guess")
	_, errs["no balance"] = api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: accounts.Statement{Day: day(5)}})
	_, errs["archived"] = api.AdjustToStatement(ctx, "old", accounts.Adjustment{EntryID: "x", Statement: s})
	_, errs["a day to come"] = api.KeepStatement(ctx, "checking", accounts.Statement{Day: f.Clock.Now().AddDate(0, 0, 2)})
	_, errs["another currency"] = api.Reconciliation(ctx, "checking", &accounts.Statement{Balance: &euro, Day: day(5)})
	_, errs["too large"] = api.Reconciliation(ctx, "checking", &accounts.Statement{Balance: &huge, Day: day(5)})
	for name, err := range errs {
		if !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("%s: %v, want it refused", name, err)
		}
	}
	missing := map[string]error{}
	_, missing["reconciliation"] = api.Reconciliation(ctx, "gone", nil)
	_, missing["keep"] = api.KeepStatement(ctx, "gone", s)
	_, missing["finish"] = api.FinishReconciliation(ctx, "gone", accounts.Finish{Statement: s})
	_, missing["reopen"] = api.ReopenReconciliation(ctx, "gone", day(1))
	_, missing["tick"] = api.SetCleared(ctx, "checking", true, "gone")
	_, missing["cancel"] = api.CancelReconciliation(ctx, "checking", nil, []string{"gone"})
	for name, err := range missing {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s of something unknown: %v", name, err)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	refused := map[string]error{}
	_, refused["keep"] = api.KeepStatement(ctx, "checking", s)
	_, refused["tick"] = api.SetCleared(ctx, "checking", true, "coffee")
	_, refused["adjust"] = api.AdjustToStatement(ctx, "checking", accounts.Adjustment{EntryID: "x", Statement: s})
	_, refused["finish"] = api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s})
	_, refused["cancel"] = api.CancelReconciliation(ctx, "checking", nil, nil)
	_, refused["reopen"] = api.ReopenReconciliation(ctx, "checking", day(1))
	for name, err := range refused {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s by a viewer: %v", name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("a refused command changed something")
	}
}

func TestDiscardStatementClearsWarningKeepsLedgerAndUndoes(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()

	if _, err := api.KeepStatement(ctx, "checking", statement(90_00, 5)); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetCleared(ctx, "checking", true, "coffee"); err != nil {
		t.Fatal(err)
	}
	before := page(t, api, accounts.View{})
	if !slices.ContainsFunc(before.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.Unfinished }) {
		t.Fatalf("expected Unfinished concern before discard, got %+v", before.Concerns)
	}

	rec, err := api.DiscardStatement(ctx, "checking")
	if err != nil || !rec.Changed() {
		t.Fatalf("DiscardStatement = changed:%v err:%v", rec.Changed(), err)
	}
	after := page(t, api, accounts.View{})
	if slices.ContainsFunc(after.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.Unfinished }) {
		t.Fatalf("Unfinished concern still present after DiscardStatement: %+v", after.Concerns)
	}
	// Existing cleared row remains untouched in the ledger.
	coffee, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (domain.Transaction, error) {
		got, _, err := kernel.Get(r, kernel.Transactions, "coffee")
		return got, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !coffee.Cleared {
		t.Fatal("DiscardStatement should keep existing cleared ledger rows intact")
	}
	// Calling DiscardStatement again when no draft exists is an idempotent no-op.
	noop, err := api.DiscardStatement(ctx, "checking")
	if err != nil || noop.Changed() {
		t.Fatalf("second DiscardStatement = changed:%v err:%v, want false/nil", noop.Changed(), err)
	}
	// Undo brings back the unfinished statement warning.
	if _, err := f.Undo(ctx, rec); err != nil {
		t.Fatalf("Undo(DiscardStatement): %v", err)
	}
	undone := page(t, api, accounts.View{})
	if !slices.ContainsFunc(undone.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.Unfinished }) {
		t.Fatalf("expected Unfinished concern restored after Undo, got %+v", undone.Concerns)
	}
}

func TestStaleCancelAfterDiscardRefused(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Checking opens at 100.00; coffee is -4.00 (day 3).
	s := statement(90_00, 5)
	if _, err := api.KeepStatement(ctx, "checking", s); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetCleared(ctx, "checking", true, "coffee"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.AdjustToStatement(ctx, "checking", accounts.Adjustment{
		EntryID: "rest", Statement: s, Difference: usd(-6_00), Description: "Adjustment",
	}); err != nil {
		t.Fatal(err)
	}
	rec, err := api.DiscardStatement(ctx, "checking")
	if err != nil {
		t.Fatal(err)
	}
	afterDiscard := f.Store.Dump()

	for _, tc := range []struct {
		name   string
		ticked []string
		booked []string
	}{
		{"ticks and adjustment", []string{"coffee"}, []string{"rest"}},
		{"ticks only", []string{"coffee"}, nil},
		{"adjustment only", nil, []string{"rest"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := api.CancelReconciliation(ctx, "checking", tc.ticked, tc.booked); !errors.Is(err, kernel.ErrConflict) {
				t.Fatalf("stale CancelReconciliation after DiscardStatement: got %v, want ErrConflict", err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), afterDiscard) {
				t.Fatal("stale CancelReconciliation after DiscardStatement mutated store")
			}
			if !record(t, f, kernel.Transactions, "coffee").Cleared {
				t.Fatal("coffee should remain cleared after refused CancelReconciliation")
			}
			if !exists(t, f, kernel.Transactions, reconcile.AdjustmentID("rest")) {
				t.Fatal("adjustment rest should remain present after refused CancelReconciliation")
			}
		})
	}

	// Undo of DiscardStatement restores the active draft cleanly.
	if _, err := f.Undo(ctx, rec); err != nil {
		t.Fatalf("Undo(DiscardStatement): %v", err)
	}
	resumed, err := api.Reconciliation(ctx, "checking", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !resumed.Resumed {
		t.Fatal("expected active draft resumed after Undo(DiscardStatement)")
	}
	if len(resumed.Ticked) != 1 || resumed.Ticked[0].ID != "coffee" {
		t.Fatalf("resumed.Ticked = %+v, want [coffee]", resumed.Ticked)
	}
	if len(resumed.BookedIDs) != 1 || resumed.BookedIDs[0] != reconcile.AdjustmentID("rest") {
		t.Fatalf("resumed.BookedIDs = %+v, want [%s]", resumed.BookedIDs, reconcile.AdjustmentID("rest"))
	}
}

func TestStaleCancelCannotDeleteRetainedAdjustmentAfterRecheck(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Checking opens at 100.00; coffee is -4.00 (day 3).
	s := statement(90_00, 5)
	if _, err := api.KeepStatement(ctx, "checking", s); err != nil {
		t.Fatal(err)
	}
	if _, err := api.AdjustToStatement(ctx, "checking", accounts.Adjustment{
		EntryID: "rest", Statement: s, Difference: usd(-10_00), Description: "Adjustment",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.DiscardStatement(ctx, "checking"); err != nil {
		t.Fatal(err)
	}

	// Uncheck and recheck the retained adjustment strictly after StatementSince so its ClearedAt moves forward.
	adjID := reconcile.AdjustmentID("rest")
	f.Clock.Set(f.Clock.Now().Add(time.Hour))
	if _, err := api.SetCleared(ctx, "checking", false, adjID); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetCleared(ctx, "checking", true, adjID); err != nil {
		t.Fatal(err)
	}
	beforeCancel := f.Store.Dump()

	if _, err := api.CancelReconciliation(ctx, "checking", nil, []string{"rest"}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("stale CancelReconciliation after recheck: got %v, want ErrConflict", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), beforeCancel) {
		t.Fatal("stale CancelReconciliation after recheck mutated store")
	}
	if !exists(t, f, kernel.Transactions, adjID) {
		t.Fatalf("retained adjustment %s should remain in store after refused CancelReconciliation", adjID)
	}
}
