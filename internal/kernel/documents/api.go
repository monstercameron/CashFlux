// SPDX-License-Identifier: MIT

// Package documents holds the business logic of importing statements and other files, and their history.
//
// What every import can be relied on for:
//
//   - Nothing twice. The import remembers for each line of a file which transaction it became or
//     was found to be. That holds after the transaction is renamed, moved to another account,
//     merged or deleted, and when two devices add the same import.
//   - Nothing silent. Every line of a file is in exactly one of the four states, and Counts add up
//     to the lines of the file. What is not among them, such as a worksheet without payments, is in LeftOut. Add is refused while one line or question is without an answer.
//   - One step back. Add and TakeBack are one commit each, with everything they cause: links,
//     splits, set-aside money, tasks and what the rules did.
//   - Agreed to. ReadWithService sends to an AI service only what an Offer named that a person has just
//     agreed to. AskSmart sends the texts of lines and the names of categories, and only to the service
//     that the person switched on for that in Settings.
//
// An import that is not finished belongs to the household: it is there on every device. Its lines
// are kept. Its file is kept only while a service can still read it, which ends when the import is added or
// thrown away, or when a copy in Files was asked for.
//
// Amounts are negative when money leaves an account. They are in the currency of the account and
// never converted, so no exchange rate can be missing. A line in another currency is a line that
// cannot be read. Days are midnight UTC, and included at both ends of a period.
//
// A command needs a member who may edit and is refused with kernel.ErrForbidden otherwise. It fails
// with kernel.ErrNotFound when the import, a line or an account is gone, and commands of a review
// with ProblemFinished once the import was added.
package documents

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with imports.
type API interface {
	// Page returns the imports, latest first. The search looks in names of files and accounts. The
	// answer and the concerns are about the whole household, whatever the view asks for.
	Page(ctx context.Context, view View) (Page, error)
	// Review returns an import that is not finished, compared with the transactions as they are now.
	// For a finished one it fails with kernel.ErrNotFound.
	Review(ctx context.Context, importID string) (Review, error)
	// Details returns an import that was added, also when it was taken back later.
	Details(ctx context.Context, importID string) (Details, error)

	// Read reads a file on the device and keeps it as an unfinished import under the given id, which
	// comes from kernel.NewID. Reading into an import that has not been read yet takes its place;
	// into any other one it is refused with ProblemFinished. A file that was imported before saves
	// nothing, and the outcome says which import that is, unless that one was taken back. A file
	// only a service can read is kept unread. Every other failure saves nothing and is one of the
	// problems about files below.
	Read(ctx context.Context, importID string, file File) (Outcome, error)
	// Offer says what a service would get, and what that costs. It sends and saves nothing.
	Offer(ctx context.Context, importID string, ask Ask) (Offer, error)
	// ReadWithService sends what the offer named, once. An agreement that was used, or that was made
	// for something else, is refused with ProblemAgreed. The answer of the service is read like a
	// file, in one commit: all its lines are there, for every account of a statement, or none is. They
	// take the place of those the import had, with what a person said about them. When anything fails
	// the import stays as it was.
	ReadWithService(ctx context.Context, importID string, agreed Agreed) (Outcome, error)
	// AskSmart asks the service that the person switched on for categories about the new lines that have
	// none, and keeps what it is sure of as proposals. Without one, while it is blocked or asked already,
	// for a file that is not read and for a question that it had before it does nothing. found is how many
	// texts got a category.
	AskSmart(ctx context.Context, importID string) (found int, err error)

	// Answer settles how the whole file is read, and reads its lines anew. What a person decided
	// about a line stays where the line still says the same. The answer is remembered for this
	// account and kind of file. A choice that was not offered is refused with ProblemChoice.
	Answer(ctx context.Context, importID string, question QuestionKind, choice string) (kernel.Receipt, error)
	// SetColumns says which column of the file is what, counted from 0, and works like Answer.
	// Without a day, a text and either an amount or money out or in it is refused with
	// ProblemColumns.
	SetColumns(ctx context.Context, importID string, columns map[Column]int) (kernel.Receipt, error)
	// SetStatement gives the balances a statement states when the file does not. Nil leaves one out.
	SetStatement(ctx context.Context, importID string, start, end *money.Money) (kernel.Receipt, error)

	// Decide gives the same answer for one or more lines, all or none. An answer that does not fit
	// a line is refused with ProblemDecision.
	Decide(ctx context.Context, importID string, decision Decision, lineIDs ...string) (kernel.Receipt, error)
	// EditLine changes what a line says, or adds a line when the id is new. The line is then
	// compared again. What the file said stays in Line.Raw.
	EditLine(ctx context.Context, importID string, line LineEdit) (kernel.Receipt, error)
	// Categorize sets the category of new lines, or of lines of a receipt. An empty category takes
	// it away.
	Categorize(ctx context.Context, importID, categoryID string, lineIDs ...string) (kernel.Receipt, error)
	// FileRest puts what the lines of a receipt leave open up to its total under a category.
	FileRest(ctx context.Context, importID, categoryID string) (kernel.Receipt, error)

	// Add books the new lines, links and splits what was found, and finishes the import. seen is the
	// stamp of the review a person looked at: when the same review would now say something else it
	// fails with kernel.ErrConflict and books nothing. While Counts.Need is not 0 or a question is
	// open it is refused with ProblemOpen.
	Add(ctx context.Context, importID string, seen kernel.Stamp) (kernel.Receipt, error)
	// TakeBack removes what an import added, undoes its links and splits, and brings back what it took out. Nothing else changes,
	// and the lines stay to be read. What happens to transactions somebody changed since is said by
	// changed. An import from an earlier version that did not mark its transactions is refused with
	// ProblemOld.
	TakeBack(ctx context.Context, importID string, changed Changed) (kernel.Receipt, error)
	// Discard throws an unfinished import away. A copy in Files stays.
	Discard(ctx context.Context, importID string) (kernel.Receipt, error)
}

