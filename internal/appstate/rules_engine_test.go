// SPDX-License-Identifier: MIT

package appstate_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// TestAutoCategorizeAppliesRename proves the C102 rename action fires on the
// ENTRY path — it previously applied only on the Apply-to-existing backfill,
// so a fresh transaction kept its raw description forever.
func TestAutoCategorizeAppliesRename(t *testing.T) {
	app := makeApp(t, domain.RoleOwner)
	acct := validAccount()
	if err := app.PutAccount(acct); err != nil {
		t.Fatalf("put account: %v", err)
	}
	if err := app.PutCategory(domain.Category{ID: "cat-loan", Name: "Loans", Kind: domain.KindExpense}); err != nil {
		t.Fatalf("put category: %v", err)
	}
	if err := app.Store().PutRule(rules.Rule{
		ID: "r1", Match: "autopay loanco", SetCategoryID: "cat-loan",
		SetTags: []string{"loan"}, RenameDesc: "Auto loan payment",
	}); err != nil {
		t.Fatalf("put rule: %v", err)
	}

	got := app.AutoCategorizeTransaction(domain.Transaction{
		ID: "t1", AccountID: acct.ID, Date: time.Now(),
		Desc: "AUTOPAY LOANCO 0038-XK", Amount: money.Money{Amount: -25000, Currency: "USD"},
	})
	if got.CategoryID != "cat-loan" {
		t.Fatalf("category = %q, want cat-loan", got.CategoryID)
	}
	if got.Desc != "Auto loan payment" {
		t.Fatalf("rename on entry: desc = %q, want the rule's RenameDesc", got.Desc)
	}
}

// TestAutoLinkBillPayment proves a rule can carry ONLY a bill-account action (no
// category) and that it links a matching transaction as a bill payment — the path
// that auto-ties future/imported payments to the account the user first linked.
func TestAutoLinkBillPayment(t *testing.T) {
	app := makeApp(t, domain.RoleOwner)
	acct := validAccount()
	if err := app.PutAccount(acct); err != nil {
		t.Fatalf("put account: %v", err)
	}
	// A bill-only rule (no SetCategoryID) must be accepted (PutRule relaxation).
	if err := app.Store().PutRule(rules.Rule{ID: "r-bill", Match: "rocket mortgage", SetBillAccountID: acct.ID}); err != nil {
		t.Fatalf("put bill rule: %v", err)
	}

	got := app.AutoCategorizeTransaction(domain.Transaction{
		ID: "t1", AccountID: "checking", Date: time.Now(),
		Desc: "ROCKET MORTGAGE #91002", Amount: money.Money{Amount: -148000, Currency: "USD"},
	})
	if got.BillAccountID != acct.ID {
		t.Fatalf("bill link = %q, want %q (auto-linked by rule)", got.BillAccountID, acct.ID)
	}

	// A transaction already linked by hand is never overwritten.
	manual := app.AutoCategorizeTransaction(domain.Transaction{
		ID: "t2", AccountID: "checking", Date: time.Now(), BillAccountID: "other-acct",
		Desc: "ROCKET MORTGAGE #91003", Amount: money.Money{Amount: -148000, Currency: "USD"},
	})
	if manual.BillAccountID != "other-acct" {
		t.Errorf("manual bill link overwritten: got %q, want other-acct", manual.BillAccountID)
	}
}

// TestBillActionNotShadowedByCategoryRule proves the bill-account action applies
// independently of the first-match category rule: an earlier category-only rule that
// wins the primary match must NOT prevent a later bill-only rule from linking.
func TestBillActionNotShadowedByCategoryRule(t *testing.T) {
	app := makeApp(t, domain.RoleOwner)
	acct := validAccount()
	if err := app.PutAccount(acct); err != nil {
		t.Fatalf("put account: %v", err)
	}
	if err := app.PutCategory(domain.Category{ID: "cat-home", Name: "Home", Kind: domain.KindExpense}); err != nil {
		t.Fatalf("put category: %v", err)
	}
	// Category rule first (lower Order = higher precedence), bill rule second — both
	// match "acme mortgage".
	if err := app.Store().PutRule(rules.Rule{ID: "r-cat", Match: "acme mortgage", SetCategoryID: "cat-home", Order: 1}); err != nil {
		t.Fatalf("put category rule: %v", err)
	}
	if err := app.Store().PutRule(rules.Rule{ID: "r-bill", Match: "acme mortgage", SetBillAccountID: acct.ID, Order: 2}); err != nil {
		t.Fatalf("put bill rule: %v", err)
	}

	got := app.AutoCategorizeTransaction(domain.Transaction{
		ID: "t1", AccountID: "checking", Date: time.Now(),
		Desc: "ACME MORTGAGE 0091", Amount: money.Money{Amount: -120000, Currency: "USD"},
	})
	if got.CategoryID != "cat-home" {
		t.Errorf("category = %q, want cat-home (first-match rule wins category)", got.CategoryID)
	}
	if got.BillAccountID != acct.ID {
		t.Errorf("bill link = %q, want %q (bill action must apply even though the category rule matched first)", got.BillAccountID, acct.ID)
	}
}

// TestNextRuleOrderAppends proves new rules land AFTER every existing rule in
// the first-match-wins chain (the zero Order + ID tie-break used to jump them
// to the top).
func TestNextRuleOrderAppends(t *testing.T) {
	app := makeApp(t, domain.RoleOwner)
	if err := app.Store().PutRule(rules.Rule{ID: "rule-seed", Match: "coffee", SetCategoryID: "c1"}); err != nil {
		t.Fatalf("seed rule: %v", err)
	}
	next := app.NextRuleOrder()
	if next < 1 {
		t.Fatalf("NextRuleOrder = %d, want >= 1 with a seed rule present", next)
	}
	// A broad new rule added at the end must NOT shadow the seed.
	if err := app.Store().PutRule(rules.Rule{ID: "aaaa-new", Match: "c", SetCategoryID: "c2", Order: next}); err != nil {
		t.Fatalf("new rule: %v", err)
	}
	rs := app.Rules()
	if len(rs) != 2 || rs[0].ID != "rule-seed" || rs[1].ID != "aaaa-new" {
		t.Fatalf("rule order = %v, want seed first then the appended rule", []string{rs[0].ID, rs[1].ID})
	}
}
