// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// The records of these tests that somebody removes, and one of each kind that stays.
const (
	leavingID = "leaving-record"
	stayingID = "staying-record"
	heirID    = "heir-record"
)

// naming is one way in which a record names another.
type naming struct {
	// to is the table of the record that is named, and field the place that names it.
	to, field string
	// put stores a record that names id, and touch changes something else about it.
	put   func(tx *kernel.Tx, recordID, id string) error
	touch func(tx *kernel.Tx, recordID string) error
	// livesIn marks what means nothing without an account: when the other device has added it, the account stays.
	livesIn bool
	// once marks a place where only one record can name the same.
	once bool
}

func names[T any](to string, c kernel.Collection[T], field string, base func(id string) T, set func(*T, string)) naming {
	return naming{
		to: to, field: c.Table() + "." + field,
		put: func(tx *kernel.Tx, recordID, id string) error {
			v := base(recordID)
			set(&v, id)
			return kernel.Put(tx, c, v)
		},
		touch: func(tx *kernel.Tx, recordID string) error {
			v, err := kernel.Require(tx, c, recordID)
			if err != nil {
				return err
			}
			switch v := any(&v).(type) {
			case *domain.Transaction:
				v.Note = "touched"
			case *domain.Goal:
				v.Notes = "touched"
			case *domain.Budget:
				v.Notes = "touched"
			case *domain.Account:
				v.Notes = "touched"
			case *domain.Task:
				v.Notes = "touched"
			case *domain.Document:
				v.Filename = "touched"
			case *domain.Recurring:
				v.Provider = "touched"
			case *rules.Rule:
				v.Match = "touched"
			case *workflow.Workflow:
				v.Name = "touched"
			case *domain.SharedExpense:
				v.Desc = "touched"
			}
			return kernel.Put(tx, c, v)
		},
	}
}

func lives(n naming) naming {
	n.livesIn = true
	return n
}

func once(n naming) naming {
	n.once = true
	return n
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func namedPayment(id string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Date: reviewDay(1), Payee: "Payee " + id, CategoryID: "c1", Amount: usd(-1000)}
}

func namedSplit(id string) domain.Transaction {
	t := namedPayment(id)
	t.CategoryID, t.Splits = "", []domain.CategorySplit{{CategoryID: "c1", Amount: usd(-400)}, {CategoryID: "c2", Amount: usd(-600)}}
	return t
}

func namedGoal(id string) domain.Goal {
	return domain.Goal{ID: id, Name: "Goal " + id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: usd(9000_00), CurrentAmount: usd(0)}
}

func namedBudget(id string) domain.Budget {
	return domain.Budget{ID: id, Name: "Budget " + id, CategoryID: "c1", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(500_00)}
}

func namedAccount(id string) domain.Account { return edgeAccount(id, "Account "+id, 0) }

func namedTask(id string) domain.Task {
	return domain.Task{ID: id, Title: "Task " + id, Status: domain.StatusOpen}
}

func namedBill(id string) domain.Recurring {
	return domain.Recurring{ID: id, Label: "Bill " + id, AccountID: "chk", CategoryID: "c1", Amount: usd(-5000), Cadence: domain.CadenceMonthly, NextDue: reviewDay(-9)}
}

func namedRule(id string) rules.Rule {
	return rules.Rule{ID: id, Match: "match " + id, SetCategoryID: "c1"}
}

func namedDocument(id string) domain.Document {
	return domain.Document{ID: id, Filename: id + ".csv", UploadedAt: reviewDay(2)}
}

func namedMember(id string) domain.Member {
	return domain.Member{ID: id, Name: "Person " + id}
}

func namedLink(id string) domain.TxnLink {
	return domain.TxnLink{ID: id, Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"x00001", "x00002"}, CreatedAt: reviewDay(1)}
}

func namedCost(id string) domain.SharedExpense {
	return domain.SharedExpense{ID: id, Desc: "Cost " + id, Date: reviewDay(1), PayerID: stayingID, Shares: []domain.SharedExpenseShare{{MemberID: heirID, Amount: usd(500)}}, CreatedAt: reviewDay(1)}
}

func namedWorkflow(id string) workflow.Workflow {
	return workflow.Workflow{ID: id, Name: "Workflow " + id, Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Actions: []workflow.Action{{Kind: workflow.ActionNotify, Message: "x"}}}
}

func related(kind domain.RelatedType) func(*domain.Task, string) {
	return func(v *domain.Task, id string) { v.RelatedType, v.RelatedID = kind, id }
}

