// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func dropRec(_ kernel.Receipt, err error) error { return err }

func TestEmptyHouseholdQueries(t *testing.T) {
	f := kerneltest.New(t)
	api := accounts.New(f.Kernel)
	ctx := t.Context()

	p := page(t, api, accounts.View{})
	if p.Accounts != 0 || len(p.Sides) != 0 || len(p.Archived) != 0 || !p.CanEdit || p.CanTransfer {
		t.Errorf("empty page: %+v", p)
	}
	if checks, err := api.Checks(ctx); err != nil || len(checks.Banks) != 0 || !checks.CanEdit {
		t.Errorf("empty checks: %+v, %v", checks, err)
	}
	if form, err := api.Form(ctx, ""); err != nil || !form.CanEdit || form.Currency != "USD" || len(form.Currencies) == 0 {
		t.Errorf("empty form: %+v, %v", form, err)
	}
	if tf, err := api.TransferForm(ctx, "", ""); err != nil || len(tf.Accounts) != 0 || !tf.CanEdit {
		t.Errorf("empty transfer form: %+v, %v", tf, err)
	}
	if sw, err := api.Sweeps(ctx); err != nil || len(sw.Rules) != 0 || len(sw.Suggestions) != 0 || !sw.CanEdit {
		t.Errorf("empty sweeps: %+v, %v", sw, err)
	}
	if dr, err := api.DebtRepairs(ctx, accounts.DebtQuery{Scope: accounts.AllDebts}); err != nil || len(dr.Rows) != 0 || !dr.CanEdit {
		t.Errorf("empty debt repairs: %+v, %v", dr, err)
	}
	if gf, err := api.GroupForm(ctx, ""); err != nil || len(gf.Choices) != 0 || !gf.CanEdit {
		t.Errorf("empty group form: %+v, %v", gf, err)
	}
	if inst, err := api.Institutions(ctx); err != nil || len(inst.Rows) != 0 || !inst.CanEdit {
		t.Errorf("empty institutions: %+v, %v", inst, err)
	}
	for name, err := range map[string]error{
		"details": func() error { _, err := api.Details(ctx, "missing", 1); return err }(),
		"balance": func() error { _, err := api.Balance(ctx, "missing"); return err }(),
		"previewBalance": func() error {
			_, err := api.PreviewBalance(ctx, "missing", accounts.BalanceUpdate{Target: usd(0)})
			return err
		}(),
		"reconciliation": func() error { _, err := api.Reconciliation(ctx, "missing", nil); return err }(),
		"previewTransfer": func() error {
			_, err := api.PreviewTransfer(ctx, accounts.Transfer{FromAccountID: "a", ToAccountID: "b", Amount: usd(1)})
			return err
		}(),
		"documents":    func() error { _, err := api.Documents(ctx, "missing"); return err }(),
		"billMoveForm": func() error { _, err := api.BillMoveForm(ctx, "missing"); return err }(),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s on empty: got %v, want ErrNotFound", name, err)
		}
	}
}

