// SPDX-License-Identifier: MIT

// Package recurring holds the business logic of bills, subscriptions and other recurring transactions.
//
// api.go holds the interface and the types of its commands, views.go those of what pages show.
//
// page.go lists the items, agenda.go what is due, forecast.go plays it against the cash there is,
// moves.go does that with one payment on another day, and
// review.go gathers what the app noticed; read.go loads the records for them.
//
// forms.go saves items, schedule.go knows which due dates are dealt with, pay.go books payments,
// match.go finds them among the transactions, price.go takes over new prices, watch.go keeps track
// of detected charges, and setaside.go keeps the goal that saves for a yearly bill.
//
// A due date is dealt with once it is booked by the app, matched to a transaction, or marked as
// paid. The app never books one that is dealt with, and the next due date of an item only moves
// past those that are: formal/recurring/Occurrence.tla.
package recurring

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/billmatches"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read and do.
type API interface {
	// Page returns everything the page shows: the items and what they add up to, what is overdue, a
	// forecast, what is due in the days of the view, and what the app noticed.
	Page(ctx context.Context, view View) (Page, error)
	// Review returns what the app noticed. It reads through all transactions, so a page asks for it
	// apart from Page.
	Review(ctx context.Context) (Review, error)
	// Item returns everything about one item. The id is that of the item, of its bill, or of a debt
	// with a minimum payment.
	Item(ctx context.Context, id string) (Detail, error)
	// ItemOn returns everything about one item, selecting the exact scheduled occurrence on day on
	// Detail.Bill when day is non-zero and found. When day is zero it behaves like Item.
	ItemOn(ctx context.Context, id string, day time.Time) (Detail, error)
	// Choices returns what the form and the filters offer.
	Choices(ctx context.Context) (Choices, error)
	// Later suggests bills to ask another day for, the one that helps most first.
	Later(ctx context.Context) ([]LaterDay, error)
	// Moves plays one open due date of a bill on every day it could be paid, from today to Opening.Until.
	// Nothing is saved. It is empty for a bill that does not take cash, such as one charged to a card.
	// A due date that Forecast.Events does not have is refused with ProblemNotDue.
	Moves(ctx context.Context, billID string, due time.Time) ([]Moved, error)
	// Export returns what a view shows as CSV with day, name, amount and currency: the days from From
	// to To, or what is ahead when both are zero.
	Export(ctx context.Context, view View) ([]byte, error)
	// Form returns an item as its form shows it.
	Form(ctx context.Context, id string) (Form, error)

	// Add creates an item. One with the name of something cancelled is in use again.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Edit replaces the details of an item. Whether it is paused stays as it is.
	Edit(ctx context.Context, form Form) (kernel.Receipt, error)
	// Remove deletes an item and what the app keeps for it: matches, the goal that saves for it
	// and price reminders. Booked transactions stay.
	Remove(ctx context.Context, id string) (kernel.Receipt, error)
	// Pause suspends an item, or resumes it.
	Pause(ctx context.Context, id string, paused bool) (kernel.Receipt, error)

	// Pay books the payment of one due date. A due date that is already dealt with is left alone,
	// so asking twice books once.
	Pay(ctx context.Context, payment Payment) (Paid, error)
	// MarkPaid records that one due date of a bill is paid, without booking anything. The bill is
	// "recurring:" and the id of an item, or the id of an account with a minimum payment.
	MarkPaid(ctx context.Context, billID string, due time.Time) (kernel.Receipt, error)
	// MarkAllPaid does that for several at once, with one undo.
	MarkAllPaid(ctx context.Context, bills ...Bill) (kernel.Receipt, error)
	// Skip leaves out one due date of an item, one that is still open: nothing is booked, nobody is asked
	// about it any more, and it counts in no forecast. The next one comes as always. The receipt undoes it.
	Skip(ctx context.Context, itemID string, due time.Time) (kernel.Receipt, error)
	// Move puts the next open due date of an item on another day; its own day puts it back. The payment
	// keeps its place in the rhythm, so the one after it is due as always. Item says in Movable which
	// days are allowed: from today on, after the due date before it and before the one after it.
	Move(ctx context.Context, itemID string, due, to time.Time) (kernel.Receipt, error)
	// SetKeep says how much cash the household wants to have at all times; zero for nothing.
	SetKeep(ctx context.Context, amount money.Money) (kernel.Receipt, error)
	// PostDue books everything that is due by today for the items that post themselves. An item
	// that cannot be booked is reported as a notice and stays due; the others go on. A due date whose
	// booking somebody took back is left to them: it stays due, and Pay books it.
	PostDue(ctx context.Context) (Posted, error)
	// Match looks for transactions that pay a due date, as it happens after every command that
	// changes transactions.
	Match(ctx context.Context) (kernel.Receipt, error)
	// Unmatch says that a transaction is not the payment of the bill it was matched to: of one due date when
	// Match has a day, else of all that it was matched to, and the receipt says how many. They are open again
	// and not matched a second time.
	Unmatch(ctx context.Context, match Match) (kernel.Receipt, error)

	// AcceptPrice makes a new price the expected amount, and optionally raises a budget by the
	// difference.
	AcceptPrice(ctx context.Context, change PriceChange) (kernel.Receipt, error)
	// QuestionPrice creates a task to cancel or downgrade. It is done by itself when the old price
	// is charged again or the item is deleted.
	QuestionPrice(ctx context.Context, question PriceQuestion) (kernel.Receipt, error)

	// Track turns a detected charge into an item and matches the charges it was detected from.
	Track(ctx context.Context, charge Charge) (kernel.Receipt, error)
	// Dismiss says that something found does not repeat, so that it is not shown again. The name is
	// what the person saw. Restore takes that back.
	Dismiss(ctx context.Context, signature, name string) (kernel.Receipt, error)
	Restore(ctx context.Context, signature string) (kernel.Receipt, error)
	// Confirm says that a charge is a subscription, whatever its name looks like.
	Confirm(ctx context.Context, name string) (kernel.Receipt, error)
	// Cancel records that subscriptions were cancelled today. Known ones get the new date.
	Cancel(ctx context.Context, names ...string) (kernel.Receipt, error)
	// CancelItem records an item-scoped cancellation for one recurring schedule without affecting
	// other schedules that share the same name.
	CancelItem(ctx context.Context, id string) (kernel.Receipt, error)
	// Uncancel takes that back by item ID when one matches, or otherwise by name.
	Uncancel(ctx context.Context, nameOrID string) (kernel.Receipt, error)
	// Ignore stops showing a detected charge as a subscription.
	Ignore(ctx context.Context, name string) (kernel.Receipt, error)
	// Unignore takes that back.
	Unignore(ctx context.Context, name string) (kernel.Receipt, error)

	// UseCard sets the account of a bill without one to the card that made its payments.
	UseCard(ctx context.Context, itemID, cardID string) (kernel.Receipt, error)
	// DismissCardOffer stops offering a card for a bill without an account.
	DismissCardOffer(ctx context.Context, itemID string) (kernel.Receipt, error)
}