// namings are all places in which one record names another. TestEveryNameIsTriedWithSync fails when one is missing.
func namings() []naming {
	member, category, account := kernel.Members.Table(), kernel.Categories.Table(), kernel.Accounts.Table()
	goal, budget, bill, event := kernel.Goals.Table(), kernel.Budgets.Table(), kernel.Recurring.Table(), kernel.Events.Table()
	file, payment, task := kernel.Artifacts.Table(), kernel.Transactions.Table(), kernel.Tasks.Table()
	return []naming{
		names(member, kernel.Transactions, "memberId", namedPayment, func(v *domain.Transaction, id string) { v.MemberID = id }),
		names(member, kernel.Transactions, "memberIds", namedPayment, func(v *domain.Transaction, id string) { v.MemberIDs = []string{id} }),
		names(member, kernel.Transactions, "splits.memberId", namedSplit, func(v *domain.Transaction, id string) { v.Splits[1].MemberID = id }),
		names(member, kernel.Goals, "ownerId", namedGoal, func(v *domain.Goal, id string) { v.OwnerID, v.Scope = id, domain.ScopeIndividual }),
		names(member, kernel.Goals, "pledges", namedGoal, func(v *domain.Goal, id string) { v.Pledges = map[string]money.Money{id: usd(100_00)} }),
		names(member, kernel.Goals, "contributions.memberId", namedGoal, func(v *domain.Goal, id string) {
			v.CurrentAmount = usd(700)
			v.Contributions = []domain.GoalContribution{{Amount: usd(700), At: reviewDay(1), MemberID: id}}
		}),
		names(member, kernel.Budgets, "ownerId", namedBudget, func(v *domain.Budget, id string) { v.OwnerID, v.Scope = id, domain.ScopeIndividual }),
		names(member, kernel.Accounts, "ownerId", namedAccount, func(v *domain.Account, id string) { v.OwnerID, v.Scope = id, domain.ScopeIndividual }),
		names(member, kernel.Accounts, "ownershipShares", namedAccount, func(v *domain.Account, id string) { v.OwnershipShares = map[string]int{id: 40, "third": 60} }),
		names(member, kernel.Tasks, "memberId", namedTask, func(v *domain.Task, id string) { v.MemberID = id }),
		names(member, kernel.Rules, "SetMemberID", namedRule, func(v *rules.Rule, id string) { v.SetMemberID = id }),
		names(member, kernel.Documents, "memberId", namedDocument, func(v *domain.Document, id string) { v.MemberID = id }),
		names(member, kernel.Members, "prefs.defaultMemberId", namedMember, func(v *domain.Member, id string) { v.Prefs.DefaultMemberID = id }),
		names(member, kernel.SharedExpenses, "payerId", namedCost, func(v *domain.SharedExpense, id string) { v.PayerID = id }),
		names(member, kernel.SharedExpenses, "shares.memberId", namedCost, func(v *domain.SharedExpense, id string) {
			v.PayerID, v.Shares = "third", []domain.SharedExpenseShare{{MemberID: id, Amount: usd(500)}}
		}),
		names(member, kernel.Settlements, "fromId", func(id string) domain.Settlement {
			return domain.Settlement{ID: id, ToID: "third", Amount: usd(500), Date: reviewDay(1), CreatedAt: reviewDay(1)}
		}, func(v *domain.Settlement, id string) { v.FromID = id }),
		names(member, kernel.Settlements, "toId", func(id string) domain.Settlement {
			return domain.Settlement{ID: id, FromID: "third", Amount: usd(500), Date: reviewDay(1), CreatedAt: reviewDay(1)}
		}, func(v *domain.Settlement, id string) { v.ToID = id }),

		names(category, kernel.Transactions, "categoryId", namedPayment, func(v *domain.Transaction, id string) { v.CategoryID = id }),
		names(category, kernel.Transactions, "splits.categoryId", namedSplit, func(v *domain.Transaction, id string) { v.Splits[1].CategoryID = id }),
		names(category, kernel.Rules, "SetCategoryID", namedRule, func(v *rules.Rule, id string) { v.SetCategoryID = id }),
		names(category, kernel.Recurring, "categoryId", namedBill, func(v *domain.Recurring, id string) { v.CategoryID = id }),
		names(category, kernel.Budgets, "categoryId", namedBudget, func(v *domain.Budget, id string) { v.CategoryID = id }),
		names(category, kernel.Budgets, "categoryIds", namedBudget, func(v *domain.Budget, id string) { v.CategoryIDs = []string{"c1", id} }),
		names(category, kernel.Goals, "categoryId", namedGoal, func(v *domain.Goal, id string) { v.CategoryID = id }),
		names(category, kernel.Goals, "spent.categoryId", namedGoal, func(v *domain.Goal, id string) {
			v.Spent = []domain.GoalSpending{{TransactionID: "x00003", CategoryID: id, Amount: usd(0)}}
		}),
		names(category, kernel.Categories, "parentId", func(id string) domain.Category {
			return domain.Category{ID: id, Name: "Category " + id, Kind: domain.KindExpense}
		}, func(v *domain.Category, id string) { v.ParentID = id }),
		names(category, kernel.Workflows, "actions.categoryId", namedWorkflow, func(v *workflow.Workflow, id string) {
			v.Actions = []workflow.Action{{Kind: workflow.ActionSetCategory, CategoryID: id}}
		}),

		lives(names(account, kernel.Transactions, "accountId", namedPayment, func(v *domain.Transaction, id string) { v.AccountID = id })),
		lives(names(account, kernel.Transactions, "transferAccountId", namedPayment, func(v *domain.Transaction, id string) { v.CategoryID, v.TransferAccountID = "", id })),
		names(account, kernel.Transactions, "billAccountId", namedPayment, func(v *domain.Transaction, id string) { v.BillAccountID = id }),
		names(account, kernel.AccountGroups, "accountIds", func(id string) domain.AccountGroup {
			return domain.AccountGroup{ID: id, Name: "Group " + id}
		}, func(v *domain.AccountGroup, id string) { v.AccountIDs = []string{id} }), // the groups share no account: each one is in one group
		names(account, kernel.Rules, "SetBillAccountID", namedRule, func(v *rules.Rule, id string) { v.SetBillAccountID = id }),
		names(account, kernel.Documents, "accountId", namedDocument, func(v *domain.Document, id string) { v.AccountID = id }),
		lives(names(account, kernel.Recurring, "accountId", namedBill, func(v *domain.Recurring, id string) { v.AccountID = id })),
		names(account, kernel.Recurring, "paysAccountId", namedBill, func(v *domain.Recurring, id string) { v.PaysAccountID = id }),
		names(account, kernel.Goals, "accountId", namedGoal, func(v *domain.Goal, id string) { v.AccountID = id }),
		names(account, kernel.Goals, "accountIds", namedGoal, func(v *domain.Goal, id string) { v.AccountIDs = []string{"chk", id} }),
		names(account, kernel.Goals, "allocations.accountId", namedGoal, func(v *domain.Goal, id string) {
			v.Allocations = []domain.GoalAllocation{{AccountID: id, Amount: usd(0)}}
		}),
		names(account, kernel.Goals, "contributions.accountId", namedGoal, func(v *domain.Goal, id string) {
			v.CurrentAmount = usd(700)
			v.Contributions = []domain.GoalContribution{{Amount: usd(700), At: reviewDay(1), AccountID: id}}
		}),
		lives(names(account, kernel.Earmarks, "destinationId", func(id string) domain.Earmark {
			return domain.Earmark{ID: id, DestinationKind: domain.EarmarkKindAccount, Amount: usd(100), Currency: "USD", CreatedAt: reviewDay(1)}
		}, func(v *domain.Earmark, id string) { v.DestinationID = id })),
		lives(names(account, kernel.Earmarks, "fromId", func(id string) domain.Earmark {
			return domain.Earmark{ID: id, DestinationID: "sav", DestinationKind: domain.EarmarkKindAccount, Amount: usd(100), Currency: "USD", CreatedAt: reviewDay(1)}
		}, func(v *domain.Earmark, id string) { v.FromID = id })),
		lives(names(account, kernel.SweepRules, "sourceAccountId", func(id string) domain.SweepRule {
			return domain.SweepRule{ID: id, DestAccountID: "sav", KeepMinor: 9_000_000_00}
		}, func(v *domain.SweepRule, id string) { v.SourceAccountID = id })),
		lives(names(account, kernel.SweepRules, "destAccountId", func(id string) domain.SweepRule {
			return domain.SweepRule{ID: id, SourceAccountID: "chk", KeepMinor: 9_000_000_00}
		}, func(v *domain.SweepRule, id string) { v.DestAccountID = id })),
		lives(names(account, kernel.DebtPayeeRules, "debtAccountId", func(id string) domain.DebtPayeeRule {
			return domain.DebtPayeeRule{ID: id, Payee: "Payee " + id, CreatedAt: reviewDay(1)}
		}, func(v *domain.DebtPayeeRule, id string) { v.DebtAccountID = id })),
		lives(names(account, kernel.DebtPayeeRules, "sourceAccountId", func(id string) domain.DebtPayeeRule {
			return domain.DebtPayeeRule{ID: id, Payee: "Payee " + id, DebtAccountID: "sav", CreatedAt: reviewDay(1)}
		}, func(v *domain.DebtPayeeRule, id string) { v.SourceAccountID = id })),
		lives(names(account, kernel.DebtPayments, "debtAccountId", func(id string) domain.DebtPaymentLink {
			return domain.DebtPaymentLink{ID: id, TransactionIDs: []string{"x00003"}, Currency: "USD", PrincipalMinor: 100, CreatedAt: reviewDay(1)}
		}, func(v *domain.DebtPaymentLink, id string) { v.DebtAccountID = id })),
		lives(names(account, kernel.Holdings, "accountId", func(id string) domain.Holding {
			return domain.Holding{ID: id, Name: "Holding " + id}
		}, func(v *domain.Holding, id string) { v.AccountID = id })),
		lives(names(account, kernel.RealizedSales, "accountId", func(id string) domain.RealizedSale {
			return domain.RealizedSale{ID: id, Name: "Sale " + id, Date: reviewDay(1)}
		}, func(v *domain.RealizedSale, id string) { v.AccountID = id })),
		names(account, kernel.BalanceSnapshots, "accountId", func(id string) domain.BalanceSnapshot {
			return domain.BalanceSnapshot{ID: id, Currency: "USD", AsOf: reviewDay(1)}
		}, func(v *domain.BalanceSnapshot, id string) { v.AccountID = id }),
		names(account, kernel.Members, "prefs.defaultAccountId", namedMember, func(v *domain.Member, id string) { v.Prefs.DefaultAccountID = id }),
		names(account, kernel.Workflows, "actions.transferToAccountId", namedWorkflow, func(v *workflow.Workflow, id string) {
			v.Actions = []workflow.Action{{Kind: workflow.ActionTransfer, TransferFromAccountID: "chk", TransferToAccountID: id, TransferAmount: 100}}
		}),
		names(account, kernel.Workflows, "actions.transferFromAccountId", namedWorkflow, func(v *workflow.Workflow, id string) {
			v.Actions = []workflow.Action{{Kind: workflow.ActionTransfer, TransferFromAccountID: id, TransferToAccountID: "sav", TransferAmount: 100}}
		}),
		names(account, kernel.Tasks, "relatedId", namedTask, related(domain.RelatedAccount)),

		names(goal, kernel.Transactions, "goalId", namedPayment, func(v *domain.Transaction, id string) { v.GoalID = id }),
		names(goal, kernel.Budgets, "linkedGoalId", namedBudget, func(v *domain.Budget, id string) { v.LinkedGoalID = id }),
		names(goal, kernel.Tasks, "relatedId", namedTask, related(domain.RelatedGoal)),

		names(budget, kernel.Goals, "budgetIds", namedGoal, func(v *domain.Goal, id string) { v.BudgetIDs = []string{"bc1", id} }),
		names(budget, kernel.Budgets, "recurringCover.sources.budgetId", namedBudget, func(v *domain.Budget, id string) {
			v.RecurringCover = &domain.RecurringCover{AmountMinor: 100, Sources: []domain.CoverShare{{BudgetID: id, Weight: 1}}}
		}),
		names(budget, kernel.Tasks, "relatedId", namedTask, related(domain.RelatedBudget)),

		names(bill, kernel.TxnLinks, "recurringId", namedLink, func(v *domain.TxnLink, id string) {
			at := map[string]int{"old": 1, "new": 2, "was": 3}[v.ID[:3]] // a payment and a due date have one match
			v.Kind, v.TxnIDs, v.RecurringID, v.OccurrenceDate = domain.TxnLinkBillMatch, []string{fmt.Sprintf("x%05d", 7+at)}, id, reviewDay(at)
		}),
		names(event, kernel.TxnLinks, "eventId", namedLink, func(v *domain.TxnLink, id string) {
			v.Kind, v.TxnIDs, v.EventID = domain.TxnLinkEventTxn, []string{"x00005"}, id
		}),
		names(kernel.Institutions.Table(), kernel.Accounts, "institutionId", namedAccount, func(v *domain.Account, id string) { v.InstitutionID = id }),

		names(file, kernel.Transactions, "attachments.artifactId", namedPayment, func(v *domain.Transaction, id string) {
			v.Attachments = []domain.AttachmentRef{{ArtifactID: id, Name: "file"}}
		}),
		names(file, kernel.Accounts, "docRefs.artifactId", namedAccount, func(v *domain.Account, id string) {
			v.DocRefs = []domain.AccountDocRef{{ArtifactID: id, AttachedAt: reviewDay(1)}}
		}),
		names(file, kernel.Goals, "goalImageArtifactId", namedGoal, func(v *domain.Goal, id string) { v.GoalImageArtifactID = id }),

		names(payment, kernel.TxnLinks, "txnIds", namedLink, func(v *domain.TxnLink, id string) { v.TxnIDs = []string{"x00006", "x00007", id} }),
		names(payment, kernel.Goals, "contributions.txnId", namedGoal, func(v *domain.Goal, id string) {
			v.CurrentAmount = usd(700)
			v.Contributions = []domain.GoalContribution{{Amount: usd(700), At: reviewDay(1), TxnID: id}}
		}),
		names(payment, kernel.Goals, "moves.txnId", namedGoal, func(v *domain.Goal, id string) {
			v.Moves = []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: reviewDay(1), Amount: usd(300), TransactionID: id, Payee: "Shop"}}
		}),
		names(payment, kernel.Goals, "spent.txnId", namedGoal, func(v *domain.Goal, id string) {
			v.CurrentAmount = usd(400)
			v.Spent = []domain.GoalSpending{{TransactionID: id, Amount: usd(300)}}
		}),
		names(payment, kernel.DebtPayments, "transactionIds", func(id string) domain.DebtPaymentLink {
			return domain.DebtPaymentLink{ID: id, DebtAccountID: "sav", Currency: "USD", PrincipalMinor: 100, CreatedAt: reviewDay(1)}
		}, func(v *domain.DebtPaymentLink, id string) { v.TransactionIDs = []string{id} }),
		once(names(payment, kernel.SharedExpenses, "transactionId", namedCost, func(v *domain.SharedExpense, id string) { v.TransactionID = id })),
		names(payment, kernel.Tasks, "relatedId", namedTask, related(domain.RelatedTransaction)),

		names(task, kernel.Tasks, "parentId", namedTask, func(v *domain.Task, id string) { v.ParentID = id }),
	}
}

