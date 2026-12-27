// SPDX-License-Identifier: MIT

package household_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func withHooks(t *testing.T) *home {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = household.Reactions()
		c.Invariants = household.Invariants()
	})
	h := &home{Fixture: f, device: &device{}}
	h.API = household.New(h.Kernel, h.device, nil)
	h.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})}) // float: how rates are saved
	kerneltest.Seed(t, h.Fixture, kernel.Members,
		domain.Member{ID: "marcus", Name: "Marcus", Order: 1, IsDefault: true, Role: domain.RoleOwner},
		domain.Member{ID: "priya", Name: "Priya", Order: 2, Role: domain.RoleAdmin},
	)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts,
		domain.Account{
			ID: "joint", Name: "Joint Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
		},
	)
	return h
}

// Regression test for R7-S8-4: a payment can be split with the household only once, from any path,
// older shared costs without a link stay as they are, and editing or deleting a split payment tells
// the person what happens to the shared cost with exact Undo.
func TestSplitPaymentOnceAndFollowsChanges(t *testing.T) {
	h := withHooks(t)
	ctx := t.Context()

	// Older shared cost (no TransactionID): Priya paid $64.00, split equally -> Marcus owes Priya $32.00.
	kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{
		ID:      "old-dinner",
		Desc:    "Older shared dinner",
		Date:    day(time.March, 1),
		PayerID: "priya",
		Shares: []domain.SharedExpenseShare{
			{MemberID: "marcus", Amount: usd(3200)},
			{MemberID: "priya", Amount: usd(3200)},
		},
	})
	barbers := domain.Transaction{
		ID: "tx-barbers", AccountID: "joint", Payee: "Main Street Barbers", Desc: "Main Street Barbers",
		Date: day(time.March, 10), Amount: usd(-4471),
	}
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, barbers)

	if got := owes(h.page(t).Payments); got != "marcus>priya 3200 USD" {
		t.Fatalf("initial debt = %s, want marcus>priya 3200 USD", got)
	}

	// Split Main Street Barbers ($44.71) paid by Marcus: Marcus's part is $22.36, Priya's is $22.35,
	// so Marcus now owes Priya $32.00 - $22.35 = $9.65.
	first := cost("cost-barbers", usd(4471), "marcus", "marcus", "priya")
	first.What, first.Day, first.TransactionID = "Main Street Barbers", day(time.March, 10), "tx-barbers"
	h.split(t, first)

	if got := owes(h.page(t).Payments); got != "marcus>priya 965 USD" {
		t.Fatalf("debt after first split = %s, want marcus>priya 965 USD", got)
	}
	opened, err := h.Open(ctx, "cost-barbers")
	if err != nil || opened.Cost == nil || opened.Cost.TransactionID != "tx-barbers" {
		t.Fatalf("opened cost = %+v, err = %v", opened.Cost, err)
	}
	older, err := h.Open(ctx, "old-dinner")
	if err != nil || older.Cost == nil || older.Cost.TransactionID != "" {
		t.Fatalf("older cost must remain unlinked: %+v, err = %v", older.Cost, err)
	}

	// Submitting the exact same draft ID again is idempotent and changes nothing.
	h.split(t, first)
	if got := owes(h.page(t).Payments); got != "marcus>priya 965 USD" {
		t.Fatalf("debt after idempotent repeat = %s, want marcus>priya 965 USD", got)
	}

	// A copy of the form (new draft ID) splitting the same payment is refused by Split and Parts.
	second := first
	second.ID = "cost-barbers-copy"
	beforeCopy := h.Store.Dump()
	_, err = h.Parts(ctx, second)
	refused(t, err, "transactionId alreadySplit")
	_, err = h.Split(ctx, second)
	refused(t, err, "transactionId alreadySplit")
	same(t, "store after refused second split", h.Store.Dump(), beforeCopy)
	if got := owes(h.page(t).Payments); got != "marcus>priya 965 USD" {
		t.Fatalf("debt must stay marcus>priya 965 USD, got %s", got)
	}

	// Any other caller (assistant, workflow, import) writing a second shared cost for the same
	// transaction is blocked by the kernel invariant.
	_, err = h.Kernel.Do(ctx, kernel.Command{
		Name: "test.secondSplit", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.SharedExpenses, domain.SharedExpense{
				ID: "cost-workflow", Desc: "Main Street Barbers", Date: day(time.March, 10),
				PayerID: "marcus", TransactionID: "tx-barbers",
				Shares: []domain.SharedExpenseShare{
					{MemberID: "marcus", Amount: usd(2236)},
					{MemberID: "priya", Amount: usd(2235)},
				},
			})
		},
	})
	if !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("direct second split err = %v, want ErrConflict", err)
	}
	same(t, "store after refused invariant", h.Store.Dump(), beforeCopy)

	// Splitting a transaction that does not exist is refused.
	missing := cost("cost-missing", usd(1000), "marcus", "marcus", "priya")
	missing.TransactionID = "tx-does-not-exist"
	_, err = h.Split(ctx, missing)
	refused(t, err, "transactionId transactionGone")

	// Editing only the note of a split payment emits no notice.
	receipt, err := h.Kernel.Do(ctx, kernel.Command{
		Name: "test.editNote", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			cur, err := kernel.Require(tx, kernel.Transactions, "tx-barbers")
			if err != nil {
				return err
			}
			cur.Note = "haircut"
			return kernel.Put(tx, kernel.Transactions, cur)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(receipt.Notices) != 0 {
		t.Errorf("note-only edit emitted notices %+v, want none", receipt.Notices)
	}

	// Editing the amount of a split payment notifies the person and keeps Undo exact.
	beforeEdit := h.Store.Dump()
	editReceipt, err := h.Kernel.Do(ctx, kernel.Command{
		Name: "test.editAmount", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			cur, err := kernel.Require(tx, kernel.Transactions, "tx-barbers")
			if err != nil {
				return err
			}
			cur.Amount = usd(-5000)
			return kernel.Put(tx, kernel.Transactions, cur)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(editReceipt.Notices, func(n kernel.Notice) bool { return n.Code == household.NoticePaymentChanged }) {
		t.Errorf("amount edit notices = %+v, want %s", editReceipt.Notices, household.NoticePaymentChanged)
	}
	if _, err := h.Undo(ctx, editReceipt); err != nil {
		t.Fatalf("undo amount edit: %v", err)
	}
	same(t, "store after undo of amount edit", h.Store.Dump(), beforeEdit)

	// Deleting the split payment unlinks the shared cost (keeping settled/open debts intact), emits
	// NoticePaymentDeleted, and Undo restores both the payment and its link exactly.
	beforeDelete := h.Store.Dump()
	delReceipt, err := h.Kernel.Do(ctx, kernel.Command{
		Name: "test.deleteTxn", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Transactions, "tx-barbers")
			return err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(delReceipt.Notices, func(n kernel.Notice) bool { return n.Code == household.NoticePaymentDeleted }) {
		t.Errorf("delete notices = %+v, want %s", delReceipt.Notices, household.NoticePaymentDeleted)
	}
	afterDel, err := h.Open(ctx, "cost-barbers")
	if err != nil || afterDel.Cost == nil || afterDel.Cost.TransactionID != "" {
		t.Fatalf("shared cost after payment delete = %+v, err = %v; want unlinked cost to stay", afterDel.Cost, err)
	}
	if got := owes(h.page(t).Payments); got != "marcus>priya 965 USD" {
		t.Fatalf("debt after payment delete = %s, want marcus>priya 965 USD", got)
	}
	if _, err := h.Undo(ctx, delReceipt); err != nil {
		t.Fatalf("undo payment delete: %v", err)
	}
	same(t, "store after undo of payment delete", h.Store.Dump(), beforeDelete)
	restored, err := h.Open(ctx, "cost-barbers")
	if err != nil || restored.Cost == nil || restored.Cost.TransactionID != "tx-barbers" {
		t.Fatalf("restored cost after undo = %+v, err = %v", restored.Cost, err)
	}

	// Removing the shared cost frees the payment to be split again, and Undo restores the link.
	beforeRemove := h.Store.Dump()
	rmReceipt, err := h.RemoveEntry(ctx, "cost-barbers")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Undo(ctx, rmReceipt); err != nil {
		t.Fatalf("undo remove entry: %v", err)
	}
	same(t, "store after undo of remove entry", h.Store.Dump(), beforeRemove)
	_ = money.Zero("USD")
}

// Two devices can each split the same payment before they sync. Both costs are there then, and each can
// still be edited and removed, so that somebody can put it right.
func TestCostsSplitOnTwoDevicesCanBeEdited(t *testing.T) {
	h := withHooks(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{ID: "tx", AccountID: "joint", Payee: "Barbers", Date: day(time.March, 10), Amount: usd(-4000)})
	for _, id := range []string{"phone", "laptop"} {
		kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: id, Desc: "Barbers", Date: day(time.March, 10), PayerID: "marcus", TransactionID: "tx",
			Shares: []domain.SharedExpenseShare{{MemberID: "marcus", Amount: usd(2000)}, {MemberID: "priya", Amount: usd(2000)}}})
	}
	_, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.rename", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		cost, err := kernel.Require(tx, kernel.SharedExpenses, "phone")
		if err != nil {
			return err
		}
		cost.Desc = "Barbers, twice"
		return kernel.Put(tx, kernel.SharedExpenses, cost)
	}})
	if err != nil {
		t.Errorf("one of the two costs cannot be edited: %v", err)
	}
	if _, err := h.RemoveEntry(t.Context(), "laptop"); err != nil {
		t.Errorf("one of the two costs cannot be removed: %v", err)
	}
}
