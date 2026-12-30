// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func dumpNonHistory(t *testing.T, b *books) map[string]string {
	t.Helper()
	out := make(map[string]string)
	for _, table := range store.RecordTables() {
		if table == kernel.History.Table() {
			continue
		}
		rows, _, err := b.app.Store().ListRecords(b.ctx, table)
		b.ok(err)
		for _, row := range rows {
			out[table+"/"+row.ID] = string(row.Data)
		}
	}
	return out
}

// runAllAccountsWriteCommands invokes every EditRecords and Automatic command on accounts.API
// and asserts that each returns kernel.ErrForbidden without mutating any table in the store.
func assertAllAccountsMutationsForbidden(t *testing.T, b *books, label string, ownerUndo kernel.Receipt) {
	t.Helper()
	before := dumpNonHistory(t, b)
	bal := money.New(100_00, "USD")
	st := accounts.Statement{Day: b.h.Kernel.Today(), Balance: &bal}
	renewal := accounts.RenewalTask{Title: func(d string) string { return "Renew " + d }, Notes: "Renew soon"}

	form, err := b.h.Accounts.Form(b.ctx, "chk")
	b.ok(err)
	if form.CanEdit {
		t.Fatalf("%s: Form.CanEdit = true, want false", label)
	}
	gf, err := b.h.Accounts.GroupForm(b.ctx, "g1")
	b.ok(err)
	if gf.CanEdit {
		t.Fatalf("%s: GroupForm.CanEdit = true, want false", label)
	}
	insts, err := b.h.Accounts.Institutions(b.ctx)
	b.ok(err)
	if insts.CanEdit {
		t.Fatalf("%s: Institutions.CanEdit = true, want false", label)
	}
	var instEdit accounts.InstitutionEdit
	for _, row := range insts.Rows {
		if row.ID == "inst1" {
			instEdit = row.InstitutionEdit
		}
	}
	sweeps, err := b.h.Accounts.Sweeps(b.ctx)
	b.ok(err)
	if sweeps.CanEdit {
		t.Fatalf("%s: Sweeps.CanEdit = true, want false", label)
	}
	suggestion := accounts.SweepSuggestion{ID: "sug-1", RuleID: "sw1", FromAccountID: "chk", ToAccountID: "sav", Amount: money.New(10_00, "USD")}
	if len(sweeps.Suggestions) > 0 {
		suggestion = sweeps.Suggestions[0]
	}

	calls := map[string]func() error{
		"Add": func() error {
			_, err := b.h.Accounts.Add(b.ctx, accounts.Draft{
				ID: "unauth-add", Details: accountedit.Details{Name: "Sneaky", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
				Start: &accounts.Start{Amount: money.New(50_00, "USD")},
			})
			return err
		},
		"Edit": func() error {
			edit := form.Edit
			edit.Name = "Renamed"
			_, err := b.h.Accounts.Edit(b.ctx, edit)
			return err
		},
		"SetBalance": func() error {
			_, err := b.h.Accounts.SetBalance(b.ctx, "chk", accounts.BalanceUpdate{EntryID: "unauth-bal", Target: money.New(1_00, "USD"), Description: "Fix"})
			return err
		},
		"SetArchived": func() error { _, err := b.h.Accounts.SetArchived(b.ctx, "chk", true); return err },
		"Remove":      func() error { _, err := b.h.Accounts.Remove(b.ctx, "sav"); return err },
		"SeparateCurrencies": func() error {
			_, err := b.h.Accounts.SeparateCurrencies(b.ctx, "chk")
			return err
		},
		"ConfirmBalances":     func() error { _, err := b.h.Accounts.ConfirmBalances(b.ctx, "chk"); return err },
		"SetHouseholdDefault": func() error { _, err := b.h.Accounts.SetHouseholdDefault(b.ctx, "chk"); return err },
		"SetCleared":          func() error { _, err := b.h.Accounts.SetCleared(b.ctx, "chk", true, "tx-1"); return err },
		"AdjustToStatement": func() error {
			_, err := b.h.Accounts.AdjustToStatement(b.ctx, "chk", accounts.Adjustment{EntryID: "unauth-adj", Statement: st, Difference: money.New(1_00, "USD"), Description: "Adj"})
			return err
		},
		"FinishReconciliation": func() error {
			_, err := b.h.Accounts.FinishReconciliation(b.ctx, "chk", accounts.Finish{Statement: st})
			return err
		},
		"KeepStatement": func() error { _, err := b.h.Accounts.KeepStatement(b.ctx, "chk", st); return err },
		"CancelReconciliation": func() error {
			_, err := b.h.Accounts.CancelReconciliation(b.ctx, "chk", nil, nil)
			return err
		},
		"ReopenReconciliation": func() error {
			_, err := b.h.Accounts.ReopenReconciliation(b.ctx, "chk", b.h.Kernel.Today())
			return err
		},
		"Transfer": func() error {
			_, err := b.h.Accounts.Transfer(b.ctx, accounts.Transfer{ID: "unauth-xfer", FromAccountID: "chk", ToAccountID: "sav", Amount: money.New(10_00, "USD"), Day: b.h.Kernel.Today(), Description: "Move", Source: accounts.ByHand})
			return err
		},
		"AddSweepRule": func() error {
			_, err := b.h.Accounts.AddSweepRule(b.ctx, accounts.SweepDraft{ID: "unauth-sw", FromAccountID: "chk", ToAccountID: "sav", Keep: money.New(100_00, "USD"), Cadence: accounts.EveryMonth})
			return err
		},
		"RemoveSweepRule": func() error { _, err := b.h.Accounts.RemoveSweepRule(b.ctx, "sw1"); return err },
		"ApproveSweep":    func() error { _, err := b.h.Accounts.ApproveSweep(b.ctx, suggestion, "Sweep"); return err },
		"DismissSweep":    func() error { _, err := b.h.Accounts.DismissSweep(b.ctx, suggestion); return err },
		"RunMonthlySweep": func() error { _, err := b.h.Accounts.RunMonthlySweep(b.ctx, "Sweep"); return err },
		"RunMonthlyRoundUp": func() error {
			_, err := b.h.Accounts.RunMonthlyRoundUp(b.ctx, "Round up")
			return err
		},
		"AttachDocument": func() error {
			_, err := b.h.Accounts.AttachDocument(b.ctx, accounts.DocumentDraft{AccountID: "chk", FileID: "unauth-doc", Name: "doc.pdf", MIME: "application/pdf", Data: []byte("%PDF-1.4\n")}, renewal)
			return err
		},
		"RemoveDocument": func() error {
			_, err := b.h.Accounts.RemoveDocument(b.ctx, "chk", "doc1", renewal)
			return err
		},
		"RemindOfRenewals": func() error { _, err := b.h.Accounts.RemindOfRenewals(b.ctx, renewal); return err },
		"RepairDebt": func() error {
			_, err := b.h.Accounts.RepairDebt(b.ctx, "chk", accounts.DebtRepair{Copy: "c1"})
			return err
		},
		"AddGroup": func() error {
			_, err := b.h.Accounts.AddGroup(b.ctx, accounts.GroupDraft{ID: "unauth-g", Name: "Sneaky"})
			return err
		},
		"EditGroup": func() error {
			ge := gf.GroupEdit
			ge.Name = "Renamed Group"
			_, err := b.h.Accounts.EditGroup(b.ctx, ge)
			return err
		},
		"RemoveGroup": func() error { _, err := b.h.Accounts.RemoveGroup(b.ctx, "g1"); return err },
		"AddInstitution": func() error {
			_, err := b.h.Accounts.AddInstitution(b.ctx, accounts.InstitutionDraft{ID: "unauth-i", Name: "Sneaky Bank"})
			return err
		},
		"EditInstitution": func() error {
			instEdit.Name = "Renamed Bank"
			_, err := b.h.Accounts.EditInstitution(b.ctx, instEdit)
			return err
		},
		"RemoveInstitution": func() error { _, err := b.h.Accounts.RemoveInstitution(b.ctx, "inst1"); return err },
		"UndoPriorOwnerChange": func() error {
			_, err := b.h.Kernel.Undo(b.ctx, ownerUndo)
			return err
		},
	}

	for name, fn := range calls {
		err := fn()
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s: %s returned %v, want ErrForbidden", label, name, err)
		}
		if !maps.Equal(before, dumpNonHistory(t, b)) {
			t.Fatalf("%s: %s mutated store despite ErrForbidden", label, name)
		}
	}
}