// notTried are the places with an id that no removal puts in order, with the reason.
var notTried = map[string]string{
	"transactions.transferGroupId":               "a name that the two sides share, not a record",
	"transactions.sourceDocId":                   "says where the row came from, also when the file is gone",
	"transactions.holdingId":                     "removing a holding leaves it, and pages leave out a holding that is gone",
	"transactions.debtMark.id":                   "its own id",
	"documents.checkpointId":                     "a backup on one device",
	"balance_snapshots.debtMark.id":              "its own id",
	"debt_payee_rules.workspaceId":               "not a record",
	"goals.contributions.id":                     "its own id",
	"goals.moves.id":                             "its own id",
	"goals.moves.accountId":                      "says where it came from",
	"goals.spent.accountId":                      "says where it came from",
	"accounts.saidBalances.knownTxnIds":          "says what was in a balance already, also when that is gone",
	"earmarks.knownTxnIds":                       "says what was there already, also when that is gone",
	"recurring.history.categoryId":               "says where it was filed then, also when that is gone",
	"recurring.history.accountId":                "says what paid it then, also when that is gone",
	"holdings.lots.id":                           "its own id",
	"realizedsales.holdingId":                    "a holding that was sold is gone",
	"realizedsales.SaleDetails.used.lotId":       "a lot that was sold is gone",
	"realizedsales.SaleDetails.closed.id":        "the holding as it was",
	"realizedsales.SaleDetails.closed.accountId": "the holding as it was",
	"realizedsales.SaleDetails.closed.lots.id":   "the holding as it was",
}

