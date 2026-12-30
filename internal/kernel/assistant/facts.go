// SPDX-License-Identifier: MIT

package assistant

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Fact is one sentence the kernel has to say. The page finds the words for its Kind, and the Kind
// says which of the fields it uses; the others are zero.
type Fact struct {
	Kind FactKind
	// Name, Other and Was are names of records or shops.
	Name, Other, Was string
	// Amount and Than are never negative. Where a sum of several currencies cannot be complete,
	// Missing follows as a fact of its own.
	Amount, Than money.Money
	Count        int
	// Day and Until are both included.
	Day, Until time.Time
	// Currencies are the ones without an exchange rate.
	Currencies []string
}

// FactKind says what a Fact is about.
type FactKind string

// Questions to begin with. All of them can be answered on the device, except those about a page.
const (
	StartSpendable     FactKind = "start.spendable"     // what can be spent
	StartBills         FactKind = "start.bills"         // which bills are due
	StartAfford        FactKind = "start.afford"        // whether Amount can be spent in the month of Day
	StartCategory      FactKind = "start.category"      // what was spent on Name last month
	StartSubscriptions FactKind = "start.subscriptions" // what the subscriptions cost
	StartBudget        FactKind = "start.budget"        // how to keep to the budget Name
	StartGoal          FactKind = "start.goal"          // how to reach the goal Name
	StartFinding       FactKind = "start.finding"       // what to do about the finding about Name
	StartCredit        FactKind = "start.credit"
	StartRules         FactKind = "start.rules"
	StartHealth        FactKind = "start.health"
	StartReport        FactKind = "start.report"
	StartAllocate      FactKind = "start.allocate"
)

// What looks unusual. Each kind is also a check that can be switched off. With Count above 1 and no
// Name the fact stands for that many findings of its kind.
const (
	// FoundDuplicate: Count payments of Amount to Name on Day that may be the same one. Which ones
	// are still open is decided in internal/dedupe.
	FoundDuplicate FactKind = "found.duplicate"
	// FoundUnpaid: the bill Name of Amount was due on Day, before today, and is not dealt with.
	FoundUnpaid FactKind = "found.unpaid"
	// FoundDearer: the repeating payment Name went up from Than to Amount.
	FoundDearer FactKind = "found.dearer"
	// FoundLarge: the payment of Amount to Name on Day is far above what is usual for its category.
	FoundLarge FactKind = "found.large"
	// FoundNew: Name took Amount for the first time on Day and it looks like a subscription.
	FoundNew FactKind = "found.new"
	// FoundFee: the account Name was charged fees or interest of Amount since the first of the month.
	FoundFee FactKind = "found.fee"
	// FoundMoved: the balance of the account Name changed by Amount since Day, unusual for it.
	FoundMoved FactKind = "found.moved"
	// FoundOldBalance: the balance of the account Name needs confirming, the last time was on Day.
	FoundOldBalance FactKind = "found.balance"
	// FoundShort: on Day the account Name is expected to be Amount below zero.
	FoundShort FactKind = "found.short"
	// FoundOverdrawn: the account Name is Amount below zero on Day, today.
	FoundOverdrawn FactKind = "found.overdrawn"
	// FoundOverLimit: the card Name owes Amount more than its limit on Day, today.
	FoundOverLimit FactKind = "found.limit"
	// FoundUnsorted: Count payments, Amount together, have no category.
	FoundUnsorted FactKind = "found.unsorted"
)