func setupRightsHousehold(t *testing.T) (*books, kernel.Receipt, kernel.Receipt) {
	t.Helper()
	b := newBooks(t)
	_, err := b.h.Household.AddPerson(b.ctx, household.PersonDraft{ID: "ben", Name: "Ben", Role: domain.RoleAdmin})
	b.ok(err)
	_, err = b.h.Household.AddPerson(b.ctx, household.PersonDraft{ID: "kid", Name: "Cleo", Role: domain.RoleViewer})
	b.ok(err)
	b.account("chk", "Checking", domain.TypeChecking, "USD", 500_00)
	b.account("sav", "Savings", domain.TypeSavings, "USD", 200_00)
	_, err = b.add("tx-1", "chk", "c-food", money.New(25_00, "USD"), false, b.day(10))
	b.ok(err)
	_, err = b.h.Accounts.AddGroup(b.ctx, accounts.GroupDraft{ID: "g1", Name: "Daily", AccountIDs: []string{"chk"}})
	b.ok(err)
	_, err = b.h.Accounts.AddInstitution(b.ctx, accounts.InstitutionDraft{ID: "inst1", Name: "First Bank"})
	b.ok(err)
	_, err = b.h.Accounts.AddSweepRule(b.ctx, accounts.SweepDraft{ID: "sw1", FromAccountID: "chk", ToAccountID: "sav", Keep: money.New(100_00, "USD"), Cadence: accounts.EveryMonth})
	b.ok(err)
	_, err = b.h.Accounts.AttachDocument(b.ctx, accounts.DocumentDraft{
		AccountID: "chk", FileID: "doc1", Name: "statement.pdf", MIME: "application/pdf", Data: []byte("%PDF-1.4\n"),
		Renews: b.h.Kernel.Today().AddDate(0, 0, 5),
	}, accounts.RenewalTask{Title: func(d string) string { return "Renew " + d }})
	b.ok(err)
	ownerRec, err := b.h.Accounts.ConfirmBalances(b.ctx, "chk")
	b.ok(err)
	ownerOwnRec, err := b.h.Accounts.SetFolded(b.ctx, "g1", true)
	b.ok(err)
	return b, ownerRec, ownerOwnRec
}

