// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/docexpiry"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestRemoveRefusesAnAccountInUse(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	for _, id := range []string{"checking", "savings"} {
		_, err := api.Remove(t.Context(), id)
		wantProblems(t, err, accounts.ProblemHasTransactions)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused removal changed the dataset")
	}
}

// A sale stays in the account where it took place, so deleting that account would change the taxes of
// a past year. Once the sale is gone the account can go.
func TestRemoveKeepsAnAccountInWhichSomethingWasSold(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, asset("broker", "Broker", domain.TypeInvestment), asset("other", "Other", domain.TypeInvestment))
	kerneltest.Seed(t, f, kernel.RealizedSales, domain.RealizedSale{ID: "sale", AccountID: "broker"})
	before := f.Store.Dump()
	_, err := api.Remove(t.Context(), "broker")
	wantProblems(t, err, accounts.ProblemHasSales)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused removal changed the dataset")
	}
	if _, err := api.Remove(t.Context(), "other"); err != nil {
		t.Errorf("an account without a sale: %v", err)
	}
	if _, err := api.SetArchived(t.Context(), "broker", true); err != nil {
		t.Fatal(err)
	}
	_, err = api.Remove(t.Context(), "broker")
	wantProblems(t, err, accounts.ProblemHasSales)
}

// seedReferences adds one record of every kind that can point at an account, once for the unused
// account and once for another one.
func seedReferences(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	spare := asset("spare", "Spare", domain.TypeChecking)
	spare.DocRefs = []domain.AccountDocRef{{ArtifactID: "own-file"}, {ArtifactID: "shared-file"}, {ArtifactID: "own-file"}}
	savings := asset("savings", "savings", domain.TypeSavings)
	savings.DocRefs = []domain.AccountDocRef{{ArtifactID: "shared-file"}}
	kerneltest.Seed(t, f, kernel.Accounts, spare, savings)
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "own-file"}, domain.Artifact{ID: "shared-file"})
	f.Store.Write(t, "settings", "app", map[string]any{"baseCurrency": "USD", "defaultAccountId": "spare"})
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "ana", Name: "Ana", Prefs: domain.MemberPrefs{DefaultAccountID: "spare"}},
		domain.Member{ID: "ben", Name: "Ben", Prefs: domain.MemberPrefs{DefaultAccountID: "savings"}})
	for _, id := range []string{"spare", "savings"} {
		kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{ID: id, DebtAccountID: id})
		kerneltest.Seed(t, f, kernel.DebtPayeeRules,
			domain.DebtPayeeRule{ID: id, DebtAccountID: id}, domain.DebtPayeeRule{ID: id + "-from", SourceAccountID: id})
		kerneltest.Seed(t, f, kernel.SweepRules,
			domain.SweepRule{ID: id, SourceAccountID: id}, domain.SweepRule{ID: id + "-to", DestAccountID: id})
		kerneltest.Seed(t, f, kernel.Holdings, domain.Holding{ID: id, AccountID: id})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: id, AccountID: id}, domain.Recurring{ID: "pays-" + id, AccountID: "checking", PaysAccountID: id})
		kerneltest.Seed(t, f, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: id, AccountID: id})
		kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: id, DestinationID: id})
		kerneltest.Seed(t, f, kernel.Documents, domain.Document{ID: id, AccountID: id})
		kerneltest.Seed(t, f, kernel.Tasks,
			domain.Task{ID: id, RelatedType: domain.RelatedAccount, RelatedID: id},
			domain.Task{ID: id + "-renew", RelatedType: domain.RelatedAccount, RelatedID: id, Custom: map[string]any{docexpiry.TaskField: "k"}})
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bill-" + id, AccountID: "checking", BillAccountID: id, Amount: usd(-1_00)})
	}
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g", TargetAmount: usd(500_00), AccountID: "spare", AccountIDs: []string{"savings", "spare"}, Allocations: []domain.GoalAllocation{{AccountID: "spare"}, {AccountID: "savings"}}},
		domain.Goal{ID: "among", TargetAmount: usd(500_00), AccountIDs: []string{"savings", "spare"}},
		domain.Goal{ID: "other", TargetAmount: usd(500_00), AccountID: "savings"})
	kerneltest.Seed(t, f, kernel.AccountGroups, domain.AccountGroup{ID: "g", Name: "G", AccountIDs: []string{"spare", "savings"}})
	f.Store.Write(t, "appkv", reconcile.DraftKey("spare"), "12.00|2026-03-01")
	raw, err := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{{ID: "a", AccountID: "spare"}, {ID: "b", AccountID: "savings"}}})
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "appkv", txntemplate.Key, raw)
}

