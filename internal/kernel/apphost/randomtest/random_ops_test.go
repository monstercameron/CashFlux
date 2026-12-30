// SPDX-License-Identifier: MIT

package randomtest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	rulespkg "github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

type opKind string

const (
	// Accounts
	opAccountAdd         opKind = "accounts.Add"
	opAccountEdit        opKind = "accounts.Edit"
	opAccountSetBalance  opKind = "accounts.SetBalance"
	opAccountSetArchived opKind = "accounts.SetArchived"
	opAccountRemove      opKind = "accounts.Remove"
	opAccountConfirm     opKind = "accounts.ConfirmBalances"
	opAccountTransfer    opKind = "accounts.Transfer"
	opAccountSetCleared  opKind = "accounts.SetCleared"
	opAccountReconcile   opKind = "accounts.FinishReconciliation"
	opAccountAddGroup    opKind = "accounts.AddGroup"

	// Transactions
	opTxnAdd          opKind = "transactions.Add"
	opTxnAddLine      opKind = "transactions.AddLine"
	opTxnEdit         opKind = "transactions.Edit"
	opTxnRemove       opKind = "transactions.Remove"
	opTxnCategorize   opKind = "transactions.Categorize"
	opTxnAccept       opKind = "transactions.Accept"
	opTxnSnooze       opKind = "transactions.Snooze"
	opTxnSplit        opKind = "transactions.Split"
	opTxnMoneyBack    opKind = "transactions.SetMoneyBack"
	opTxnChange       opKind = "transactions.Change"
	opTxnMakeTransfer opKind = "transactions.MakeTransfer"
	opTxnEndTransfer  opKind = "transactions.EndTransfer"
	opTxnSetLeftOut   opKind = "transactions.SetLeftOut"
	opTxnLinkRefund   opKind = "transactions.LinkRefund"
	opTxnGroup        opKind = "transactions.Group"

	// Categories
	opCatAdd    opKind = "categories.Add"
	opCatEdit   opKind = "categories.Edit"
	opCatMerge  opKind = "categories.Merge"
	opCatRemove opKind = "categories.Remove"

	// Budgets
	opBudgetAdd     opKind = "budgets.Add"
	opBudgetEdit    opKind = "budgets.Edit"
	opBudgetRaise   opKind = "budgets.Raise"
	opBudgetRelease opKind = "budgets.Release"
	opBudgetCover   opKind = "budgets.Cover"
	opBudgetMethod  opKind = "budgets.SetMethod"
	opBudgetRemove  opKind = "budgets.Remove"

	// Goals
	opGoalAdd         opKind = "goals.Add"
	opGoalEdit        opKind = "goals.Edit"
	opGoalSetAside    opKind = "goals.SetAside"
	opGoalTakeOut     opKind = "goals.TakeOut"
	opGoalProposalAll opKind = "goals.SetAsideAll"
	opGoalPause       opKind = "goals.Pause"
	opGoalResume      opKind = "goals.Resume"
	opGoalFinish      opKind = "goals.Finish"
	opGoalReopen      opKind = "goals.Reopen"
	opGoalRemove      opKind = "goals.Remove"

	// Recurring
	opRecAdd      opKind = "recurring.Add"
	opRecEdit     opKind = "recurring.Edit"
	opRecPay      opKind = "recurring.Pay"
	opRecMarkPaid opKind = "recurring.MarkPaid"
	opRecSkip     opKind = "recurring.Skip"
	opRecPause    opKind = "recurring.Pause"
	opRecSetKeep  opKind = "recurring.SetKeep"
	opRecPostDue  opKind = "recurring.PostDue"
	opRecRemove   opKind = "recurring.Remove"

	// Allocation
	opAllocShare    opKind = "allocation.Share"
	opAllocResolve  opKind = "allocation.ResolveWaiting"
	opAllocLeaveOut opKind = "allocation.LeaveOut"

	// Debt & Loans
	opDebtSetPlan   opKind = "debt.SetPlan"
	opDebtSetInPlan opKind = "debt.SetInPlan"
	opLoanSetTerms  opKind = "loans.SetTerms"

	// Household
	opHHAddPerson    opKind = "household.AddPerson"
	opHHEditPerson   opKind = "household.EditPerson"
	opHHRemovePerson opKind = "household.RemovePerson"
	opHHSplitCost    opKind = "household.Split"
	opHHPayDebt      opKind = "household.Pay"
	opHHRemoveEntry  opKind = "household.RemoveEntry"

	// Tasks & Events
	opTaskAdd      opKind = "tasks.Add"
	opTaskComplete opKind = "tasks.Complete"
	opTaskReopen   opKind = "tasks.Reopen"
	opTaskRemove   opKind = "tasks.Remove"
	opEventAdd     opKind = "events.Add"
	opEventChoose  opKind = "events.Choose"
	opEventRemove  opKind = "events.Remove"

	// Rules & Workflows
	opRuleAdd        opKind = "rules.Add"
	opRuleFilePast   opKind = "rules.FilePast"
	opRuleRemove     opKind = "rules.Remove"
	opWorkflowAdd    opKind = "workflows.Add"
	opWorkflowRun    opKind = "workflows.Run"
	opWorkflowRunDue opKind = "workflows.RunDue"
	opWorkflowRemove opKind = "workflows.Remove"

	// Investments
	opInvAddHolding   opKind = "investments.Add"
	opInvBuy          opKind = "investments.Buy"
	opInvSell         opKind = "investments.Sell"
	opInvSetPrice     opKind = "investments.SetPrices"
	opInvRecordIncome opKind = "investments.RecordIncome"

	// Duplicates
	opDupKeepApart opKind = "duplicates.KeepApart"
	opDupMerge     opKind = "duplicates.Merge"

	// Documents (CSV & receipt import)
	opDocReadCSV     opKind = "documents.ReadCSV"
	opDocReadReceipt opKind = "documents.ReadReceipt"
	opDocEdit        opKind = "documents.Edit"
	opDocAdd         opKind = "documents.Add"
	opDocTakeBack    opKind = "documents.TakeBack"

	// Assistant writes
	opAssistantAsk     opKind = "assistant.Ask"
	opAssistantSend    opKind = "assistant.Send"
	opAssistantApprove opKind = "assistant.Approve"

	// Settings, Setup, Planning, Reports, Dashboard
	opSetRate         opKind = "settings.SetRate"
	opRemoveRate      opKind = "settings.RemoveRate"
	opSetBaseCurrency opKind = "settings.SetBase"
	opSetWeekStart    opKind = "settings.SetWeekStart"
	opSetupSkip       opKind = "setup.Skip"
	opPlanAddPlan     opKind = "planning.AddPlan"
	opReportsSaveView opKind = "reports.SaveView"
	opDashboardVisit  opKind = "dashboard.Visit"

	// Meta: Undo, Reverse, Clock changes (including month/year ends & step-back), Viewer refusal
	opUndo        opKind = "kernel.Undo"
	opReverse     opKind = "kernel.Reverse"
	opClockChange opKind = "clock.Set"
)

// allOpKinds enumerates every command op in the whole-kernel random suite so sweeps can report
// exact acceptance vs refusal counts for all of them.
var allOpKinds = []opKind{
	opAccountAdd, opAccountEdit, opAccountSetBalance, opAccountSetArchived, opAccountRemove,
	opAccountConfirm, opAccountTransfer, opAccountSetCleared, opAccountReconcile, opAccountAddGroup,
	opTxnAdd, opTxnAddLine, opTxnEdit, opTxnRemove, opTxnCategorize, opTxnAccept, opTxnSnooze,
	opTxnSplit, opTxnMakeTransfer, opTxnEndTransfer, opTxnSetLeftOut, opTxnLinkRefund, opTxnGroup,
	opTxnMoneyBack, opTxnChange,
	opCatAdd, opCatEdit, opCatMerge, opCatRemove,
	opBudgetAdd, opBudgetEdit, opBudgetRaise, opBudgetRelease, opBudgetCover, opBudgetMethod, opBudgetRemove,
	opGoalAdd, opGoalEdit, opGoalSetAside, opGoalTakeOut, opGoalProposalAll, opGoalPause, opGoalResume,
	opGoalFinish, opGoalReopen, opGoalRemove,
	opRecAdd, opRecEdit, opRecPay, opRecMarkPaid, opRecSkip, opRecPause, opRecSetKeep, opRecPostDue, opRecRemove,
	opAllocShare, opAllocResolve, opAllocLeaveOut,
	opDebtSetPlan, opDebtSetInPlan, opLoanSetTerms,
	opHHAddPerson, opHHEditPerson, opHHRemovePerson, opHHSplitCost, opHHPayDebt, opHHRemoveEntry,
	opTaskAdd, opTaskComplete, opTaskReopen, opTaskRemove,
	opEventAdd, opEventChoose, opEventRemove,
	opRuleAdd, opRuleFilePast, opRuleRemove,
	opWorkflowAdd, opWorkflowRun, opWorkflowRunDue, opWorkflowRemove,
	opInvAddHolding, opInvBuy, opInvSell, opInvSetPrice, opInvRecordIncome,
	opDupKeepApart, opDupMerge,
	opDocReadCSV, opDocReadReceipt, opDocEdit, opDocAdd, opDocTakeBack,
	opAssistantAsk, opAssistantSend, opAssistantApprove,
	opSetRate, opRemoveRate, opSetBaseCurrency, opSetWeekStart,
	opSetupSkip, opPlanAddPlan, opReportsSaveView, opDashboardVisit,
	opUndo, opReverse, opClockChange,
}

// randomOp is a fully self-contained, replayable, printable operation.
// Commands that take a stamp look up the current stamp at execution time unless stale=true.
type randomOp struct {
	kind     opKind
	id       string
	id2      string
	id3      string
	name     string
	currency string
	cur2     string
	amount   int64
	amount2  int64
	fee      int64
	day      time.Time
	flag     bool
	flag2    bool
	intVal   int
	strVal   string
	stale    bool // pass an intentionally stale stamp to test conflict refusal
	asViewer bool // run as RoleViewer to test forbidden refusal + zero storage change
	invalid  bool // inject invalid input to test validation refusal + zero storage change
}

func (o randomOp) String() string {
	var parts []string
	if o.asViewer {
		parts = append(parts, "VIEWER")
	}
	if o.stale {
		parts = append(parts, "STALE")
	}
	if o.invalid {
		parts = append(parts, "INVALID")
	}
	if o.id != "" {
		parts = append(parts, "id="+o.id)
	}
	if o.id2 != "" {
		parts = append(parts, "id2="+o.id2)
	}
	if o.id3 != "" {
		parts = append(parts, "id3="+o.id3)
	}
	if o.name != "" {
		parts = append(parts, fmt.Sprintf("name=%q", o.name))
	}
	if o.amount != 0 || o.currency != "" {
		parts = append(parts, fmt.Sprintf("amt=%d %s", o.amount, o.currency))
	}
	if o.amount2 != 0 || o.cur2 != "" {
		parts = append(parts, fmt.Sprintf("amt2=%d %s", o.amount2, o.cur2))
	}
	if o.fee != 0 {
		parts = append(parts, fmt.Sprintf("fee=%d", o.fee))
	}
	if !o.day.IsZero() {
		parts = append(parts, "day="+o.day.Format(time.DateOnly))
	}
	if o.strVal != "" {
		parts = append(parts, fmt.Sprintf("val=%q", o.strVal))
	}
	if o.intVal != 0 {
		parts = append(parts, fmt.Sprintf("n=%d", o.intVal))
	}
	if o.flag {
		parts = append(parts, "flag=true")
	}
	if o.flag2 {
		parts = append(parts, "flag2=true")
	}
	return fmt.Sprintf("%s(%s)", o.kind, strings.Join(parts, ", "))
}

var testCurrencies = []struct {
	code      string
	rateToUSD string // worth of 1 unit in USD
	decimals  int
}{
	{"USD", "1", 2},
	{"EUR", "1.0837", 2},
	{"GBP", "1.2715", 2},
	{"JPY", "0.0067", 0}, // 0-decimal currency!
	{"CAD", "0.735", 2},
	{"AUD", "0.655", 2},
	{"CHF", "1.12", 2}, // sometimes left without a rate
	{"CNY", "0.138", 2},
	{"INR", "0.012", 2},
	{"MXN", "0.058", 2},
}

func rateWorthToUSD(code string) string {
	for _, c := range testCurrencies {
		if c.code == code {
			return c.rateToUSD
		}
	}
	return "1.05"
}

func randomAmountFor(rng *rand.Rand, code string, maxMajor int64) int64 {
	if maxMajor < 2 {
		maxMajor = 2
	}
	major := int64(1 + rng.IntN(int(maxMajor)))
	switch code {
	case "JPY":
		return clampMinor(major * 100)
	default:
		return clampMinor(major*100 + int64(rng.IntN(100)))
	}
}

type undoRecord struct {
	receipt      kernel.Receipt
	beforeDump   storageSnapshot
	commandLabel string
}

type execState struct {
	app                *appstate.App
	host               *apphost.Host
	device             *household.Memory
	ai                 *randomAIService
	now                time.Time
	forceView          bool
	undoStack          []undoRecord
	lastEntry          string
	nextSeq            int
	viewerID           string
	ownerID            string
	workflowMarksDirty bool
}

func formatPlainAmount(minor int64, cur string) string {
	neg := minor < 0
	abs := minor
	if neg {
		abs = -abs
	}
	prefix := ""
	if neg {
		prefix = "-"
	}
	if cur == "JPY" {
		return fmt.Sprintf("%s%d", prefix, abs)
	}
	return fmt.Sprintf("%s%d.%02d", prefix, abs/100, abs%100)
}

func (s *execState) clockNow() time.Time { return s.now }

