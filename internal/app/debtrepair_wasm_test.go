// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// positiveCard stores what is owed as positive.
var positiveCard = domain.Account{ID: "old-card", Name: "Old card", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
	LiabilitySign: domain.LiabilityPositiveOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(500_00, "USD")}

// oldDebt is a household with a positiveCard. save stands for the storage a copy goes to, and gets the
// copies.
func oldDebt(t *testing.T, save func(copies map[string]string) error) *appstate.App {
	t.Helper()
	a := solp1App(t)
	if err := a.PutAccount(positiveCard); err != nil {
		t.Fatal(err)
	}
	noDebtChecked(t, save)
	return a
}

// noDebtChecked is the state right after the start: no debt was looked at yet.
func noDebtChecked(t *testing.T, save func(copies map[string]string) error) {
	t.Helper()
	forget := func() {
		if debtRepair.again != nil {
			debtRepair.again.Stop()
		}
		debtRepair.running, debtRepair.failed, debtRepair.again = false, false, nil
		debtRepair.round = syncstate.FirstRound{Patience: 30 * time.Second}
	}
	forget()
	restore := uistate.SetCheckpointCommitForTest(func(values, _ map[string]string, done func(error)) { done(save(values)) })
	t.Cleanup(func() {
		restore()
		forget()
	})
}

func oldCard(t *testing.T, a *appstate.App) domain.Account {
	t.Helper()
	card, found, err := a.Store().GetAccount("old-card")
	if err != nil || !found {
		t.Fatalf("the card is gone: %v", err)
	}
	return card
}

func TestAnOldDebtIsConvertedOnceAndItsOriginalKept(t *testing.T) {
	var copies []map[string]string
	a := oldDebt(t, func(values map[string]string) error {
		copies = append(copies, values)
		return nil
	})
	repairDebts()
	repairDebts()
	card := oldCard(t, a)
	if card.LiabilitySign != domain.LiabilityNegativeOwed || card.OpeningBalance.Amount != -500_00 || card.DebtRepair == nil {
		t.Fatalf("the card was not converted: %+v", card)
	}
	if len(copies) != 1 {
		t.Fatalf("%d copies for one conversion", len(copies))
	}
	for key, value := range copies[0] {
		if !strings.HasSuffix(key, card.DebtRepair.Copy) {
			continue
		}
		original, err := store.Import([]byte(value))
		if err != nil {
			t.Fatal(err)
		}
		for _, was := range original.Accounts {
			if was.ID == card.ID && was.LiabilitySign == domain.LiabilityPositiveOwed && was.OpeningBalance.Amount == 500_00 {
				return
			}
		}
	}
	t.Error("the copy does not have the card as it was")
}

// checkpointStore keeps the copies like the browser does. The key of the index has no id in it.
func checkpointStore(t *testing.T) (save func(map[string]string) error) {
	t.Helper()
	var keys []string
	t.Cleanup(func() {
		for _, key := range keys {
			browserstore.Remove(key)
		}
	})
	return func(values map[string]string) error {
		for key, value := range values {
			keys = append(keys, key)
			browserstore.Set(key, value)
		}
		return nil
	}
}

// Whoever restores the copy gets the household as it was. Then the debts are corrected again, and the
// copy of that state takes the place of the first one, so that they do not pile up. Copies for entries
// that come in later replace each other as well, and none takes the place of a person's own.
func TestCopiesDoNotPileUp(t *testing.T) {
	a := oldDebt(t, checkpointStore(t))
	uistate.SaveCheckpointThen("Before my import", nil)
	repairDebts()
	for range 7 {
		copyID := oldCard(t, a).DebtRepair.Copy
		if _, ok := uistate.RestoreCheckpoint(copyID); !ok {
			t.Fatal("the copy could not be restored")
		}
		if card := oldCard(t, a); card.LiabilitySign != domain.LiabilityPositiveOwed || card.OpeningBalance.Amount != 500_00 || card.DebtRepair != nil {
			t.Fatalf("restored: %+v", card)
		}
		repairDebts()
		if card := oldCard(t, a); card.OpeningBalance.Amount != -500_00 || !uistate.HasCheckpoint(card.DebtRepair.Copy) {
			t.Fatalf("corrected again: %+v", card)
		}
	}
	if got := uistate.Checkpoints(); len(got) != 2 {
		t.Fatalf("%d copies: %+v", len(got), got)
	}
	original := oldCard(t, a).DebtRepair.Copy
	for i := range 7 {
		late := domain.Transaction{ID: "late" + strconv.Itoa(i), AccountID: "old-card", Date: time.Now().UTC(), Desc: "Cinema",
			Amount: money.New(12_00, "USD"), Source: domain.TxnSourceScanned}
		raw, err := json.Marshal(late)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Store().ReplayChanges([]store.RecordChange{{Table: "transactions", ID: late.ID, After: raw}}); err != nil {
			t.Fatal(err)
		}
		repairDebts()
		if row, _, err := a.Store().GetTransaction(late.ID); err != nil || row.Amount.Amount != -12_00 {
			t.Fatalf("an entry that came in later: %+v, %v", row, err)
		}
	}
	if got := uistate.Checkpoints(); len(got) != 3 || got[0].Label != "Before my import" || !uistate.HasCheckpoint(original) {
		t.Errorf("%d copies: %+v", len(got), got)
	}
}