func TestEveryNameIsTriedWithSync(t *testing.T) {
	tried := map[string]bool{}
	for _, n := range namings() {
		tried[n.field] = true
	}
	isID := regexp.MustCompile(`(ID|IDs|Id|Ids)$|^id$`)
	seen := map[string]bool{}
	var visit func(of reflect.Type, path []string)
	visit = func(of reflect.Type, path []string) {
		for i := range of.NumField() {
			field := of.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "" {
				name = field.Name
			}
			here := append(slices.Clone(path), name)
			kind := field.Type
			for kind.Kind() == reflect.Pointer || kind.Kind() == reflect.Slice {
				kind = kind.Elem()
			}
			if kind.Kind() == reflect.Struct && kind.PkgPath() != "time" && len(path) < 5 {
				visit(kind, here)
				continue
			}
			full := strings.Join(here, ".")
			if kind.Kind() != reflect.String || !isID.MatchString(name) || len(path) == 1 && strings.EqualFold(name, "id") {
				continue
			}
			seen[full] = true
			if tried[full] == (notTried[full] != "") {
				t.Errorf("%s: tried with sync %v, left out because %q; want one of them", full, tried[full], notTried[full])
			}
		}
	}
	for table, of := range map[string]any{
		"members": domain.Member{}, "accounts": domain.Account{}, "accountgroups": domain.AccountGroup{}, "balance_snapshots": domain.BalanceSnapshot{},
		"categories": domain.Category{}, "transactions": domain.Transaction{}, "txnlinks": domain.TxnLink{}, "rules": rules.Rule{},
		"documents": domain.Document{}, "recurring": domain.Recurring{}, "budgets": domain.Budget{}, "goals": domain.Goal{},
		"earmarks": domain.Earmark{}, "sweeprules": domain.SweepRule{}, "debt_payment_links": domain.DebtPaymentLink{},
		"debt_payee_rules": domain.DebtPayeeRule{}, "holdings": domain.Holding{}, "realizedsales": domain.RealizedSale{},
		"sharedexpenses": domain.SharedExpense{}, "settlements": domain.Settlement{}, "tasks": domain.Task{}, "workflows": workflow.Workflow{},
	} {
		visit(reflect.TypeOf(of), []string{table})
	}
	for name := range notTried {
		if !seen[name] {
			t.Errorf("%s: left out, but there is no such place", name)
		}
	}
}