// Choice is something to choose, such as an account or a category.
type Choice struct{ ID, Name string }

// Kind says what a file holds.
type Kind string

// The kinds of file.
const (
	Statement Kind = "statement" // transactions of one account
	Receipt   Kind = "receipt"   // one purchase with its parts
	Orders    Kind = "orders"    // several purchases from one shop
)

// Counts say what became of the lines. New, Here, Left and Need always add up to Lines, which
// includes lines a person added.
type Counts struct{ Lines, New, Here, Left, Need int }

// File is something to import.
type File struct {
	// Name is empty for pasted text.
	Name, MIME string
	Data       []byte
	// FileID is a file that is already among the household's files. Data is ignored then.
	FileID string
	// AccountID is where the lines belong. Empty: the file says it, or it becomes a question.
	AccountID string
	// TransactionID makes it a receipt for that payment.
	TransactionID string
	// Keep puts a copy in Files.
	Keep bool
	// Smart keeps the file while the import is unfinished so that Smart+ can read it through Offer and
	// ReadWithService even when this device read it (for example a CSV or OFX file).
	Smart bool
}

// Outcome is what reading came to.
type Outcome struct {
	kernel.Receipt
	// ImportID is the import to show: the one that was asked for, or the one this file already is.
	ImportID string
	// Known is when the file was imported before. Zero: never. Finished says whether that import is
	// finished, and so whether to show its details or its review.
	Known    time.Time
	Finished bool
	// NeedsService: the file is kept, and can only be read by a service. ServiceToo: it was read here, and
	// a service that is set up can read it as well.
	NeedsService, ServiceToo bool
	// Others is how many more imports the file became, because it has as many more accounts or worksheets.
	// They are in the list of imports. Those that were taken back do not count.
	Others int
	// Sheets says that they are worksheets, and not accounts that the file names.
	Sheets bool
}

// Ask says what a service should do.
type Ask string

// The things to ask a service for.
const (
	AskRead       Ask = "read"       // read the file
	AskCategories Ask = "categories" // suggest a category for the new lines that have none
)

// Agreed stands for what one Offer named: the file, what is asked, and the service that gets it. It is
// good for that once, for an hour.
type Agreed string

// Through says how a service is reached, and Blocked why nothing can be sent now.
type (
	Through = aidesk.Through
	Blocked = aidesk.Blocked
)