// Draft is an item as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID   string
	Name string
	// Amount is negative for a bill and positive for income.
	Amount  money.Money
	Cadence domain.RecurringCadence
	// NextDue is zero for today.
	NextDue time.Time
	// MonthDays are the two days of an item that comes twice a month. Form fills them in. Empty stands for
	// the day of NextDue and the one half a month away: the 1st and the 15th, or the 10th and the 25th.
	MonthDays  domain.MonthDays
	AccountID  string
	CategoryID string
	// PaysAccountID is the loan or card that a bill pays, whatever its amount, and PaysNoDebt says that it
	// pays none. Form fills in the debt that the bill is taken to pay when nobody has said, and saving
	// keeps it. Income has neither.
	PaysAccountID string
	PaysNoDebt    bool
	// PostsItself books the item on its due date. It needs an account.
	PostsItself bool
	// PaidByBiller means that the biller collects the money, so nobody has to pay by hand.
	PaidByBiller bool
	// SetAside saves for a bill that comes four times a year or yearly with a goal of its own.
	SetAside bool
	// Service lists the item on the accounts page as a service of Provider.
	Service  bool
	Provider string
	// PaidWith is the transaction that a new bill was made from, if any. It belongs to the bill from
	// the start, whatever the bill is called.
	PaidWith string
}

// Form is a saved item with the stamp that Edit checks.
type Form struct {
	Draft
	Stamp  kernel.Stamp
	Paused bool
}