// Undo takes back what the person did, and not the correction that came after it.
func TestUndoLeavesTheCorrection(t *testing.T) {
	a := oldDebt(t, func(map[string]string) error { return nil })
	contributionUndoHistory(t, a)
	repairDebts()
	captureUndoPoint()
	if id := newestUndoID(); id != "" {
		t.Errorf("the correction is a step to undo: %s", id)
	}
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	card := oldCard(t, a)
	card.Name = "Renamed"
	if err := a.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	captureUndoPoint()
	if newestUndoID() == "" {
		t.Error("what the person did cannot be undone")
	}
	if found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts}); err != nil || len(found.Rows) != 0 {
		t.Errorf("still open: %+v, %v", found.Rows, err)
	}
}

// Undo brings back what was deleted before the correction with its old sign, and the next look at the
// debts corrects it: a purchase of 50.00 that is back raises the debt.
func TestUndoOfADeletionFromBeforeTheCorrection(t *testing.T) {
	a := oldDebt(t, func(map[string]string) error { return nil })
	shop := domain.Transaction{ID: "shop", AccountID: "old-card", Date: time.Now().UTC(), Desc: "Shop", Amount: money.New(-50_00, "USD"), Source: domain.TxnSourceManual}
	if err := a.PutTransaction(shop); err != nil {
		t.Fatal(err)
	}
	contributionUndoHistory(t, a)
	if err := a.DeleteTransaction("shop"); err != nil {
		t.Fatal(err)
	}
	captureUndoPoint()
	repairDebts()
	if oldCard(t, a).DebtRepair == nil {
		t.Fatal("not converted")
	}
	if err := contributionUndoRequest(t, false); err != nil {
		t.Fatal(err)
	}
	repairDebts()
	row, found, err := a.Store().GetTransaction("shop")
	if err != nil || !found || row.Amount.Amount != -50_00 || !row.DebtMark.Of("shop") {
		t.Errorf("found %v: %+v, %v", found, row, err)
	}
	if card := oldCard(t, a); card.OpeningBalance.Amount != -500_00 || card.DebtRepair == nil {
		t.Errorf("the card was changed: %+v", card)
	}
}

func TestWhatTheNoticeSays(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	debt := func(name string, before, after int64, months ...int) accounts.DebtRepairRow {
		row := accounts.DebtRepairRow{Account: name, Before: usd(before), After: usd(after)}
		for _, m := range months {
			row.Months = append(row.Months, accounts.DebtRepairMonth{Month: time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC)})
		}
		return row
	}
	const kept = " Settings has a copy of your data from before."
	const visa = "Visa now shows $720.00 owed instead of $680.00, because purchases had lowered it."
	for name, tt := range map[string]struct {
		rows, failed []accounts.DebtRepairRow
		want         string
	}{
		"nothing to notice": {[]accounts.DebtRepairRow{debt("Loan", -500_00, -500_00)}, nil, ""},
		"one":               {[]accounts.DebtRepairRow{debt("Visa", -680_00, -720_00)}, nil, visa + kept},
		"only a month":      {[]accounts.DebtRepairRow{debt("Visa", -5, -5, 3)}, nil, "The spending or income of 1 month counts differently now." + kept},
		"in credit": {[]accounts.DebtRepairRow{debt("Visa", 20_00, -20_00)}, nil,
			"Visa now shows $20.00 owed instead of $20.00 in credit, because purchases had lowered it." + kept},
		"money in": {[]accounts.DebtRepairRow{debt("Visa", -20_00, -10_00)}, nil,
			"Visa now shows $10.00 owed instead of $20.00, because payments had raised it." + kept},
		"one of two": {[]accounts.DebtRepairRow{debt("Visa", -680_00, -720_00)}, []accounts.DebtRepairRow{debt("Loan", 1, 2)},
			visa + kept + " Loan could not be corrected, so its balance can still be wrong. CashFlux tries again when you open it the next time."},
		"none of three": {nil, []accounts.DebtRepairRow{debt("Visa", 1, 2), debt("B", 1, 2), debt("C", 1, 2)},
			"Visa and 2 more debts could not be corrected, so their balances can still be wrong. CashFlux tries again when you open it the next time."},
		"four": {[]accounts.DebtRepairRow{debt("Visa", -680_00, -720_00, 1, 2), debt("B", -1_00, -2_00, 2), debt("C", -1_00, -2_00), debt("D", -1_00, -2_00)}, nil,
			visa + " B now shows $2.00 owed instead of $1.00, because purchases had lowered it. C now shows $2.00 owed instead of $1.00, because purchases had lowered it." +
				" 1 more debt changed as well, see Accounts. The spending or income of 2 months counts differently now." + kept},
		"five": {[]accounts.DebtRepairRow{debt("Visa", -680_00, -720_00), debt("B", -1, -2), debt("C", -1, -2), debt("D", -1, -2), debt("E", -1, -2)}, nil,
			visa + " B now shows $0.02 owed instead of $0.01, because purchases had lowered it. C now shows $0.02 owed instead of $0.01, because purchases had lowered it." +
				" 2 more debts changed as well, see Accounts." + kept},
	} {
		if got := uistate.DebtNotice(tt.rows, tt.failed); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tt.want)
		}
	}
}