// What an Offer says about the service. Package aidesk explains each.
const (
	OwnKey = aidesk.OwnKey
	Server = aidesk.Server

	BlockedOff     = aidesk.BlockedOff
	BlockedKey     = aidesk.BlockedKey
	BlockedRefused = aidesk.BlockedRefused
	BlockedOffline = aidesk.BlockedOffline
	BlockedLimit   = aidesk.BlockedLimit
	BlockedPrice   = aidesk.BlockedPrice
	BlockedCost    = aidesk.BlockedCost
)

// Offer is what a service would get.
type Offer struct {
	Agreed        Agreed
	Ask           Ask
	File, Service string
	Through       Through
	// Picture is true for a picture and false for another file. Size is what would be sent of it.
	Picture bool
	Size    int64
	// Lines is how many texts would be sent when asking for categories, or how many lines the file has
	// the way it was Read already. The service would replace those, with what a person said about Answered
	// of them.
	Lines, Answered int
	Read            bool
	// ReadBy is the service that read those lines, and empty when the device did.
	ReadBy string
	// Locked: the file is protected. Only one that opens without a password can be read.
	Locked bool
	// Cost is an estimate, rounded up. Nil when the price is not known.
	Cost    *money.Money
	Blocked Blocked
}

// QuestionKind is something about the whole file.
type QuestionKind string

// The questions about a file, in the order to ask them.
const (
	QuestionAccount QuestionKind = "account" // options are accounts
	QuestionOrder   QuestionKind = "order"   // options are the days Example could be: "2006-01-02"
	QuestionDecimal QuestionKind = "decimal" // options are the amounts Example could be
	// QuestionWord is there for each word that says the direction of lines, which is Example, such as "Af". It
	// is open while neither the app nor the balances of the file explain it. The options begin with "in:",
	// "out:" and "either:": lines with a word that can be both are asked about one by one.
	QuestionWord QuestionKind = "word"
	// QuestionSign is there when nothing else in the file says the direction. The options are "minus" and
	// "plus", the sign of a purchase.
	QuestionSign    QuestionKind = "sign"
	QuestionReceipt QuestionKind = "receipt" // options are "yes" and "no": is this text one receipt
	// QuestionEnd is there for a file that ends too early, so that payments may be missing. The only
	// option is "accept". Example is the last whole day before the end as "2006-01-02", empty while no
	// day can be read. It is asked for every such file anew. Of a file with several accounts it is on the
	// import of the last one, as further accounts may be missing as well, or on each import of a table
	// that mixes their lines.
	QuestionEnd QuestionKind = "end"
	// QuestionSums is there when the lines that a service read miss the balances of the statement, by
	// Amount: something was left out or read wrongly. The only option is "accept". It goes away when a line
	// is corrected and they agree.
	QuestionSums QuestionKind = "sums"
)

// The options that are words. The page has the text for them; Choice.Name is empty.
const (
	SignMinus = "minus"
	SignPlus  = "plus"
	Yes       = "yes"
	No        = "no"
	Accept    = "accept"
)

// Question is one thing about the file that a person can settle or change.
type Question struct {
	Kind QuestionKind
	// Example comes from the file, such as "03/04".
	Example string
	Options []Choice
	// Chosen is the answer that holds now, given or found in the file.
	Chosen string
	// Open: neither the file nor a person has settled it. Add waits for it.
	Open bool
	// Older is for QuestionEnd: the file goes from new to old, so that what may be missing is older than
	// Example and not newer.
	Older bool
	// Amount is for QuestionSums: positive when the lines come to more than the statement.
	Amount *money.Money
}

// Column is what a column of a file can be.
type Column string

// The columns that matter.
const (
	ColumnDay    Column = "day"
	ColumnText   Column = "text"
	ColumnAmount Column = "amount"
	ColumnOut    Column = "out"
	ColumnIn     Column = "in"
)

// MoneyBack reports whether a line as it is filled in is booked as money back, unless AsIncome says otherwise.
func (r Review) MoneyBack(e LineEdit) bool {
	return e.Amount != nil && e.Amount.IsPositive() && e.FromAccountID == "" && slices.Contains(r.MoneyBackIn, e.CategoryID)
}

// FileColumn is a column of the file: its heading, or its first value when it has none.
type FileColumn struct {
	Name string
	// Is is what it is read as, or empty.
	Is Column
}