// Payment is one due date to book.
type Payment struct {
	ID  string
	Due time.Time
	// Amount is what was paid, above zero and in the currency of the account; zero for the expected
	// amount.
	Amount money.Money
	// On is the day it was paid; zero for today.
	On time.Time
	// AccountID is where it was paid from, or where it went; empty for the account of the item.
	AccountID string
	// Note goes on the transaction when it is booked on another day than it is due, to say which due
	// date it is for.
	Note string
	// UseAmount makes Amount the expected amount of the item from now on.
	UseAmount bool
}

// Bill is one due date of a bill, as in Due.
type Bill struct {
	ID  string
	Due time.Time
}

// Paid is the outcome of Pay.
type Paid struct {
	kernel.Receipt
	// Already is set when the due date was dealt with before, so nothing was booked.
	Already bool
}

// Posted is the outcome of PostDue.
type Posted struct {
	kernel.Receipt
	// Count is the number of due dates that were booked.
	Count int
}

// Match is what Unmatch takes apart.
type Match = billmatches.Match

// PriceChange is a new price to accept.
type PriceChange struct {
	ID string
	// Price is what is charged now, above zero and in the currency of the item.
	Price money.Money
	// BudgetID names the budget to raise by the difference, as shown to the person. Empty raises
	// none. The command is refused when the item now counts towards another budget.
	BudgetID string
}

// PriceQuestion asks for a task about a higher price.
type PriceQuestion struct {
	TaskID string
	ID     string
	// OldPrice is what was charged before, above zero and in the currency of the item.
	OldPrice money.Money
}

// Charge is a repeating charge that the app detected.
type Charge struct {
	// ID is that of the item to create. It comes from kernel.NewID.
	ID   string
	Name string
	// Amount is negative for a bill. It is converted when the account has another currency.
	Amount   money.Money
	Cadence  domain.RecurringCadence
	LastSeen time.Time
	// Day is the day of the month it usually falls on, when it comes monthly or more rarely, and MonthDays
	// are its two days when it comes twice a month.
	Day       int
	MonthDays domain.MonthDays
	AccountID string
	// TransactionIDs are the charges it was detected from.
	TransactionIDs []string
}

// The problems this area reports.
const (
	ProblemName         = "recurring.problem.name"
	ProblemAmount       = "recurring.problem.amount"
	ProblemTooLarge     = "recurring.problem.tooLarge"
	ProblemCurrency     = "recurring.problem.currency"     // args: account name, its currency
	ProblemItemCurrency = "recurring.problem.itemCurrency" // args: the currency of the item
	ProblemCadence      = "recurring.problem.cadence"
	ProblemMonthDays    = "recurring.problem.monthDays"  // two days that are not two dates in every month
	ProblemNotThatDay   = "recurring.problem.notThatDay" // the next date is on neither of the two days
	ProblemAccount      = "recurring.problem.account"
	ProblemCategory     = "recurring.problem.category"
	ProblemDirection    = "recurring.problem.direction" // a bill is not filed in a category for income
	ProblemDebt         = "recurring.problem.debt"      // what a bill pays has to be a loan or card in use, and not where it is paid from
	ProblemNeedsAccount = "recurring.problem.needsAccount"
	ProblemPaused       = "recurring.problem.paused"     // args: name
	ProblemNoDate       = "recurring.problem.noDate"     // args: name
	ProblemNotDue       = "recurring.problem.notDue"     // args: name, date
	ProblemNotNext      = "recurring.problem.notNext"    // args: name, the day of the payment that can be moved
	ProblemMoveDay      = "recurring.problem.moveDay"    // args: name, the first and the last allowed day
	ProblemCannotMove   = "recurring.problem.cannotMove" // args: name; the payment after it is due today or was before
	ProblemRate         = "recurring.problem.rate"       // args: currency
	ProblemMatched      = billmatches.ProblemNone        // the transaction is not matched to a bill
	ProblemBudget       = "recurring.problem.budget"
	ProblemRange        = "recurring.problem.range"
)

// The notices this area sends.
const (
	// NoticeNotPosted: args are the name and the due date.
	NoticeNotPosted = "recurring.notice.notPosted"
	// NoticeQuestionDone: a price reminder is done because its item was deleted. Args: the name.
	NoticeQuestionDone = "recurring.notice.questionDone"
	// NoticeUnmatched: a payment was taken off more than one due date. Args: how many.
	NoticeUnmatched = billmatches.NoticeSeveral
)