// removal is a way to remove the record that the other device names meanwhile.
type removal struct {
	name, table string
	remove      func(ctx context.Context, h *apphost.Host) error
	// keeps are places that say the id also after a removal on one device: who took part in an old cost, and
	// where money of a goal came from.
	keeps []string
	// alone marks a removal that one device refuses while something names the record.
	alone bool
}

func removals() []removal {
	person := func(heir string) func(context.Context, *apphost.Host) error {
		return func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Household.RemovePerson(ctx, leavingID, heir)
			return err
		}
	}
	past := []string{".sharedExpenses", ".settlements", "cashflux:household:left:"}
	return []removal{
		{name: "a person with an heir", table: "members", remove: person(heirID), keeps: past},
		{name: "a person without an heir", table: "members", remove: person(""), keeps: past},
		{name: "a category", table: "categories", alone: true, remove: func(ctx context.Context, h *apphost.Host) error {
			stamp, err := stampOf(ctx, h, kernel.Categories, leavingID)
			if err == nil {
				_, err = h.Categories.Remove(ctx, leavingID, stamp)
			}
			return err
		}},
		{name: "a category into another", table: "categories", keeps: []string{"cashflux:category-merges"}, remove: func(ctx context.Context, h *apphost.Host) error {
			stamp, err := stampOf(ctx, h, kernel.Categories, leavingID)
			if err == nil {
				_, err = h.Categories.Merge(ctx, categories.Merge{FromID: leavingID, Stamp: stamp, Into: categories.MergeTarget{ID: stayingID}})
			}
			return err
		}},
		{name: "an account", table: "accounts", keeps: []string{".contributions.accountId"}, remove: func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Accounts.Remove(ctx, leavingID)
			return err
		}},
		{name: "a goal", table: "goals", remove: func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Goals.Remove(ctx, leavingID)
			return err
		}},
		{name: "a budget", table: "budgets", remove: func(ctx context.Context, h *apphost.Host) error {
			stamp, err := stampOf(ctx, h, kernel.Budgets, leavingID)
			if err == nil {
				_, err = h.Budgets.Remove(ctx, leavingID, stamp)
			}
			return err
		}},
		{name: "a bill", table: "recurring", remove: func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Recurring.Remove(ctx, leavingID)
			return err
		}},
		{name: "an event", table: "events", remove: func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Events.Remove(ctx, leavingID)
			return err
		}},
		{name: "an institution", table: "institutions", remove: func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Accounts.RemoveInstitution(ctx, leavingID)
			return err
		}},
		{name: "a file", table: "artifacts", alone: true, remove: func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Artifacts.Remove(ctx, []string{leavingID})
			return err
		}},
		{name: "a payment", table: "transactions", keeps: []string{".moves.payee"}, remove: func(ctx context.Context, h *apphost.Host) error {
			refs, err := h.Transactions.Refs(ctx, []string{leavingID})
			if err == nil {
				_, err = h.Transactions.Remove(ctx, refs)
			}
			return err
		}},
		{name: "a task", table: "tasks", alone: true, remove: func(ctx context.Context, h *apphost.Host) error {
			_, err := h.Tasks.Remove(ctx, leavingID)
			return err
		}},
	}
}