func TestEmptyHouseholdMissingCommands(t *testing.T) {
	f := kerneltest.New(t)
	api := accounts.New(f.Kernel)
	ctx := t.Context()

	s := statement(0, 5)
	for name, err := range map[string]error{
		"edit":              dropRec(api.Edit(ctx, accounts.Edit{Draft: accounts.Draft{ID: "missing"}})),
		"setBalance":        dropRec(api.SetBalance(ctx, "missing", accounts.BalanceUpdate{EntryID: "b1", Target: usd(0)})),
		"removeValuation":   dropRec(api.RemoveValuation(ctx, "missing", day(1), "")),
		"setArchived":       dropRec(api.SetArchived(ctx, "missing", true)),
		"remove":            dropRec(api.Remove(ctx, "missing")),
		"setMemberDefault":  dropRec(api.SetMemberDefault(ctx, "missing")),
		"setCleared":        dropRec(api.SetCleared(ctx, "missing", true, "tx1")),
		"adjustToStatement": dropRec(api.AdjustToStatement(ctx, "missing", accounts.Adjustment{EntryID: "a1", Statement: s})),
		"finishReconciliation": func() error {
			_, err := api.FinishReconciliation(ctx, "missing", accounts.Finish{Statement: s})
			return err
		}(),
		"keepStatement":        dropRec(api.KeepStatement(ctx, "missing", s)),
		"discardStatement":     dropRec(api.DiscardStatement(ctx, "missing")),
		"cancelReconciliation": dropRec(api.CancelReconciliation(ctx, "missing", nil, nil)),
		"reopenReconciliation": dropRec(api.ReopenReconciliation(ctx, "missing", day(1))),
		"transfer": func() error {
			_, err := api.Transfer(ctx, accounts.Transfer{ID: "t1", FromAccountID: "a", ToAccountID: "b", Amount: usd(1)})
			return err
		}(),
		"addSweepRule":      dropRec(api.AddSweepRule(ctx, accounts.SweepDraft{ID: "s1", FromAccountID: "a", ToAccountID: "b", Keep: usd(0)})),
		"attachDocument":    dropRec(api.AttachDocument(ctx, pdf("missing", "f1", day(30)), renewal)),
		"removeDocument":    dropRec(api.RemoveDocument(ctx, "missing", "f1", renewal)),
		"repairDebt":        dropRec(api.RepairDebt(ctx, "missing", accounts.DebtRepair{Copy: "c"})),
		"editGroup":         dropRec(api.EditGroup(ctx, accounts.GroupEdit{GroupDraft: accounts.GroupDraft{ID: "missing"}})),
		"removeGroup":       dropRec(api.RemoveGroup(ctx, "missing")),
		"editInstitution":   dropRec(api.EditInstitution(ctx, accounts.InstitutionEdit{InstitutionDraft: accounts.InstitutionDraft{ID: "missing"}})),
		"removeInstitution": dropRec(api.RemoveInstitution(ctx, "missing")),
		"moveToBills": func() error {
			_, err := api.MoveToBills(ctx, accounts.BillMove{AccountID: "missing", RecurringID: "r1"})
			return err
		}(),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s on empty: got %v, want ErrNotFound", name, err)
		}
	}
	if _, err := api.ApproveSweep(ctx, accounts.SweepSuggestion{ID: "s1", RuleID: "r1"}, ""); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("ApproveSweep on empty: got %v, want ErrConflict", err)
	}
}

func TestEmptyHouseholdNoOpAndWriteCommands(t *testing.T) {
	f := kerneltest.New(t)
	api := accounts.New(f.Kernel)
	ctx := t.Context()

	for name, run := range map[string]func() (kernel.Receipt, error){
		"confirmBalances":     func() (kernel.Receipt, error) { return api.ConfirmBalances(ctx) },
		"setHouseholdDefault": func() (kernel.Receipt, error) { return api.SetHouseholdDefault(ctx, "") },
		"removeSweepRule":     func() (kernel.Receipt, error) { return api.RemoveSweepRule(ctx, "missing") },
		"dismissSweep": func() (kernel.Receipt, error) {
			return api.DismissSweep(ctx, accounts.SweepSuggestion{ID: "s1", RuleID: "r1"})
		},
		"remindOfRenewals":  func() (kernel.Receipt, error) { return api.RemindOfRenewals(ctx, renewal) },
		"runMonthlySweep":   func() (kernel.Receipt, error) { m, err := api.RunMonthlySweep(ctx, ""); return m.Receipt, err },
		"runMonthlyRoundUp": func() (kernel.Receipt, error) { m, err := api.RunMonthlyRoundUp(ctx, ""); return m.Receipt, err },
	} {
		if rec, err := run(); err != nil || rec.Changed() {
			t.Errorf("%s on empty: changed=%v, err=%v", name, rec.Changed(), err)
		}
	}
	for name, run := range map[string]func() (kernel.Receipt, error){
		"setFolded":   func() (kernel.Receipt, error) { return api.SetFolded(ctx, "own:cash", true) },
		"setGrouping": func() (kernel.Receipt, error) { return api.SetGrouping(ctx, accounts.ByBank) },
		"add": func() (kernel.Receipt, error) {
			return api.Add(ctx, accounts.Draft{ID: "w1", Details: accountedit.Details{
				Name: "Wallet", Type: domain.TypeCash, OwnerID: domain.GroupOwnerID, Currency: "USD", Opening: usd(0),
			}})
		},
		"addGroup": func() (kernel.Receipt, error) { return api.AddGroup(ctx, accounts.GroupDraft{ID: "g1", Name: "Daily"}) },
		"addInstitution": func() (kernel.Receipt, error) {
			return api.AddInstitution(ctx, accounts.InstitutionDraft{ID: "i1", Name: "Bank"})
		},
	} {
		before := f.Store.Dump()
		rec, err := run()
		if err != nil || !rec.Changed() {
			t.Fatalf("%s on empty: changed=%v, err=%v", name, rec.Changed(), err)
		}
		if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s undo on empty: err=%v", name, err)
		}
	}
}