// refusing converts no debt whose id it has an error for.
type refusing struct {
	accounts.API
	errs map[string]error
}

func (r refusing) RepairDebt(ctx context.Context, id string, repair accounts.DebtRepair) (kernel.Receipt, error) {
	if err := r.errs[id]; err != nil {
		return kernel.Receipt{}, err
	}
	return r.API.RepairDebt(ctx, id, repair)
}

// A debt that cannot be corrected is named, and tried again when the app is opened the next time. One
// that changed in between is not: the next check has a new copy and the new records.
func TestADebtThatCannotBeCorrectedIsNamed(t *testing.T) {
	full := errors.New("storage is full")
	const named = "Old card could not be corrected, so its balance can still be wrong. CashFlux tries again when you open it the next time."
	for name, tt := range map[string]struct {
		errs   map[string]error
		want   string
		failed bool
		copies bool
	}{
		"both work":        {want: "", copies: true},
		"one fails":        {errs: map[string]error{"old-card": full}, want: named, failed: true, copies: true},
		"both fail":        {errs: map[string]error{"old-card": full, "old-loan": full}, want: "Old card and Old loan could not be corrected, so their balances can still be wrong. CashFlux tries again when you open it the next time.", failed: true},
		"changed meantime": {errs: map[string]error{"old-card": kernel.ErrConflict, "old-loan": kernel.ErrConflict}},
	} {
		t.Run(name, func(t *testing.T) {
			f := render.New(t)
			defer f.Cleanup()
			var notice state.Atom[uistate.Notice]
			f.Render(ui.CreateElement(func() ui.Node { notice = uistate.UseNotice(); return Div() }))
			a := oldDebt(t, checkpointStore(t))
			loan := positiveCard
			loan.ID, loan.Name = "old-loan", "Old loan"
			if err := a.PutAccount(loan); err != nil {
				t.Fatal(err)
			}
			host, err := uistate.Kernel()
			if err != nil {
				t.Fatal(err)
			}
			found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts})
			if err != nil || len(found.Rows) != 2 {
				t.Fatalf("got %+v, %v", found.Rows, err)
			}
			copyID := ""
			uistate.SaveOriginalThen(uistate.Original{Label: "before", Repair: "debts"}, func(id string, err error) {
				if copyID = id; err != nil {
					t.Fatal(err)
				}
			})
			notice.Set(uistate.Notice{})
			correctDebts(a, refusing{host.Accounts, tt.errs}, found.Rows, copyID, false)
			if got := notice.Get(); got.Text != tt.want || got.Err != tt.failed {
				t.Errorf("it says %q, as an error: %v", got.Text, got.Err)
			}
			if debtRepair.failed != tt.failed {
				t.Errorf("tried again only when the app is opened: %v", debtRepair.failed)
			}
			if uistate.HasCheckpoint(copyID) != tt.copies {
				t.Errorf("the copy is there: %v", !tt.copies)
			}
			if card := oldCard(t, a); (card.LiabilitySign == domain.LiabilityNegativeOwed) != (tt.errs["old-card"] == nil) {
				t.Errorf("the card is %+v", card)
			}
		})
	}
}