// Review is an import that is not finished.
type Review struct {
	Row
	Today   time.Time
	Stamp   kernel.Stamp
	CanEdit bool
	// AccountID and Currency are empty while the account is not known.
	AccountID, Currency string
	Questions           []Question
	// Columns are there for files with columns. ColumnsOpen: they were not recognized, and Add waits.
	Columns              []FileColumn
	ColumnsOpen          bool
	Accounts, Categories []Choice
	// MoneyBackIn has the ids of the Categories in which money that comes in is money back: those for spending. It
	// is empty for a debt that still keeps what is owed above zero.
	MoneyBackIn []string
	// NoCategory is how many new lines have no category.
	NoCategory int
	// TookBack is how many lines have a Line.TookBack that nobody has answered. Add does not wait for them.
	TookBack int
	Sums     Sums
	// Check is nil when no balance is known.
	Check *Check
	// NotCompared is NoticeNotCompared when the statement gives balances and they were not compared.
	NotCompared *kernel.Notice
	// LeftOut says what of the file is in none of its imports, one for each NoticeLeft code. It is on the
	// first import of a file.
	LeftOut []kernel.Notice
	Lines   Lines
	// ReadsAgain: the file is still there, and AskRead can be asked for once more.
	ReadsAgain bool
	// SameIDs are the lines that can all be answered with Same, each with its first Other.
	SameIDs []string
	// Receipt is there for a receipt.
	Receipt *ReceiptSheet
}

// Lines are the lines of a file by what becomes of them, each in the order of the file. Need is in
// the order to ask.
type Lines struct{ Need, New, Here, Left []Line }

// Sums are what adding would do, from the new lines alone. Both sums are zero or above.
type Sums struct {
	In, Out money.Money
	// Before and After are the balance of the account, After also without what is taken out. For a debt they are
	// what is owed, zero or above, and Owed is true. Nil when the account or its balance is not known.
	Before, After *money.Money
	Owed          bool
}

// Check compares all lines that belong to the account with the balances a statement gives.
type Check struct {
	Start, End *money.Money
	From, To   time.Time
	// Off is by how much the lines miss the end: positive when they come to more. Nil unless both
	// balances are known.
	Off *money.Money
	// Line is the number of the line where a balance written beside the lines stops adding up. 0: it
	// adds up, or there is none.
	Line int
}

// State says what becomes of a line.
type State string

// The states of a line.
const (
	StateNeed State = "need"
	StateNew  State = "new"  // it will be booked, or was
	StateHere State = "here" // it is a transaction that was there before
	StateLeft State = "left" // a person left it out, or the bank says that it did not happen: Line.CalledOff
)

// Doubt is the question a line has.
type Doubt string

// The questions, in the order to ask them. An exact match of the bank's own number, or of account,
// day, amount and original text, is no question.
const (
	DoubtUnreadable Doubt = "unreadable" // Problem says why
	DoubtSame       Doubt = "same"       // a transaction with this amount, up to 5 days away or with another name, such as a bill marked as paid
	DoubtDeleted    Doubt = "deleted"    // it was imported before and deleted, on Line.Deleted
	DoubtCalledOff  Doubt = "calledOff"  // another file says that the bank called it off: Line.CalledOff and CalledOffIn
	DoubtTransfer   Doubt = "transfer"   // the opposite amount in another account of the household
	DoubtReceipt    Doubt = "receipt"    // a receipt that waits for such a payment
	DoubtPayment    Doubt = "payment"    // which payment a receipt or an order is for
)

// Unreadable says why a line cannot be read.
type Unreadable string

// The reasons.
const (
	UnreadableDay      Unreadable = "day"
	UnreadableAmount   Unreadable = "amount"
	UnreadableText     Unreadable = "text"
	UnreadableCurrency Unreadable = "currency" // Line.Currency is not that of the account
	UnreadableShort    Unreadable = "short"    // it has fewer columns than the others
	// UnreadableDirection: the file does not say whether money came or went.
	UnreadableDirection Unreadable = "direction"
	UnreadableStrange   Unreadable = "strange" // a service read a day that does not fit the statement
)