func TestViewerQueriesAndMonthlySweep(t *testing.T) {
	f, api := organised(t)
	f.Identity.Become(domain.RoleViewer)
	ctx := t.Context()

	if p := page(t, api, accounts.View{}); p.CanEdit || p.CanTransfer {
		t.Errorf("viewer Page: %+v", p)
	}
	if d, err := api.Details(ctx, "checking", 1); err != nil || d.Form.CanEdit || d.CanMatch || d.CanTransfer {
		t.Errorf("viewer Details: %+v, %v", d, err)
	}
	if ch, err := api.Checks(ctx); err != nil || ch.CanEdit {
		t.Errorf("viewer Checks: %+v, %v", ch, err)
	}
	if form, err := api.Form(ctx, "checking"); err != nil || form.CanEdit {
		t.Errorf("viewer Form: %+v, %v", form, err)
	}
	if _, err := api.Balance(ctx, "checking"); err != nil {
		t.Errorf("viewer Balance: %v", err)
	}
	if _, err := api.PreviewBalance(ctx, "checking", accounts.BalanceUpdate{Target: usd(90_00)}); err != nil {
		t.Errorf("viewer PreviewBalance: %v", err)
	}
	if rec, err := api.Reconciliation(ctx, "checking", nil); err != nil || rec.CanEdit {
		t.Errorf("viewer Reconciliation: %+v, %v", rec, err)
	}
	if tf, err := api.TransferForm(ctx, "checking", "savings"); err != nil || tf.CanEdit {
		t.Errorf("viewer TransferForm: %+v, %v", tf, err)
	}
	if _, err := api.PreviewTransfer(ctx, payCard()); err != nil {
		t.Errorf("viewer PreviewTransfer: %v", err)
	}
	if sw, err := api.Sweeps(ctx); err != nil || sw.CanEdit {
		t.Errorf("viewer Sweeps: %+v, %v", sw, err)
	}
	if docs, err := api.Documents(ctx, "held"); err != nil || docs.CanEdit {
		t.Errorf("viewer Documents: %+v, %v", docs, err)
	}
	if dr, err := api.DebtRepairs(ctx, accounts.DebtQuery{Scope: accounts.AllDebts}); err != nil || dr.CanEdit {
		t.Errorf("viewer DebtRepairs: %+v, %v", dr, err)
	}
	if gf, err := api.GroupForm(ctx, "daily"); err != nil || gf.CanEdit {
		t.Errorf("viewer GroupForm: %+v, %v", gf, err)
	}
	if inst, err := api.Institutions(ctx); err != nil || inst.CanEdit {
		t.Errorf("viewer Institutions: %+v, %v", inst, err)
	}
	if _, err := api.RunMonthlySweep(ctx, ""); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer RunMonthlySweep: %v", err)
	}
	if _, err := api.RemoveValuation(ctx, "checking", day(1), ""); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer RemoveValuation: %v", err)
	}
	if _, err := api.DiscardStatement(ctx, "checking"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer DiscardStatement: %v", err)
	}
	if _, err := api.MoveToBills(ctx, accounts.BillMove{AccountID: "checking", RecurringID: "r1"}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer MoveToBills: %v", err)
	}
}