func TestRemoveLeavesNothingPointingAtTheAccount(t *testing.T) {
	f, api := household(t)
	seedReferences(t, f)
	if _, err := api.Remove(t.Context(), "spare"); err != nil {
		t.Fatal(err)
	}
	for table, rows := range f.Store.Dump() {
		for id, raw := range rows {
			if strings.HasPrefix(id, "spare") && table != "tasks" && table != "documents" {
				t.Errorf("%s %q is still there", table, id)
			}
			if strings.Contains(raw, `"spare"`) && id != "spare" {
				t.Errorf("%s %q still points at the account: %s", table, id, raw)
			}
		}
	}
	for name, there := range map[string]bool{
		"debt payment": exists(t, f, kernel.DebtPayments, "savings"), "payee rule": exists(t, f, kernel.DebtPayeeRules, "savings-from"),
		"sweep": exists(t, f, kernel.SweepRules, "savings-to"), "holding": exists(t, f, kernel.Holdings, "savings"),
		"recurring": exists(t, f, kernel.Recurring, "savings"),
		"history":   exists(t, f, kernel.BalanceSnapshots, "savings"), "earmark": exists(t, f, kernel.Earmarks, "savings"),
		"document": exists(t, f, kernel.Documents, "spare"), "task": exists(t, f, kernel.Tasks, "spare"),
		"other reminder": exists(t, f, kernel.Tasks, "savings-renew"), "shared file": exists(t, f, kernel.Artifacts, "shared-file"),
	} {
		if !there {
			t.Errorf("the %s was deleted too", name)
		}
	}
	if exists(t, f, kernel.Tasks, "spare-renew") || exists(t, f, kernel.Artifacts, "own-file") {
		t.Error("the renewal reminder or the account's own file is still there")
	}
	if unlinked, linked := record(t, f, kernel.Recurring, "pays-spare"), record(t, f, kernel.Recurring, "pays-savings"); unlinked.PaysAccountID != "" || linked.PaysAccountID != "savings" {
		t.Errorf("the bills pay %q and %q", unlinked.PaysAccountID, linked.PaysAccountID)
	}
	goal := record(t, f, kernel.Goals, "g")
	if goal.AccountID != "" || !reflect.DeepEqual(goal.AccountIDs, []string{"savings"}) || len(goal.Allocations) != 1 {
		t.Errorf("the goal became %+v", goal)
	}
	if among := record(t, f, kernel.Goals, "among"); !reflect.DeepEqual(among.AccountIDs, []string{"savings"}) {
		t.Errorf("a goal that also saves in the account became %+v", among)
	}
	if off, on := record(t, f, kernel.Documents, "spare"), record(t, f, kernel.Documents, "savings"); off.AccountID != "" || on.AccountID != "savings" {
		t.Errorf("the documents are of %q and %q", off.AccountID, on.AccountID)
	}
	if got := record(t, f, kernel.Members, "ben").Prefs.DefaultAccountID; got != "savings" {
		t.Errorf("another member's default became %q", got)
	}
}

// Only "Account deleted" was said, although a bill does not remind any more and a goal has less than before.
func TestRemoveSaysWhatElseIsGone(t *testing.T) {
	rent, wage := domain.Recurring{ID: "rent", Label: "Rent", AccountID: "pot"}, domain.Recurring{ID: "wage", Label: "Wage", AccountID: "pot"}
	aside := func(id, account string) domain.Goal {
		return domain.Goal{ID: id, Name: id, TargetAmount: usd(900_00), Allocations: []domain.GoalAllocation{{AccountID: account, Amount: usd(400_00)}}}
	}
	for name, c := range map[string]struct {
		repeats []domain.Recurring
		goals   []domain.Goal
		want    []kernel.Notice
	}{
		"nothing": {[]domain.Recurring{{ID: "other", Label: "Other", AccountID: "checking"}}, []domain.Goal{aside("Car", "savings")}, nil},
		"one of each": {[]domain.Recurring{rent}, []domain.Goal{aside("Trip", "pot")}, []kernel.Notice{
			{Code: accounts.NoticeRepeatGone}, {Code: accounts.NoticeAsideGone, Args: []any{usd(400_00), "Trip"}}}},
		"several": {[]domain.Recurring{rent, wage}, []domain.Goal{aside("Boat", "pot"), aside("Trip", "pot")}, []kernel.Notice{
			{Code: accounts.NoticeRepeatsGone, Args: []any{2}}, {Code: accounts.NoticeAsidesGone, Args: []any{2}}}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			pot := asset("pot", "Pot", domain.TypeSavings)
			pot.OpeningBalance = usd(1_000_00)
			kerneltest.Seed(t, f, kernel.Accounts, pot)
			kerneltest.Seed(t, f, kernel.Recurring, c.repeats...)
			kerneltest.Seed(t, f, kernel.Goals, c.goals...)
			receipt, err := api.Remove(t.Context(), "pot")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(receipt.Notices, c.want) {
				t.Errorf("it says %v, want %v", receipt.Notices, c.want)
			}
		})
	}
}

