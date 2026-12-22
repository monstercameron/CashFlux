// SPDX-License-Identifier: MIT

// Package integrity checks that a household's books tie out: rules 1, 4, 5, 7 and 9 of
// docs/adr/0002-money.md, on the records themselves and in exact whole numbers.
//
//   - An account's opening balance plus its entries is its balance, in the currency of the account.
//   - Both sides of a transfer exist, point at each other, go in opposite directions and, in one
//     currency, have the same size. The lines of a split add up to it. Ownership adds up to 100.
//   - The accounts add up to net worth, and the balance sheet shows the same.
//   - Each due date is paid by one transaction, and a transaction pays one due date.
//   - What was matched with a statement still adds up to it.
//   - Goals and reserved money are possible amounts, and not more than there is.
//
// The app runs it for the person, and kerneltest runs it on the household every test leaves behind.
package integrity

import (
	"cmp"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Check identifies which cross-check produced a finding.
type Check string

const (
	// CheckTransferOrphan: a transfer leg with no counterpart in the other account.
	CheckTransferOrphan Check = "transfer-orphan"
	// CheckTransferUnlinked: a transfer leg whose counterpart is probably there, but was never marked
	// as a transfer, so it counts as income or spending.
	CheckTransferUnlinked Check = "transfer-unlinked"
	// CheckTransferMismatch: rows that say they are one transfer but do not point at each other, or
	// are more than two.
	CheckTransferMismatch Check = "transfer-mismatch"
	// CheckTransferLegsDisagree: a transfer whose two legs exist but do not cancel, so the pair moved
	// money into existence or out of it. Distinct from an orphan on purpose: the far side IS there,
	// and telling someone to go looking for a missing transaction wastes the trip.
	CheckTransferLegsDisagree Check = "transfer-legs-disagree"
	// CheckSplitSum: a split transaction whose lines don't sum to its amount.
	CheckSplitSum Check = "split-sum"
	// CheckSplitCurrency: a split line in another currency than its transaction.
	CheckSplitCurrency Check = "split-currency"
	// CheckOwnership: an account whose shares do not add up to 100 percent.
	CheckOwnership Check = "ownership-shares"
	// CheckCurrencyMismatch: a transaction denominated differently from its account.
	CheckCurrencyMismatch Check = "currency-mismatch"
	// CheckOrphanAccount: a transaction pointing at an account that doesn't exist.
	CheckOrphanAccount Check = "orphan-account"
	// CheckBalance: an account whose balance is not its opening balance plus its entries.
	CheckBalance Check = "balance"
	// CheckNetWorth: accounts that do not add up to net worth.
	CheckNetWorth Check = "net-worth"
	// CheckLiabilitySign: a debt whose balance says that money is owned.
	CheckLiabilitySign Check = "liability-sign"
	// CheckReconcileDrift: cleared history no longer matches a balance that was matched with a
	// statement.
	CheckReconcileDrift Check = "reconcile-drift"
	// CheckPaidTwice: a due date with more than one payment.
	CheckPaidTwice Check = "paid-twice"
	// CheckPaysTwoDates: a transaction that counts as the payment of more than one due date.
	CheckPaysTwoDates Check = "pays-two-dates"
	// CheckBudgetLimit: a budget with a zero or negative limit.
	CheckBudgetLimit Check = "budget-limit"
	// CheckGoalArithmetic: a goal with a non-positive target or negative progress.
	CheckGoalArithmetic Check = "goal-arithmetic"
	// CheckGoalOverfunded: a goal whose progress exceeds its target.
	CheckGoalOverfunded Check = "goal-overfunded"
	// CheckReserved: more is set aside for goals in an account than it holds.
	CheckReserved Check = "reserved"
)

// Checks lists every check.
var Checks = []Check{
	CheckBalance, CheckBudgetLimit, CheckCurrencyMismatch, CheckGoalArithmetic, CheckGoalOverfunded,
	CheckLiabilitySign, CheckNetWorth, CheckOrphanAccount, CheckOwnership, CheckPaidTwice,
	CheckPaysTwoDates, CheckReconcileDrift, CheckReserved, CheckSplitCurrency, CheckSplitSum,
	CheckTransferLegsDisagree, CheckTransferMismatch, CheckTransferOrphan, CheckTransferUnlinked,
}

// Severity ranks a finding. Warnings distort money math; infos are worth a
// look but may be intentional.
type Severity string

const (
	SevWarning Severity = "warning"
	SevInfo    Severity = "info"
)

// Finding is one detected inconsistency, with enough typed context for the UI
// to compose a plain-English line and a drill-through. ID is stable for a
// given dataset state (check + entity), so lists diff cleanly across runs.
type Finding struct {
	ID         string
	Check      Check
	Severity   Severity
	EntityType string // "transaction" | "account" | "budget" | "goal" | "recurring" | "household"
	EntityID   string
	Name       string // display name: txn description, account/budget/goal name
	Currency   string
	// AmountMinor is what the records come to and OtherMinor what it has to be. A figure that does
	// not fit is cut off at the largest one there is.
	AmountMinor int64
	OtherMinor  int64
	// Records are the ids of all records involved, EntityID first.
	Records []string
	// Detail says in a few words for a developer what the two figures are.
	Detail string
}

// String describes a finding for a log or a failed test. It has ids and amounts, and no names.
func (f Finding) String() string {
	return fmt.Sprintf("%s: %s %s: %s: %d, want %d %s", f.Check, f.EntityType, strings.Join(f.Records, ", "), f.Detail, f.AmountMinor, f.OtherMinor, f.Currency)
}

// Input carries the records the checks read.
type Input struct {
	Accounts     []domain.Account
	Transactions []domain.Transaction
	Budgets      []domain.Budget
	Goals        []domain.Goal
	Recurring    []domain.Recurring
	Links        []domain.TxnLink
	// Paid is what bills.Paid reads: the due dates that were marked as paid.
	Paid map[string]int64
	// Rates convert to the household's currency. Without a base, net worth is not checked.
	Rates currency.Rates
	// Today is the last day whose entries are in a balance that money is set aside from. A zero day
	// means all entries.
	Today time.Time
}

// books is an Input prepared for the checks.
type books struct {
	Input
	account map[string]domain.Account
	rows    map[string][]domain.Transaction // by account
}

// Run executes every check and returns findings in a deterministic order
// (check, then entity id). A healthy dataset returns an empty slice.
func Run(in Input) []Finding {
	b := books{Input: in, account: make(map[string]domain.Account, len(in.Accounts)), rows: map[string][]domain.Transaction{}}
	for _, a := range in.Accounts {
		b.account[a.ID] = a
	}
	for _, t := range in.Transactions {
		b.rows[t.AccountID] = append(b.rows[t.AccountID], t)
	}
	out := slices.Concat(
		b.checkTransfers(), b.checkTransactions(), b.checkBalances(), b.checkNetWorth(), b.checkStatements(),
		b.checkDueDates(), b.checkReserved(), checkBudgets(in.Budgets), checkGoals(in.Goals),
	)
	for i := range out {
		f := &out[i]
		f.ID = fmt.Sprintf("%s:%s", f.Check, f.EntityID)
		if len(f.Records) == 0 {
			f.Records = []string{f.EntityID}
		}
	}
	slices.SortStableFunc(out, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Check, b.Check), cmp.Compare(a.EntityID, b.EntityID))
	})
	return out
}