func checkUndoAndCommitError(t *testing.T, f *kerneltest.Fixture, run func() (kernel.Receipt, error)) {
	t.Helper()
	before := f.Store.Dump()
	f.Store.FailCommits(errors.New("disk full"))
	if _, err := run(); err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("failed commit hidden or wrote data: %v", err)
	}
	f.Store.FailCommits(nil)
	rec, err := run()
	if err != nil || !rec.Changed() {
		t.Fatalf("command failed: changed=%v, err=%v", rec.Changed(), err)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("undo did not restore dataset: %v", err)
	}
}

func TestMissingCommandUndos(t *testing.T) {
	ctx := t.Context()
	cases := map[string]func(*testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)){
		"setBalance": func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := household(t)
			return f, func() (kernel.Receipt, error) {
				return api.SetBalance(ctx, "checking", accounts.BalanceUpdate{EntryID: "fix", Target: usd(90_00), Description: "Fix"})
			}
		},
		"setCleared": func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := household(t)
			return f, func() (kernel.Receipt, error) { return api.SetCleared(ctx, "checking", true, "coffee") }
		},
		"adjustToStatement": func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := household(t)
			s := statement(90_00, 5)
			seen := against(t, api, "checking", s)
			return f, func() (kernel.Receipt, error) {
				return api.AdjustToStatement(ctx, "checking", accounts.Adjustment{EntryID: "adj", Statement: s, Difference: seen.Difference})
			}
		},
		"keepStatement": func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := household(t)
			return f, func() (kernel.Receipt, error) { return api.KeepStatement(ctx, "checking", statement(90_00, 5)) }
		},
		"discardStatement": func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := household(t)
			if _, err := api.KeepStatement(ctx, "checking", statement(90_00, 5)); err != nil {
				t.Fatal(err)
			}
			return f, func() (kernel.Receipt, error) { return api.DiscardStatement(ctx, "checking") }
		},
		"cancelReconciliation": func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := household(t)
			if _, err := api.SetCleared(ctx, "checking", true, "coffee"); err != nil {
				t.Fatal(err)
			}
			return f, func() (kernel.Receipt, error) {
				return api.CancelReconciliation(ctx, "checking", []string{"coffee"}, nil)
			}
		},
		"reopenReconciliation": func(t *testing.T) (*kerneltest.Fixture, func() (kernel.Receipt, error)) {
			f, api := household(t)
			if _, err := api.SetCleared(ctx, "checking", true, "coffee", "out"); err != nil {
				t.Fatal(err)
			}
			if _, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: statement(86_00, 4)}); err != nil {
				t.Fatal(err)
			}
			return f, func() (kernel.Receipt, error) { return api.ReopenReconciliation(ctx, "checking", day(4)) }
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f, run := setup(t)
			checkUndoAndCommitError(t, f, run)
		})
	}
}

func TestQueryErrorsOnDamagedRecords(t *testing.T) {
	ctx := t.Context()
	f, api := organised(t)
	f.Unreadable("accounts damaged on purpose")
	f.Store.Write(t, kernel.Accounts.Table(), "broken", "{")
	if _, err := api.Page(ctx, accounts.View{}); err == nil {
		t.Error("Page hid damaged account")
	}
	if _, err := api.Checks(ctx); err == nil {
		t.Error("Checks hid damaged account")
	}
	if _, err := api.Institutions(ctx); err == nil {
		t.Error("Institutions hid damaged account")
	}
	f2, api2 := organised(t)
	f2.Unreadable("sweep rules damaged on purpose")
	f2.Store.Write(t, kernel.SweepRules.Table(), "broken", "{")
	if _, err := api2.Sweeps(ctx); err == nil {
		t.Error("Sweeps hid damaged rule")
	}
}