func stampOf[T any](ctx context.Context, h *apphost.Host, c kernel.Collection[T], id string) (kernel.Stamp, error) {
	return kernel.Query(ctx, h.Kernel, func(r kernel.Reader) (kernel.Stamp, error) { return kernel.StampOf(r, c, id) })
}

// seedNames is a household with two records of every kind that others can name.
func seedNames(t *testing.T, table string) []byte {
	t.Helper()
	ds, err := store.Import(seedReviewHousehold(t, 20, 0))
	if err != nil {
		t.Fatal(err)
	}
	ds.Members = []domain.Member{{ID: "owner", Name: "Owner", Role: domain.RoleOwner, IsDefault: true}, namedMember(heirID), namedMember("third")}
	add := func(kind, id string) {
		if id == leavingID && kind != table {
			return // so that the id is found nowhere else
		}
		switch kind {
		case "members":
			ds.Members = append(ds.Members, namedMember(id))
		case "categories":
			ds.Categories = append(ds.Categories, domain.Category{ID: id, Name: "Category " + id, Kind: domain.KindExpense})
		case "accounts":
			ds.Accounts = append(ds.Accounts, namedAccount(id))
		case "goals":
			ds.Goals = append(ds.Goals, namedGoal(id))
		case "budgets":
			ds.Budgets = append(ds.Budgets, namedBudget(id))
		case "recurring":
			ds.Recurring = append(ds.Recurring, namedBill(id))
		case "events":
			ds.Events = append(ds.Events, domain.Event{ID: id, Name: "Event " + id, Start: reviewDay(5), CreatedAt: reviewDay(6)})
		case "institutions":
			ds.Institutions = append(ds.Institutions, domain.Institution{ID: id, Name: map[string]string{leavingID: "Old Bank", stayingID: "New Bank"}[id]})
		case "artifacts":
			ds.Artifacts = append(ds.Artifacts, domain.Artifact{ID: id, Name: "File " + id, Kind: "table", CreatedAt: reviewDay(6)})
		case "transactions":
			ds.Transactions = append(ds.Transactions, namedPayment(id))
		case "tasks":
			ds.Tasks = append(ds.Tasks, namedTask(id))
		}
	}
	added := map[string]bool{}
	for _, r := range removals() {
		if !added[r.table] {
			add(r.table, leavingID)
			add(r.table, stayingID)
		}
		added[r.table] = true
	}
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (d *reviewDevice) plan(ctx context.Context, name string, plan func(*kernel.Tx) error) {
	d.t.Helper()
	_, err := d.host.Kernel.Do(ctx, kernel.Command{Name: name, Needs: kernel.ManageMembers, Plan: plan})
	d.must(name, err)
}

func putAll(all []naming, prefix, to string) func(*kernel.Tx) error {
	return func(tx *kernel.Tx) error {
		for i, n := range all {
			if n.once && to == leavingID && prefix == "new" {
				continue
			}
			if err := n.put(tx, fmt.Sprintf("%s-%02d", prefix, i), to); err != nil {
				return fmt.Errorf("%s: %w", n.field, err)
			}
		}
		return nil
	}
}

// places lists where ds says id, apart from history and the places of keeps.
func places(t *testing.T, ds store.Dataset, id string, keeps []string) []string {
	t.Helper()
	ds.AuditEntries = nil
	raw, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	var out []string
	found := func(path, text string) {
		if strings.Contains(text, id) && !slices.ContainsFunc(keeps, func(keep string) bool { return strings.Contains(path, keep) }) {
			out = append(out, path)
		}
	}
	var walk func(path string, value any)
	walk = func(path string, value any) {
		switch v := value.(type) {
		case map[string]any:
			if own, ok := v["id"].(string); ok {
				path += "(" + own + ")"
			}
			for _, key := range slices.Sorted(maps.Keys(v)) {
				found(path+"."+key, key)
				walk(path+"."+key, v[key])
			}
		case []any:
			for _, inner := range v {
				walk(path, inner)
			}
		case string:
			found(path, v)
		}
	}
	walk("", value)
	return out
}

// books is ds without history and what only sync knows, as text to compare.
func booksText(t *testing.T, ds store.Dataset) string {
	t.Helper()
	ds.AuditEntries = nil
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func firstDifference(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return fmt.Sprintf("line %d:\n%s\n%s", i, strings.Join(x[max(0, i-6):min(len(x), i+3)], "\n"), strings.Join(y[max(0, i-6):min(len(y), i+3)], "\n"))
		}
	}
	return fmt.Sprintf("%d and %d lines", len(x), len(y))
}

