// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func TestSetAsideGoalAdvancesAfterAutoMatchMarkPaidAndSkip(t *testing.T) {
	setupIns := func(t *testing.T) (*kerneltest.Fixture, API) {
		t.Helper()
		f, api := setup(t, bill("gym", day(3, 15)))
		f.Clock.Set(day(6, 15))
		if _, err := api.Add(t.Context(), Draft{
			ID: "car-ins", Name: "Car Insurance", Amount: usd(-1200_00),
			Cadence: domain.CadenceYearly, NextDue: day(6, 15),
			AccountID: "chk", CategoryID: "fun", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("initial goal TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
		return f, api
	}

	want2027 := time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC)

	t.Run("auto-match advances target date and delete reopens", func(t *testing.T) {
		f, _ := setupIns(t)
		receipt, err := f.Do(t.Context(), kernel.Command{
			Name: "test.import", Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				return kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "ins-pay", AccountID: "chk", Date: day(6, 15),
					Payee: "Car Insurance", CategoryID: "fun", Amount: usd(-1200_00),
				})
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
			t.Fatalf("after auto-match TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
		}
		// Exact Undo brings TargetDate back to 2026-06-15.
		undoRec, err := f.Kernel.Undo(t.Context(), receipt)
		if err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("after Undo TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
		// Redo advances it back to 2027-06-15.
		if _, err := f.Kernel.Undo(t.Context(), undoRec); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
			t.Fatalf("after Redo TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
		}
		// Deleting the matched transaction reopens 2026-06-15 and pulls TargetDate back.
		mustDo(t, f, func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Transactions, "ins-pay")
			return err
		})
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("after deleting matched txn TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
	})

	t.Run("MarkPaid advances target date with exact undo", func(t *testing.T) {
		f, api := setupIns(t)
		receipt, err := api.MarkPaid(t.Context(), "recurring:car-ins", day(6, 15))
		if err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
			t.Fatalf("after MarkPaid TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
		}
		if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("after Undo TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
	})

	t.Run("Skip advances target date with exact undo", func(t *testing.T) {
		f, api := setupIns(t)
		receipt, err := api.Skip(t.Context(), "car-ins", day(6, 15))
		if err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
			t.Fatalf("after Skip TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
		}
		if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("after Undo TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
	})
}

func TestSetAsideGoalPausesOnBillPauseAndCancel(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	f.Clock.Set(day(3, 18))
	if _, err := api.Add(t.Context(), Draft{
		ID: "car-ins", Name: "Car Insurance", Amount: usd(-1200_00),
		Cadence: domain.CadenceYearly, NextDue: day(9, 15),
		AccountID: "chk", CategoryID: "fun", SetAside: true,
	}); err != nil {
		t.Fatal(err)
	}
	assertActive := func(step string, wantCurrent int64) {
		t.Helper()
		all := goals(t, f)
		if len(all) != 1 {
			t.Fatalf("%s: got %d goals, want 1", step, len(all))
		}
		g := all[0]
		if g.CurrentAmount != usd(wantCurrent) {
			t.Fatalf("%s: CurrentAmount = %s, want %s", step, g.CurrentAmount, usd(wantCurrent))
		}
		hh, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
		if err != nil {
			t.Fatal(err)
		}
		gp, err := goalplan.Of(g, kernelread.Rates(hh), f.Today())
		if err != nil {
			t.Fatal(err)
		}
		if gp.Paused || gp.Needs.IsZero() {
			t.Fatalf("%s: expected active goal demanding monthly contribution, got Paused=%v Needs=%s", step, gp.Paused, gp.Needs)
		}
	}
	assertStopped := func(step string, wantCurrent int64) {
		t.Helper()
		all := goals(t, f)
		if wantCurrent == 0 && len(all) == 0 {
			return
		}
		if len(all) != 1 {
			t.Fatalf("%s: got %d goals, want 1 (preserving %s)", step, len(all), usd(wantCurrent))
		}
		g := all[0]
		if g.CurrentAmount != usd(wantCurrent) {
			t.Fatalf("%s: CurrentAmount = %s, want %s", step, g.CurrentAmount, usd(wantCurrent))
		}
		hh, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
		if err != nil {
			t.Fatal(err)
		}
		gp, err := goalplan.Of(g, kernelread.Rates(hh), f.Today())
		if err != nil {
			t.Fatal(err)
		}
		if !gp.Paused || !gp.Needs.IsZero() {
			t.Fatalf("%s: expected paused goal with $0 need, got Paused=%v Needs=%s", step, gp.Paused, gp.Needs)
		}
	}

	assertActive("initial", 0)

	// 1. Pause empty bill -> stopped ($0 need), resume -> active again.
	recPause, err := api.Pause(t.Context(), "car-ins", true)
	if err != nil {
		t.Fatal(err)
	}
	assertStopped("paused (empty)", 0)
	if _, err := f.Kernel.Undo(t.Context(), recPause); err != nil {
		t.Fatal(err)
	}
	assertActive("undo pause", 0)
	if _, err := api.Pause(t.Context(), "car-ins", true); err != nil {
		t.Fatal(err)
	}
	assertStopped("paused again", 0)
	if _, err := api.Pause(t.Context(), "car-ins", false); err != nil {
		t.Fatal(err)
	}
	assertActive("resumed", 0)

	// 2. Cancel empty bill -> goal removed, undo/uncancel -> restored.
	recCancel, err := api.Cancel(t.Context(), "Car Insurance")
	if err != nil {
		t.Fatal(err)
	}
	if got := goals(t, f); len(got) != 0 {
		t.Fatalf("cancelled (empty): got %d goals, want 0", len(got))
	}
	if _, err := f.Kernel.Undo(t.Context(), recCancel); err != nil {
		t.Fatal(err)
	}
	assertActive("undo cancel (empty)", 0)
	if _, err := api.Cancel(t.Context(), "Car Insurance"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Uncancel(t.Context(), "Car Insurance"); err != nil {
		t.Fatal(err)
	}
	assertActive("uncancel (empty)", 0)

	// 3. Seed saved money ($300), pause and cancel -> money preserved and $0 need!
	mustDo(t, f, func(tx *kernel.Tx) error {
		g, ok, err := kernel.Get(tx, kernel.Goals, "set-aside-car-ins")
		if err != nil || !ok {
			t.Fatalf("missing goal: ok=%v err=%v", ok, err)
		}
		g.CurrentAmount = usd(300_00)
		return kernel.Put(tx, kernel.Goals, g)
	})
	if _, err := api.Pause(t.Context(), "car-ins", true); err != nil {
		t.Fatal(err)
	}
	assertStopped("paused ($300 saved)", 300_00)
	if _, err := api.Pause(t.Context(), "car-ins", false); err != nil {
		t.Fatal(err)
	}
	assertActive("resumed ($300 saved)", 300_00)
	recCancelSaved, err := api.Cancel(t.Context(), "Car Insurance")
	if err != nil {
		t.Fatal(err)
	}
	assertStopped("cancelled ($300 saved)", 300_00)
	if _, err := f.Kernel.Undo(t.Context(), recCancelSaved); err != nil {
		t.Fatal(err)
	}
	assertActive("undo cancel ($300 saved)", 300_00)
	if _, err := api.Cancel(t.Context(), "Car Insurance"); err != nil {
		t.Fatal(err)
	}
	assertStopped("cancelled again ($300 saved)", 300_00)
	if _, err := api.Uncancel(t.Context(), "Car Insurance"); err != nil {
		t.Fatal(err)
	}
	assertActive("uncancel ($300 saved)", 300_00)
}

func TestIncomeCannotSetAside(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	f.Clock.Set(day(3, 18))
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Categories, domain.Category{ID: "inc", Name: "Bonus", Kind: domain.KindIncome})
	})

	t.Run("uncategorized yearly income ignores SetAside", func(t *testing.T) {
		if _, err := api.Add(t.Context(), Draft{
			ID: "bonus-plain", Name: "Annual Bonus", Amount: usd(2400_00),
			Cadence: domain.CadenceYearly, NextDue: day(12, 15),
			AccountID: "chk", SetAside: true,
		}); err != nil {
			t.Fatalf("Add failed: %v", err)
		}
		if got := goals(t, f); len(got) != 0 {
			t.Fatalf("created goal for income: %+v", got)
		}
		d, err := api.Item(t.Context(), "bonus-plain")
		if err != nil {
			t.Fatal(err)
		}
		if d.SetAside {
			t.Fatalf("income Detail.SetAside = true, want false")
		}
		if item(t, f, "bonus-plain").SmoothIntoBudgets {
			t.Fatalf("stored income SmoothIntoBudgets = true, want false")
		}
	})

	t.Run("categorized yearly income ignores SetAside without categories.rule.spends", func(t *testing.T) {
		if _, err := api.Add(t.Context(), Draft{
			ID: "bonus-cat", Name: "Annual Bonus Cat", Amount: usd(2400_00),
			Cadence: domain.CadenceYearly, NextDue: day(12, 15),
			AccountID: "chk", CategoryID: "inc", SetAside: true,
		}); err != nil {
			t.Fatalf("Add failed: %v", err)
		}
		if got := goals(t, f); len(got) != 0 {
			t.Fatalf("created goal for categorized income: %+v", got)
		}
		d, err := api.Item(t.Context(), "bonus-cat")
		if err != nil {
			t.Fatal(err)
		}
		if d.SetAside {
			t.Fatalf("categorized income Detail.SetAside = true, want false")
		}
	})
}

func TestSetAsideGoalAdvancesWhenDebtBillPaidByTransfer(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	f.Clock.Set(day(6, 15))
	mustDo(t, f, func(tx *kernel.Tx) error {
		card := creditCard("card", "Visa", "USD", -2000_00, 50_00, 15)
		return kernel.Create(tx, kernel.Accounts, card)
	})
	if _, err := api.Add(t.Context(), Draft{
		ID: "yr-debt", Name: "Annual Card Paydown", Amount: usd(-1200_00),
		Cadence: domain.CadenceYearly, NextDue: day(6, 15),
		AccountID: "chk", PaysAccountID: "card", CategoryID: "fun", SetAside: true,
	}); err != nil {
		t.Fatal(err)
	}
	if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
		t.Fatalf("initial goal TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
	}

	// Book a transfer paying the debt (covers the yearly bill plus the card minimum).
	xfer, err := f.Do(t.Context(), kernel.Command{
		Name: "test.transfer", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			out := domain.Transaction{
				ID: "x-out", AccountID: "chk", TransferAccountID: "card", TransferGroupID: "g1",
				Date: day(6, 15), Payee: "Visa", Amount: usd(-1250_00),
			}
			in := domain.Transaction{
				ID: "x-in", AccountID: "card", TransferAccountID: "chk", TransferGroupID: "g1",
				Date: day(6, 15), Payee: "Checking", Amount: usd(1250_00),
			}
			if err := kernel.Create(tx, kernel.Transactions, out); err != nil {
				return err
			}
			return kernel.Create(tx, kernel.Transactions, in)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	want2027 := time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC)
	if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
		t.Fatalf("after transfer TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
	}

	// Check monthly demand on 2026-07-01 ($1,200 / 12 = $100/mo, not $1,200/mo).
	f.Clock.Set(day(7, 1))
	hh, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
	if err != nil {
		t.Fatal(err)
	}
	gp, err := goalplan.Of(goals(t, f)[0], kernelread.Rates(hh), f.Today())
	if err != nil {
		t.Fatal(err)
	}
	if gp.Needs != usd(100_00) {
		t.Fatalf("on 2026-07-01 goal Needs = %s, want $100.00", gp.Needs)
	}

	// Exact Undo brings TargetDate back to 2026-06-15; Redo advances again.
	f.Clock.Set(day(6, 15))
	undoRec, err := f.Kernel.Undo(t.Context(), xfer)
	if err != nil {
		t.Fatal(err)
	}
	if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
		t.Fatalf("after Undo TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
	}
	if _, err := f.Kernel.Undo(t.Context(), undoRec); err != nil {
		t.Fatal(err)
	}
	if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
		t.Fatalf("after Redo TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
	}
}

func TestSetAsideGoalRestoredAfterCancelPauseUncancelResume(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	f.Clock.Set(day(3, 18))
	if _, err := api.Add(t.Context(), Draft{
		ID: "ins", Name: "Car Insurance", Amount: usd(-1200_00),
		Cadence: domain.CadenceYearly, NextDue: day(9, 15),
		AccountID: "chk", CategoryID: "fun", SetAside: true,
	}); err != nil {
		t.Fatal(err)
	}
	if len(goals(t, f)) != 1 {
		t.Fatalf("initial goals = %d, want 1", len(goals(t, f)))
	}
	if _, err := api.Cancel(t.Context(), "Car Insurance"); err != nil {
		t.Fatal(err)
	}
	if len(goals(t, f)) != 0 {
		t.Fatalf("after Cancel goals = %d, want 0", len(goals(t, f)))
	}
	if _, err := api.Pause(t.Context(), "ins", true); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Uncancel(t.Context(), "Car Insurance"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Pause(t.Context(), "ins", false); err != nil {
		t.Fatal(err)
	}
	all := goals(t, f)
	if len(all) != 1 || all[0].ID != "set-aside-ins" || !all[0].PausedUntil.IsZero() {
		t.Fatalf("after Cancel->Pause->Uncancel->Resume goals = %+v, want 1 active set-aside-ins goal", all)
	}
}

func TestSetAsideGoalPausesWhenDebtPaidOffByTransfer(t *testing.T) {
	setupCard := func(t *testing.T, cad domain.RecurringCadence, saved int64) (*kerneltest.Fixture, API) {
		t.Helper()
		f, api := setup(t, bill("gym", day(3, 15)))
		f.Clock.Set(day(6, 15))
		mustDo(t, f, func(tx *kernel.Tx) error {
			card := creditCard("card", "Visa", "USD", -2000_00, 50_00, 15)
			return kernel.Create(tx, kernel.Accounts, card)
		})
		if _, err := api.Add(t.Context(), Draft{
			ID: "yr-debt", Name: "Card Paydown", Amount: usd(-1200_00),
			Cadence: cad, NextDue: day(6, 15),
			AccountID: "chk", PaysAccountID: "card", CategoryID: "fun", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
		if saved > 0 {
			mustDo(t, f, func(tx *kernel.Tx) error {
				g, ok, err := kernel.Get(tx, kernel.Goals, "set-aside-yr-debt")
				if err != nil || !ok {
					t.Fatalf("missing goal: ok=%v err=%v", ok, err)
				}
				g.CurrentAmount = usd(saved)
				return kernel.Put(tx, kernel.Goals, g)
			})
		}
		return f, api
	}
	planOf := func(t *testing.T, f *kerneltest.Fixture, g domain.Goal) goalplan.Goal {
		t.Helper()
		hh, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
		if err != nil {
			t.Fatal(err)
		}
		gp, err := goalplan.Of(g, kernelread.Rates(hh), f.Today())
		if err != nil {
			t.Fatal(err)
		}
		return gp
	}
	payoff := func(t *testing.T, f *kerneltest.Fixture, outID, inID, groupID string) kernel.Receipt {
		t.Helper()
		rec, err := f.Do(t.Context(), kernel.Command{
			Name: "test.transfer", Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: outID, AccountID: "chk", TransferAccountID: "card", TransferGroupID: groupID,
					Date: day(6, 15), Payee: "Visa", Amount: usd(-2000_00),
				}); err != nil {
					return err
				}
				return kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: inID, AccountID: "card", TransferAccountID: "chk", TransferGroupID: groupID,
					Date: day(6, 15), Payee: "Checking", Amount: usd(2000_00),
				})
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}

	t.Run("full payoff pauses preserving saved money and resumes on undo delete or new charge", func(t *testing.T) {
		f, _ := setupCard(t, domain.CadenceYearly, 300_00)
		rec := payoff(t, f, "x1-out", "x1-in", "g1")

		f.Clock.Set(day(7, 1))
		all := goals(t, f)
		if len(all) != 1 {
			t.Fatalf("after payoff got %d goals, want 1", len(all))
		}
		if gp := planOf(t, f, all[0]); !all[0].PausedUntil.Equal(pausedForever) || !gp.Paused || !gp.Needs.IsZero() || all[0].CurrentAmount != usd(300_00) {
			t.Fatalf("after full payoff on 2026-07-01: PausedUntil=%s Paused=%v Needs=%s Current=%s (want pausedForever, paused, $0.00, $300.00)",
				all[0].PausedUntil.Format(time.DateOnly), gp.Paused, gp.Needs, all[0].CurrentAmount)
		}

		// Undo & Redo are exact.
		f.Clock.Set(day(6, 15))
		undoRec, err := f.Kernel.Undo(t.Context(), rec)
		if err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.IsZero() || !g.TargetDate.Equal(day(6, 15)) || g.CurrentAmount != usd(300_00) {
			t.Fatalf("after Undo: PausedUntil=%s TargetDate=%s Current=%s", g.PausedUntil.Format(time.DateOnly), g.TargetDate.Format(time.DateOnly), g.CurrentAmount)
		}
		if _, err := f.Kernel.Undo(t.Context(), undoRec); err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.Equal(pausedForever) {
			t.Fatalf("after Redo: PausedUntil=%s, want pausedForever", g.PausedUntil.Format(time.DateOnly))
		}

		// Deleting the transfer directly resumes the active goal.
		mustDo(t, f, func(tx *kernel.Tx) error {
			if _, err := kernel.Delete(tx, kernel.Transactions, "x1-out"); err != nil {
				return err
			}
			_, err := kernel.Delete(tx, kernel.Transactions, "x1-in")
			return err
		})
		if g := goals(t, f)[0]; !g.PausedUntil.IsZero() || !g.TargetDate.Equal(day(6, 15)) {
			t.Fatalf("after deleting payoff transfer: PausedUntil=%s TargetDate=%s, want active 2026-06-15", g.PausedUntil.Format(time.DateOnly), g.TargetDate.Format(time.DateOnly))
		}

		// Paying off again pauses it; adding a new charge on the card later resumes it.
		payoff(t, f, "x2-out", "x2-in", "g2")
		if g := goals(t, f)[0]; !g.PausedUntil.Equal(pausedForever) {
			t.Fatalf("after second payoff: PausedUntil=%s, want pausedForever", g.PausedUntil.Format(time.DateOnly))
		}
		f.Clock.Set(day(6, 20))
		chargeRec, err := f.Do(t.Context(), kernel.Command{
			Name: "test.charge", Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				return kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "chg1", AccountID: "card", Date: day(6, 20),
					Payee: "Flight", CategoryID: "fun", Amount: usd(-1500_00),
				})
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.IsZero() || g.CurrentAmount != usd(300_00) {
			t.Fatalf("after new charge on card: PausedUntil=%s Current=%s, want active $300.00", g.PausedUntil.Format(time.DateOnly), g.CurrentAmount)
		}
		// Undoing the new charge pauses the goal again cleanly.
		if _, err := f.Kernel.Undo(t.Context(), chargeRec); err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.Equal(pausedForever) {
			t.Fatalf("after undoing new charge: PausedUntil=%s, want pausedForever", g.PausedUntil.Format(time.DateOnly))
		}
	})

	t.Run("quarterly empty goal pauses on full payoff and resumes on undo", func(t *testing.T) {
		f, _ := setupCard(t, domain.CadenceQuarterly, 0)
		rec := payoff(t, f, "q-out", "q-in", "qg1")
		f.Clock.Set(day(7, 1))
		g := goals(t, f)[0]
		if gp := planOf(t, f, g); !g.PausedUntil.Equal(pausedForever) || !gp.Paused || !gp.Needs.IsZero() {
			t.Fatalf("quarterly after payoff: PausedUntil=%s Paused=%v Needs=%s", g.PausedUntil.Format(time.DateOnly), gp.Paused, gp.Needs)
		}
		f.Clock.Set(day(6, 15))
		if _, err := f.Kernel.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.IsZero() {
			t.Fatalf("quarterly after Undo: PausedUntil=%s, want zero", g.PausedUntil.Format(time.DateOnly))
		}
	})
}

func TestCancelSmoothedBillWithAllocationsKeepsPausedGoal(t *testing.T) {
	setupBill := func(t *testing.T, allocs []domain.GoalAllocation) (*kerneltest.Fixture, API) {
		t.Helper()
		f, api := setup(t, bill("gym", day(3, 15)))
		f.Clock.Set(day(3, 15))
		if _, err := api.Add(t.Context(), Draft{
			ID: "ins", Name: "Car Insurance", Amount: usd(-1200_00),
			Cadence: domain.CadenceYearly, NextDue: day(9, 15),
			AccountID: "chk", CategoryID: "fun", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
		if len(allocs) > 0 {
			mustDo(t, f, func(tx *kernel.Tx) error {
				g, ok, err := kernel.Get(tx, kernel.Goals, "set-aside-ins")
				if err != nil || !ok {
					t.Fatalf("missing goal: ok=%v err=%v", ok, err)
				}
				g.Allocations = allocs
				return kernel.Put(tx, kernel.Goals, g)
			})
		}
		return f, api
	}
	planOf := func(t *testing.T, f *kerneltest.Fixture, g domain.Goal) goalplan.Goal {
		t.Helper()
		hh, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
		if err != nil {
			t.Fatal(err)
		}
		gp, err := goalplan.Of(g, kernelread.Rates(hh), f.Today())
		if err != nil {
			t.Fatal(err)
		}
		return gp
	}

	t.Run("earmarked USD in Allocations stays paused on cancel with exact undo and redo", func(t *testing.T) {
		f, api := setupBill(t, []domain.GoalAllocation{{AccountID: "chk", Amount: usd(600_00)}})
		rec, err := api.Cancel(t.Context(), "Car Insurance")
		if err != nil {
			t.Fatal(err)
		}
		all := goals(t, f)
		if len(all) != 1 {
			t.Fatalf("cancelled with $600 in Allocations: got %d goals, want 1", len(all))
		}
		g := all[0]
		if !g.PausedUntil.Equal(pausedForever) || g.AllocatedMinor() != 600_00 || !g.CurrentAmount.IsZero() {
			t.Fatalf("after cancel: PausedUntil=%s Allocated=%d Current=%s, want pausedForever, 60000, $0.00",
				g.PausedUntil.Format(time.DateOnly), g.AllocatedMinor(), g.CurrentAmount)
		}
		if gp := planOf(t, f, g); !gp.Paused || !gp.Needs.IsZero() || gp.Have != usd(600_00) {
			t.Fatalf("plan after cancel: Paused=%v Needs=%s Have=%s, want paused, $0.00, $600.00", gp.Paused, gp.Needs, gp.Have)
		}

		// Exact Undo restores the active goal with $600 still earmarked.
		undoRec, err := f.Kernel.Undo(t.Context(), rec)
		if err != nil {
			t.Fatal(err)
		}
		g = goals(t, f)[0]
		if !g.PausedUntil.IsZero() || g.AllocatedMinor() != 600_00 {
			t.Fatalf("after Undo: PausedUntil=%s Allocated=%d, want active with 60000", g.PausedUntil.Format(time.DateOnly), g.AllocatedMinor())
		}
		if gp := planOf(t, f, g); gp.Paused || gp.Needs.IsZero() || gp.Have != usd(600_00) {
			t.Fatalf("plan after Undo: Paused=%v Needs=%s Have=%s, want active with need and $600.00", gp.Paused, gp.Needs, gp.Have)
		}

		// Exact Redo pauses it again while keeping $600 earmarked.
		if _, err := f.Kernel.Undo(t.Context(), undoRec); err != nil {
			t.Fatal(err)
		}
		g = goals(t, f)[0]
		if !g.PausedUntil.Equal(pausedForever) || g.AllocatedMinor() != 600_00 {
			t.Fatalf("after Redo: PausedUntil=%s Allocated=%d, want pausedForever with 60000", g.PausedUntil.Format(time.DateOnly), g.AllocatedMinor())
		}

		// Uncancel restores the active goal with $600 still earmarked.
		if _, err := api.Uncancel(t.Context(), "Car Insurance"); err != nil {
			t.Fatal(err)
		}
		g = goals(t, f)[0]
		if !g.PausedUntil.IsZero() || g.AllocatedMinor() != 600_00 {
			t.Fatalf("after Uncancel: PausedUntil=%s Allocated=%d, want active with 60000", g.PausedUntil.Format(time.DateOnly), g.AllocatedMinor())
		}
	})

	t.Run("zero-only allocation still deletes on cancel", func(t *testing.T) {
		f, api := setupBill(t, []domain.GoalAllocation{{AccountID: "chk", Amount: usd(0)}})
		if _, err := api.Cancel(t.Context(), "Car Insurance"); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f); len(got) != 0 {
			t.Fatalf("cancelled with only $0 allocation: got %d goals, want 0", len(got))
		}
	})
}

func TestSetAsideGoalPausesOnAccountEditZeroAndArchive(t *testing.T) {
	setupCard := func(t *testing.T) (*kerneltest.Fixture, API) {
		t.Helper()
		f, api := setup(t, bill("gym", day(3, 15)))
		f.Clock.Set(day(6, 15))
		mustDo(t, f, func(tx *kernel.Tx) error {
			card := creditCard("card", "Visa", "USD", -2000_00, 50_00, 15)
			return kernel.Create(tx, kernel.Accounts, card)
		})
		if _, err := api.Add(t.Context(), Draft{
			ID: "yr-debt", Name: "Card Paydown", Amount: usd(-1200_00),
			Cadence: domain.CadenceYearly, NextDue: day(6, 15),
			AccountID: "chk", PaysAccountID: "card", CategoryID: "fun", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
		mustDo(t, f, func(tx *kernel.Tx) error {
			g, ok, err := kernel.Get(tx, kernel.Goals, "set-aside-yr-debt")
			if err != nil || !ok {
				t.Fatalf("missing goal: ok=%v err=%v", ok, err)
			}
			g.CurrentAmount = usd(300_00)
			return kernel.Put(tx, kernel.Goals, g)
		})
		return f, api
	}
	planOf := func(t *testing.T, f *kerneltest.Fixture, g domain.Goal) goalplan.Goal {
		t.Helper()
		hh, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
		if err != nil {
			t.Fatal(err)
		}
		gp, err := goalplan.Of(g, kernelread.Rates(hh), f.Today())
		if err != nil {
			t.Fatal(err)
		}
		return gp
	}

	t.Run("editing opening balance to zero pauses goal and undo resumes", func(t *testing.T) {
		f, _ := setupCard(t)
		rec, err := f.Do(t.Context(), kernel.Command{
			Name: "test.account.zero", Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				a, ok, err := kernel.Get(tx, kernel.Accounts, "card")
				if err != nil || !ok {
					t.Fatalf("missing card: ok=%v err=%v", ok, err)
				}
				a.OpeningBalance = usd(0)
				return kernel.Put(tx, kernel.Accounts, a)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(day(7, 1))
		g := goals(t, f)[0]
		if gp := planOf(t, f, g); !g.PausedUntil.Equal(pausedForever) || !gp.Paused || !gp.Needs.IsZero() || g.CurrentAmount != usd(300_00) {
			t.Fatalf("after opening balance zero on 2026-07-01: PausedUntil=%s Paused=%v Needs=%s Current=%s",
				g.PausedUntil.Format(time.DateOnly), gp.Paused, gp.Needs, g.CurrentAmount)
		}
		f.Clock.Set(day(6, 15))
		undoRec, err := f.Kernel.Undo(t.Context(), rec)
		if err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.IsZero() || g.CurrentAmount != usd(300_00) {
			t.Fatalf("after Undo: PausedUntil=%s Current=%s, want active $300.00", g.PausedUntil.Format(time.DateOnly), g.CurrentAmount)
		}
		if _, err := f.Kernel.Undo(t.Context(), undoRec); err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.Equal(pausedForever) {
			t.Fatalf("after Redo: PausedUntil=%s, want pausedForever", g.PausedUntil.Format(time.DateOnly))
		}
		// Raising opening balance back resumes the goal.
		mustDo(t, f, func(tx *kernel.Tx) error {
			a, ok, err := kernel.Get(tx, kernel.Accounts, "card")
			if err != nil || !ok {
				t.Fatalf("missing card: ok=%v err=%v", ok, err)
			}
			a.OpeningBalance = usd(-1500_00)
			return kernel.Put(tx, kernel.Accounts, a)
		})
		if g := goals(t, f)[0]; !g.PausedUntil.IsZero() || g.CurrentAmount != usd(300_00) {
			t.Fatalf("after restoring debt balance: PausedUntil=%s Current=%s, want active $300.00", g.PausedUntil.Format(time.DateOnly), g.CurrentAmount)
		}
	})

	t.Run("archiving followed debt pauses goal and unarchiving resumes", func(t *testing.T) {
		f, _ := setupCard(t)
		rec, err := f.Do(t.Context(), kernel.Command{
			Name: "test.account.archive", Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				a, ok, err := kernel.Get(tx, kernel.Accounts, "card")
				if err != nil || !ok {
					t.Fatalf("missing card: ok=%v err=%v", ok, err)
				}
				a.Archived = true
				return kernel.Put(tx, kernel.Accounts, a)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(day(7, 1))
		g := goals(t, f)[0]
		if gp := planOf(t, f, g); !g.PausedUntil.Equal(pausedForever) || !gp.Paused || !gp.Needs.IsZero() || g.CurrentAmount != usd(300_00) {
			t.Fatalf("after archive on 2026-07-01: PausedUntil=%s Paused=%v Needs=%s Current=%s",
				g.PausedUntil.Format(time.DateOnly), gp.Paused, gp.Needs, g.CurrentAmount)
		}
		f.Clock.Set(day(6, 15))
		undoRec, err := f.Kernel.Undo(t.Context(), rec)
		if err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.IsZero() || g.CurrentAmount != usd(300_00) {
			t.Fatalf("after Undo archive: PausedUntil=%s Current=%s, want active $300.00", g.PausedUntil.Format(time.DateOnly), g.CurrentAmount)
		}
		if _, err := f.Kernel.Undo(t.Context(), undoRec); err != nil {
			t.Fatal(err)
		}
		if g := goals(t, f)[0]; !g.PausedUntil.Equal(pausedForever) {
			t.Fatalf("after Redo archive: PausedUntil=%s, want pausedForever", g.PausedUntil.Format(time.DateOnly))
		}
		// Unarchiving resumes the goal.
		mustDo(t, f, func(tx *kernel.Tx) error {
			a, ok, err := kernel.Get(tx, kernel.Accounts, "card")
			if err != nil || !ok {
				t.Fatalf("missing card: ok=%v err=%v", ok, err)
			}
			a.Archived = false
			return kernel.Put(tx, kernel.Accounts, a)
		})
		if g := goals(t, f)[0]; !g.PausedUntil.IsZero() || g.CurrentAmount != usd(300_00) {
			t.Fatalf("after unarchive: PausedUntil=%s Current=%s, want active $300.00", g.PausedUntil.Format(time.DateOnly), g.CurrentAmount)
		}
	})
}