// Answers from the device. An answer is one or a few of them, the answer itself first.
const (
	// SaySpendable: Amount can be spent until Until, as on Home. SayShort: Amount is missing until
	// Until.
	SaySpendable FactKind = "say.spendable"
	SayShort     FactKind = "say.short"
	// SayKeepShort follows SaySpendable when bills and goals are covered, and Amount is missing of what
	// the household wants to have at all times.
	SayKeepShort FactKind = "say.keepShort"
	// SayCash: Amount is in cash and savings at the end of today.
	SayCash FactKind = "say.cash"
	// SayWorth: the net worth is Amount, SayOwed that it is Amount below zero.
	SayWorth FactKind = "say.worth"
	SayOwed  FactKind = "say.owed"
	// SayMadeOf follows them: the household owns Amount and owes Than.
	SayMadeOf FactKind = "say.madeOf"
	// SayAccount: the account Name holds Amount in its own currency. SayDebt: Amount is owed on it.
	// SayOverdrawn: it is one for cash and Amount below zero.
	SayAccount   FactKind = "say.account"
	SayDebt      FactKind = "say.debt"
	SayOverdrawn FactKind = "say.overdrawn"
	// SaySpent: Amount was spent on Name, on everything without a Name, from Day to Until. Refunds
	// lower it, transfers and later days do not count. SaySpentNothing: nothing was.
	SaySpent        FactKind = "say.spent"
	SaySpentNothing FactKind = "say.spentNothing"
	// SayMore, SayLess and SaySame compare what was said with the same number of days before, from
	// Day to Until. Amount is the difference.
	SayMore FactKind = "say.more"
	SayLess FactKind = "say.less"
	SaySame FactKind = "say.same"
	// SayMost: the most was spent on the category Name, Amount from Day to Until. It has no Name when that
	// was without a category.
	SayMost FactKind = "say.most"
	// SayLargest: the largest payment is Amount to Name on Day. SayOutOf follows it and SayMost: it is out of Amount
	// spent from Day to Until.
	SayLargest FactKind = "say.largest"
	SayOutOf   FactKind = "say.outOf"
	// SayPaid: Amount was paid to Name on Day. SayReceived: Amount came from Name on Day.
	// These and SayLargest are in the currency of the payment, and without a Name when it has none.
	SayPaid     FactKind = "say.paid"
	SayReceived FactKind = "say.received"
	// SayHealth: the financial health score is Count of 100, and Other its band as Health names it.
	// SayNoHealth: there is no score yet. There is one on Day, when that is not zero.
	SayHealth   FactKind = "say.health"
	SayNoHealth FactKind = "say.noHealth"
	// SayBills: Count bills, Amount together, are due until Until. SayNoBills: none is. SayBill: the
	// next one is Name, Amount, on Day. SayBillSince: no other follows Name, Amount, which was due on Day
	// and may still be booked.
	SayBills     FactKind = "say.bills"
	SayNoBills   FactKind = "say.noBills"
	SayBill      FactKind = "say.bill"
	SayBillSince FactKind = "say.billSince"
	// SayLate: Count bills are late, Amount together. The oldest is Name, and was due on Day.
	SayLate FactKind = "say.late"
	// SayBudget: Amount is left of the budget Name until Until. The everyday amount of the flex method has no
	// Name, and budgets.EverydayID as its Other, here and in FigureBudget and SayUnknown. SayBudgetOver: it is over by Amount.
	SayBudget     FactKind = "say.budget"
	SayBudgetOver FactKind = "say.budgetOver"
	// SayBudgetShort: Amount is still to be set aside for the budget Name, which is one for saving, until
	// Until. SayBudgetMet: Amount is set aside for it, which is all it asks for.
	SayBudgetShort FactKind = "say.budgetShort"
	SayBudgetMet   FactKind = "say.budgetMet"
	// The same at the end of Day, which has passed.
	SayBudgetWas      FactKind = "say.budgetWas"
	SayBudgetWasOver  FactKind = "say.budgetWasOver"
	SayBudgetWasShort FactKind = "say.budgetWasShort"
	SayBudgetWasMet   FactKind = "say.budgetWasMet"
	// SayNoFigures: nothing came in or went out in the month of Day, or it has not begun. SayNoBudgets and
	// SayNoGoals: there is none.
	SayNoFigures FactKind = "say.noFigures"
	SayNoBudgets FactKind = "say.noBudgets"
	SayNoGoals   FactKind = "say.noGoals"
	// SayGoal: the goal Name has Amount of Than. SayGoalBy: with its part every month it is reached in the
	// month of Day.
	SayGoal   FactKind = "say.goal"
	SayGoalBy FactKind = "say.goalBy"
	// SayGoalOpen: the goal Name has Amount, and no target.
	SayGoalOpen FactKind = "say.goalOpen"
	// SaySubscriptions: Count subscriptions cost Amount a month.
	SaySubscriptions FactKind = "say.subscriptions"
	// SayAfford: Amount can be paid in the month of Day, now when that is zero, and Than is still there
	// to spend after it, as on Planning. SayNotAfford: Than is missing. Until is the last day of this
	// month, for which the figures on what there is now hold. SayAffordBy: Amount fits in the month of
	// Day for the first time. SayAffordSooner: Amount fits in the month of Day, now when that is zero, with
	// Than left, and not in the later month asked for. SayNoPace: nothing can be said about later months before Day, because there
	// is no usual month yet.
	SayAfford       FactKind = "say.afford"
	SayNotAfford    FactKind = "say.notAfford"
	SayAffordBy     FactKind = "say.affordBy"
	SayAffordAsk    FactKind = "say.affordAsk"
	SayAffordSooner FactKind = "say.affordSooner"
	SayNoPace       FactKind = "say.noPace"
	// SayFindings: Count things look unusual. SayTasks: Count to-dos are open.
	SayFindings FactKind = "say.findings"
	SayTasks    FactKind = "say.tasks"
	// SayMissing: amounts in Currencies are left out, for want of an exchange rate. SayUnknown: the
	// figure cannot be worked out at all because of them.
	SayMissing FactKind = "say.missing"
	SayUnknown FactKind = "say.unknown"
	// SayUnchecked: some payments could not be checked, for want of an exchange rate for Currencies.
	SayUnchecked FactKind = "say.unchecked"
	// CannotSay: the device has no answer to this question.
	CannotSay FactKind = "say.cannot"
)