// Line is one line of a file, or one that a person added.
type Line struct {
	ID string
	// Number is its place in the file, from 1. 0: a person added it.
	Number int
	// Raw is what the file says.
	Raw string
	// Day is zero and Amount nil while they cannot be read.
	Day      time.Time
	Text     string
	Amount   *money.Money
	Currency string // only for UnreadableCurrency
	// CalledOff is the word of the bank for a payment that did not happen, such as "DECLINED". Such a line starts
	// out as left out. Separate adds it all the same. With DoubtCalledOff it is the word in another file, CalledOffIn.
	CalledOff, CalledOffIn string
	// TookBack is there when the bank called the line off and its payment is in the books, because an earlier file
	// had it. In Details it is there when the payment was taken out.
	TookBack *TookBack
	// CategoryID may be empty: a line without a category holds nothing up.
	CategoryID, Category string
	// MoneyBack says that it comes in under a category for spending, so it is booked as money back: it lowers what
	// was spent there and is no income. LineEdit.AsIncome says otherwise.
	MoneyBack bool
	// ProposedCategoryID and ProposedCategory name a category an AI service proposed and nobody has
	// accepted yet. A proposal is never booked until a person accepts or chooses it.
	ProposedCategoryID, ProposedCategory string
	// FromAccountID is the account that paid when the line is a payment to a card or loan.
	FromAccountID string
	State         State
	// Doubt is only there in StateNeed. Problem belongs to DoubtUnreadable, Deleted to
	// DoubtDeleted, and Others are what the line was compared with, the likeliest first.
	Doubt   Doubt
	Problem Unreadable
	Deleted time.Time
	Others  []Other
	// TransactionID is what the line became or was found to be. Empty when that is gone.
	TransactionID string
}

// TookBack is a payment in the books that the bank took back.
type TookBack struct {
	// Payment is nil when several can be it. Then none is named, and nothing can be taken out.
	Payment *Other
	// Side is the other side when it is one side of a transfer. It is taken out as well, unless SideStays: a file of
	// its own account has it, and it goes on as a payment of its own.
	Side      *Other
	SideStays bool
	// Matched: a finished match with a statement counts on it, and opens again when it is taken out.
	Matched bool
	// Answer is what a person said: TakeOut, Leave when it stays in the books, or nothing yet.
	Answer DecisionKind
}

// Other is a transaction a line may be.
type Other struct {
	TransactionID       string
	Name, Account       string
	AccountID, Category string
	Day                 time.Time
	Amount              money.Money
	Source              domain.TxnSource
	ImportID, File      string // the import it came with
	Shop, WaitingFrom   string // for a receipt: its shop and the import it waits in
}

// DecisionKind is an answer about lines.
type DecisionKind string

// The answers.
const (
	// Same: the line is TransactionID, or its first Other when that is empty. For a receipt or an
	// order that payment is split by its parts.
	Same DecisionKind = "same"
	// Separate: it is a payment of its own, whatever it was compared with. For DoubtDeleted it is
	// booked again.
	Separate DecisionKind = "separate"
	// Transfer: it is one transfer with TransactionID, or with AccountID, where the other side is
	// booked too.
	Transfer DecisionKind = "transfer"
	// Leave: it is not booked. A payment that the bank took back stays in the books.
	Leave DecisionKind = "leave"
	// TakeOut: Line.TookBack.Payment is taken out of the books with this import. TakeBack brings it back.
	TakeOut DecisionKind = "take-out"
	// Wait: a receipt or order is kept until its payment comes in.
	Wait DecisionKind = "wait"
	// Paid: a receipt or order is booked as a payment from AccountID, such as the wallet.
	Paid DecisionKind = "paid"
	// Again takes an answer back: the line is compared again.
	Again DecisionKind = "again"
)

// Decision is what a person says about lines.
type Decision struct {
	Kind                     DecisionKind
	TransactionID, AccountID string
}

// LineEdit is a line as filled in on a form. An id that is new, from kernel.NewID, adds a line.
type LineEdit struct {
	ID                        string
	Day                       time.Time
	Text                      string
	Amount                    *money.Money
	CategoryID, FromAccountID string
	// AsIncome books what comes in under a category for spending as income, and not as money back. It says
	// nothing about any other line.
	AsIncome bool
}

// ReceiptSheet is what a receipt says.
type ReceiptSheet struct {
	Shop  string
	Day   time.Time
	Total money.Money
	// Rest is what its lines leave open up to the total, such as tax. It can be below zero.
	Rest  money.Money
	Lines []ReceiptLine
}