func (s *execState) today() time.Time {
	return time.Date(s.now.Year(), s.now.Month(), s.now.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *execState) withViewer(asViewer bool, fn func() error) error {
	if !asViewer {
		return fn()
	}
	// Prefer using a real viewer member via Household.Use when one exists; also enforce
	// active role fallback so viewer refusal is exercised even on empty households.
	if s.viewerID != "" && s.ownerID != "" {
		if err := s.host.Household.Use(context.Background(), s.viewerID, ""); err == nil {
			defer func() { _ = s.host.Household.Use(context.Background(), s.ownerID, "") }()
			return fn()
		}
	}
	s.forceView = true
	defer func() { s.forceView = false }()
	return fn()
}

type execOutcome struct {
	receipt       kernel.Receipt
	err           error
	expect        moneyExpectation
	fromAcct      string
	toAcct        string
	explicitFee   int64
	wasUndo       bool
	undoneBefore  storageSnapshot
	undoneLabel   string
	undoneCommand string
	skip          bool // e.g., opUndo when stack is empty during shrunk replay
}

// execOp runs one replayable randomOp against the host and returns its outcome + money expectation.
func (s *execState) execOp(ctx context.Context, op randomOp) execOutcome {
	// Clock changes are non-kernel meta steps.
	if op.kind == opClockChange {
		s.now = op.day
		return execOutcome{expect: moneyNone}
	}

	// Undo / Reverse meta steps.
	if op.kind == opUndo {
		if len(s.undoStack) == 0 {
			return execOutcome{skip: true, expect: moneyNone}
		}
		top := s.undoStack[len(s.undoStack)-1]
		var rec kernel.Receipt
		var err error
		_ = s.withViewer(op.asViewer, func() error {
			rec, err = s.host.Kernel.Undo(ctx, top.receipt)
			return err
		})
		out := execOutcome{
			receipt:       rec,
			err:           err,
			expect:        moneyDeclared,
			wasUndo:       true,
			undoneBefore:  top.beforeDump,
			undoneLabel:   top.commandLabel,
			undoneCommand: top.receipt.Command,
		}
		if err == nil {
			s.undoStack = s.undoStack[:len(s.undoStack)-1]
		}
		return out
	}

	if op.kind == opReverse {
		entryID := s.lastEntry
		if entryID == "" {
			return execOutcome{skip: true, expect: moneyNone}
		}
		var rec kernel.Receipt
		var err error
		agree := func(*kernel.Tx, kernel.Reversal) error { return nil }
		_ = s.withViewer(op.asViewer, func() error {
			rec, err = s.host.Kernel.Reverse(ctx, entryID, agree)
			return err
		})
		if err == nil {
			// Reverse invalidates the simple undo stack for earlier entries.
			s.undoStack = nil
		}
		return execOutcome{receipt: rec, err: err, expect: moneyDeclared}
	}

	var out execOutcome
	out.expect = moneyNone

	_ = s.withViewer(op.asViewer, func() error {
		switch op.kind {
		// ---------------- ACCOUNTS ----------------
		case opAccountAdd:
			out.expect = moneyDeclared
			cur := op.currency
			amt := op.amount
			if op.invalid {
				cur = "ZZZ"
			}
			aType := domain.AccountType(op.strVal)
			if aType == "" {
				aType = domain.TypeChecking
			}
			isDebt := aType == domain.TypeCreditCard || aType == domain.TypeLoan || aType == domain.TypeMortgage
			draft := accounts.Draft{
				ID: op.id,
				Details: accountedit.Details{
					Name:         op.name,
					Type:         aType,
					OwnerID:      cmp.Or(op.id2, domain.GroupOwnerID),
					Currency:     cur,
					CountsAsDebt: isDebt,
				},
				Start: &accounts.Start{
					Amount: money.New(randomAbs64(amt), cur),
					Owed:   isDebt && op.flag,
				},
			}
			if isDebt {
				apr := 7.5
				draft.APR = &apr
				draft.DueDay = 15
				draft.MinPayment = money.New(max(randomAbs64(amt)/20, 100), cur)
				if aType == domain.TypeCreditCard {
					draft.CreditLimit = money.New(max(randomAbs64(amt)*2, 50000), cur)
				}
			}
			out.receipt, out.err = s.host.Accounts.Add(ctx, draft)

		case opAccountEdit:
			out.expect = moneyDeclared
			form, err := s.host.Accounts.Form(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			edit := form.Edit
			if op.stale {
				edit.Stamp = kernel.Stamp("stale-stamp")
			}
			switch op.intVal {
			case 1: // edit opening balance (reopens closed reconciliations!)
				start := form.Opened
				start.Amount = money.New(op.amount, edit.Currency)
				edit.Start = &start
			case 2: // edit account kind (reopens closed reconciliations!)
				if op.strVal != "" {
					nextType := domain.AccountType(op.strVal)
					edit.Type = nextType
					edit.CountsAsDebt = nextType == domain.TypeCreditCard || nextType == domain.TypeLoan || nextType == domain.TypeMortgage
				}
			case 3: // edit account currency (reopens closed reconciliations!)
				if op.currency != "" {
					edit.Currency = op.currency
				}
			default:
				if op.name != "" {
					edit.Name = op.name
				}
				edit.Notes = op.strVal
				if op.flag {
					edit.ExcludeNetWorth = !edit.ExcludeNetWorth
				}
			}
			if op.invalid {
				edit.Name = ""
			}
			out.receipt, out.err = s.host.Accounts.Edit(ctx, edit)

		case opAccountSetBalance:
			out.expect = moneyDeclared
			cur := op.currency
			day := op.day
			if op.invalid {
				day = s.today().AddDate(0, 0, 10) // future day must be refused
			}
			out.receipt, out.err = s.host.Accounts.SetBalance(ctx, op.id, accounts.BalanceUpdate{
				EntryID:     op.id2,
				Target:      money.New(op.amount, cur),
				Owed:        op.flag,
				Day:         day,
				Description: corrected,
			})

		case opAccountSetArchived:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Accounts.SetArchived(ctx, op.id, op.flag)

		case opAccountRemove:
			out.expect = moneyDeclared
			out.receipt, out.err = s.host.Accounts.Remove(ctx, op.id)

		case opAccountConfirm:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Accounts.ConfirmBalances(ctx, op.id)

		case opAccountTransfer:
			amt := op.amount
			if op.invalid {
				amt = -500
			}
			tr := accounts.Transfer{
				ID:            op.id,
				FromAccountID: op.id2,
				ToAccountID:   op.id3,
				Amount:        money.New(amt, op.currency),
				Day:           op.day,
				Description:   op.name,
			}
			if op.fee > 0 {
				f := money.New(op.fee, op.currency)
				tr.Fee = &f
			}
			if op.currency == op.cur2 {
				out.expect = moneySameCurrencyTransfer
				out.fromAcct, out.toAcct, out.explicitFee = op.id2, op.id3, op.fee
			} else {
				out.expect = moneyCrossCurrencyTransfer
				out.fromAcct, out.toAcct, out.explicitFee = op.id2, op.id3, op.fee
				if op.amount2 > 0 {
					recv := money.New(op.amount2, op.cur2)
					tr.Received = &recv
				}
			}
			res, err := s.host.Accounts.Transfer(ctx, tr)
			out.receipt, out.err = res.Receipt, err

		case opAccountSetCleared:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Accounts.SetCleared(ctx, op.id, op.flag, op.id2)

		case opAccountReconcile:
			out.expect = moneyDeclared
			bal, err := s.host.Accounts.Balance(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			balNow := bal.Now
			stmt := accounts.Statement{
				Day:     s.today(),
				Balance: &balNow,
			}
			rec, err := s.host.Accounts.Reconciliation(ctx, op.id, &stmt)
			if err != nil {
				out.err = err
				return err
			}
			var finish accounts.Finish
			finish.Statement = stmt
			if !rec.Difference.IsZero() {
				d := rec.Difference
				finish.Accepted = &d
			}
			res, err := s.host.Accounts.FinishReconciliation(ctx, op.id, finish)
			out.receipt, out.err = res.Receipt, err

		case opAccountAddGroup:
			out.expect = moneyNone
			var acctIDs []string
			if op.id2 != "" {
				acctIDs = []string{op.id2}
			}
			out.receipt, out.err = s.host.Accounts.AddGroup(ctx, accounts.GroupDraft{
				ID:         op.id,
				Name:       op.name,
				AccountIDs: acctIDs,
			})

		// ---------------- TRANSACTIONS ----------------
		case opTxnAdd:
			out.expect = moneyDeclared
			amtVal := op.amount
			if op.invalid {
				amtVal = 0
			}
			amt := money.New(amtVal, op.currency)
			draft := transactions.Draft{
				ID:         op.id,
				Amount:     &amt,
				ComesIn:    op.flag,
				MoneyBack:  op.flag && op.intVal == 1,
				Payee:      op.name,
				CategoryID: op.id3,
				AccountID:  op.id2,
				Day:        op.day,
				Cleared:    op.flag2,
			}
			if op.strVal != "" {
				draft.MemberIDs = []string{op.strVal}
			}
			out.receipt, out.err = s.host.Transactions.Add(ctx, draft)

		case opTxnAddLine:
			out.expect = moneyDeclared
			line := op.strVal
			if op.invalid {
				line = "no money here"
			}
			out.receipt, out.err = s.host.Transactions.AddLine(ctx, op.id, line, op.flag)

		case opTxnEdit:
			out.expect = moneyDeclared
			form, err := s.host.Transactions.Form(ctx, op.id, transactions.Seed{})
			if err != nil {
				out.err = err
				return err
			}
			edit := form.Edit
			if op.stale {
				edit.Stamp = kernel.Stamp("stale-stamp")
			}
			switch op.intVal {
			case 1: // note only (and optionally toggle Cleared — exercises transfer cleared rule!)
				edit.Note = op.strVal
				if op.flag {
					edit.Cleared = !edit.Cleared
				}
			case 2: // flip direction (ComesIn) — exercises split income->expense direction rule!
				edit.ComesIn = !edit.ComesIn
				if op.id2 != "" && !form.Split && !form.Transfer {
					edit.CategoryID = op.id2
				}
			case 3: // toggle MoneyBack
				edit.MoneyBack = !edit.MoneyBack
			case 4: // change CategoryID (including trying income/spending categories on any txn)
				edit.CategoryID = op.id2
			default:
				if op.amount > 0 && edit.Amount != nil {
					amt := money.New(op.amount, edit.Amount.Currency)
					edit.Amount = &amt
					if form.TwoCurrency && op.amount2 > 0 && edit.Received != nil {
						recv := money.New(op.amount2, edit.Received.Currency)
						edit.Received = &recv
					}
				}
				if !op.day.IsZero() {
					edit.Day = op.day
				}
				if op.name != "" {
					edit.Payee = op.name
				}
				if op.strVal != "" {
					edit.Note = op.strVal
				}
			}
			if op.invalid && edit.Amount != nil {
				zero := money.New(0, edit.Amount.Currency)
				edit.Amount = &zero
			}
			out.receipt, out.err = s.host.Transactions.Edit(ctx, edit)

		case opTxnRemove:
			out.expect = moneyDeclared
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil {
				out.err = err
				return err
			}
			if len(refs) == 0 {
				out.err = kernel.ErrNotFound
				return out.err
			}
			if op.stale {
				refs[0].Stamp = kernel.Stamp("stale-stamp")
			}
			out.receipt, out.err = s.host.Transactions.Remove(ctx, refs)

		case opTxnCategorize:
			out.expect = moneyNone
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			out.receipt, out.err = s.host.Transactions.Categorize(ctx, transactions.Categorized{
				Transactions: refs,
				CategoryID:   op.id2,
			})

		case opTxnAccept:
			out.expect = moneyNone
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			out.receipt, out.err = s.host.Transactions.Accept(ctx, refs)

		case opTxnSnooze:
			out.expect = moneyNone
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			out.receipt, out.err = s.host.Transactions.Snooze(ctx, refs)

		case opTxnSplit:
			out.expect = moneyNone
			form, err := s.host.Transactions.SplitForm(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			if op.intVal == 1 && !op.invalid {
				// Unsplit back to a single transaction.
				out.receipt, out.err = s.host.Transactions.Split(ctx, transactions.Split{Ref: form.Ref})
				return out.err
			}
			total := form.Amount.Amount
			if total < 2 {
				out.err = kernel.ErrInvalid
				return out.err
			}
			part1 := total / 2
			part2 := total - part1
			if op.invalid {
				part2 += 1 // deliberately unbalanced split must be refused
			}
			a1 := money.New(part1, form.Amount.Currency)
			a2 := money.New(part2, form.Amount.Currency)
			split := transactions.Split{
				Ref: form.Ref,
				Lines: []transactions.SplitLine{
					{ID: "l1", CategoryID: op.id2, Amount: &a1},
					{ID: "l2", CategoryID: op.id3, Amount: &a2},
				},
			}
			if op.flag && !op.invalid {
				s1, s2 := 4000, 6000
				split.ByShare = true
				split.Lines = []transactions.SplitLine{
					{ID: "l1", CategoryID: op.id2, Share: &s1},
					{ID: "l2", CategoryID: op.id3, Share: &s2},
				}
			}
			out.receipt, out.err = s.host.Transactions.Split(ctx, split)

		case opTxnMakeTransfer:
			out.expect = moneyDeclared
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			pairing := transactions.Pairing{
				Transaction: refs[0],
			}
			if op.flag && op.id2 != "" {
				// Pair two existing transactions into one transfer.
				otherRefs, err := s.host.Transactions.Refs(ctx, []string{op.id2})
				if err != nil || len(otherRefs) == 0 {
					out.err = cmp.Or(err, kernel.ErrNotFound)
					return out.err
				}
				pairing.Other = &otherRefs[0]
			} else {
				pairing.NewID = op.id2
				pairing.AccountID = op.id3
				if op.amount2 > 0 && op.cur2 != "" {
					r := money.New(op.amount2, op.cur2)
					pairing.Received = &r
				}
			}
			out.receipt, out.err = s.host.Transactions.MakeTransfer(ctx, pairing)

		case opTxnEndTransfer:
			out.expect = moneyDeclared
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			out.receipt, out.err = s.host.Transactions.EndTransfer(ctx, refs[0])

		case opTxnSetLeftOut:
			out.expect = moneyNone
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			out.receipt, out.err = s.host.Transactions.SetLeftOut(ctx, refs[0], op.flag)

		case opTxnMoneyBack:
			out.expect = moneyNone
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			out.receipt, out.err = s.host.Transactions.SetMoneyBack(ctx, refs[0], op.flag)

		case opTxnChange:
			out.expect = moneyNone
			ids := []string{op.id}
			if op.id3 != "" && op.id3 != op.id {
				ids = append(ids, op.id3)
			}
			refs, err := s.host.Transactions.Refs(ctx, ids)
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			ch := transactions.Change{Transactions: refs}
			switch op.intVal {
			case 1:
				mb := op.flag
				ch.MoneyBack = &mb
			case 2:
				cl := op.flag
				ch.Cleared = &cl
			case 3:
				lo := op.flag
				ch.LeftOut = &lo
				if op.strVal != "" {
					ch.AddTags = []string{op.strVal}
				}
			case 4:
				mb, cl := op.flag, op.flag2
				ch.CategoryID = &op.id2
				ch.MoneyBack = &mb
				ch.Cleared = &cl
			default:
				ch.CategoryID = &op.id2
			}
			out.receipt, out.err = s.host.Transactions.Change(ctx, ch)

		case opTxnLinkRefund:
			out.expect = moneyNone
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id})
			if err != nil || len(refs) == 0 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			out.receipt, out.err = s.host.Transactions.Link(ctx, transactions.Link{
				Transaction: refs[0],
				Kind:        transactions.LinkRefund,
				RecordID:    op.id2,
			})

		case opTxnGroup:
			out.expect = moneyNone
			refs, err := s.host.Transactions.Refs(ctx, []string{op.id2, op.id3})
			if err != nil || len(refs) < 2 {
				out.err = cmp.Or(err, kernel.ErrNotFound)
				return out.err
			}
			out.receipt, out.err = s.host.Transactions.Group(ctx, op.id, refs)

		// ---------------- CATEGORIES ----------------
		case opCatAdd:
			out.expect = moneyNone
			kind := categories.Spending
			if op.flag {
				kind = categories.Income
			}
			name := op.name
			if op.invalid {
				name = ""
			}
			out.receipt, out.err = s.host.Categories.Add(ctx, categories.Draft{
				ID:       op.id,
				Name:     name,
				Kind:     kind,
				PartOfID: op.id2,
			})

		case opCatEdit:
			out.expect = moneyNone
			form, err := s.host.Categories.Form(ctx, op.id, "")
			if err != nil {
				out.err = err
				return err
			}
			draft := form.Draft
			if op.stale {
				draft.Stamp = kernel.Stamp("stale-stamp")
			}
			draft.Name = op.name
			if op.flag { // from spending to income, or back
				draft.Kind = map[categories.Kind]categories.Kind{categories.Spending: categories.Income, categories.Income: categories.Spending}[draft.Kind]
			}
			out.receipt, out.err = s.host.Categories.Edit(ctx, draft)

		case opCatMerge:
			out.expect = moneyNone
			form, err := s.host.Categories.Form(ctx, op.id, "")
			if err != nil {
				out.err = err
				return err
			}
			res, err := s.host.Categories.Merge(ctx, categories.Merge{
				FromID: op.id,
				Stamp:  form.Draft.Stamp,
				Into:   categories.MergeTarget{ID: op.id2},
			})
			out.receipt, out.err = res.Receipt, err

		case opCatRemove:
			out.expect = moneyNone
			form, err := s.host.Categories.Form(ctx, op.id, "")
			if err != nil {
				out.err = err
				return err
			}
			res, err := s.host.Categories.Remove(ctx, op.id, form.Draft.Stamp)
			out.receipt, out.err = res.Receipt, err

		// ---------------- BUDGETS ----------------
		case opBudgetAdd:
			out.expect = moneyNone
			amt := op.amount
			if op.invalid {
				amt = -100
			}
			period := budgets.Period(op.strVal)
			if period == "" {
				period = budgets.Monthly
			}
			res, err := s.host.Budgets.Add(ctx, budgets.Draft{
				ID:          op.id,
				Name:        op.name,
				OwnerID:     cmp.Or(op.id3, budgets.Shared),
				CategoryIDs: []string{op.id2},
				Period:      period,
				Amount:      money.New(amt, op.currency),
				Day:         op.day,
				CarryOver:   op.flag,
				Saving:      op.flag2,
			})
			out.receipt, out.err = res.Receipt, err

		case opBudgetEdit:
			out.expect = moneyNone
			form, err := s.host.Budgets.Form(ctx, op.id, s.today())
			if err != nil {
				out.err = err
				return err
			}
			edit := budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}
			if op.stale {
				edit.Stamp = kernel.Stamp("stale-stamp")
			}
			if op.amount > 0 {
				edit.Amount = money.New(op.amount, edit.Amount.Currency)
			}
			edit.Day = s.today()
			out.receipt, out.err = s.host.Budgets.Edit(ctx, edit)

		case opBudgetRaise:
			out.expect = moneyNone
			form, err := s.host.Budgets.Form(ctx, op.id, s.today())
			if err != nil {
				out.err = err
				return err
			}
			out.receipt, out.err = s.host.Budgets.Raise(ctx, budgets.Raise{
				ID:      op.id,
				Stamp:   form.Stamp,
				Day:     s.today(),
				Amount:  money.New(op.amount, form.Amount.Currency),
				ForGood: op.flag,
			})

		case opBudgetRelease:
			out.expect = moneyNone
			form, err := s.host.Budgets.Form(ctx, op.id, s.today())
			if err != nil {
				out.err = err
				return err
			}
			out.receipt, out.err = s.host.Budgets.Release(ctx, op.id, form.Stamp, s.today())

		case opBudgetCover:
			out.expect = moneyNone
			offer, err := s.host.Budgets.CoverOffer(ctx, budgets.CoverAsk{Day: s.today()})
			if err != nil {
				out.err = err
				return err
			}
			if len(offer.Moves) == 0 {
				out.skip = true
				return nil
			}
			out.receipt, out.err = s.host.Budgets.Cover(ctx, budgets.Cover{
				Day:   s.today(),
				Moves: offer.Moves,
			})

		case opBudgetMethod:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Budgets.SetMethod(ctx, budgets.Method(op.strVal))

		case opBudgetRemove:
			out.expect = moneyNone
			form, err := s.host.Budgets.Form(ctx, op.id, s.today())
			if err != nil {
				out.err = err
				return err
			}
			out.receipt, out.err = s.host.Budgets.Remove(ctx, op.id, form.Stamp)

		// ---------------- GOALS ----------------
		case opGoalAdd:
			out.expect = moneyNone
			target := money.New(op.amount, op.currency)
			if op.invalid {
				target = money.New(0, op.currency)
			}
			draft := goals.Draft{
				ID:        op.id,
				Name:      op.name,
				Measure:   goals.Money,
				Currency:  op.currency,
				Target:    &target,
				Day:       op.day,
				AccountID: op.id2,
				OwnerID:   cmp.Or(op.id3, goals.Shared),
			}
			if op.flag && !op.invalid {
				g := 400 // 4.00% annual growth
				draft.Growth = &g
			}
			out.receipt, out.err = s.host.Goals.Add(ctx, draft)

		case opGoalEdit:
			out.expect = moneyNone
			det, err := s.host.Goals.Goal(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			edit := goals.Edit{Draft: det.Form.Draft, Stamp: det.Form.Stamp}
			if op.stale {
				edit.Stamp = kernel.Stamp("stale-stamp")
			}
			if op.amount > 0 && edit.Measure == goals.Money {
				t := money.New(op.amount, edit.Currency)
				edit.Target = &t
			}
			out.receipt, out.err = s.host.Goals.Edit(ctx, edit)

		case opGoalSetAside:
			amt := money.New(op.amount, op.currency)
			if op.invalid {
				amt = money.New(-10, op.currency)
			}
			sa := goals.SetAside{
				ID:        op.id,
				GoalID:    op.id2,
				AccountID: op.id3,
				Amount:    &amt,
				FromID:    op.strVal,
				Day:       s.today(),
			}
			if op.strVal != "" {
				// SetAside with FromID books a transfer between accounts!
				out.expect = moneyDeclared
			} else {
				out.expect = moneyNone
			}
			res, err := s.host.Goals.SetAside(ctx, sa)
			out.receipt, out.err = res.Receipt, err

		case opGoalTakeOut:
			out.expect = moneyNone
			amt := money.New(op.amount, op.currency)
			out.receipt, out.err = s.host.Goals.TakeOut(ctx, goals.TakeOut{
				ID:        op.id,
				GoalID:    op.id2,
				AccountID: op.id3,
				Amount:    &amt,
			})

		case opGoalProposalAll:
			out.expect = moneyNone
			prop, err := s.host.Goals.Proposal(ctx, goals.ProposalAsk{ID: op.id})
			if err != nil {
				out.err = err
				return err
			}
			if len(prop.Plan.Parts) == 0 && prop.Plan.RoundUp == nil {
				out.skip = true
				return nil
			}
			out.receipt, out.err = s.host.Goals.SetAsideAll(ctx, prop.Plan)

		case opGoalPause:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Goals.Pause(ctx, op.id, s.today().AddDate(0, 1, 0))

		case opGoalResume:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Goals.Resume(ctx, op.id)

		case opGoalFinish:
			out.expect = moneyNone
			res, err := s.host.Goals.Finish(ctx, op.id)
			out.receipt, out.err = res.Receipt, err

		case opGoalReopen:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Goals.Reopen(ctx, op.id)

		case opGoalRemove:
			out.expect = moneyNone
			res, err := s.host.Goals.Remove(ctx, op.id)
			out.receipt, out.err = res.Receipt, err

		// ---------------- RECURRING ----------------
		case opRecAdd:
			out.expect = moneyNone
			amt := op.amount
			if !op.flag {
				amt = -randomAbs64(amt) // bill
			} else {
				amt = randomAbs64(amt) // income
			}
			if op.invalid {
				amt = 0
			}
			cad := domain.RecurringCadence(op.strVal)
			if cad == "" {
				cad = domain.CadenceMonthly
			}
			out.receipt, out.err = s.host.Recurring.Add(ctx, recurring.Draft{
				ID:          op.id,
				Name:        op.name,
				Amount:      money.New(amt, op.currency),
				Cadence:     cad,
				NextDue:     op.day,
				AccountID:   op.id2,
				CategoryID:  op.id3,
				PostsItself: op.flag2 && op.id2 != "",
			})

		case opRecEdit:
			out.expect = moneyNone
			form, err := s.host.Recurring.Form(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			if op.stale {
				form.Stamp = kernel.Stamp("stale-stamp")
			}
			if op.amount > 0 {
				sign := int64(-1)
				if form.Amount.Amount > 0 {
					sign = 1
				}
				form.Amount = money.New(sign*op.amount, form.Amount.Currency)
			}
			out.receipt, out.err = s.host.Recurring.Edit(ctx, form)

		case opRecPay:
			out.expect = moneyDeclared
			det, err := s.host.Recurring.Item(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			due := det.NextDue
			if due.IsZero() {
				due = s.today()
			}
			res, err := s.host.Recurring.Pay(ctx, recurring.Payment{
				ID:  op.id,
				Due: due,
				On:  s.today(),
			})
			out.receipt, out.err = res.Receipt, err

		case opRecMarkPaid:
			out.expect = moneyNone
			det, err := s.host.Recurring.Item(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			due := det.NextDue
			if due.IsZero() {
				due = s.today()
			}
			out.receipt, out.err = s.host.Recurring.MarkPaid(ctx, "recurring:"+op.id, due)

		case opRecSkip:
			out.expect = moneyNone
			det, err := s.host.Recurring.Item(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			due := det.NextDue
			if due.IsZero() {
				due = s.today()
			}
			out.receipt, out.err = s.host.Recurring.Skip(ctx, op.id, due)

		case opRecPause:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Recurring.Pause(ctx, op.id, op.flag)

		case opRecSetKeep:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Recurring.SetKeep(ctx, money.New(op.amount, op.currency))

		case opRecPostDue:
			out.expect = moneyDeclared
			res, err := s.host.Recurring.PostDue(ctx)
			out.receipt, out.err = res.Receipt, err

		case opRecRemove:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Recurring.Remove(ctx, op.id)

		// ---------------- ALLOCATION ----------------
		case opAllocShare:
			out.expect = moneyNone
			sources, err := s.host.Allocation.Sources(ctx, "")
			if err != nil {
				out.err = err
				return err
			}
			if len(sources) == 0 || sources[0].Free.Amount <= 0 {
				out.skip = true
				return nil
			}
			src := sources[0]
			amt := money.New(max(src.Free.Amount/2, 1), src.Free.Currency)
			ask := allocation.Ask{Amount: &amt, FromAccountID: src.AccountID}
			plan, err := s.host.Allocation.Plan(ctx, ask)
			if err != nil {
				out.err = err
				return err
			}
			if !plan.CanShare && !op.asViewer && !op.stale {
				out.skip = true
				return nil
			}
			stamp := plan.Stamp
			if op.stale {
				stamp = kernel.Stamp("stale-stamp")
			}
			out.receipt, out.err = s.host.Allocation.Share(ctx, allocation.Share{
				ID:    op.id,
				Ask:   ask,
				Stamp: stamp,
			})

		case opAllocResolve:
			out.expect = moneyNone
			plan, err := s.host.Allocation.Plan(ctx, allocation.Ask{})
			if err != nil {
				out.err = err
				return err
			}
			if len(plan.Waiting) == 0 {
				out.skip = true
				return nil
			}
			w := plan.Waiting[0]
			if op.flag {
				out.receipt, out.err = s.host.Allocation.Transferred(ctx, w.ID, w.Stamp)
			} else {
				out.receipt, out.err = s.host.Allocation.Forget(ctx, w.ID, w.Stamp)
			}

		case opAllocLeaveOut:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Allocation.LeaveOut(ctx, op.id, op.flag)

		// ---------------- DEBT & LOANS ----------------
		case opDebtSetPlan:
			out.expect = moneyNone
			page, err := s.host.Debt.Page(ctx, debt.View{})
			if err != nil {
				out.err = err
				return err
			}
			var stamp kernel.Stamp
			if page.Plan != nil {
				stamp = page.Plan.Edit.Stamp
			}
			order := debt.ByRate
			if op.flag {
				order = debt.ByBalance
			}
			amt := op.amount
			if op.invalid {
				amt = -500
			}
			out.receipt, out.err = s.host.Debt.SetPlan(ctx, debt.PlanEdit{
				Extra: money.New(amt, op.currency),
				By:    order,
				Stamp: stamp,
			})

		case opDebtSetInPlan:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Debt.SetInPlan(ctx, op.id, op.flag)

		case opLoanSetTerms:
			out.expect = moneyNone
			form, err := s.host.Loans.Form(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			edit := form.Edit
			if op.stale {
				edit.Stamp = kernel.Stamp("stale-stamp")
			}
			r, err := money.ParseRate("0.065")
			if err == nil {
				edit.Rate = &r
			}
			pmt := money.New(max(op.amount, 100), form.Currency)
			edit.Payment = &pmt
			dueDay := 12
			edit.DueDay = &dueDay
			out.receipt, out.err = s.host.Loans.SetTerms(ctx, edit)

		// ---------------- HOUSEHOLD ----------------
		case opHHAddPerson:
			out.expect = moneyNone
			role := domain.MemberRole(op.strVal)
			if role == "" {
				role = domain.RoleAdmin
			}
			name := op.name
			if op.invalid {
				name = ""
			}
			out.receipt, out.err = s.host.Household.AddPerson(ctx, household.PersonDraft{
				ID:   op.id,
				Name: name,
				Role: role,
			})
			if out.err == nil {
				if role == domain.RoleViewer && s.viewerID == "" {
					s.viewerID = op.id
				}
				if role == domain.RoleOwner && s.ownerID == "" {
					s.ownerID = op.id
				}
			}

		case opHHEditPerson:
			out.expect = moneyNone
			form, err := s.host.Household.PersonForm(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			edit := form.Edit
			if op.stale {
				edit.Stamp = kernel.Stamp("stale-stamp")
			}
			if op.name != "" {
				edit.Name = op.name
			}
			out.receipt, out.err = s.host.Household.EditPerson(ctx, edit)

		case opHHRemovePerson:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Household.RemovePerson(ctx, op.id, op.id2)
			if out.err == nil {
				if s.viewerID == op.id {
					s.viewerID = ""
				}
				if s.ownerID == op.id {
					s.ownerID = ""
				}
			}

		case opHHSplitCost:
			out.expect = moneyNone
			amt := money.New(op.amount, op.currency)
			if op.invalid {
				amt = money.New(0, op.currency)
			}
			out.receipt, out.err = s.host.Household.Split(ctx, household.CostDraft{
				ID:       op.id,
				Amount:   &amt,
				Currency: op.currency,
				PayerID:  op.id2,
				SharedBy: []string{op.id2, op.id3},
				How:      household.Equally,
				Day:      op.day,
				What:     op.name,
			})

		case opHHPayDebt:
			out.expect = moneyNone
			page, err := s.host.Household.Page(ctx, household.View{})
			if err != nil {
				out.err = err
				return err
			}
			if len(page.Payments) == 0 {
				out.skip = true
				return nil
			}
			d := page.Payments[0]
			var partial *money.Money
			if op.flag && d.Amount.Amount > 1 {
				p := money.New(d.Amount.Amount/2, d.Amount.Currency)
				partial = &p
			}
			out.receipt, out.err = s.host.Household.Pay(ctx, household.PaymentDraft{
				DebtID: d.ID,
				Amount: partial,
				Day:    s.today(),
			})

		case opHHRemoveEntry:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Household.RemoveEntry(ctx, op.id)

		// ---------------- TASKS & EVENTS ----------------
		case opTaskAdd:
			out.expect = moneyNone
			title := op.name
			if op.invalid {
				title = ""
			}
			draft := tasks.Draft{
				ID: op.id,
				Fields: tasks.Fields{
					Title:    title,
					Due:      op.day,
					Priority: tasks.Medium,
					MemberID: op.id2,
				},
			}
			if op.flag && !op.day.IsZero() {
				draft.Repeat = tasks.Monthly
			}
			out.receipt, out.err = s.host.Tasks.Add(ctx, draft)

		case opTaskComplete:
			out.expect = moneyNone
			res, err := s.host.Tasks.Complete(ctx, op.id)
			out.receipt, out.err = res.Receipt, err

		case opTaskReopen:
			out.expect = moneyNone
			res, err := s.host.Tasks.Reopen(ctx, op.id)
			out.receipt, out.err = res.Receipt, err

		case opTaskRemove:
			out.expect = moneyNone
			res, err := s.host.Tasks.Remove(ctx, op.id)
			out.receipt, out.err = res.Receipt, err

		case opEventAdd:
			out.expect = moneyNone
			draft := events.Draft{
				ID:       op.id,
				Name:     op.name,
				FirstDay: op.day,
				LastDay:  op.day.AddDate(0, 0, 5),
			}
			if op.amount > 0 {
				p := money.New(op.amount, op.currency)
				draft.Planned = &p
			}
			res, err := s.host.Events.Add(ctx, draft)
			out.receipt, out.err = res.Receipt, err

		case opEventChoose:
			out.expect = moneyNone
			ch, err := s.host.Events.Choosing(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			var take []events.Ref
			for _, p := range ch.Payments {
				if p.Place == events.Proposed {
					take = append(take, p.Ref)
					break
				}
			}
			if len(take) == 0 {
				out.skip = true
				return nil
			}
			res, err := s.host.Events.Choose(ctx, events.Choice{EventID: op.id, Take: take})
			out.receipt, out.err = res.Receipt, err

		case opEventRemove:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Events.Remove(ctx, op.id)

		// ---------------- RULES & WORKFLOWS ----------------
		case opRuleAdd:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Rules.Add(ctx, rules.Draft{
				ID:       op.id,
				Text:     op.name,
				Category: op.id2,
				Tags:     []string{"auto"},
			})

		case opRuleFilePast:
			out.expect = moneyNone
			how := rules.Fill
			if op.flag {
				how = rules.Change
			}
			out.receipt, out.err = s.host.Rules.FilePast(ctx, rules.Past{Since: rules.LastTwelveMonths, How: how})

		case opRuleRemove:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Rules.Remove(ctx, op.id)

		case opWorkflowAdd:
			out.expect = moneyNone
			draft := workflows.Draft{
				ID:   op.id,
				Name: op.name,
				On:   true,
				Start: workflows.Start{
					Kind:     workflows.StartScheduled,
					Every:    workflows.Monthly,
					FirstDay: s.today(),
				},
				Actions: []workflows.Action{
					{Kind: workflows.ActionNotify, Text: "Reminder " + op.name},
				},
			}
			switch op.intVal {
			case 1:
				if op.id2 != "" && op.id3 != "" && op.amount > 0 {
					amt := money.New(op.amount, op.currency)
					draft.Actions = []workflows.Action{
						{Kind: workflows.ActionTransfer, FromAccountID: op.id2, ToAccountID: op.id3, Amount: &amt},
					}
				}
			case 2: // TriggerTxnAdded setting a category (spending or income)
				draft.Start = workflows.Start{Kind: workflow.TriggerTxnAdded}
				draft.Actions = []workflows.Action{
					{Kind: workflow.ActionSetCategory, CategoryID: op.id2},
				}
			case 3: // TriggerTxnAdded applying rules
				draft.Start = workflows.Start{Kind: workflow.TriggerTxnAdded}
				draft.Actions = []workflows.Action{
					{Kind: workflow.ActionApplyRules},
				}
			}
			out.receipt, out.err = s.host.Workflows.Add(ctx, draft)

		case opWorkflowRun:
			out.expect = moneyDeclared
			res, err := s.host.Workflows.Run(ctx, op.id, op.id2)
			out.receipt, out.err = res.Receipt, err

		case opWorkflowRunDue:
			out.expect = moneyDeclared
			res, err := s.host.Workflows.RunDue(ctx)
			out.receipt, out.err = res.Receipt, err

		case opWorkflowRemove:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Workflows.Remove(ctx, op.id)

		// ---------------- INVESTMENTS ----------------
		case opInvAddHolding:
			out.expect = moneyNone
			paid := money.New(op.amount, op.currency)
			price := investments.Price{Units: investments.Decimal(100_00000000), Currency: op.currency}
			out.receipt, out.err = s.host.Investments.Add(ctx, investments.Draft{
				ID:        op.id,
				AccountID: op.id2,
				Details: investments.Details{
					Ticker: op.strVal,
					Name:   op.name,
				},
				Shares: investments.Decimal(10_00000000),
				Paid:   &paid,
				Price:  &price,
				Bought: s.today(),
			})

		case opInvBuy:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Investments.Buy(ctx, investments.Purchase{
				ID:        op.id,
				HoldingID: op.id2,
				Day:       s.today(),
				Shares:    investments.Decimal(2_00000000),
				Paid:      money.New(op.amount, op.currency),
			})

		case opInvSell:
			out.expect = moneyNone
			h, err := s.host.Investments.Holding(ctx, op.id2)
			if err != nil {
				out.err = err
				return err
			}
			if h.Shares <= investments.Decimal(1_00000000) {
				out.skip = true
				return nil
			}
			out.receipt, out.err = s.host.Investments.Sell(ctx, investments.Order{
				ID:        op.id,
				HoldingID: op.id2,
				Day:       s.today(),
				Shares:    investments.Decimal(1_00000000),
				Received:  money.New(op.amount, holdingCurrency(h)),
				Pick:      investments.OldestFirst,
				Stamp:     h.Stamp,
			})

		case opInvSetPrice:
			out.expect = moneyNone
			prices, err := s.host.Investments.Prices(ctx)
			if err != nil {
				out.err = err
				return err
			}
			if len(prices.Rows) == 0 {
				out.skip = true
				return nil
			}
			q := prices.Rows[0]
			out.receipt, out.err = s.host.Investments.SetPrices(ctx, s.today(), investments.NewPrice{
				SecurityID: q.SecurityID,
				Price:      investments.Price{Units: investments.Decimal(max(op.amount, 1) * 1_000000), Currency: q.Currency},
				Shown:      q.Price,
			})

		case opInvRecordIncome:
			out.expect = moneyDeclared
			out.receipt, out.err = s.host.Investments.RecordIncome(ctx, investments.Income{
				ID:          op.id,
				HoldingID:   op.id2,
				Day:         s.today(),
				Amount:      money.New(op.amount, op.currency),
				CategoryID:  op.id3,
				Description: "Dividend " + op.name,
			})

		// ---------------- DUPLICATES ----------------
		case opDupKeepApart:
			out.expect = moneyNone
			page, err := s.host.Duplicates.Page(ctx, duplicates.View{})
			if err != nil {
				out.err = err
				return err
			}
			var grp *duplicates.Group
			if len(page.Likely) > 0 {
				grp = &page.Likely[0]
			} else if len(page.Unclear) > 0 {
				grp = &page.Unclear[0]
			}
			if grp == nil {
				out.skip = true
				return nil
			}
			out.receipt, out.err = s.host.Duplicates.KeepApart(ctx, grp.Entries)

		case opDupMerge:
			out.expect = moneyDeclared
			page, err := s.host.Duplicates.Page(ctx, duplicates.View{})
			if err != nil {
				out.err = err
				return err
			}
			var grp *duplicates.Group
			if len(page.Likely) > 0 {
				grp = &page.Likely[0]
			} else if len(page.Unclear) > 0 {
				grp = &page.Unclear[0]
			}
			if grp == nil {
				out.skip = true
				return nil
			}
			comp, err := s.host.Duplicates.Compare(ctx, grp.ID, nil)
			if err != nil {
				out.err = err
				return err
			}
			ticked := comp.Ticked
			if len(ticked) < 2 && len(comp.Entries) >= 2 {
				ticked = []string{comp.Entries[0].TransactionID, comp.Entries[1].TransactionID}
			}
			if len(ticked) < 2 {
				out.skip = true
				return nil
			}
			right := map[duplicates.Field]string{}
			pick := ticked[op.intVal%len(ticked)]
			right[duplicates.FieldCategory] = pick
			if len(ticked) > 1 {
				right[duplicates.FieldBill] = ticked[(op.intVal+1)%len(ticked)]
			}
			out.receipt, out.err = s.host.Duplicates.Merge(ctx, duplicates.Merge{
				Group:     comp.Entries,
				TickedIDs: ticked,
				Right:     right,
			})

		// ---------------- DOCUMENTS (CSV & RECEIPT IMPORT) ----------------
		case opDocReadCSV:
			out.expect = moneyNone
			res, err := s.host.Documents.Read(ctx, op.id, documents.File{
				Name:      op.name,
				MIME:      "text/csv",
				Data:      []byte(op.strVal),
				AccountID: op.id2,
			})
			out.receipt, out.err = res.Receipt, err

		case opDocReadReceipt:
			out.expect = moneyNone
			res, err := s.host.Documents.Read(ctx, op.id, documents.File{
				Name:          op.name,
				MIME:          "text/plain",
				Data:          []byte(op.strVal),
				TransactionID: op.id2,
			})
			out.receipt, out.err = res.Receipt, err

		case opDocEdit:
			out.expect = moneyNone
			rev, err := s.host.Documents.Review(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			for _, q := range rev.Questions {
				if q.Open && len(q.Options) > 0 {
					out.receipt, out.err = s.host.Documents.Answer(ctx, op.id, q.Kind, q.Options[0].ID)
					return out.err
				}
			}
			if len(rev.Lines.Need) > 0 {
				line := rev.Lines.Need[0]
				dec := documents.Decision{Kind: documents.Separate}
				switch line.Doubt {
				case documents.DoubtTransfer:
					dec = documents.Decision{Kind: documents.Transfer}
					if len(line.Others) > 0 {
						dec.TransactionID = line.Others[0].TransactionID
					}
				case documents.DoubtPayment, documents.DoubtSame:
					dec = documents.Decision{Kind: documents.Same}
					if len(line.Others) > 0 {
						dec.TransactionID = line.Others[0].TransactionID
					}
				case documents.DoubtUnreadable:
					dec = documents.Decision{Kind: documents.Leave}
				}
				out.receipt, out.err = s.host.Documents.Decide(ctx, op.id, dec, line.ID)
				return out.err
			}
			if rev.Receipt != nil && len(rev.Receipt.Lines) > 0 && op.id2 != "" {
				target := rev.Receipt.Lines[op.intVal%len(rev.Receipt.Lines)].ID
				out.receipt, out.err = s.host.Documents.Categorize(ctx, op.id, op.id2, target)
				return out.err
			}
			if len(rev.Lines.New) > 0 {
				line := rev.Lines.New[op.intVal%len(rev.Lines.New)]
				if op.flag && line.Amount != nil {
					amt := *line.Amount
					if op.flag2 {
						amt = amt.Neg()
					}
					out.receipt, out.err = s.host.Documents.EditLine(ctx, op.id, documents.LineEdit{
						ID:         line.ID,
						Day:        line.Day,
						Text:       cmp.Or(op.name, line.Text),
						Amount:     &amt,
						CategoryID: op.id2,
					})
					return out.err
				}
				out.receipt, out.err = s.host.Documents.Categorize(ctx, op.id, op.id2, line.ID)
				return out.err
			}
			out.skip = true
			return nil

		case opDocAdd:
			out.expect = moneyDeclared
			rev, err := s.host.Documents.Review(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			stamp := rev.Stamp
			if op.stale {
				stamp = kernel.Stamp("stale-stamp")
			}
			out.receipt, out.err = s.host.Documents.Add(ctx, op.id, stamp)

		case opDocTakeBack:
			out.expect = moneyDeclared
			out.receipt, out.err = s.host.Documents.TakeBack(ctx, op.id, documents.ChangedKeep)

		// ---------------- ASSISTANT WRITES ----------------
		case opAssistantAsk:
			out.expect = moneyNone
			res, err := s.host.Assistant.Ask(ctx, assistant.Question{
				ID:             op.id,
				AnswerID:       op.id + "-a",
				ConversationID: op.id + "-c",
				Text:           "Help me organize my accounts and payments.",
			})
			out.receipt, out.err = res.Receipt, err

		case opAssistantSend:
			out.expect = moneyNone
			var calls []aidesk.Call
			if op.strVal != "" {
				_ = json.Unmarshal([]byte(op.strVal), &calls)
			}
			s.ai.calls = calls
			prev, err := s.host.Assistant.Preview(ctx, op.id, assistant.Detail)
			if err != nil {
				out.err = err
				return err
			}
			stamp := prev.Stamp
			if op.stale {
				stamp = kernel.Stamp("stale-stamp")
			}
			_, out.err = s.host.Assistant.Send(ctx, assistant.Sending{
				MessageID: op.id,
				Share:     assistant.Detail,
				Stamp:     stamp,
			}, nil)
			if out.err == nil {
				// Assistant.Send commits the service answer, proposal, and aiSpend without an undoable receipt.
				s.undoStack = nil
			}

		case opAssistantApprove:
			out.expect = moneyDeclared
			prop, err := s.host.Assistant.Proposal(ctx, op.id)
			if err != nil {
				out.err = err
				return err
			}
			var ids []string
			for _, ch := range prop.Changes {
				ids = append(ids, ch.ID)
			}
			if len(ids) == 0 {
				out.skip = true
				return nil
			}
			stamp := prop.Stamp
			if op.stale {
				stamp = kernel.Stamp("stale-stamp")
			}
			out.receipt, out.err = s.host.Assistant.Approve(ctx, assistant.Approval{
				ProposalID: prop.ID,
				ChangeIDs:  ids,
				Stamp:      stamp,
			})

		// ---------------- SETTINGS, SETUP, PLANNING, REPORTS, DASHBOARD ----------------
		case opSetRate:
			out.expect = moneyNone
			curs, err := s.host.Settings.Currencies(ctx)
			if err != nil {
				out.err = err
				return err
			}
			var stamp kernel.Stamp
			for _, r := range curs.Rates {
				if r.Code == op.currency {
					stamp = r.Stamp
					break
				}
			}
			if op.stale {
				stamp = kernel.Stamp("stale-stamp")
			}
			worth := op.strVal
			if op.invalid {
				worth = "-2.5"
			}
			out.receipt, out.err = s.host.Settings.SetRate(ctx, settings.RateEdit{
				RateDraft: settings.RateDraft{
					Code:  op.currency,
					Worth: worth,
					Day:   s.today(),
				},
				Stamp: stamp,
			})

		case opRemoveRate:
			out.expect = moneyNone
			curs, err := s.host.Settings.Currencies(ctx)
			if err != nil {
				out.err = err
				return err
			}
			var stamp kernel.Stamp
			found := false
			for _, r := range curs.Rates {
				if r.Code == op.currency && r.Worth != nil {
					stamp = r.Stamp
					found = true
					break
				}
			}
			if !found {
				out.skip = true
				return nil
			}
			out.receipt, out.err = s.host.Settings.RemoveRate(ctx, op.currency, stamp)

		case opSetBaseCurrency:
			out.expect = moneyNone
			draft := settings.BaseDraft{Code: op.currency, Worth: op.strVal}
			prev, err := s.host.Settings.PreviewBase(ctx, draft)
			if err != nil {
				out.err = err
				return err
			}
			stamp := prev.Stamp
			if op.stale {
				stamp = kernel.Stamp("stale-stamp")
			}
			out.receipt, out.err = s.host.Settings.SetBase(ctx, draft, stamp)

		case opSetWeekStart:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Settings.SetWeekStart(ctx, settings.WeekStart(op.strVal))

		case opSetupSkip:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Setup.Skip(ctx, setup.Step(op.strVal))

		case opPlanAddPlan:
			out.expect = moneyNone
			form, err := s.host.Planning.PlanForm(ctx, "")
			if err != nil {
				out.err = err
				return err
			}
			draft := form.PlanDraft
			draft.ID = op.id
			draft.Name = op.name
			cur := cmp.Or(form.Currency, "USD")
			monthly := money.New(max(op.amount, 100), cur)
			draft.Monthly = &monthly
			out.receipt, out.err = s.host.Planning.AddPlan(ctx, draft)

		case opReportsSaveView:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Reports.SaveView(ctx, op.id, op.name, reports.View{
				Time: reports.Time{Kind: reports.Months, Months: 3},
			})

		case opDashboardVisit:
			out.expect = moneyNone
			out.receipt, out.err = s.host.Dashboard.Visit(ctx)
		}
		return out.err
	})
	return out
}

// nextRandomOp inspects the current household state and synthesizes the next mixed randomOp
// using rng. Every generated op is concrete and replayable without rng.
func (s *execState) nextRandomOp(ctx context.Context, rng *rand.Rand) randomOp {
	s.nextSeq++
	seq := s.nextSeq
	id := func(prefix string) string { return fmt.Sprintf("%s-%d", prefix, seq) }

	// Snapshot lightweight entity lists from the kernel so we pick valid targets most of the time.
	type world struct {
		base       string
		rates      map[string]money.Rate
		accounts   []domain.Account
		txns       []domain.Transaction
		categories []domain.Category
		budgets    []domain.Budget
		goals      []domain.Goal
		recurring  []domain.Recurring
		members    []domain.Member
		tasks      []domain.Task
		events     []domain.Event
		rules      []rulespkg.Rule
		workflows  []workflow.Workflow
		holdings   []domain.Holding
		splits     []domain.SharedExpense
	}
	w, err := kernel.Query(ctx, s.host.Kernel, func(r kernel.Reader) (world, error) {
		var out world
		st, err := kernel.Settings(r)
		if err != nil {
			return out, err
		}
		out.base = cmp.Or(st.BaseCurrency, "USD")
		out.rates = st.FXRates
		out.accounts, _ = kernel.List(r, kernel.Accounts)
		out.txns, _ = kernel.List(r, kernel.Transactions)
		out.categories, _ = kernel.List(r, kernel.Categories)
		out.budgets, _ = kernel.List(r, kernel.Budgets)
		out.goals, _ = kernel.List(r, kernel.Goals)
		out.recurring, _ = kernel.List(r, kernel.Recurring)
		out.members, _ = kernel.List(r, kernel.Members)
		out.tasks, _ = kernel.List(r, kernel.Tasks)
		out.events, _ = kernel.List(r, kernel.Events)
		out.rules, _ = kernel.List(r, kernel.Rules)
		out.workflows, _ = kernel.List(r, kernel.Workflows)
		out.holdings, _ = kernel.List(r, kernel.Holdings)
		out.splits, _ = kernel.List(r, kernel.SharedExpenses)
		return out, nil
	})
	if err != nil {
		w.base = "USD"
	}

	activeAccts := slices.DeleteFunc(slices.Clone(w.accounts), func(a domain.Account) bool { return a.Archived })
	spendAccts := slices.DeleteFunc(slices.Clone(activeAccts), func(a domain.Account) bool {
		return a.Type != domain.TypeChecking && a.Type != domain.TypeSavings && a.Type != domain.TypeCash
	})
	debtAccts := slices.DeleteFunc(slices.Clone(activeAccts), func(a domain.Account) bool {
		return a.Class != domain.ClassLiability
	})
	loanAccts := slices.DeleteFunc(slices.Clone(activeAccts), func(a domain.Account) bool {
		return a.Type != domain.TypeLoan && a.Type != domain.TypeMortgage
	})
	invAccts := slices.DeleteFunc(slices.Clone(activeAccts), func(a domain.Account) bool {
		return a.Type != domain.TypeInvestment
	})
	spendCats := slices.DeleteFunc(slices.Clone(w.categories), func(c domain.Category) bool { return c.Kind != domain.KindExpense })
	incomeCats := slices.DeleteFunc(slices.Clone(w.categories), func(c domain.Category) bool { return c.Kind != domain.KindIncome })
	nonXferTxns := slices.DeleteFunc(slices.Clone(w.txns), func(t domain.Transaction) bool {
		return t.TransferGroupID != "" || t.IsBalanceCheckpoint()
	})
	xferTxns := slices.DeleteFunc(slices.Clone(w.txns), func(t domain.Transaction) bool {
		return t.TransferGroupID == ""
	})

	pickCur := func() string {
		// Bias toward base + JPY (0-decimal) + EUR + occasional GBP/CAD/AUD/CHF/CNY/INR/MXN.
		pool := []string{w.base, w.base, "USD", "EUR", "JPY", "JPY", "GBP", "CAD", "AUD", "CHF", "MXN"}
		return pool[rng.IntN(len(pool))]
	}
	pickDay := func() time.Time {
		// Mix past, today, and occasional future-dated transactions.
		offset := rng.IntN(35) - 28
		return s.today().AddDate(0, 0, offset)
	}

	// 1. ~14% chance: Undo the previous command (tests exact byte-for-byte restoration!).
	if len(s.undoStack) > 0 && rng.IntN(100) < 14 {
		return randomOp{kind: opUndo, asViewer: rng.IntN(15) == 0}
	}

	// 2. ~7% chance: Clock change (including explicit month ends, year ends, and step-backs!).
	if rng.IntN(100) < 7 {
		var next time.Time
		switch rng.IntN(5) {
		case 0: // Jump to last day of current month (month-end boundary)
			firstNext := time.Date(s.now.Year(), s.now.Month()+1, 1, 12, 0, 0, 0, time.UTC)
			next = firstNext.AddDate(0, 0, -1)
			if !next.After(s.now) {
				next = firstNext // cross into the 1st of the new month!
			}
		case 1: // Cross month end directly into 1st of next month
			next = time.Date(s.now.Year(), s.now.Month()+1, 1, 12, 0, 0, 0, time.UTC)
		case 2: // Jump to Dec 31 or Jan 1 (year-end boundary!)
			dec31 := time.Date(s.now.Year(), time.December, 31, 12, 0, 0, 0, time.UTC)
			if s.now.Before(dec31) {
				next = dec31
			} else {
				next = time.Date(s.now.Year()+1, time.January, 1, 12, 0, 0, 0, time.UTC)
			}
		case 3: // Clock step-back (1-3 days backward!)
			next = s.now.AddDate(0, 0, -(1 + rng.IntN(3)))
		default: // Normal forward step (1-7 days)
			next = s.now.AddDate(0, 0, 1+rng.IntN(7))
		}
		return randomOp{kind: opClockChange, day: next}
	}

	// 3. Ensure an empty household quickly builds up accounts/categories/members so every area runs.
	if len(activeAccts) < 2 && rng.IntN(100) < 55 {
		cur := pickCur()
		kinds := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCash, domain.TypeCreditCard, domain.TypeLoan, domain.TypeInvestment}
		aType := kinds[rng.IntN(len(kinds))]
		if len(spendAccts) == 0 {
			aType = domain.TypeChecking
		}
		return randomOp{
			kind:     opAccountAdd,
			id:       id("acct"),
			name:     fmt.Sprintf("Acct %d", seq),
			currency: cur,
			amount:   randomAmountFor(rng, cur, 5000),
			strVal:   string(aType),
			flag:     true,
		}
	}
	if len(spendCats) == 0 && rng.IntN(100) < 50 {
		return randomOp{kind: opCatAdd, id: id("cat"), name: fmt.Sprintf("Cat %d", seq), flag: false}
	}

	// Decide whether this command should be attempted as a viewer (~6%), with stale stamp (~3%), or invalid (~4%).
	asViewer := rng.IntN(100) < 6
	stale := !asViewer && rng.IntN(100) < 3
	invalid := !asViewer && !stale && rng.IntN(100) < 4

	// Weighted dispatch across ALL kernel areas.
	bucket := rng.IntN(100)
	switch {
	// --- ACCOUNTS (14%) ---
	case bucket < 14:
		switch rng.IntN(9) {
		case 0: // Add account
			cur := pickCur()
			kinds := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCash, domain.TypeCreditCard, domain.TypeLoan, domain.TypeMortgage, domain.TypeInvestment}
			aType := kinds[rng.IntN(len(kinds))]
			owner := domain.GroupOwnerID
			if len(w.members) > 0 && rng.IntN(2) == 0 {
				owner = w.members[rng.IntN(len(w.members))].ID
			}
			return randomOp{
				kind: opAccountAdd, id: id("acct"), id2: owner, name: fmt.Sprintf("Acct %d", seq),
				currency: cur, amount: randomAmountFor(rng, cur, 6000), strVal: string(aType), flag: true,
				asViewer: asViewer, invalid: invalid,
			}
		case 1: // Transfer between two active accounts
			if len(activeAccts) >= 2 {
				a := activeAccts[rng.IntN(len(activeAccts))]
				b := activeAccts[rng.IntN(len(activeAccts))]
				if a.ID != b.ID {
					amt := randomAmountFor(rng, a.Currency, 400)
					var amt2, fee int64
					if a.Currency != b.Currency {
						// Sometimes provide Received, sometimes rely on FX rate.
						if rng.IntN(2) == 0 {
							amt2 = randomAmountFor(rng, b.Currency, 400)
						}
					}
					if rng.IntN(3) == 0 {
						fee = randomAmountFor(rng, a.Currency, 10)
					}
					return randomOp{
						kind: opAccountTransfer, id: id("xfer"), id2: a.ID, id3: b.ID,
						name: fmt.Sprintf("Transfer %d", seq), currency: a.Currency, cur2: b.Currency,
						amount: amt, amount2: amt2, fee: fee, day: pickDay(),
						asViewer: asViewer, invalid: invalid,
					}
				}
			}
		case 2: // Edit account (name/notes, opening balance, kind, or currency!)
			if len(w.accounts) > 0 {
				a := w.accounts[rng.IntN(len(w.accounts))]
				mode := rng.IntN(4)
				op := randomOp{
					kind: opAccountEdit, id: a.ID, name: fmt.Sprintf("Acct %d", seq),
					strVal: fmt.Sprintf("note-%d", seq), flag: rng.IntN(4) == 0,
					intVal: mode, asViewer: asViewer, stale: stale, invalid: invalid,
				}
				switch mode {
				case 1: // opening balance
					op.amount = randomAmountFor(rng, a.Currency, 5000)
					op.currency = a.Currency
				case 2: // kind
					kinds := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCash, domain.TypeCreditCard, domain.TypeLoan, domain.TypeInvestment}
					op.strVal = string(kinds[rng.IntN(len(kinds))])
				case 3: // currency
					op.currency = pickCur()
				}
				return op
			}
		case 3: // SetBalance
			if len(activeAccts) > 0 {
				a := activeAccts[rng.IntN(len(activeAccts))]
				return randomOp{
					kind: opAccountSetBalance, id: a.ID, id2: id("bal"),
					currency: a.Currency, amount: randomAmountFor(rng, a.Currency, 4000),
					flag: a.Class == domain.ClassLiability, day: s.today(),
					asViewer: asViewer, invalid: invalid,
				}
			}
		case 4: // SetArchived
			if len(w.accounts) > 1 {
				a := w.accounts[rng.IntN(len(w.accounts))]
				return randomOp{kind: opAccountSetArchived, id: a.ID, flag: !a.Archived, asViewer: asViewer}
			}
		case 5: // ConfirmBalances
			if len(activeAccts) > 0 {
				a := activeAccts[rng.IntN(len(activeAccts))]
				return randomOp{kind: opAccountConfirm, id: a.ID, asViewer: asViewer}
			}
		case 6: // SetCleared
			if len(w.txns) > 0 {
				tx := w.txns[rng.IntN(len(w.txns))]
				return randomOp{kind: opAccountSetCleared, id: tx.AccountID, id2: tx.ID, flag: !tx.Cleared, asViewer: asViewer}
			}
		case 7: // FinishReconciliation
			if len(activeAccts) > 0 {
				a := activeAccts[rng.IntN(len(activeAccts))]
				return randomOp{kind: opAccountReconcile, id: a.ID, asViewer: asViewer}
			}
		case 8: // Remove or AddGroup
			if len(w.accounts) > 2 && rng.IntN(2) == 0 {
				a := w.accounts[rng.IntN(len(w.accounts))]
				return randomOp{kind: opAccountRemove, id: a.ID, asViewer: asViewer}
			}
			var acctID string
			if len(activeAccts) > 0 {
				acctID = activeAccts[rng.IntN(len(activeAccts))].ID
			}
			return randomOp{kind: opAccountAddGroup, id: id("grp"), id2: acctID, name: fmt.Sprintf("Group %d", seq), asViewer: asViewer}
		}

	// --- TRANSACTIONS (22%) ---
	case bucket < 36:
		switch rng.IntN(13) {
		case 0, 1, 2: // Add transaction
			if len(activeAccts) > 0 {
				a := activeAccts[rng.IntN(len(activeAccts))]
				comesIn := rng.IntN(4) == 0
				if none := !comesIn && len(spendCats) == 0 || comesIn && len(incomeCats) == 0; none && rng.IntN(4) != 0 {
					// A payment needs a category, so a household without one gets it first.
					return randomOp{kind: opCatAdd, id: id("cat"), name: fmt.Sprintf("Cat %d", seq), flag: comesIn, asViewer: asViewer, invalid: invalid}
				}
				var catID string
				if comesIn && len(incomeCats) > 0 {
					catID = incomeCats[rng.IntN(len(incomeCats))].ID
				} else if !comesIn && len(spendCats) > 0 && rng.IntN(5) != 0 {
					catID = spendCats[rng.IntN(len(spendCats))].ID
				}
				var memID string
				if len(w.members) > 0 && rng.IntN(2) == 0 {
					memID = w.members[rng.IntN(len(w.members))].ID
				}
				if len(w.txns) > 0 && !invalid && rng.IntN(8) == 0 {
					dup := w.txns[rng.IntN(len(w.txns))]
					if dup.Amount.Amount != 0 && !dup.Date.IsZero() && !dup.IsBalanceCheckpoint() {
						dupCat := dup.CategoryID
						if dupCat == "" {
							if dup.Amount.Amount > 0 && len(incomeCats) > 0 {
								dupCat = incomeCats[rng.IntN(len(incomeCats))].ID
							} else if len(spendCats) > 0 {
								dupCat = spendCats[rng.IntN(len(spendCats))].ID
							}
						}
						return randomOp{
							kind: opTxnAdd, id: id("txn"), id2: dup.AccountID, id3: dupCat,
							name: cmp.Or(dup.Payee, dup.Desc, "Copy"), currency: dup.Amount.Currency,
							amount: randomAbs64(dup.Amount.Amount), day: dup.Date,
							flag: dup.Amount.Amount > 0, intVal: rng.IntN(2), asViewer: asViewer,
						}
					}
				}
				payees := []string{"Coffee Shop", "Grocer", "Rent Co", "Salary", "Utility", "Bookstore", "Flight"}
				moneyBack := 0
				if comesIn && rng.IntN(3) == 0 {
					moneyBack = 1
					if len(spendCats) > 0 {
						catID = spendCats[rng.IntN(len(spendCats))].ID
					}
				}
				return randomOp{
					kind: opTxnAdd, id: id("txn"), id2: a.ID, id3: catID,
					name: payees[rng.IntN(len(payees))], currency: a.Currency,
					amount: randomAmountFor(rng, a.Currency, 800), day: pickDay(),
					flag: comesIn, flag2: rng.IntN(3) == 0, intVal: moneyBack, strVal: memID,
					asViewer: asViewer, invalid: invalid,
				}
			}
		case 3: // AddLine
			if len(activeAccts) > 0 {
				payee := fmt.Sprintf("Cafe %d", seq)
				if !invalid && len(nonXferTxns) > 0 {
					catByPayee := map[string]string{}
					ambiguous := map[string]bool{}
					for _, t := range nonXferTxns {
						p := strings.ToLower(strings.TrimSpace(t.Payee))
						if p == "" || !t.Amount.IsNegative() {
							continue
						}
						if t.CategoryID == "" {
							ambiguous[p] = true
							continue
						}
						if prev, ok := catByPayee[p]; ok && prev != t.CategoryID {
							ambiguous[p] = true
						} else {
							catByPayee[p] = t.CategoryID
						}
					}
					for _, t := range nonXferTxns {
						raw := strings.TrimSpace(t.Payee)
						p := strings.ToLower(raw)
						if raw != "" && catByPayee[p] != "" && !ambiguous[p] {
							payee = raw
							break
						}
					}
				}
				return randomOp{
					kind: opTxnAddLine, id: id("line"),
					strVal:   fmt.Sprintf("%d.50 %s", 5+rng.IntN(80), payee),
					asViewer: asViewer, invalid: invalid,
				}
			}
		case 4: // Edit transaction (amount/payee/note, cleared, flip direction, money back, category)
			if len(w.txns) > 0 {
				tx := w.txns[rng.IntN(len(w.txns))]
				mode := rng.IntN(5)
				var catID string
				if len(w.categories) > 0 {
					catID = w.categories[rng.IntN(len(w.categories))].ID
				}
				return randomOp{
					kind: opTxnEdit, id: tx.ID, id2: catID, name: fmt.Sprintf("Edited %d", seq),
					strVal:  fmt.Sprintf("note-%d", seq),
					amount:  randomAmountFor(rng, tx.Amount.Currency, 500),
					amount2: randomAmountFor(rng, tx.Amount.Currency, 500),
					day:     pickDay(), intVal: mode, flag: rng.IntN(2) == 0,
					asViewer: asViewer, stale: stale, invalid: invalid,
				}
			}
		case 5: // Split or unsplit transaction (exercises any category kind and transfers/splits)
			if len(w.txns) > 0 && len(w.categories) >= 1 {
				tx := w.txns[rng.IntN(len(w.txns))]
				c1 := w.categories[rng.IntN(len(w.categories))].ID
				c2 := w.categories[rng.IntN(len(w.categories))].ID
				unsplit := 0
				if tx.HasSplits() && rng.IntN(3) == 0 {
					unsplit = 1
				}
				return randomOp{
					kind: opTxnSplit, id: tx.ID, id2: c1, id3: c2,
					intVal: unsplit, flag: rng.IntN(2) == 0, asViewer: asViewer, invalid: invalid,
				}
			}
		case 6: // Categorize / Accept / Snooze / LeftOut
			if len(nonXferTxns) > 0 {
				tx := nonXferTxns[rng.IntN(len(nonXferTxns))]
				switch rng.IntN(4) {
				case 0:
					var catID string
					if tx.Amount.Amount > 0 && len(incomeCats) > 0 {
						catID = incomeCats[rng.IntN(len(incomeCats))].ID
					} else if len(spendCats) > 0 {
						catID = spendCats[rng.IntN(len(spendCats))].ID
					}
					if catID != "" {
						return randomOp{kind: opTxnCategorize, id: tx.ID, id2: catID, asViewer: asViewer}
					}
				case 1:
					return randomOp{kind: opTxnAccept, id: tx.ID, asViewer: asViewer}
				case 2:
					return randomOp{kind: opTxnSnooze, id: tx.ID, asViewer: asViewer}
				case 3:
					return randomOp{kind: opTxnSetLeftOut, id: tx.ID, flag: !tx.ExcludeFromReports, asViewer: asViewer}
				}
			}
		case 7: // MakeTransfer (pair two existing txns OR create a peer in another account)
			if len(nonXferTxns) > 0 && len(activeAccts) >= 2 {
				tx := nonXferTxns[rng.IntN(len(nonXferTxns))]
				if rng.IntN(2) == 0 {
					for _, cand := range nonXferTxns {
						if cand.ID != tx.ID && cand.AccountID != tx.AccountID && cand.Amount.IsPositive() != tx.Amount.IsPositive() {
							return randomOp{
								kind: opTxnMakeTransfer, id: tx.ID, id2: cand.ID,
								flag: true, asViewer: asViewer,
							}
						}
					}
				}
				other := activeAccts[rng.IntN(len(activeAccts))]
				if other.ID != tx.AccountID {
					var amt2 int64
					var cur2 string
					if other.Currency != tx.Amount.Currency {
						amt2 = randomAmountFor(rng, other.Currency, 400)
						cur2 = other.Currency
					}
					return randomOp{
						kind: opTxnMakeTransfer, id: tx.ID, id2: id("peer"), id3: other.ID,
						amount2: amt2, cur2: cur2, asViewer: asViewer,
					}
				}
			}
		case 8: // EndTransfer
			if len(xferTxns) > 0 {
				tx := xferTxns[rng.IntN(len(xferTxns))]
				return randomOp{kind: opTxnEndTransfer, id: tx.ID, asViewer: asViewer}
			}
		case 9: // Link refund or Group
			if len(nonXferTxns) >= 2 {
				t1 := nonXferTxns[rng.IntN(len(nonXferTxns))]
				t2 := nonXferTxns[rng.IntN(len(nonXferTxns))]
				if t1.ID != t2.ID {
					if rng.IntN(2) == 0 {
						return randomOp{kind: opTxnLinkRefund, id: t1.ID, id2: t2.ID, asViewer: asViewer}
					}
					return randomOp{kind: opTxnGroup, id: id("ord"), id2: t1.ID, id3: t2.ID, asViewer: asViewer}
				}
			}
		case 10: // Remove transaction
			if len(w.txns) > 0 {
				tx := w.txns[rng.IntN(len(w.txns))]
				return randomOp{kind: opTxnRemove, id: tx.ID, asViewer: asViewer, stale: stale}
			}
		case 11: // Mark as money back, or take the mark off
			came := slices.DeleteFunc(slices.Clone(nonXferTxns), func(t domain.Transaction) bool { return !t.Amount.IsPositive() })
			if len(came) > 0 {
				tx := came[rng.IntN(len(came))]
				return randomOp{kind: opTxnMoneyBack, id: tx.ID, flag: !tx.MoneyBack, asViewer: asViewer}
			}
		case 12: // Bulk edit across any transactions (including transfers & splits!)
			if len(w.txns) > 0 && len(w.categories) > 0 {
				return randomOp{
					kind: opTxnChange, id: w.txns[rng.IntN(len(w.txns))].ID, id3: w.txns[rng.IntN(len(w.txns))].ID,
					id2:    w.categories[rng.IntN(len(w.categories))].ID,
					intVal: rng.IntN(5), flag: rng.IntN(2) == 0, flag2: rng.IntN(2) == 0,
					strVal: "bulk", asViewer: asViewer,
				}
			}
		}

	// --- CATEGORIES (5%) ---
	case bucket < 41:
		switch rng.IntN(4) {
		case 0:
			isIncome := rng.IntN(4) == 0
			var parent string
			if !isIncome && len(spendCats) > 0 && rng.IntN(3) == 0 {
				parent = spendCats[rng.IntN(len(spendCats))].ID
			}
			return randomOp{
				kind: opCatAdd, id: id("cat"), id2: parent,
				name: fmt.Sprintf("Cat %d", seq), flag: isIncome,
				asViewer: asViewer, invalid: invalid,
			}
		case 1:
			if len(w.categories) > 0 {
				c := w.categories[rng.IntN(len(w.categories))]
				return randomOp{kind: opCatEdit, id: c.ID, name: fmt.Sprintf("CatRenamed %d", seq), flag: rng.IntN(2) == 0, asViewer: asViewer, stale: stale}
			}
		case 2:
			if len(incomeCats) >= 2 && rng.IntN(3) == 0 {
				c1 := incomeCats[rng.IntN(len(incomeCats))]
				c2 := incomeCats[rng.IntN(len(incomeCats))]
				if c1.ID != c2.ID {
					return randomOp{kind: opCatMerge, id: c1.ID, id2: c2.ID, asViewer: asViewer}
				}
			}
			if len(spendCats) >= 2 {
				c1 := spendCats[rng.IntN(len(spendCats))]
				c2 := spendCats[rng.IntN(len(spendCats))]
				if c1.ID != c2.ID {
					return randomOp{kind: opCatMerge, id: c1.ID, id2: c2.ID, asViewer: asViewer}
				}
			}
		case 3:
			if len(w.categories) > 2 {
				c := w.categories[rng.IntN(len(w.categories))]
				return randomOp{kind: opCatRemove, id: c.ID, asViewer: asViewer}
			}
		}

	// --- BUDGETS (8%) ---
	case bucket < 49:
		switch rng.IntN(7) {
		case 0:
			if len(spendCats) > 0 {
				c := spendCats[rng.IntN(len(spendCats))]
				periods := []budgets.Period{budgets.Monthly, budgets.Weekly, budgets.EveryTwoWeeks, budgets.Quarterly, budgets.Yearly}
				owner := budgets.Shared
				if len(w.members) > 0 && rng.IntN(2) == 0 {
					owner = w.members[rng.IntN(len(w.members))].ID
				}
				return randomOp{
					kind: opBudgetAdd, id: id("bud"), id2: c.ID, id3: owner,
					name: fmt.Sprintf("Budget %d", seq), currency: w.base,
					amount: randomAmountFor(rng, w.base, 1200), day: s.today(),
					strVal: string(periods[rng.IntN(len(periods))]),
					flag:   rng.IntN(2) == 0, flag2: rng.IntN(5) == 0,
					asViewer: asViewer, invalid: invalid,
				}
			}
		case 1:
			if len(w.budgets) > 0 {
				b := w.budgets[rng.IntN(len(w.budgets))]
				return randomOp{
					kind: opBudgetEdit, id: b.ID,
					amount:   randomAmountFor(rng, b.Limit.Currency, 1500),
					asViewer: asViewer, stale: stale,
				}
			}
		case 2:
			if len(w.budgets) > 0 {
				b := w.budgets[rng.IntN(len(w.budgets))]
				return randomOp{
					kind: opBudgetRaise, id: b.ID,
					amount: randomAmountFor(rng, b.Limit.Currency, 300),
					flag:   rng.IntN(2) == 0, asViewer: asViewer,
				}
			}
		case 3:
			if len(w.budgets) > 0 {
				b := w.budgets[rng.IntN(len(w.budgets))]
				return randomOp{kind: opBudgetRelease, id: b.ID, asViewer: asViewer}
			}
		case 4:
			return randomOp{kind: opBudgetCover, asViewer: asViewer}
		case 5:
			methods := []budgets.Method{budgets.Simple, budgets.ZeroBased, budgets.Envelope, budgets.Flex}
			return randomOp{kind: opBudgetMethod, strVal: string(methods[rng.IntN(len(methods))]), asViewer: asViewer}
		case 6:
			if len(w.budgets) > 0 {
				b := w.budgets[rng.IntN(len(w.budgets))]
				return randomOp{kind: opBudgetRemove, id: b.ID, asViewer: asViewer}
			}
		}

	// --- GOALS (9%) ---
	case bucket < 58:
		switch rng.IntN(9) {
		case 0:
			cur := w.base
			var acctID string
			if len(spendAccts) > 0 && rng.IntN(2) == 0 {
				a := spendAccts[rng.IntN(len(spendAccts))]
				acctID = a.ID
				if _, hasRate := w.rates[a.Currency]; a.Currency == w.base || hasRate {
					cur = a.Currency
				}
			} else if len(debtAccts) > 0 && rng.IntN(3) == 0 {
				a := debtAccts[rng.IntN(len(debtAccts))]
				acctID = a.ID
				cur = a.Currency
			}
			owner := goals.Shared
			if len(w.members) > 0 && rng.IntN(2) == 0 {
				owner = w.members[rng.IntN(len(w.members))].ID
			}
			return randomOp{
				kind: opGoalAdd, id: id("goal"), id2: acctID, id3: owner,
				name: fmt.Sprintf("Goal %d", seq), currency: cur,
				amount: randomAmountFor(rng, cur, 5000),
				day:    s.today().AddDate(0, 3+rng.IntN(18), 0),
				flag:   rng.IntN(3) == 0, asViewer: asViewer, invalid: invalid,
			}
		case 1:
			if len(w.goals) > 0 && len(spendAccts) > 0 {
				g := w.goals[rng.IntN(len(w.goals))]
				a := spendAccts[rng.IntN(len(spendAccts))]
				var fromID string
				if len(spendAccts) >= 2 && rng.IntN(3) == 0 {
					other := spendAccts[rng.IntN(len(spendAccts))]
					if other.ID != a.ID {
						fromID = other.ID
					}
				}
				return randomOp{
					kind: opGoalSetAside, id: id("sa"), id2: g.ID, id3: a.ID, strVal: fromID,
					currency: a.Currency, amount: randomAmountFor(rng, a.Currency, 200),
					asViewer: asViewer, invalid: invalid,
				}
			}
		case 2:
			if len(w.goals) > 0 {
				g := w.goals[rng.IntN(len(w.goals))]
				acctID := ""
				cur := g.TargetAmount.Currency
				if len(g.Allocations) > 0 {
					acctID = g.Allocations[0].AccountID
					cur = g.Allocations[0].Amount.Currency
				}
				return randomOp{
					kind: opGoalTakeOut, id: id("to"), id2: g.ID, id3: acctID,
					currency: cur, amount: randomAmountFor(rng, cur, 100),
					asViewer: asViewer,
				}
			}
		case 3:
			return randomOp{kind: opGoalProposalAll, id: id("prop"), asViewer: asViewer}
		case 4:
			if len(w.goals) > 0 {
				g := w.goals[rng.IntN(len(w.goals))]
				return randomOp{kind: opGoalEdit, id: g.ID, amount: randomAmountFor(rng, g.TargetAmount.Currency, 6000), asViewer: asViewer, stale: stale}
			}
		case 5:
			if len(w.goals) > 0 {
				g := w.goals[rng.IntN(len(w.goals))]
				return randomOp{kind: opGoalPause, id: g.ID, asViewer: asViewer}
			}
		case 6:
			if len(w.goals) > 0 {
				g := w.goals[rng.IntN(len(w.goals))]
				return randomOp{kind: opGoalResume, id: g.ID, asViewer: asViewer}
			}
		case 7:
			if len(w.goals) > 0 {
				g := w.goals[rng.IntN(len(w.goals))]
				if g.Archived {
					return randomOp{kind: opGoalReopen, id: g.ID, asViewer: asViewer}
				}
				return randomOp{kind: opGoalFinish, id: g.ID, asViewer: asViewer}
			}
		case 8:
			if len(w.goals) > 0 {
				g := w.goals[rng.IntN(len(w.goals))]
				return randomOp{kind: opGoalRemove, id: g.ID, asViewer: asViewer}
			}
		}

	// --- RECURRING (8%) ---
	case bucket < 66:
		switch rng.IntN(8) {
		case 0:
			var acctID, cur string
			if len(activeAccts) > 0 {
				a := activeAccts[rng.IntN(len(activeAccts))]
				acctID, cur = a.ID, a.Currency
			} else {
				cur = w.base
			}
			isIncome := rng.IntN(4) == 0
			var catID string
			if isIncome && len(incomeCats) > 0 {
				catID = incomeCats[rng.IntN(len(incomeCats))].ID
			} else if !isIncome && len(spendCats) > 0 {
				catID = spendCats[rng.IntN(len(spendCats))].ID
			}
			cads := []domain.RecurringCadence{domain.CadenceMonthly, domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceQuarterly, domain.CadenceYearly}
			return randomOp{
				kind: opRecAdd, id: id("rec"), id2: acctID, id3: catID,
				name: fmt.Sprintf("Bill %d", seq), currency: cur,
				amount: randomAmountFor(rng, cur, 600), day: s.today().AddDate(0, 0, rng.IntN(20)-5),
				strVal: string(cads[rng.IntN(len(cads))]),
				flag:   isIncome, flag2: rng.IntN(2) == 0,
				asViewer: asViewer, invalid: invalid,
			}
		case 1:
			if len(w.recurring) > 0 {
				r := w.recurring[rng.IntN(len(w.recurring))]
				return randomOp{kind: opRecPay, id: r.ID, asViewer: asViewer}
			}
		case 2:
			if len(w.recurring) > 0 {
				r := w.recurring[rng.IntN(len(w.recurring))]
				return randomOp{kind: opRecMarkPaid, id: r.ID, asViewer: asViewer}
			}
		case 3:
			if len(w.recurring) > 0 {
				r := w.recurring[rng.IntN(len(w.recurring))]
				return randomOp{kind: opRecSkip, id: r.ID, asViewer: asViewer}
			}
		case 4:
			return randomOp{kind: opRecPostDue, asViewer: asViewer}
		case 5:
			return randomOp{kind: opRecSetKeep, currency: w.base, amount: randomAmountFor(rng, w.base, 1500), asViewer: asViewer}
		case 6:
			if len(w.recurring) > 0 {
				r := w.recurring[rng.IntN(len(w.recurring))]
				return randomOp{kind: opRecEdit, id: r.ID, amount: randomAmountFor(rng, r.Amount.Currency, 700), asViewer: asViewer, stale: stale}
			}
		case 7:
			if len(w.recurring) > 0 {
				r := w.recurring[rng.IntN(len(w.recurring))]
				if rng.IntN(2) == 0 {
					return randomOp{kind: opRecPause, id: r.ID, flag: !r.Paused, asViewer: asViewer}
				}
				return randomOp{kind: opRecRemove, id: r.ID, asViewer: asViewer}
			}
		}

	// --- ALLOCATION, DEBT & LOANS (5%) ---
	case bucket < 71:
		switch rng.IntN(6) {
		case 0:
			return randomOp{kind: opAllocShare, id: id("share"), asViewer: asViewer, stale: stale}
		case 1:
			return randomOp{kind: opAllocResolve, flag: rng.IntN(2) == 0, asViewer: asViewer}
		case 2:
			return randomOp{
				kind: opDebtSetPlan, currency: w.base,
				amount: randomAmountFor(rng, w.base, 500), flag: rng.IntN(2) == 0,
				asViewer: asViewer, invalid: invalid,
			}
		case 3:
			if len(debtAccts) > 0 {
				a := debtAccts[rng.IntN(len(debtAccts))]
				return randomOp{kind: opDebtSetInPlan, id: a.ID, flag: rng.IntN(2) == 0, asViewer: asViewer}
			}
		case 4:
			if len(loanAccts) > 0 {
				a := loanAccts[rng.IntN(len(loanAccts))]
				return randomOp{
					kind: opLoanSetTerms, id: a.ID,
					amount:   randomAmountFor(rng, a.Currency, 800),
					asViewer: asViewer, stale: stale,
				}
			}
		case 5:
			if len(w.goals) > 0 && rng.IntN(2) == 0 {
				g := w.goals[rng.IntN(len(w.goals))]
				return randomOp{kind: opAllocLeaveOut, id: "goal:" + g.ID, flag: rng.IntN(2) == 0, asViewer: asViewer}
			}
			if len(activeAccts) > 0 {
				a := activeAccts[rng.IntN(len(activeAccts))]
				return randomOp{kind: opAllocLeaveOut, id: "account:" + a.ID, flag: rng.IntN(2) == 0, asViewer: asViewer}
			}
		}

	// --- HOUSEHOLD (5%) ---
	case bucket < 76:
		switch rng.IntN(5) {
		case 0:
			roles := []domain.MemberRole{domain.RoleAdmin, domain.RoleViewer, domain.RoleOwner}
			role := roles[rng.IntN(len(roles))]
			if len(w.members) == 0 {
				role = domain.RoleOwner
			} else if s.viewerID == "" {
				role = domain.RoleViewer
			}
			return randomOp{
				kind: opHHAddPerson, id: id("mem"), name: fmt.Sprintf("Person %d", seq),
				strVal: string(role), asViewer: asViewer, invalid: invalid,
			}
		case 1:
			if len(w.members) >= 2 {
				p1 := w.members[rng.IntN(len(w.members))]
				p2 := w.members[rng.IntN(len(w.members))]
				if p1.ID != p2.ID {
					cur := w.base
					if len(activeAccts) > 0 && rng.IntN(2) == 0 {
						cur = activeAccts[rng.IntN(len(activeAccts))].Currency
					}
					return randomOp{
						kind: opHHSplitCost, id: id("cost"), id2: p1.ID, id3: p2.ID,
						name: fmt.Sprintf("Dinner %d", seq), currency: cur,
						amount: randomAmountFor(rng, cur, 300), day: s.today(),
						asViewer: asViewer, invalid: invalid,
					}
				}
			}
		case 2:
			return randomOp{kind: opHHPayDebt, flag: rng.IntN(2) == 0, asViewer: asViewer}
		case 3:
			if len(w.members) > 0 {
				m := w.members[rng.IntN(len(w.members))]
				return randomOp{kind: opHHEditPerson, id: m.ID, name: fmt.Sprintf("Renamed %d", seq), asViewer: asViewer, stale: stale}
			}
		case 4:
			if len(w.splits) > 0 && rng.IntN(2) == 0 {
				sp := w.splits[rng.IntN(len(w.splits))]
				return randomOp{kind: opHHRemoveEntry, id: sp.ID, asViewer: asViewer}
			}
			if len(w.members) > 2 {
				m := w.members[rng.IntN(len(w.members))]
				return randomOp{kind: opHHRemovePerson, id: m.ID, asViewer: asViewer}
			}
		}

	// --- TASKS, EVENTS, RULES, WORKFLOWS (7%) ---
	case bucket < 83:
		switch rng.IntN(8) {
		case 0:
			var memID string
			if len(w.members) > 0 && rng.IntN(2) == 0 {
				memID = w.members[rng.IntN(len(w.members))].ID
			}
			return randomOp{
				kind: opTaskAdd, id: id("task"), id2: memID,
				name: fmt.Sprintf("Task %d", seq), day: pickDay(),
				flag: rng.IntN(3) == 0, asViewer: asViewer, invalid: invalid,
			}
		case 1:
			if len(w.tasks) > 0 {
				tk := w.tasks[rng.IntN(len(w.tasks))]
				if rng.IntN(3) == 0 {
					return randomOp{kind: opTaskRemove, id: tk.ID, asViewer: asViewer}
				}
				if tk.Status == domain.StatusDone {
					return randomOp{kind: opTaskReopen, id: tk.ID, asViewer: asViewer}
				}
				return randomOp{kind: opTaskComplete, id: tk.ID, asViewer: asViewer}
			}
		case 2:
			return randomOp{
				kind: opEventAdd, id: id("evt"), name: fmt.Sprintf("Trip %d", seq),
				day: s.today().AddDate(0, 0, -2), currency: w.base,
				amount: randomAmountFor(rng, w.base, 1500), asViewer: asViewer,
			}
		case 3:
			if len(w.events) > 0 {
				ev := w.events[rng.IntN(len(w.events))]
				if rng.IntN(2) == 0 {
					return randomOp{kind: opEventChoose, id: ev.ID, asViewer: asViewer}
				}
				return randomOp{kind: opEventRemove, id: ev.ID, asViewer: asViewer}
			}
		case 4:
			if len(w.categories) > 0 {
				c := w.categories[rng.IntN(len(w.categories))]
				payee := []string{"Coffee", "Salary", "Merchant", "Grocer", "Bookstore"}[rng.IntN(5)]
				if len(nonXferTxns) > 0 && rng.IntN(2) == 0 {
					if p := strings.TrimSpace(nonXferTxns[rng.IntN(len(nonXferTxns))].Payee); p != "" {
						payee = p
					}
				}
				return randomOp{kind: opRuleAdd, id: id("rule"), id2: c.ID, name: payee, asViewer: asViewer}
			}
		case 5:
			if len(w.rules) > 0 && rng.IntN(3) == 0 {
				rl := w.rules[rng.IntN(len(w.rules))]
				return randomOp{kind: opRuleRemove, id: rl.ID, asViewer: asViewer}
			}
			return randomOp{kind: opRuleFilePast, flag: rng.IntN(2) == 0, asViewer: asViewer}
		case 6:
			op := randomOp{kind: opWorkflowAdd, id: id("wf"), name: fmt.Sprintf("WF %d", seq), asViewer: asViewer}
			switch rng.IntN(4) {
			case 1:
				if len(spendAccts) >= 2 {
					a, b := spendAccts[0], spendAccts[1]
					op.intVal = 1
					op.id2, op.id3, op.currency = a.ID, b.ID, a.Currency
					op.amount = randomAmountFor(rng, a.Currency, 50)
				}
			case 2:
				if len(w.categories) > 0 {
					op.intVal = 2
					op.id2 = w.categories[rng.IntN(len(w.categories))].ID
				}
			case 3:
				op.intVal = 3
			}
			return op
		case 7:
			if len(w.workflows) > 0 {
				wf := w.workflows[rng.IntN(len(w.workflows))]
				switch rng.IntN(3) {
				case 0:
					for _, cand := range w.workflows {
						if cand.Trigger.Kind != workflow.TriggerTxnAdded {
							wf = cand
							break
						}
					}
					return randomOp{kind: opWorkflowRun, id: wf.ID, id2: id("press"), asViewer: asViewer}
				case 1:
					return randomOp{kind: opWorkflowRemove, id: wf.ID, asViewer: asViewer}
				}
			}
			return randomOp{kind: opWorkflowRunDue, asViewer: asViewer}
		}

	// --- DOCUMENTS: CSV & RECEIPT IMPORT, EDIT/DECIDE/CATEGORIZE, ADD, TAKE BACK (7%) ---
	case bucket < 90:
		docPage, _ := s.host.Documents.Page(ctx, documents.View{})
		if len(docPage.Open) > 0 {
			open := docPage.Open[rng.IntN(len(docPage.Open))]
			if open.Counts.Need > 0 || rng.IntN(3) != 0 {
				var catID string
				if len(w.categories) > 0 {
					catID = w.categories[rng.IntN(len(w.categories))].ID
				}
				return randomOp{
					kind: opDocEdit, id: open.ID, id2: catID, name: fmt.Sprintf("EditedLine %d", seq),
					intVal: rng.IntN(4), flag: rng.IntN(2) == 0, flag2: rng.IntN(3) == 0,
					asViewer: asViewer,
				}
			}
			return randomOp{kind: opDocAdd, id: open.ID, asViewer: asViewer, stale: stale}
		}
		if len(docPage.Done) > 0 && rng.IntN(2) == 0 {
			for _, done := range docPage.Done {
				if det, err := s.host.Documents.Details(ctx, done.ID); err == nil && det.CanTakeBack {
					return randomOp{kind: opDocTakeBack, id: done.ID, asViewer: asViewer}
				}
			}
		}
		if len(nonXferTxns) > 0 && rng.IntN(2) == 0 {
			var spendTxns []domain.Transaction
			for _, t := range nonXferTxns {
				if t.Amount.IsNegative() && !t.HasSplits() && randomAbs64(t.Amount.Amount) >= 200 {
					spendTxns = append(spendTxns, t)
				}
			}
			if len(spendTxns) > 0 {
				tx := spendTxns[rng.IntN(len(spendTxns))]
				total := randomAbs64(tx.Amount.Amount)
				part1 := total / 2
				part2 := total - part1
				cur := tx.Amount.Currency
				receipt := fmt.Sprintf("MARKET %d\n%s\nItemA %s\nItemB %s\nTOTAL %s\n",
					seq, tx.Date.Format("01/02/2006"),
					formatPlainAmount(part1, cur), formatPlainAmount(part2, cur), formatPlainAmount(total, cur))
				return randomOp{
					kind: opDocReadReceipt, id: id("rcpt"), id2: tx.ID,
					name: fmt.Sprintf("receipt-%d.txt", seq), strVal: receipt,
					asViewer: asViewer,
				}
			}
		}
		if len(activeAccts) > 0 {
			a := activeAccts[rng.IntN(len(activeAccts))]
			var lines []string
			lines = append(lines, "Date,Description,Amount")
			d1 := pickDay().Format(time.DateOnly)
			a1 := randomAmountFor(rng, a.Currency, 200)
			lines = append(lines, fmt.Sprintf("%s,CSV Shop %d,-%s", d1, seq, formatPlainAmount(a1, a.Currency)))
			d2 := pickDay().Format(time.DateOnly)
			a2 := randomAmountFor(rng, a.Currency, 300)
			lines = append(lines, fmt.Sprintf("%s,CSV Pay %d,%s", d2, seq, formatPlainAmount(a2, a.Currency)))
			for _, t := range nonXferTxns {
				if t.AccountID != a.ID && t.Amount.Currency == a.Currency && t.Amount.Amount != 0 {
					opp := -t.Amount.Amount
					lines = append(lines, fmt.Sprintf("%s,Transfer Match %d,%s", t.Date.Format(time.DateOnly), seq, formatPlainAmount(opp, a.Currency)))
					break
				}
			}
			return randomOp{
				kind: opDocReadCSV, id: id("csv"), id2: a.ID,
				name: fmt.Sprintf("stmt-%d.csv", seq), strVal: strings.Join(lines, "\n") + "\n",
				asViewer: asViewer,
			}
		}

	// --- ASSISTANT WRITES: ASK -> SEND (PROPOSE) -> APPROVE (6%) ---
	case bucket < 96:
		if len(activeAccts) > 0 {
			aPage, _ := s.host.Assistant.Page(ctx, assistant.View{})
			var needSendMsgID, openPropID string
			for _, line := range aPage.Conversations {
				conv, err := s.host.Assistant.Conversation(ctx, line.ID)
				if err != nil {
					continue
				}
				for _, m := range conv.Messages {
					if m.Proposal != nil && m.Proposal.State == assistant.Open && openPropID == "" {
						openPropID = m.Proposal.ID
					}
					if m.By == assistant.ByDevice && m.Needs != assistant.Nothing && needSendMsgID == "" {
						needSendMsgID = m.ID
					}
				}
			}
			if openPropID != "" {
				return randomOp{kind: opAssistantApprove, id: openPropID, asViewer: asViewer, stale: stale}
			}
			if needSendMsgID != "" {
				dayStr := s.today().Format(time.DateOnly)
				catName := ""
				if len(w.categories) > 0 {
					catName = w.categories[rng.IntN(len(w.categories))].Name
				}
				var calls []aidesk.Call
				switch rng.IntN(7) {
				case 0:
					calls = append(calls, aidesk.Call{Tool: "add_payment", Input: json.RawMessage(fmt.Sprintf(`{"name":"AI Shop %d","amount":"15.00","day":%q,"account":"a1"}`, seq, dayStr))})
				case 1:
					calls = append(calls, aidesk.Call{Tool: "add_income", Input: json.RawMessage(fmt.Sprintf(`{"name":"AI Pay %d","amount":"120.00","day":%q,"account":"a1"}`, seq, dayStr))})
				case 2:
					if len(w.txns) > 0 && catName != "" {
						b, _ := json.Marshal(map[string]string{"payment": "p1", "category": catName})
						calls = append(calls, aidesk.Call{Tool: "set_category", Input: b})
					}
				case 3:
					if len(activeAccts) >= 2 {
						calls = append(calls, aidesk.Call{Tool: "move_money", Input: json.RawMessage(fmt.Sprintf(`{"from":"a1","to":"a2","amount":"25.00","day":%q}`, dayStr))})
					}
				case 4:
					if catName != "" {
						b, _ := json.Marshal(map[string]string{"name": "Coffee", "category": catName})
						calls = append(calls, aidesk.Call{Tool: "add_rule", Input: b})
					}
				case 5:
					calls = append(calls, aidesk.Call{Tool: "set_balance", Input: json.RawMessage(`{"account":"a1","amount":"500.00"}`)})
				case 6:
					if len(w.txns) >= 2 {
						calls = append(calls, aidesk.Call{Tool: "merge_payments", Input: json.RawMessage(`{"payments":["p1","p2"]}`)})
					}
				}
				if len(calls) == 0 {
					calls = append(calls, aidesk.Call{Tool: "add_payment", Input: json.RawMessage(fmt.Sprintf(`{"name":"AI Shop %d","amount":"15.00","day":%q,"account":"a1"}`, seq, dayStr))})
				}
				raw, _ := json.Marshal(calls)
				return randomOp{kind: opAssistantSend, id: needSendMsgID, strVal: string(raw), asViewer: asViewer, stale: stale}
			}
			return randomOp{kind: opAssistantAsk, id: id("ask"), asViewer: asViewer}
		}

	// --- INVESTMENTS, DUPLICATES, SETTINGS, PLANNING, REPORTS (4%) ---
	default:
		switch rng.IntN(9) {
		case 0: // Investments: Add holding / Buy / Sell / SetPrices / RecordIncome
			if len(invAccts) > 0 {
				a := invAccts[rng.IntN(len(invAccts))]
				if len(w.holdings) == 0 || rng.IntN(3) == 0 {
					return randomOp{
						kind: opInvAddHolding, id: id("hld"), id2: a.ID,
						name: fmt.Sprintf("Fund %d", seq), strVal: fmt.Sprintf("F%d", seq%20),
						currency: a.Currency, amount: randomAmountFor(rng, a.Currency, 1000),
						asViewer: asViewer,
					}
				}
				h := w.holdings[rng.IntN(len(w.holdings))]
				cur := a.Currency
				for _, ac := range w.accounts {
					if ac.ID == h.AccountID {
						cur = ac.Currency
						break
					}
				}
				switch rng.IntN(4) {
				case 0:
					return randomOp{kind: opInvBuy, id: id("buy"), id2: h.ID, currency: cur, amount: randomAmountFor(rng, cur, 300), asViewer: asViewer}
				case 1:
					return randomOp{kind: opInvSell, id: id("sell"), id2: h.ID, currency: cur, amount: randomAmountFor(rng, cur, 300), asViewer: asViewer}
				case 2:
					return randomOp{kind: opInvSetPrice, amount: int64(50 + rng.IntN(200)), asViewer: asViewer}
				case 3:
					var catID string
					if len(incomeCats) > 0 {
						catID = incomeCats[rng.IntN(len(incomeCats))].ID
					}
					return randomOp{kind: opInvRecordIncome, id: id("div"), id2: h.ID, id3: catID, name: h.Name, currency: cur, amount: randomAmountFor(rng, cur, 100), asViewer: asViewer}
				}
			}
		case 1: // Set FX rate (including 0-decimal JPY/KRW and 3-decimal KWD!)
			cur := pickCur()
			if cur == w.base {
				cur = "JPY"
				if w.base == "JPY" {
					cur = "USD"
				}
			}
			return randomOp{
				kind: opSetRate, currency: cur, strVal: rateWorthToUSD(cur),
				asViewer: asViewer, stale: stale, invalid: invalid,
			}
		case 2: // Remove an FX rate (exercises missing-rate handling across all pages!)
			cur := "CHF"
			if rng.IntN(2) == 0 {
				cur = "CAD"
			}
			return randomOp{kind: opRemoveRate, currency: cur, asViewer: asViewer}
		case 3: // Change main (base) currency — including to/from JPY (0 decimals)!
			targets := []string{"USD", "EUR", "JPY", "GBP", "CAD"}
			nextBase := targets[rng.IntN(len(targets))]
			if nextBase == w.base {
				nextBase = "JPY"
				if w.base == "JPY" {
					nextBase = "USD"
				}
			}
			return randomOp{
				kind: opSetBaseCurrency, currency: nextBase, strVal: "1.15",
				asViewer: asViewer, stale: stale,
			}
		case 4: // WeekStart
			ws := []settings.WeekStart{settings.WeekSunday, settings.WeekMonday, settings.WeekSaturday}
			return randomOp{kind: opSetWeekStart, strVal: string(ws[rng.IntN(len(ws))]), asViewer: asViewer}
		case 5: // Duplicates KeepApart or Merge (with field choices!)
			if rng.IntN(3) == 0 {
				return randomOp{kind: opDupKeepApart, asViewer: asViewer}
			}
			return randomOp{kind: opDupMerge, intVal: rng.IntN(4), asViewer: asViewer}
		case 6: // Planning / Reports / Dashboard
			switch rng.IntN(3) {
			case 0:
				return randomOp{kind: opPlanAddPlan, id: id("plan"), name: fmt.Sprintf("Plan %d", seq), amount: randomAmountFor(rng, w.base, 800), asViewer: asViewer}
			case 1:
				return randomOp{kind: opReportsSaveView, id: id("rview"), name: fmt.Sprintf("View %d", seq), asViewer: asViewer}
			case 2:
				return randomOp{kind: opDashboardVisit, asViewer: asViewer}
			}
		case 7: // Reverse an earlier history entry
			return randomOp{kind: opReverse, asViewer: asViewer}
		case 8: // Setup.Skip
			steps := []setup.Step{setup.Bills, setup.Pay, setup.People}
			return randomOp{kind: opSetupSkip, strVal: string(steps[rng.IntN(len(steps))]), asViewer: asViewer}
		}
	}

	// Fallback: always return a valid transaction or account add so every step does real work.
	if len(activeAccts) > 0 {
		a := activeAccts[rng.IntN(len(activeAccts))]
		return randomOp{
			kind: opTxnAdd, id: id("txn"), id2: a.ID, name: fmt.Sprintf("Fallback %d", seq),
			currency: a.Currency, amount: randomAmountFor(rng, a.Currency, 200), day: s.today(),
			asViewer: asViewer,
		}
	}
	cur := pickCur()
	return randomOp{
		kind: opAccountAdd, id: id("acct"), name: fmt.Sprintf("Acct %d", seq),
		currency: cur, amount: randomAmountFor(rng, cur, 2000), strVal: string(domain.TypeChecking),
		asViewer: asViewer,
	}
}

func randomAbs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// holdingCurrency reads a holding's currency from its cost, value, or price.
func holdingCurrency(h investments.Holding) string {
	if h.Cost != nil && h.Cost.Currency != "" {
		return h.Cost.Currency
	}
	if h.Value != nil && h.Value.Currency != "" {
		return h.Value.Currency
	}
	if h.Price != nil && h.Price.Currency != "" {
		return h.Price.Currency
	}
	return "USD"
}
