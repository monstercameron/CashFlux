// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func stmtPaper(t *testing.T, name string, build func(h handHousehold)) {
	t.Helper()
	b := newBooks(t)
	b.now = onDay(2026, 12, 29).Add(12 * time.Hour)
	h := handHousehold{b}
	build(h)
	if dir := os.Getenv("HANDFILES"); dir != "" {
		h.ok(os.MkdirAll(dir, 0o755))
		h.ok(os.WriteFile(filepath.Join(dir, name+".json"), h.file(), 0o600))
	}
}

func seedStartNowBank(t *testing.T, h handHousehold) {
	t.Helper()
	f, err := h.h.Accounts.Form(h.ctx, "")
	h.ok(err)
	d := f.Draft
	d.ID, d.Name, d.Type, d.Currency = "bank", "Bank", domain.TypeChecking, "USD"
	d.Start = &accounts.Start{Amount: dollars(500_00), Now: true}
	_, err = h.h.Accounts.Add(h.ctx, d)
	h.ok(err)
	_, err = h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "pay", AccountID: "bank", Date: onDay(2026, 12, 20), Payee: "Employer", Amount: dollars(1_000_00), Source: domain.TxnSourceImported,
		}); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "rent", AccountID: "bank", Date: onDay(2026, 12, 23), Payee: "Landlord", Amount: dollars(-700_00), Source: domain.TxnSourceImported,
		})
	}})
	h.ok(err)
}

func buildTenStatementsPaper(t *testing.T, h handHousehold) {
	t.Helper()
	h.account("seq-chk", "Seq Checking", domain.TypeChecking, "USD", 1_000_00)
	h.account("seq-sav", "Seq Savings", domain.TypeSavings, "USD", 0)
	_, err := h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.seed-ten", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for m := 1; m <= 10; m++ {
			mo := time.Month(m)
			groc := int64(300+m*10) * 100
			rows := []domain.Transaction{
				{ID: fmt.Sprintf("m%02d-pay", m), AccountID: "seq-chk", Date: onDay(2026, mo, 1), Payee: "Employer", Amount: dollars(2_500_00)},
				{ID: fmt.Sprintf("m%02d-rent", m), AccountID: "seq-chk", Date: onDay(2026, mo, 5), Payee: "Landlord", Amount: dollars(-1_200_00)},
				{ID: fmt.Sprintf("m%02d-gro", m), AccountID: "seq-chk", Date: onDay(2026, mo, 12), Payee: "Market", Amount: dollars(-groc)},
				{ID: fmt.Sprintf("m%02d-xout", m), AccountID: "seq-chk", TransferAccountID: "seq-sav", TransferGroupID: fmt.Sprintf("xg%02d", m), Date: onDay(2026, mo, 18), Payee: "Savings", Amount: dollars(-200_00)},
				{ID: fmt.Sprintf("m%02d-xin", m), AccountID: "seq-sav", TransferAccountID: "seq-chk", TransferGroupID: fmt.Sprintf("xg%02d", m), Date: onDay(2026, mo, 18), Payee: "Checking", Amount: dollars(200_00)},
				{ID: fmt.Sprintf("m%02d-chk", m), AccountID: "seq-chk", Date: onDay(2026, mo, 25), Payee: "Check", Amount: dollars(-50_00)},
			}
			for _, row := range rows {
				if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
					return err
				}
			}
		}
		return nil
	}})
	h.ok(err)
	clearedPaper := int64(1_000_00)
	for m := 1; m <= 10; m++ {
		mo := time.Month(m)
		endDay := time.Date(2026, mo+1, 0, 0, 0, 0, 0, time.UTC)
		groc := int64(300+m*10) * 100
		tickIDs := []string{fmt.Sprintf("m%02d-pay", m), fmt.Sprintf("m%02d-rent", m), fmt.Sprintf("m%02d-gro", m), fmt.Sprintf("m%02d-xout", m)}
		clearedDelta := int64(2_500_00) - 1_200_00 - groc - 200_00
		if m > 1 {
			tickIDs = append(tickIDs, fmt.Sprintf("m%02d-chk", m-1))
			clearedDelta -= 50_00
		}
		stmtBal := clearedPaper + clearedDelta
		if m == 5 {
			stmtBal -= 15_25
		}
		if m == 8 {
			stmtBal -= 4_50
		}
		h.now = endDay.Add(18 * time.Hour)
		_, err := h.h.Accounts.SetCleared(h.ctx, "seq-chk", true, tickIDs...)
		h.ok(err)
		bal := dollars(stmtBal)
		stmt := accounts.Statement{Day: endDay, Balance: &bal}
		if m == 5 {
			rec, err := h.h.Accounts.Reconciliation(h.ctx, "seq-chk", &stmt)
			h.ok(err)
			_, err = h.h.Accounts.AdjustToStatement(h.ctx, "seq-chk", accounts.Adjustment{EntryID: "m05-adj", Statement: stmt, Difference: rec.Difference, Description: "Bank fee"})
			h.ok(err)
			clearedDelta -= 15_25
		}
		rec, err := h.h.Accounts.Reconciliation(h.ctx, "seq-chk", &stmt)
		h.ok(err)
		fin := accounts.Finish{Statement: stmt, After: &rec.After}
		if m == 8 {
			d := dollars(-4_50)
			fin.Accepted = &d
		}
		_, err = h.h.Accounts.FinishReconciliation(h.ctx, "seq-chk", fin)
		h.ok(err)
		clearedPaper += clearedDelta
	}
	h.now = onDay(2026, 12, 29).Add(12 * time.Hour)
	b, err := h.h.Accounts.Balance(h.ctx, "seq-chk")
	h.ok(err)
	if b.Now != dollars(7_934_75) {
		t.Fatalf("balance = %v, want $7,934.75", b.Now)
	}
}