// The files of an account went with it, and rules and workflows that used it stopped, without a word.
func TestRemoveSaysThatDocumentsAndWorkflowsAreGone(t *testing.T) {
	transfer := workflow.Action{Kind: workflow.ActionTransfer, TransferFromAccountID: "checking", TransferToAccountID: "pot"}
	filed := rules.Rule{ID: "filed", SetCategoryID: "food", Conditions: []rules.RuleCondition{{Field: rules.ConditionFieldAccount, Op: rules.ConditionOpIs, Value: "pot"}}}
	for name, c := range map[string]struct {
		files     []string
		rules     []rules.Rule
		workflows []workflow.Workflow
		want      []kernel.Notice
	}{
		"nothing": {nil, []rules.Rule{{ID: "coffee", Match: "coffee", SetCategoryID: "food"}}, []workflow.Workflow{{ID: "other", Actions: []workflow.Action{{Kind: workflow.ActionNotify}}}}, nil},
		"one of each": {[]string{"terms"}, []rules.Rule{filed}, nil, []kernel.Notice{
			{Code: accounts.NoticeAutomationGone}, {Code: accounts.NoticeFileGone}}},
		"several": {[]string{"terms", "card"}, []rules.Rule{filed}, []workflow.Workflow{{ID: "save", Enabled: true, Actions: []workflow.Action{transfer}}}, []kernel.Notice{
			{Code: accounts.NoticeAutomationsGone, Args: []any{2}}, {Code: accounts.NoticeFilesGone, Args: []any{2}}}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			pot := asset("pot", "Pot", domain.TypeSavings)
			for _, id := range c.files {
				pot.DocRefs = append(pot.DocRefs, domain.AccountDocRef{ArtifactID: id, Label: id})
				kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: id, Name: id})
			}
			kerneltest.Seed(t, f, kernel.Accounts, pot)
			kerneltest.Seed(t, f, kernel.Rules, c.rules...)
			kerneltest.Seed(t, f, kernel.Workflows, c.workflows...)
			receipt, err := api.Remove(t.Context(), "pot")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(receipt.Notices, c.want) {
				t.Errorf("it says %v, want %v", receipt.Notices, c.want)
			}
		})
	}
}

// Shares that somebody had entered one by one went with their account, and nobody said so.
func TestRemoveSaysThatInvestmentsAreGone(t *testing.T) {
	shares := func(id, account string) domain.Holding { return domain.Holding{ID: id, AccountID: account, Name: id} }
	for name, c := range map[string]struct {
		holdings []domain.Holding
		want     []kernel.Notice
	}{
		"in another account": {[]domain.Holding{shares("a", "savings")}, nil},
		"one":                {[]domain.Holding{shares("a", "pot"), shares("b", "savings")}, []kernel.Notice{{Code: accounts.NoticeHoldingGone}}},
		"several":            {[]domain.Holding{shares("a", "pot"), shares("b", "pot")}, []kernel.Notice{{Code: accounts.NoticeHoldingsGone, Args: []any{2}}}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.Accounts, asset("pot", "Pot", domain.TypeInvestment))
			kerneltest.Seed(t, f, kernel.Holdings, c.holdings...)
			receipt, err := api.Remove(t.Context(), "pot")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(receipt.Notices, c.want) {
				t.Errorf("it says %v, want %v", receipt.Notices, c.want)
			}
		})
	}
}

func TestUndoingARemovalGivesTheLinksBack(t *testing.T) {
	f, api := household(t)
	seedReferences(t, f)
	before := f.Store.Dump()["recurring"]
	receipt, err := api.Remove(t.Context(), "spare")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if after := f.Store.Dump()["recurring"]; !reflect.DeepEqual(before, after) {
		t.Errorf("the bills were %v and are %v", before, after)
	}
}