// One device removes a record. The other, which has not heard of it, adds and edits everything that can name it.
// After sync nothing says a name that leads nowhere, both have the same books, and these are the books of one
// device that did the one after the other. An account in which the other device put something stays.
func TestNoNameLeadsNowhereAfterSync(t *testing.T) {
	for _, r := range removals() {
		var all, mentions []naming
		for _, n := range namings() {
			if n.to == r.table {
				all = append(all, n)
				if !n.livesIn {
					mentions = append(mentions, n)
				}
			}
		}
		for _, first := range []string{"remover", "other"} {
			for _, use := range []string{"names it", "names it in old records"} {
				t.Run(fmt.Sprintf("%s, %s, %s first", r.name, use, first), func(t *testing.T) {
					t.Parallel()
					r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
						tryNames(t, ctx, r, mentions, use, first == "remover")
					})
				})
			}
			for _, n := range all {
				if !n.livesIn {
					continue
				}
				t.Run(fmt.Sprintf("%s, %s lives in it, %s first", r.name, n.field, first), func(t *testing.T) {
					t.Parallel()
					r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
						tryNames(t, ctx, r, []naming{n}, "lives in it", first == "remover")
					})
				})
			}
		}
	}
}

func tryNames(t *testing.T, ctx context.Context, r removal, all []naming, use string, removerFirst bool) {
	devs := reviewCluster(t, ctx, "names", seedNames(t, r.table))
	a, b := devs[0], devs[1]
	a.plan(ctx, "test.old", func(tx *kernel.Tx) error {
		if err := putAll(all, "old", stayingID)(tx); err != nil {
			return err
		}
		if use != "names it in old records" || r.alone {
			return nil
		}
		return putAll(all, "was", leavingID)(tx)
	})
	reviewSettleAll(ctx, a, b)
	base, err := a.app.ExportJSON()
	a.must("export", err)

	edit := func(tx *kernel.Tx) error {
		if err := putAll(all, "new", leavingID)(tx); err != nil {
			return err
		}
		if use == "names it" || r.alone {
			return putAll(all, "old", leavingID)(tx)
		}
		if use == "lives in it" {
			return nil
		}
		for i, n := range all {
			if err := n.touch(tx, fmt.Sprintf("was-%02d", i)); err != nil {
				return fmt.Errorf("%s: %w", n.field, err)
			}
		}
		return nil
	}
	a.must("remove", r.remove(ctx, a.host))
	b.plan(ctx, "test.names", edit)
	order := []*reviewDevice{a, b}
	if !removerFirst {
		order = []*reviewDevice{b, a}
	}
	asked := false
	for i := range 4 {
		d := order[i%2]
		if d.sync(ctx) == settings.SyncConflict {
			asked = true
			d.must("combine", d.combine(ctx))
		}
		if i != 1 || hasRecord(t, d.data(), r.table, leavingID) {
			continue
		}
		// The second device has heard of both, and does not wait for the first to put its books in order.
		if left := places(t, d.data(), leavingID, slices.Concat(r.keeps, hidden(d.data(), r.table, leavingID))); len(left) > 0 {
			t.Errorf("names that lead nowhere on the second device:\n%s", strings.Join(left, "\n"))
		}
	}
	reviewSettleAll(ctx, a, b)
	assertReviewSame(t, a, b)

	got := a.data()
	here := hasRecord(t, got, r.table, leavingID)
	if use == "lives in it" {
		if !here {
			t.Error("the account that the other device used is gone")
		}
		if !slices.ContainsFunc(places(t, got, leavingID, nil), func(path string) bool { return strings.Contains(path, "(new-00)") }) {
			t.Error("what the other device put into the account is gone")
		}
		return
	}
	if here {
		if !asked || use == "names it" {
			t.Fatal("the record that was removed is back")
		}
		return
	}
	if hidden(got, r.table, leavingID) != nil {
		assertNowhere(t, ctx, "a", a, r.table, leavingID)
		assertNowhere(t, ctx, "b", b, r.table, leavingID)
	}
	if left := places(t, got, leavingID, slices.Concat(r.keeps, hidden(got, r.table, leavingID))); len(left) > 0 {
		t.Errorf("names that lead nowhere:\n%s", strings.Join(left, "\n"))
	}
	if r.alone || use != "names it" {
		return
	}
	one := wrapReviewDevice(t, bootR2Device(t, ctx, newR2ServerWay(t, false), "one", r2BootOpts{setPasscode: true}))
	one.must("import", one.app.ImportJSON(base))
	one.plan(ctx, "test.names", edit)
	one.must("remove", r.remove(ctx, one.host))
	if want, have := booksText(t, one.data()), booksText(t, got); want != have {
		t.Errorf("not the books of one device: %s", firstDifference(want, have))
	}
}

