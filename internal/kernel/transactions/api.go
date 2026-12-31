// SPDX-License-Identifier: MIT

// Package transactions holds the business logic of the ledger: adding, editing, splitting, linking and finding transactions.
//
// What a transaction counts as is decided in one place for every area:
//
//   - Money moved between the household's own accounts and balance corrections are neither spending
//     nor income. A transaction that is left out of reports counts for nothing.
//   - Money back that is linked to its purchase makes that purchase smaller, on the day of the
//     purchase. It is no income. Money back marked on a transaction without a linked purchase
//     lowers spending in its category on its own day and is no income; once linked to a purchase,
//     the linked-refund rule applies and it is never counted twice. Other incoming money is income.
//   - Of a split only the parts that match count, when a view asks for categories, tags or people.
//   - An amount in another currency is converted and rounded once for the whole transaction. The
//     parts of a split share the converted amount. So parts add up to their transaction, and
//     transactions to their total.
//   - A transaction dated after today is listed and counts for nothing until its day.
//   - Without an exchange rate it is listed, counts for nothing, and its currency is named.
//
// Amounts are negative when money leaves an account, in the currency of the account, unless a
// comment says otherwise. Days are included at both ends of a period.
//
// A command needs a member who may edit and is refused with kernel.ErrForbidden otherwise. It fails
// with kernel.ErrNotFound when a record is gone and with kernel.ErrConflict when a transaction
// changed since its stamp was read. A command on several transactions does all of them or none.
package transactions

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with transactions.
type API interface {
	// Page returns the transactions of a view and what they come to. View.Review is ignored.
	Page(ctx context.Context, view View) (Page, error)
	// Review returns what still needs a decision, over the days of the view. Tiers holds them grouped
	// and unpaged; Rows holds them flat, sorted by View.Sort and View.Down, and paged by View.Limit and
	// View.Skip (all rows when Limit is 0). View.By and Days are ignored.
	Review(ctx context.Context, view View) (Review, error)
	// Calendar returns what each day and week of the view's last month came to, and the
	// transactions of View.Days.
	Calendar(ctx context.Context, view View) (Calendar, error)
	// Sum says what some of the matches of a view come to, by the same rules as Page.Answer. With a filter
	// that a split fits only in part, that part counts. Ids that do not match are left out.
	Sum(ctx context.Context, view View, transactionIDs []string) (Answer, error)
	// Export returns the chosen transactions as a CSV file, or all matches of the view when there
	// are no ids. Amounts are as booked, with their currency. A transfer is there with both sides, unless
	// the view is about accounts that have only one of them.
	Export(ctx context.Context, view View, transactionIDs []string) (File, error)

	// Transaction returns everything about one transaction. Either side of a transfer can be asked
	// for; the row then is that side.
	Transaction(ctx context.Context, transactionID string) (Details, error)
	// Refs returns transactions as they are now, for a command on matches that the page has not
	// shown. What is gone is left out.
	Refs(ctx context.Context, transactionIDs []string) ([]Ref, error)
	// Form returns what the form for a transaction shows. An empty id is a new one, filled in from
	// the seed; for an existing one the seed is ignored.
	Form(ctx context.Context, transactionID string, seed Seed) (Form, error)
	// Read says what AddLine would make of a line such as "42 Whole Foods yesterday". It works on
	// the device and saves nothing.
	Read(ctx context.Context, line string) (Reading, error)

	// Add creates a transaction. The household's rules fill in what the draft leaves empty; what a
	// person chose is never replaced. A payment that a person adds needs a category: when the draft has
	// none and it is not sure where the payment belongs, it is refused with ProblemCategory. What a file,
	// the assistant or a workflow adds without one is kept and waits in the review.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// AddLine creates a transaction from a line, under the given id. With asTyped the words become
	// the payee as they stand and the day is today. The amount is the one that was typed, in the currency and
	// the direction that were typed: a line that could mean two things is refused with what Reading.Problem
	// says, and one that needs a category like a draft in Add.
	AddLine(ctx context.Context, transactionID, line string, asTyped bool) (kernel.Receipt, error)
	// Edit replaces the details of a transaction. For a transfer, amount, day, note, people, cleared and
	// left out go over to the other side in the same commit, each only when it differs from what this side
	// had: two banks can give one transfer two days. Payee, category and ComesIn are ignored. The parts of
	// a split keep their shares when the amount changes, and add up to the new amount. When the
	// transaction was matched with a statement and its amount, day or account changes, the area of
	// accounts opens the match again and says so with accounts.NoticeReopened. A payment without a
	// category is refused with ProblemCategory, also when it had none before.
	Edit(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// Remove deletes transactions with everything that refers to them. The other side of a transfer
	// goes along. Files stay among the household's files. A match with a
	// statement is opened again as in Edit.
	Remove(ctx context.Context, transactions []Ref) (kernel.Receipt, error)

	// Filing returns what the drawer to choose a category shows. In a review, the view says which
	// transactions come before and after; otherwise it is ignored.
	Filing(ctx context.Context, transactionID string, view View) (Filing, error)
	// Categorize files transactions under one category and marks them as looked at. The parts of a
	// split are replaced by it. With a rule id it also adds the rule that files this payee the same
	// way from now on. Transfers are refused with ProblemTransferCategory.
	Categorize(ctx context.Context, choice Categorized) (kernel.Receipt, error)
	// CategorizeAll does several Categorize at once, all of them or none.
	CategorizeAll(ctx context.Context, choices []Categorized) (kernel.Receipt, error)
	// AskSmart asks the service for categories about all payments that wait for one and that neither a rule
	// nor the past knows, and keeps what it is sure of as suggestions with WhySmart. It sends the texts of
	// the payments and the names of the categories, and no text twice. It does nothing while there is no
	// service or it is off, while it is asked already, and for a minute after it failed. It fails when the
	// limit for the month does not allow the request. found is how many texts got a category.
	AskSmart(ctx context.Context) (found int, err error)
	// Accept marks transactions as looked at, with nothing else changed. They leave the review. A
	// payment that looked like a transfer and has no category goes on waiting for one; any other
	// without a category is refused with ProblemCategory.
	Accept(ctx context.Context, transactions []Ref) (kernel.Receipt, error)
	// Unfile takes the category off payments that the app filed by itself, Row.ByItself. They wait for one
	// again, and as long as such a payment has none, no other one of that payee is filed by habit. A rule
	// goes on filing. For any other payment it is refused with ProblemCategory.
	Unfile(ctx context.Context, transactions []Ref) (kernel.Receipt, error)
	// FileOld gives the payments that were there before each needed a category the one that is sure, and leaves
	// the others to the review. It is one step that can be undone, and each says so with Row.ByItself. It does
	// this once for a household, so what is undone stays undone. It is for the app itself, and not while other
	// devices may have sent something that is not here yet.
	FileOld(ctx context.Context) (OldFiled, error)
	// Snooze takes transactions out of the review for seven days, counted from today.
	Snooze(ctx context.Context, transactions []Ref) (kernel.Receipt, error)

	// SplitForm returns the parts of a split. For a transaction without parts it suggests those of
	// the last split with the same payee, scaled to this amount, or two empty lines. When something
	// of a split is in none of its parts, one empty line follows them, which gets the rest.
	SplitForm(ctx context.Context, transactionID string) (SplitForm, error)
	// CheckSplit says what Split would save, without saving it.
	CheckSplit(ctx context.Context, split Split) (SplitCheck, error)
	// Split saves the parts of a transaction. They have to add up to it, after one empty line got
	// the rest, and each needs a category. No lines at all takes the parts away; the category of the
	// first part that has one stays.
	Split(ctx context.Context, split Split) (kernel.Receipt, error)

	// Counterparts returns where the money of a transaction may have gone or come from.
	Counterparts(ctx context.Context, transactionID string) (Counterparts, error)
	// MakeTransfer joins a transaction with its other side, which it creates when there is none.
	// Categories, parts and links to a purchase or bill are taken off both.
	MakeTransfer(ctx context.Context, pairing Pairing) (kernel.Receipt, error)
	// MakeTransfers turns several transactions into transfers in one commit. When Other is nil on
	// an item, a unique exact same-currency opposite-sign match on AccountID within the transfer
	// window is paired; multiple matches are refused with ProblemPairAmbiguous, and when none match
	// NewID is created as the other side.
	MakeTransfers(ctx context.Context, pairings []Pairing) (kernel.Receipt, error)
	// EndTransfer turns both sides of a transfer into payments of their own. They have no category and
	// wait for one in the review. No balance changes, and neither does a payment that is no transfer.
	EndTransfer(ctx context.Context, transaction Ref) (kernel.Receipt, error)

	// LinkOffer returns what a transaction can belong to, likely ones first in each group. search
	// looks in names and amounts of everything that could be linked; empty, only likely ones come.
	LinkOffer(ctx context.Context, transactionID, search string) ([]LinkGroup, error)
	// Link says what a transaction belongs to. A link that is there already is no error.
	Link(ctx context.Context, link Link) (kernel.Receipt, error)
	// Unlink takes such a link away. For a purchase group only this transaction leaves it, and a
	// group of one is dissolved. A payment leaves the due date of a bill as recurring.API.Unmatch says: with
	// Due that one only, else all of the bill.
	Unlink(ctx context.Context, link Link) (kernel.Receipt, error)
	// Group counts two or more transactions as one purchase, under the given id. Transfers are
	// refused with ProblemGroupTransfer, and transactions of another group with ProblemGrouped.
	Group(ctx context.Context, groupID string, transactions []Ref) (kernel.Receipt, error)

	// PreviewChange says what Change would do.
	PreviewChange(ctx context.Context, change Change) (ChangePreview, error)
	// Change sets the same details on several transactions.
	Change(ctx context.Context, change Change) (kernel.Receipt, error)
	// SetLeftOut leaves a transaction out of budgets and reports, or counts it again. Balances do
	// not change. Both sides of a transfer change.
	SetLeftOut(ctx context.Context, transaction Ref, leftOut bool) (kernel.Receipt, error)
	// SetMoneyBack marks an incoming payment as money back without a linked purchase (so it lowers
	// spending in its category on its own day instead of counting as income), or clears that mark.
	// Outgoing payments, transfers and balance corrections are refused with ProblemLinkWay. Turning
	// it on clears an income category so a spending category can be chosen.
	SetMoneyBack(ctx context.Context, transaction Ref, moneyBack bool) (kernel.Receipt, error)
	// SetAdjustment marks a transaction as a balance or market adjustment (so it adjusts the account
	// balance without counting as money in or spent), or turns it back into a regular transaction.
	// Transfers, splits, zero-amount rows and statement reconciliation adjustments are refused.
	SetAdjustment(ctx context.Context, transaction Ref, adjustment bool) (kernel.Receipt, error)

	// AttachReceipt adds a file that is kept already to a transaction. Twice the same is no error.
	AttachReceipt(ctx context.Context, transactionID string, receipt Receipt) (kernel.Receipt, error)
	// TakeOffReceipt takes a file off a transaction. The file stays.
	TakeOffReceipt(ctx context.Context, transactionID, fileID string) (kernel.Receipt, error)

	// Templates returns the saved templates by name.
	Templates(ctx context.Context) ([]Template, error)
	// SaveTemplate makes a template of a transaction, named after its payee. Transfers are refused
	// with ProblemTemplateTransfer, and a template identical to one already saved with ProblemTemplateExists.
	SaveTemplate(ctx context.Context, templateID, transactionID string) (kernel.Receipt, error)
	// RemoveTemplate deletes a template. Transactions made from it stay.
	RemoveTemplate(ctx context.Context, templateID string) (kernel.Receipt, error)

	// SavedAnswers returns what saved views come to, by the id of the view: the answer of Page to
	// SavedAnswer.View. One that is gone is left out. With a member, a view that names no members is
	// about that member; one that names some stays as it was saved.
	SavedAnswers(ctx context.Context, viewIDs []string, memberID string) (map[string]SavedAnswer, error)
	// SaveView keeps the filters, order and time of a view under a name. A view that has the name
	// already, without regard to case, is replaced and keeps its id.
	SaveView(ctx context.Context, viewID, name string, view View) (kernel.Receipt, error)
	// ForgetView deletes a saved view, and its limit.
	ForgetView(ctx context.Context, viewID string) (kernel.Receipt, error)
	// RemoveLimit takes the limit of a saved view away. No new ones are made; a budget does that.
	RemoveLimit(ctx context.Context, viewID string) (kernel.Receipt, error)
}

// Ref is a transaction as it was when the page read it.
type Ref struct {
	ID    string
	Stamp kernel.Stamp
}

// Choice is a record to choose from.
type Choice struct{ ID, Name string }

// TimeKind is a way of saying which days a view covers.
type TimeKind string

// The kinds of time.
const (
	// ThisMonth is the calendar month of today, whenever that is. It is the zero value.
	ThisMonth TimeKind = ""
	// Month and Year are the calendar month and year of From. Without From they move with today: Year
	// is this year, and Month the one that is Time.Months before this one.
	Month TimeKind = "month"
	Year  TimeKind = "year"
	// Months are the current calendar month and those before it, as many as Time.Months.
	Months  TimeKind = "months"
	AllDays TimeKind = "all"
	// Days are From to To. A zero one leaves that end open.
	Days TimeKind = "days"
)

// Time is which days a view covers.
type Time struct {
	Kind     TimeKind
	Months   int
	From, To time.Time
}

// Flow is which way money goes.
type Flow string

// The flows. As a filter, zero is all of them.
const (
	Out        Flow = "out"
	In         Flow = "in"
	Moved      Flow = "moved"
	Correction Flow = "correction"
)

// State is a condition of a transaction to filter by. Zero is any.
type State string

// The states.
const (
	Uncleared   State = "open"
	Cleared     State = "cleared"
	LeftOut     State = "left-out"
	WithReceipt State = "receipt"
	// Unpaired are transfers whose other side does not exist in the household's records.
	Unpaired State = "unpaired"
	// Uneven are splits whose parts do not add up to the transaction.
	Uneven State = "uneven"
	// Sorted are payments that FileOld gave a category, and that nobody has confirmed or changed since.
	Sorted State = "sorted"
)

// By is how a list is ordered or grouped.
type By string

// The orders.
const (
	// ByDay is newest first, in groups of a day. It is the zero value.
	ByDay By = ""
	// ByCategory, ByShop and ByAccount are groups, the largest total first regardless of its sign,
	// each with its newest transactions first. A split stands in the group of each of its parts.
	ByCategory By = "category"
	ByShop     By = "shop"
	ByAccount  By = "account"
	// ByAmount is one group, the largest amount first regardless of its sign, compared in the
	// household's currency. Amounts without an exchange rate come last.
	ByAmount By = "amount"
)

// Sort is what a table is sorted by.
type Sort string

// The orders of a table.
const (
	// SortUsual puts payments that have no category yet first, and everything newest first. It is the
	// zero value.
	SortUsual Sort = ""
	SortDay   Sort = "day"
	// SortPayee goes by the payee, and by the other account for a transfer.
	SortPayee    Sort = "payee"
	SortCategory Sort = "category"
	SortAccount  Sort = "account"
	// SortMember goes by the names of Row.Members where Row.ForOthers says to show them.
	SortMember Sort = "member"
	// SortAmount goes by the amount with its sign, in the household's currency.
	SortAmount Sort = "amount"
)

// Waiting is which part of the review a view asks for.
type Waiting string

// The parts of the review.
const (
	NotWaiting    Waiting = ""
	AllWaiting    Waiting = "waiting"
	TransfersOnly Waiting = "transfers"
)

// None stands in CategoryIDs for no category and in MemberIDs for nobody in particular.
const None = "none"

// Elsewhere matches spending filed in income categories or income filed in spending categories,
// counted line by line just as Categories totals them.
type Elsewhere string

// The kinds of Elsewhere. Zero is any.
const (
	ElsewhereSpending Elsewhere = "spending"
	ElsewhereIncome   Elsewhere = "income"
)

// Side selects spending or income by accounting classification, counted line by line.
type Side string

// The kinds of Side. Zero is any.
const (
	SideSpending Side = "spending"
	SideIncome   Side = "income"
)

// View is what a page looks at. All filters have to match; within one list any of them is enough.
type View struct {
	Time Time
	// Search looks for the text, without regard to case, in the payee, what the bank wrote, the
	// note, tags, the names of the account and the category and the household's own text fields, and
	// for an amount that is written the same. A split is found by the category of any part, as a whole.
	Search string
	// Shop is a payee as the household names it, with the household's rules for names applied.
	Shop string
	// AccountIDs also match payments that are linked to an account that is a debt.
	AccountIDs []string
	// BankID and Kind are the bank and the kind of the account.
	BankID string
	Kind   AccountKind
	// CategoryIDs include their subcategories. None matches what Row.Category is empty for, which
	// transfers and corrections never are asked about.
	CategoryIDs []string
	// Elsewhere matches spending in income categories or income in spending categories, by line.
	Elsewhere Elsewhere
	// Side selects spending or income by accounting classification, by line.
	Side      Side
	MemberIDs []string
	Tags      []string
	// BudgetID matches what counts toward the budget: its categories and tags, for its owner.
	BudgetID string
	EventID  string
	// BillID matches payments joined to a bill by link, booking or match.
	BillID string
	// ImportID matches what one import brought in.
	ImportID string
	Flow     Flow
	State    State
	Source   Source
	// Min and Max are in the household's currency, without a sign, and both included; their Currency
	// may be left empty. An amount without an exchange rate does not match either.
	Min, Max *money.Money
	Review   Waiting

	By By
	// Table asks for one list instead of groups, GroupAll, in the order of Sort. Down turns that order
	// round, and does nothing to SortUsual. What cannot be compared stays last. By is then ignored.
	Table bool
	Sort  Sort
	Down  bool
	// Days are the days whose transactions Calendar returns. Duplicates are ignored and at most
	// MaxCalendarDays are kept.
	Days []time.Time
	// Limit is how many transactions to return; 0 is 50. In groups other than days it is ignored,
	// and each group has at most ten.
	Limit int
	// Skip is how many to leave out before those, for the next page of a list by day, by amount or of a
	// table. When fewer match, the last page is returned.
	Skip int
}

// MaxCalendarDays is the most days Calendar returns transactions for at once.
const MaxCalendarDays = 62

// The problems commands report.
const (
	ProblemAmount   = "transactions.problem.amount"   // missing or not above zero
	ProblemTooLarge = "transactions.problem.tooLarge" // exceeds money.MaxMinor
	ProblemNoAmount = "transactions.problem.noAmount" // the line has no amount in it
	// A line that could mean two things, or is written as no amount is, reports one of these.
	ProblemAmounts       = "transactions.problem.amounts"       // several numbers can be the amount; args: a currency for the example
	ProblemDayOrAmount   = "transactions.problem.dayOrAmount"   // args: the number
	ProblemSign          = "transactions.problem.sign"          // args: a sign, the currencies here that it fits, one of them
	ProblemNoAccountIn   = "transactions.problem.noAccountIn"   // args: a currency as it was typed, without an account
	ProblemTwoCurrencies = "transactions.problem.twoCurrencies" // args: both
	ProblemMoves         = "transactions.problem.moves"         // the line is about a transfer
	ProblemCommas        = "transactions.problem.commas"        // a comma where no thousands end
	ProblemDecimals      = "transactions.problem.decimals"      // args: how many the currency has, an int, and the currency
	ProblemWhole         = "transactions.problem.whole"         // args: a currency without decimals

	ProblemPayee     = "transactions.problem.payee"     // neither a payee nor a category
	ProblemAccount   = "transactions.problem.account"   // missing, gone or archived
	ProblemCurrency  = "transactions.problem.currency"  // args: the currency the account needs
	ProblemReceived  = "transactions.problem.received"  // needed between two currencies
	ProblemCategory  = "transactions.problem.category"  // missing, gone or archived
	ProblemDirection = "transactions.problem.direction" // the category is for the other direction
	ProblemMember    = "transactions.problem.member"
	ProblemEvent     = "transactions.problem.event"
	ProblemEventName = "transactions.problem.eventName"
	ProblemDay       = "transactions.problem.day"
	ProblemCustom    = "transactions.problem.custom" // Field is "custom.<key>"

	ProblemTransferCategory = "transactions.problem.transferCategory"

	ProblemSplitLines   = "transactions.problem.splitLines"   // fewer than two
	ProblemSplitRest    = "transactions.problem.splitRest"    // more than one line is empty
	ProblemSplitShort   = "transactions.problem.splitShort"   // args: money.Money that is missing
	ProblemSplitOver    = "transactions.problem.splitOver"    // args: money.Money that is too much
	ProblemSplitZero    = "transactions.problem.splitZero"    // a line gets nothing
	ProblemSplitBalance = "transactions.problem.splitBalance" // a transfer or a correction

	ProblemPairSame      = "transactions.problem.pairSame"      // both sides are in one account
	ProblemPairTaken     = "transactions.problem.pairTaken"     // the other side is paired already
	ProblemPairWay       = "transactions.problem.pairWay"       // both go the same way
	ProblemPairAmount    = "transactions.problem.pairAmount"    // one currency, two amounts
	ProblemPairAmbiguous = "transactions.problem.pairAmbiguous" // more than one possible match on that account
	ProblemLinkCurrency  = "transactions.problem.linkCurrency"  // money back in another currency
	ProblemLinkWay       = "transactions.problem.linkWay"       // the direction does not fit the link
	ProblemLinkTaken     = "transactions.problem.linkTaken"     // the bill or money back has a link

	ProblemGroupFew         = "transactions.problem.groupFew" // fewer than two
	ProblemGroupTransfer    = "transactions.problem.groupTransfer"
	ProblemGrouped          = "transactions.problem.grouped"
	ProblemTemplateExists   = "transactions.problem.templateExists"
	ProblemTemplateTransfer = "transactions.problem.templateTransfer"
	ProblemViewName         = "transactions.problem.viewName"
	ProblemNothingChosen    = "transactions.problem.nothingChosen"
)

// The notices commands give.
const (
	// NoticeSkipped says how many transactions did not get the category of a Change. Args: count.
	NoticeSkipped = "transactions.notice.skipped"
	// NoticeMoneyBack says that a payment lost an income category, because it is money back, and
	// NoticeMoneyBacks that several did. Any command that puts one there can give it. Args: none, and the count.
	NoticeMoneyBack  = "transactions.notice.moneyBack"
	NoticeMoneyBacks = "transactions.notice.moneyBacks"
	// NoticeSystemTag says that one or more tags CashFlux uses itself were left out. Args: none.
	NoticeSystemTag = "transactions.notice.systemTag"
)