// TestAccountsRightsViewerPINRemovedAndChild verifies every Accounts command across:
//   - a viewer / child member (RoleViewer)
//   - an unchosen session when an owner has a PIN (including wrong PIN tries)
//   - an admin removed in the middle while their session was active on a PIN-protected household
func TestAccountsRightsViewerPINRemovedAndChild(t *testing.T) {
	t.Run("viewer or child refused all mutations and cannot undo owner's EditOwn", func(t *testing.T) {
		b, ownerRec, ownerOwnRec := setupRightsHousehold(t)
		b.ok(b.h.Household.Use(b.ctx, "kid", ""))

		assertAllAccountsMutationsForbidden(t, b, "viewer/child", ownerRec)

		// Viewer cannot undo owner's EditOwn command either.
		before := dumpNonHistory(t, b)
		if _, err := b.h.Kernel.Undo(b.ctx, ownerOwnRec); !errors.Is(err, kernel.ErrForbidden) {
			t.Fatalf("viewer undoing owner EditOwn = %v, want ErrForbidden", err)
		}
		if !maps.Equal(before, dumpNonHistory(t, b)) {
			t.Fatal("refused EditOwn undo mutated store")
		}

		// Viewer may change their own default account and undo their own change.
		rec, err := b.h.Accounts.SetMemberDefault(b.ctx, "chk")
		b.ok(err)
		if !rec.Changed() {
			t.Fatal("viewer SetMemberDefault did not save")
		}
		_, err = b.h.Kernel.Undo(b.ctx, rec)
		b.ok(err)
	})

	t.Run("owner PIN protects unchosen session and wrong PIN leaves all commands refused", func(t *testing.T) {
		b, ownerRec, _ := setupRightsHousehold(t)
		b.ok(b.h.Household.SetPIN(b.ctx, "m1", "", "4711"))
		// Simulate fresh open / nobody chosen on a PIN-protected device.
		b.ok(b.dev.Choose(""))
		using, err := b.h.Household.Using(b.ctx)
		b.ok(err)
		if !using.Locked || using.PersonID != "" {
			t.Fatalf("Using with owner PIN and nobody chosen = %+v, want Locked=true PersonID=\"\"", using)
		}
		// Wrong PIN is refused and does not grant rights.
		if err := b.h.Household.Use(b.ctx, "m1", "9999"); err == nil {
			t.Fatal("wrong PIN accepted")
		}
		assertAllAccountsMutationsForbidden(t, b, "PIN-locked unchosen", ownerRec)

		// SetMemberDefault with no active member ID returns ErrNotFound without mutating store.
		before := dumpNonHistory(t, b)
		if _, err := b.h.Accounts.SetMemberDefault(b.ctx, "chk"); !errors.Is(err, kernel.ErrNotFound) {
			t.Fatalf("unchosen SetMemberDefault = %v, want ErrNotFound", err)
		}
		if !maps.Equal(before, dumpNonHistory(t, b)) {
			t.Fatal("unchosen SetMemberDefault mutated store")
		}

		// Right PIN unlocks owner rights again.
		b.ok(b.h.Household.Use(b.ctx, "m1", "4711"))
		if _, err := b.h.Accounts.ConfirmBalances(b.ctx, "sav"); err != nil {
			t.Fatalf("ConfirmBalances after right PIN = %v", err)
		}
	})

	t.Run("admin removed in the middle loses all rights immediately including Undo of own command", func(t *testing.T) {
		b, _, _ := setupRightsHousehold(t)
		b.ok(b.h.Household.SetPIN(b.ctx, "m1", "", "4711"))
		// Ben (admin) makes a change on his device.
		b.ok(b.h.Household.Use(b.ctx, "ben", ""))
		benRec, err := b.h.Accounts.Add(b.ctx, accounts.Draft{
			ID: "ben-acct", Details: accountedit.Details{Name: "Ben Account", Type: domain.TypeCash, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start: &accounts.Start{Amount: money.New(25_00, "USD")},
		})
		b.ok(err)

		// Owner removes Ben (e.g., synced from another device), while this device still has chosen="ben".
		b.ok(b.h.Household.Use(b.ctx, "m1", "4711"))
		_, err = b.h.Household.RemovePerson(b.ctx, "ben", "m1")
		b.ok(err)
		// Restore device's stale chosen="ben" (simulating Ben's own device receiving the sync).
		b.ok(b.dev.Choose("ben"))

		// Because owner m1 has a PIN and Ben is gone, Ben immediately drops to unchosen Viewer!
		assertAllAccountsMutationsForbidden(t, b, "removed admin", benRec)
		_ = time.Second
	})
}