// ReceiptLine is one line of a receipt. Its amount is above zero for something bought.
type ReceiptLine struct {
	ID, Text                             string
	CategoryID, Category                 string
	ProposedCategoryID, ProposedCategory string
	Amount                               money.Money
}

// Details is an import that was added.
type Details struct {
	Row
	CanEdit   bool
	AccountID string
	// FileID is the copy in Files, if there is one.
	FileID string
	Check  *Check
	// NotCompared and LeftOut are as in Review.
	NotCompared *kernel.Notice
	LeftOut     []kernel.Notice
	Lines       Lines
	// NoLines: it is from an earlier version, which kept only how many there were.
	NoLines bool
	// Changed is how many of its transactions were changed or deleted since, Ticked how many of them
	// all are matched with a statement. Such a match opens again when they are taken back.
	Changed, Ticked int
	// CanTakeBack is false after that, for ProblemOld, and for who may only look.
	CanTakeBack bool
	TakenBackAt time.Time
}

// Changed says what TakeBack does with transactions somebody changed since they were added.
type Changed string

// The ways to deal with changed transactions.
const (
	// ChangedAsk is refused with ProblemChanged when there are any, or some that are matched with a
	// statement.
	ChangedAsk    Changed = ""
	ChangedKeep   Changed = "keep"   // they stay, and belong to no import any more
	ChangedRemove Changed = "remove" // they go like the others
)

// The problems about a file. Field is "file" and the first argument is the name of the file.
const (
	ProblemKind     = "documents.problem.kind"     // nothing that can be read
	ProblemDamaged  = "documents.problem.damaged"  // broken in the middle
	ProblemLocked   = "documents.problem.locked"   // it needs a password
	ProblemSize     = "documents.problem.size"     // args: name, limit in bytes
	ProblemLines    = "documents.problem.lines"    // args: name, limit
	ProblemEmpty    = "documents.problem.empty"    // no line in it
	ProblemHoldings = "documents.problem.holdings" // it belongs in Investments
	ProblemBackup   = "documents.problem.backup"   // it is a backup of CashFlux
)

// The problems with a service. The first argument is the name of the file.
const (
	ProblemAgreed  = "documents.problem.agreed"
	ProblemOffline = "documents.problem.offline"
	// ProblemMeanwhile: its lines were read again or somebody said something about them while the service read.
	// What they said stays, and nothing of the answer is used.
	ProblemMeanwhile = "documents.problem.meanwhile"
	ProblemKey       = "documents.problem.key"    // the service refused the key
	ProblemLimit     = "documents.problem.limit"  // for this month, and it is reached
	ProblemCost      = "documents.problem.cost"   // it can be more than is left of the limit
	ProblemPrice     = "documents.problem.price"  // there is a limit, and nobody knows what the model costs
	ProblemAnswer    = "documents.problem.answer" // it answered nothing that can be used
	ProblemLong      = "documents.problem.long"   // the file has more in it than one answer can hold
	ProblemCredit    = "documents.problem.credit" // the account at the service has none left
	ProblemBusy      = "documents.problem.busy"   // for a while
	// ProblemSettings: AI is off, or its address, key or model cannot be used as it is set.
	ProblemSettings = "documents.problem.settings"
	// ProblemService: it did not answer as it should, and nobody knows more.
	ProblemService = "documents.problem.service"
)

// The problems of a review and of an import.
const (
	ProblemChoice   = "documents.problem.choice"
	ProblemColumns  = "documents.problem.columns"
	ProblemDecision = "documents.problem.decision"
	ProblemOpen     = "documents.problem.open" // args: lines and questions without an answer
	ProblemFinished = "documents.problem.finished"
	ProblemOld      = "documents.problem.old"
	ProblemChanged  = "documents.problem.changed" // args: how many

	ProblemDay      = "documents.problem.day"
	ProblemText     = "documents.problem.text"
	ProblemAmount   = "documents.problem.amount"   // missing or zero
	ProblemCurrency = "documents.problem.currency" // args: the currency of the account
	ProblemCategory = "documents.problem.category" // gone or archived
	ProblemFrom     = "documents.problem.from"     // the paying account is the same one, gone or archived
)