func TestRemoveTakesTheAccountOutOfRules(t *testing.T) {
	is := rules.RuleCondition{Field: rules.ConditionFieldAccount, Op: rules.ConditionOpIs, Value: " spare "}
	isNot := rules.RuleCondition{Field: rules.ConditionFieldAccount, Op: rules.ConditionOpIsNot, Value: "spare"}
	other := rules.RuleCondition{Field: rules.ConditionFieldAccount, Op: rules.ConditionOpIsNot, Value: "savings"}
	tests := map[string]struct {
		rule rules.Rule
		want *rules.Rule
	}{
		"unrelated":              {rules.Rule{Match: "x", SetCategoryID: "c"}, &rules.Rule{Match: "x", SetCategoryID: "c"}},
		"only this account":      {rules.Rule{Match: "x", SetCategoryID: "c", Conditions: []rules.RuleCondition{is}}, nil},
		"not this account":       {rules.Rule{Match: "x", SetCategoryID: "c", Conditions: []rules.RuleCondition{isNot}}, &rules.Rule{Match: "x", SetCategoryID: "c"}},
		"one of two":             {rules.Rule{SetCategoryID: "c", Conditions: []rules.RuleCondition{isNot, other}}, &rules.Rule{SetCategoryID: "c", Conditions: []rules.RuleCondition{other}}},
		"nothing else to ask":    {rules.Rule{SetCategoryID: "c", Conditions: []rules.RuleCondition{isNot}}, &rules.Rule{SetCategoryID: "c", Conditions: []rules.RuleCondition{isNot}}},
		"asked twice":            {rules.Rule{SetCategoryID: "c", Conditions: []rules.RuleCondition{isNot, isNot}}, &rules.Rule{SetCategoryID: "c", Conditions: []rules.RuleCondition{isNot, isNot}}},
		"pays its bill":          {rules.Rule{Match: "x", SetBillAccountID: "spare"}, nil},
		"pays its bill and tags": {rules.Rule{Match: "x", SetBillAccountID: "spare", SetTags: []string{"t"}}, &rules.Rule{Match: "x", SetTags: []string{"t"}}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			test.rule.ID = "r"
			kerneltest.Seed(t, f, kernel.Rules, test.rule)
			if _, err := api.Remove(t.Context(), "spare"); err != nil {
				t.Fatal(err)
			}
			if test.want == nil {
				if exists(t, f, kernel.Rules, "r") {
					t.Error("the rule is still there")
				}
				return
			}
			test.want.ID = "r"
			if got := record(t, f, kernel.Rules, "r"); !reflect.DeepEqual(got, *test.want) {
				t.Errorf("got %+v, want %+v", got, *test.want)
			}
		})
	}
}

func TestRemoveTakesTheAccountOutOfWorkflows(t *testing.T) {
	f, api := household(t)
	move := workflow.Action{Kind: workflow.ActionTransfer, TransferFromAccountID: "checking", TransferToAccountID: "spare"}
	back := workflow.Action{Kind: workflow.ActionTransfer, TransferFromAccountID: "spare", TransferToAccountID: "checking"}
	note := workflow.Action{Kind: workflow.ActionNotify}
	kerneltest.Seed(t, f, kernel.Workflows,
		workflow.Workflow{ID: "only", Enabled: true, Actions: []workflow.Action{move}},
		workflow.Workflow{ID: "both", Enabled: true, Actions: []workflow.Action{note, move, back}},
		workflow.Workflow{ID: "neither", Enabled: true, Actions: []workflow.Action{note}},
	)
	if _, err := api.Remove(t.Context(), "spare"); err != nil {
		t.Fatal(err)
	}
	if got := record(t, f, kernel.Workflows, "only"); got.Enabled || len(got.Actions) != 0 {
		t.Errorf("a workflow with nothing left to do became %+v", got)
	}
	for _, id := range []string{"both", "neither"} {
		if got := record(t, f, kernel.Workflows, id); !got.Enabled || len(got.Actions) != 1 || got.Actions[0].Kind != workflow.ActionNotify {
			t.Errorf("%s became %+v", id, got)
		}
	}
}

// TestAnUnreadableRecordStopsRemoval makes sure an account is never removed while a record that
// might point at it cannot be read.
func TestAnUnreadableRecordStopsRemoval(t *testing.T) {
	for _, table := range []string{
		"accounts", "transactions", "members", "debt_payment_links", "debt_payee_rules", "sweeprules", "holdings",
		"realizedsales", "recurring", "balance_snapshots", "earmarks", "goals", "accountgroups", "documents", "tasks",
		"rules", "workflows", "custompages",
	} {
		t.Run(table, func(t *testing.T) {
			f, api := household(t)
			seedReferences(t, f)
			f.Unreadable("every kind of record in turn cannot be read")
			f.Store.Write(t, table, "zz-broken", "not a record")
			before := f.Store.Dump()
			if _, err := api.Remove(t.Context(), "spare"); err == nil {
				t.Fatal("the unreadable record was ignored")
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("the dataset changed")
			}
		})
	}
}