// total adds amounts without a limit on their size.
type total struct{ sum big.Int }

func (t *total) add(amount int64) { t.sum.Add(&t.sum, big.NewInt(amount)) }

func (t *total) is(amount int64) bool { return t.sum.IsInt64() && t.sum.Int64() == amount }

// minor returns the total, cut off at the largest amount there is.
func (t *total) minor() int64 {
	switch {
	case t.sum.IsInt64():
		return t.sum.Int64()
	case t.sum.Sign() < 0:
		return math.MinInt64
	default:
		return math.MaxInt64
	}
}

// checkTransactions looks at every row on its own: its account, its currency and its split.
func (b books) checkTransactions() []Finding {
	var out []Finding
	for _, t := range b.Transactions {
		found := Finding{Severity: SevWarning, EntityType: "transaction", EntityID: t.ID, Name: t.Desc, Currency: t.Amount.Currency}
		if t.HasSplits() {
			var lines total
			foreign := false
			for _, s := range t.Splits {
				lines.add(s.Amount.Amount)
				foreign = foreign || s.Amount.Currency != "" && s.Amount.Currency != t.Amount.Currency
			}
			f := found
			f.AmountMinor, f.OtherMinor = lines.minor(), t.Amount.Amount
			if !lines.is(t.Amount.Amount) {
				f.Check, f.Detail = CheckSplitSum, "the lines of the split add up to"
				out = append(out, f)
			}
			if foreign {
				f.Check, f.Detail = CheckSplitCurrency, "a line of the split is in another currency; the lines add up to"
				out = append(out, f)
			}
		}
		found.AmountMinor = t.Amount.Amount
		account, known := b.account[t.AccountID]
		switch {
		case !known:
			found.Check, found.Detail = CheckOrphanAccount, fmt.Sprintf("there is no account %q, so nothing counts", t.AccountID)
			out = append(out, found)
		case account.Currency != "" && t.Amount.Currency != account.Currency:
			found.Check, found.Detail = CheckCurrencyMismatch, fmt.Sprintf("the account is in %q, so nothing counts", account.Currency)
			out = append(out, found)
		}
	}
	return out
}

// checkBudgets flags limits that make the arithmetic meaningless.
func checkBudgets(budgets []domain.Budget) []Finding {
	var out []Finding
	for _, b := range budgets {
		if b.Limit.Amount <= 0 {
			out = append(out, Finding{
				Check:    CheckBudgetLimit,
				Severity: SevWarning, EntityType: "budget", EntityID: b.ID,
				Name: b.Name, Currency: b.Limit.Currency, AmountMinor: b.Limit.Amount, OtherMinor: 1,
				Detail: "the limit has to be at least the second figure",
			})
		}
	}
	return out
}

// checkGoals flags impossible or surprising goal arithmetic. Only financial
// goals carry money targets — checklist/milestone/habit kinds measure progress
// by tasks or check-ins and legitimately have zero amounts.
func checkGoals(goals []domain.Goal) []Finding {
	var out []Finding
	for _, g := range goals {
		if g.Kind != "" && g.Kind != domain.GoalKindFinancial {
			continue
		}
		switch {
		case g.TargetAmount.Amount <= 0 || g.CurrentAmount.Amount < 0:
			out = append(out, Finding{
				Check:    CheckGoalArithmetic,
				Severity: SevWarning, EntityType: "goal", EntityID: g.ID,
				Name: g.Name, Currency: g.TargetAmount.Currency,
				AmountMinor: g.CurrentAmount.Amount, OtherMinor: g.TargetAmount.Amount,
				Detail: "saved, against the target",
			})
		case g.CurrentAmount.Amount > g.TargetAmount.Amount:
			out = append(out, Finding{
				Check:    CheckGoalOverfunded,
				Severity: SevInfo, EntityType: "goal", EntityID: g.ID,
				Name: g.Name, Currency: g.TargetAmount.Currency,
				AmountMinor: g.CurrentAmount.Amount, OtherMinor: g.TargetAmount.Amount,
				Detail: "saved, against the target",
			})
		}
	}
	return out
}