// hidden returns the places of a bill or a budget that the months which are over still count: the record itself, marked as
// removed, and the payments of the bill. It has none when the record is not in the books at all.
func hidden(ds store.Dataset, table, id string) []string {
	switch {
	case table == "budgets" && slices.ContainsFunc(ds.Budgets, func(v domain.Budget) bool { return v.ID == id && !v.EndedOn.IsZero() }):
		return []string{".budgets(" + id + ")"}
	case table == "recurring" && slices.ContainsFunc(ds.Recurring, func(v domain.Recurring) bool { return v.ID == id && !v.RemovedOn.IsZero() }):
		return []string{".recurring(" + id + ")", ".recurringId"}
	}
	return nil
}

// assertNowhere fails when somebody can still find a bill or a budget that is only marked as removed.
func assertNowhere(t *testing.T, ctx context.Context, name string, d *reviewDevice, table, id string) {
	t.Helper()
	found, err := d.host.Search.Names(ctx)
	d.must("search", err)
	if text := fmt.Sprintf("%+v", found); strings.Contains(text, id) {
		t.Errorf("%s: the search still has what was removed from %s: %s", name, table, text)
	}
	bills, err := d.host.Recurring.Page(ctx, recurring.View{})
	d.must("bills", err)
	budgetPage, err := d.host.Budgets.Page(ctx, budgets.View{})
	d.must("budgets", err)
	for where, page := range map[string]any{"Bills": bills, "Budgets": budgetPage} {
		if raw, err := json.Marshal(page); err != nil || strings.Contains(string(raw), id) {
			t.Errorf("%s: %s still has what was removed from %s (%v)", name, where, table, err)
		}
	}
}

// hasRecord reports whether ds has a record that nobody removed.
func hasRecord(t *testing.T, ds store.Dataset, table, id string) bool {
	t.Helper()
	switch table {
	case "members":
		return slices.ContainsFunc(ds.Members, func(v domain.Member) bool { return v.ID == id })
	case "categories":
		return slices.ContainsFunc(ds.Categories, func(v domain.Category) bool { return v.ID == id })
	case "accounts":
		return reviewHasAccount(ds, id)
	case "goals":
		return slices.ContainsFunc(ds.Goals, func(v domain.Goal) bool { return v.ID == id })
	case "budgets":
		return slices.ContainsFunc(ds.Budgets, func(v domain.Budget) bool { return v.ID == id && v.EndedOn.IsZero() })
	case "recurring":
		return slices.ContainsFunc(ds.Recurring, func(v domain.Recurring) bool { return v.ID == id && v.RemovedOn.IsZero() })
	case "events":
		return slices.ContainsFunc(ds.Events, func(v domain.Event) bool { return v.ID == id })
	case "institutions":
		return slices.ContainsFunc(ds.Institutions, func(v domain.Institution) bool { return v.ID == id })
	case "artifacts":
		return slices.ContainsFunc(ds.Artifacts, func(v domain.Artifact) bool { return v.ID == id })
	case "transactions":
		return reviewHasTx(ds, id)
	case "tasks":
		return slices.ContainsFunc(ds.Tasks, func(v domain.Task) bool { return v.ID == id })
	}
	t.Fatalf("no table %q", table)
	return false
}