// Changes the service can propose. Amounts are in the currency of the account.
const (
	// ChangeTask adds the to-do Name, due on Day when that is not zero.
	ChangeTask FactKind = "change.task"
	// ChangePayment adds a payment of Amount to Name on Day from the account Other.
	ChangePayment FactKind = "change.payment"
	// ChangeIncome adds an income of Amount from Name on Day to the account Other.
	ChangeIncome FactKind = "change.income"
	// ChangeCategory puts the payment of Amount to Name on Day into the category Other instead of
	// Was, which is empty when it has none.
	ChangeCategory FactKind = "change.category"
	// ChangeMerge keeps one of Count entries of Amount to Name on Day.
	ChangeMerge FactKind = "change.merge"
	// ChangeRule puts payments whose shop contains Name into the category Other from now on.
	ChangeRule FactKind = "change.rule"
	// ChangeTransfer moves Amount from the own account Name to the own account Other on Day. Than is what
	// arrives there at the saved exchange rate, when that account is in another currency.
	ChangeTransfer FactKind = "change.transfer"
	// ChangeBalance sets the balance of the account Name from Than to Amount.
	ChangeBalance FactKind = "change.balance"
	// ChangeGoal sets Amount aside for the goal Name in the account Other.
	ChangeGoal FactKind = "change.goal"
)

// Figures behind an answer that no answer above says the same way.
const (
	FigureSpent     FactKind = "figure.spent"     // spending on Name, on everything without one
	FigureIncome    FactKind = "figure.income"    // income
	FigureCash      FactKind = "figure.cash"      // cash and savings
	FigureOverdrawn FactKind = "figure.overdrawn" // Count overdrawn accounts
	FigureBills     FactKind = "figure.bills"     // Count bills
	FigureLate      FactKind = "figure.late"      // Count bills that are late
	FigureAside     FactKind = "figure.aside"     // what is set aside for goals
	FigureGoals     FactKind = "figure.goals"     // what goals ask for this month
	FigurePlanned   FactKind = "figure.planned"   // what was shared out and still has to be transferred
	FigureKept      FactKind = "figure.kept"      // what the household wants to have at all times
	FigureAfter     FactKind = "figure.after"     // what there is to spend after paying Amount
	FigureWorth     FactKind = "figure.worth"     // net worth
	FigureDebt      FactKind = "figure.debt"      // total debt owed
	FigureAccount   FactKind = "figure.account"   // the balance of the account Name
	FigureBudget    FactKind = "figure.budget"    // what is left of the budget Name
	FigureGoal      FactKind = "figure.goal"      // what the goal or the savings budget Name has
	FigurePayment   FactKind = "figure.payment"   // the payment to Name on Day
	// FigureSubscriptions: what Count subscriptions cost a month.
	FigureSubscriptions FactKind = "figure.subscriptions"
)

// Habits. A habit is said when it held in each of the last three whole months.
const (
	// HabitWeekend: Amount more is spent on a day of the weekend than on another day.
	HabitWeekend FactKind = "habit.weekend"
	// HabitPayday: Amount more a day is spent in the three days after an income.
	HabitPayday FactKind = "habit.payday"
)

// Owner is the page a figure or a check belongs to.
type Owner string

// The owners.
const (
	OfHome         Owner = "home"
	OfTransactions Owner = "transactions"
	OfAccounts     Owner = "accounts"
	OfBills        Owner = "recurring"
	OfBudgets      Owner = "budgets"
	OfGoals        Owner = "goals"
	OfWorth        Owner = "networth"
	OfPlanning     Owner = "planning"
	OfTasks        Owner = "todo"
)