func buildCardSignsPaper(t *testing.T, h handHousehold) {
	t.Helper()
	_, err := h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.card", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		c := domain.Account{
			ID: "cc-sign", Name: "Sign Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
			LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD",
			OpeningBalance: money.New(400_00, "USD"), CreditLimit: dollars(5_000_00),
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		}
		if err := kernel.Create(tx, kernel.Accounts, c); err != nil {
			return err
		}
		conv := reconcile.ConventionFor(c)
		for _, row := range []domain.Transaction{
			{ID: "c1", AccountID: "cc-sign", Date: onDay(2026, 3, 5), Payee: "Dinner", Amount: dollars(reconcile.Stored(-120_00, conv))},
			{ID: "c2", AccountID: "cc-sign", Date: onDay(2026, 3, 15), Payee: "Payment", Amount: dollars(reconcile.Stored(200_00, conv))},
			{ID: "c3", AccountID: "cc-sign", Date: onDay(2026, 4, 2), Payee: "Refund", Amount: dollars(reconcile.Stored(370_00, conv))},
		} {
			if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
				return err
			}
		}
		return nil
	}})
	h.ok(err)
	_, err = h.h.Accounts.SetCleared(h.ctx, "cc-sign", true, "c1", "c2")
	h.ok(err)
	owed320 := dollars(320_00)
	_, err = h.h.Accounts.FinishReconciliation(h.ctx, "cc-sign", accounts.Finish{
		Statement: accounts.Statement{Day: onDay(2026, 3, 31), Balance: &owed320, Owed: true},
	})
	h.ok(err)
}

func buildEarlierAndReopenPaper(t *testing.T, h handHousehold) {
	t.Helper()
	h.account("back-chk", "Back Checking", domain.TypeChecking, "USD", 1_000_00)
	h.account("reo-chk", "Reopen Checking", domain.TypeChecking, "USD", 1_000_00)
	_, err := h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, row := range []domain.Transaction{
			{ID: "jan10", AccountID: "back-chk", Date: onDay(2026, 1, 10), Payee: "Rent", Amount: dollars(-100_00)},
			{ID: "feb10", AccountID: "back-chk", Date: onDay(2026, 2, 10), Payee: "Power", Amount: dollars(-200_00)},
			{ID: "e1", AccountID: "reo-chk", Date: onDay(2026, 5, 2), Payee: "Shop", Amount: dollars(-150_00)},
		} {
			if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
				return err
			}
		}
		return nil
	}})
	h.ok(err)
	_, err = h.h.Accounts.SetCleared(h.ctx, "back-chk", true, "jan10", "feb10")
	h.ok(err)
	bal700 := dollars(700_00)
	_, err = h.h.Accounts.FinishReconciliation(h.ctx, "back-chk", accounts.Finish{
		Statement: accounts.Statement{Day: onDay(2026, 2, 28), Balance: &bal700},
	})
	h.ok(err)
	_, err = h.h.Accounts.SetCleared(h.ctx, "reo-chk", true, "e1")
	h.ok(err)
	bal825 := dollars(825_00)
	st := accounts.Statement{Day: onDay(2026, 5, 5), Balance: &bal825}
	rec, err := h.h.Accounts.Reconciliation(h.ctx, "reo-chk", &st)
	h.ok(err)
	_, err = h.h.Accounts.AdjustToStatement(h.ctx, "reo-chk", accounts.Adjustment{EntryID: "fee1", Statement: st, Difference: rec.Difference, Description: "Statement correction"})
	h.ok(err)
	_, err = h.h.Accounts.FinishReconciliation(h.ctx, "reo-chk", accounts.Finish{Statement: st})
	h.ok(err)
}

// TestFiveStatementPaperHouseholds builds five hand-worked statement scenarios for kernel and
// browser verification (exported when HANDFILES is set).
func TestFiveStatementPaperHouseholds(t *testing.T) {
	t.Run("s1-start-now", func(t *testing.T) {
		stmtPaper(t, "s1-start-now", func(h handHousehold) {
			seedStartNowBank(t, h)
			b, err := h.h.Accounts.Balance(h.ctx, "bank")
			h.ok(err)
			if b.Now != dollars(500_00) {
				t.Fatalf("balance = %v, want $500", b.Now)
			}
		})
	})
	t.Run("s2-disagree-warn", func(t *testing.T) {
		stmtPaper(t, "s2-disagree-warn", func(h handHousehold) {
			seedStartNowBank(t, h)
			_, err := h.h.Accounts.SetBalance(h.ctx, "bank", accounts.BalanceUpdate{EntryID: "bal600", Target: dollars(600_00), Description: "Balance correction"})
			h.ok(err)
			b, err := h.h.Accounts.Balance(h.ctx, "bank")
			h.ok(err)
			if b.Now != dollars(600_00) {
				t.Fatalf("balance = %v, want $600", b.Now)
			}
		})
	})
	t.Run("s3-ten-statements", func(t *testing.T) {
		stmtPaper(t, "s3-ten-statements", func(h handHousehold) { buildTenStatementsPaper(t, h) })
	})
	t.Run("s4-card-signs", func(t *testing.T) {
		stmtPaper(t, "s4-card-signs", func(h handHousehold) { buildCardSignsPaper(t, h) })
	})
	t.Run("s5-earlier-and-reopen", func(t *testing.T) {
		stmtPaper(t, "s5-earlier-and-reopen", func(h handHousehold) { buildEarlierAndReopenPaper(t, h) })
	})
}