func TestWithoutACopyNothingIsConverted(t *testing.T) {
	tries := 0
	a := oldDebt(t, func(map[string]string) error {
		tries++
		return errors.New("storage is full")
	})
	repairDebts()
	repairDebts()
	if card := oldCard(t, a); card.LiabilitySign != domain.LiabilityPositiveOwed || card.OpeningBalance.Amount != 500_00 {
		t.Errorf("converted without a copy: %+v", card)
	}
	if tries != 1 {
		t.Errorf("tried %d times without the app being opened again", tries)
	}
}

// What is saved while the copy is made is not in the copy, so that copy is no original.
func TestAChangeDuringTheCopyWaitsForANewOne(t *testing.T) {
	var a *appstate.App
	tries := 0
	a = oldDebt(t, func(map[string]string) error {
		if tries++; tries > 1 {
			return nil
		}
		card := oldCard(t, a)
		card.Name = "Renamed"
		return a.PutAccount(card)
	})
	repairDebts()
	if card := oldCard(t, a); card.LiabilitySign != domain.LiabilityPositiveOwed {
		t.Error("converted with a copy that lacks the last change")
	}
	repairDebts()
	if card := oldCard(t, a); card.LiabilitySign != domain.LiabilityNegativeOwed || card.Name != "Renamed" {
		t.Errorf("not converted afterwards: %+v", card)
	}
}

// With sync on the first round comes first: it can bring the other side of a payment. In this
// household that has not arrived, and without waiting the payment would be taken for a purchase and
// raise the debt from 300.00 to 700.00.
func TestDebtsWaitForTheFirstSync(t *testing.T) {
	day := time.Now().UTC()
	pay := domain.Transaction{ID: "pay", AccountID: "old-card", Date: day, Desc: "Big Bank", Amount: money.New(-200_00, "USD"), Source: domain.TxnSourceManual}
	out := domain.Transaction{ID: "out", AccountID: "", Date: day, Desc: "Card", Amount: money.New(-200_00, "USD"), Source: domain.TxnSourceManual}
	arrive := func(t *testing.T, a *appstate.App, row domain.Transaction) {
		t.Helper()
		raw, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Store().ReplayChanges([]store.RecordChange{{Table: "transactions", ID: row.ID, After: raw}}); err != nil {
			t.Fatal(err)
		}
	}
	start := func(t *testing.T, rows ...domain.Transaction) *appstate.App {
		t.Helper()
		fixpullFixture(t)
		initializeHostedHydration(false)
		a := oldDebt(t, func(map[string]string) error { return nil })
		a.SetDurableWriter(func(revision uint64, done func(appstate.DurableResult)) {
			done(appstate.DurableResult{Revision: revision})
		})
		for _, row := range rows {
			arrive(t, a, row)
		}
		setSyncStatus(syncStatus{State: string(syncstate.PhaseSyncing)})
		repairDebts()
		if card := oldCard(t, a); card.DebtRepair != nil {
			t.Fatal("converted before the first sync")
		}
		if len(rows) == 0 && debtRepair.again == nil {
			t.Fatal("nothing looks at the debts again")
		}
		return a
	}
	settled := func(t *testing.T, done func() bool) bool {
		t.Helper()
		for range 300 {
			if done() {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}

	converted := func(t *testing.T, a *appstate.App) func() bool {
		return func() bool { return oldCard(t, a).DebtRepair != nil }
	}
	// waits checks that the payment is still not taken for a purchase, and that a page can say why.
	waits := func(t *testing.T, a *appstate.App) {
		t.Helper()
		if !settled(t, func() bool { return debtRepair.again == nil }) {
			t.Fatal("still waiting for the first round")
		}
		time.Sleep(50 * time.Millisecond)
		if oldCard(t, a).DebtRepair != nil {
			t.Error("a payment was read as a purchase before another device was heard")
		}
		host, err := uistate.Kernel()
		if err != nil {
			t.Fatal(err)
		}
		found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts, Unsynced: uistate.DebtsUnsynced()})
		if err != nil || len(found.Rows) != 1 || found.Rows[0].State != accounts.DebtWaits || found.Rows[0].Question != accounts.ProblemDebtUnsynced {
			t.Errorf("no reason to show: %+v, %v", found.Rows, err)
		}
		// The next round that succeeds settles it, also when it brings nothing.
		publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseSynced, LastSyncedAt: time.Now()})
		if !settled(t, converted(t, a)) {
			t.Error("not converted after a round that succeeded")
		}
	}

	t.Run("the other side comes in", func(t *testing.T) {
		a := start(t, pay)
		out.AccountID = a.Accounts()[0].ID
		arrive(t, a, out)
		publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseSynced, LastSyncedAt: time.Now()})
		if !settled(t, func() bool { return debtRepair.again == nil }) {
			t.Fatal("still waiting")
		}
		time.Sleep(50 * time.Millisecond)
		if card := oldCard(t, a); card.DebtRepair != nil {
			t.Error("a payment was read as a purchase without a question")
		}
		host, err := uistate.Kernel()
		if err != nil {
			t.Fatal(err)
		}
		found, err := host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts})
		if err != nil || len(found.Rows) != 1 || found.Rows[0].State != accounts.DebtAsks || found.Rows[0].Question != accounts.ProblemDebtUnclear {
			t.Errorf("not asked: %+v, %v", found.Rows, err)
		}
	})
	t.Run("no connection", func(t *testing.T) {
		a := start(t)
		publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseOffline})
		if !settled(t, converted(t, a)) {
			t.Error("not converted without a connection")
		}
	})
	t.Run("no connection, and an expense that may be a payment", func(t *testing.T) {
		a := start(t, pay)
		publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseOffline})
		waits(t, a)
	})
	t.Run("records are being taken over when the sync ends", func(t *testing.T) {
		a := start(t, pay)
		syncApplyPaused = true
		t.Cleanup(func() { syncApplyPaused = false })
		publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseSynced, LastSyncedAt: time.Now()})
		time.Sleep(50 * time.Millisecond)
		if oldCard(t, a).DebtRepair != nil {
			t.Error("converted in the middle of it")
		}
		syncApplyPaused = false
		if !settled(t, func() bool { return oldCard(t, a).DebtRepair != nil }) {
			t.Error("forgotten afterwards")
		}
	})
	t.Run("an error is no end", func(t *testing.T) {
		a := start(t)
		publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseError, NextRetryAt: time.Now().Add(time.Hour)})
		t.Cleanup(cancelV2Retry)
		if settled(t, func() bool { return oldCard(t, a).DebtRepair != nil }) {
			t.Error("converted after an error, long before the time was up")
		}
	})
	t.Run("no answer in time", func(t *testing.T) {
		a := start(t)
		debtRepair.round.Patience = 20 * time.Millisecond
		repairDebts()
		if !settled(t, converted(t, a)) {
			t.Error("not converted without an answer")
		}
	})
	t.Run("no answer in time, and an expense that may be a payment", func(t *testing.T) {
		a := start(t, pay)
		debtRepair.round.Patience = 20 * time.Millisecond
		repairDebts()
		waits(t, a)
	})
	t.Run("sync is off", func(t *testing.T) {
		fixpullFixture(t)
		a := oldDebt(t, func(map[string]string) error { return nil })
		arrive(t, a, pay)
		pr := uistate.LoadPrefs()
		pr.BackendDisabled = true
		uistate.PersistPrefs(pr)
		repairDebts()
		if oldCard(t, a).DebtRepair == nil {
			t.Error("waited for a sync that is switched off")
		}
	})
}

// A debt that came from another device is converted here. The conversion is a change of this device, so
// it goes to the others, although changes that came from them are not sent back (#763).
func TestAConversionIsSentToTheOtherDevices(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	noDebtChecked(t, func(map[string]string) error { return nil })
	key := v2ScopeKey(v2UnsentKeyPrefix, scope)
	saveUnsent(t, a, commits)
	solp22Batch(t, map[string]string{key: ""}, nil) // sent

	raw, err := json.Marshal(positiveCard)
	if err != nil {
		t.Fatal(err)
	}
	theirs := []store.RecordChange{{Table: "accounts", ID: positiveCard.ID, After: raw}}
	if err := (v2LocalDatasetAdapter{scope: scope}).ApplyRemoteChanges(theirs, nil); err != nil {
		t.Fatal(err)
	}
	debtRepair.round.Note(syncstate.PhaseSynced)
	repairDebts()
	if oldCard(t, a).DebtRepair == nil {
		t.Fatal("not converted")
	}
	saveUnsent(t, a, commits)

	var sent []domain.Account
	for _, batch := range syncengine.ReadUnsent(browserstore.GetString(key)).Batches {
		if batch.Whole {
			t.Error("the whole household is sent for one debt")
		}
		for _, change := range batch.Changes {
			if change.Table != "accounts" {
				continue
			}
			var account domain.Account
			if err := json.Unmarshal(change.After, &account); err != nil {
				t.Fatal(err)
			}
			sent = append(sent, account)
		}
	}
	if len(sent) != 1 || sent[0].ID != positiveCard.ID || sent[0].LiabilitySign != domain.LiabilityNegativeOwed ||
		sent[0].OpeningBalance.Amount != -500_00 || sent[0].DebtRepair == nil {
		t.Errorf("sent to the others: %+v", sent)
	}
}
