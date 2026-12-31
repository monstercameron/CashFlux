// SPDX-License-Identifier: MIT

package transactions

import (
	"path"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Details is everything about one transaction.
type Details struct {
	Row
	Today   time.Time
	CanEdit bool
	// Twice says that it was probably entered more than once, and Unpaired that it is a transfer
	// without its other side.
	Twice, Unpaired bool
	// BankText is what the bank wrote, when it differs from the payee.
	BankText string
	Note     string
	Tags     []string
	// MemberIDs holds the ids of Row.Members in the same order.
	MemberIDs []string
	// AccountOwnerID is the sole owner of the account, or empty for a shared or joint account.
	AccountOwnerID string
	// Source is empty when nobody noted it, which is not the same as SourceManual. AgreedBy is the
	// member who agreed to what the assistant added, or empty when the history does not say.
	Source   Source
	AgreedBy string
	// ImportID and ImportName are the import it came with, RuleID the rule that chose its category.
	ImportID, ImportName string
	RuleID               string
	// ImportForm is what kind of file the import was, and ReadBy the AI service that read it. ReadBy is empty
	// when the device did.
	ImportForm FileForm
	ReadBy     string
	// MatchedOn is the day of the statement it was matched with, or zero.
	MatchedOn time.Time
	// Lines are the parts of a split.
	Lines     []Line
	OtherSide *Row
	Belongs   []Belongs
	Receipts  []Receipt
	Fields    []customfields.Def
	Custom    map[string]any
	Usual     *Usual
	Similar   *Similar
	// CanSplit is not set for transfers and corrections. CanTransfer is set for what Counterparts
	// can be asked about. CanCategorize is on the embedded Row. HasBill says that an existing bill
	// is linked to, booked, or matches this payment. CanToggleAdjustment reports whether this row
	// can be marked or unmarked as a balance/market adjustment.
	CanSplit, CanTransfer, HasBill, CanToggleAdjustment bool
	// NextBillDay is the suggested first due date strictly after Today when turning this payment
	// into a recurring bill, advancing by whole months with month-end clamping.
	NextBillDay time.Time
}

// FileForm is a kind of file that transactions come from.
type FileForm string

// The kinds of files. FormOther is a file whose name does not say.
const (
	FormOther       FileForm = ""
	FormTable       FileForm = "csv"
	FormBank        FileForm = "bank" // OFX or QFX
	FormSpreadsheet FileForm = "sheet"
	FormPDF         FileForm = "pdf"
	FormPicture     FileForm = "picture"
)

// formOf reads the kind of a file from its name.
func formOf(name string) FileForm {
	switch strings.ToLower(path.Ext(name)) {
	case ".csv", ".tsv", ".txt":
		return FormTable
	case ".ofx", ".qfx", ".qbo":
		return FormBank
	case ".xlsx", ".xls":
		return FormSpreadsheet
	case ".pdf":
		return FormPDF
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".heic":
		return FormPicture
	}
	return FormOther
}

// Line is a part of a split.
type Line struct {
	// ID is unique within the split.
	ID                   string
	CategoryID, Category string
	// MemberID is empty when the part is for the same people as the transaction.
	MemberID, Member string
	Amount           money.Money
}

// LinkKind is what a transaction can belong to.
type LinkKind string

// The kinds. A purchase and the money back for it are linked from either end.
const (
	LinkBill   LinkKind = "bill"
	LinkRefund LinkKind = "refund"
	LinkDebt   LinkKind = "debt"
	// LinkOrder is a purchase made of several transactions, LinkGoal the goal that paid for it,
	// LinkEvent an event and LinkHolding the investment that paid it out. LinkOffer and Link do not
	// take these four; Unlink takes LinkOrder and LinkEvent.
	LinkOrder   LinkKind = "order"
	LinkGoal    LinkKind = "goal"
	LinkEvent   LinkKind = "event"
	LinkHolding LinkKind = "holding"
	// LinkShared is a household shared cost split from this payment.
	LinkShared LinkKind = "shared"
)

// Belongs is one thing a transaction belongs to.
type Belongs struct {
	Kind LinkKind
	// RecordID is the bill, the debt's account, the other transaction, or the group, goal, event or
	// holding, and Due the due date of a bill.
	RecordID  string
	Name      string
	Due       time.Time
	Amount    *money.Money
	CanUnlink bool
	// OtherCurrency is set on LinkRefund when the purchase and refund are in different currencies,
	// so the refund is not taken off the purchase inside the link. RefundMarked says whether the
	// refund is marked as money back so that it counts on its own.
	OtherCurrency bool
	RefundMarked  bool
}

// Receipt is a file with a transaction.
type Receipt struct {
	FileID string
	Name   string
	MIME   string
}

// Usual is what a payee costs, from what was spent there in the last twelve calendar months up to
// today, in the currency of the transaction. It is nil with fewer than three payments.
type Usual struct {
	// Low and High hold the middle half of the payments. Both are above zero.
	Low, High money.Money
	Count     int
	Total     money.Money
	// Listed is how many transactions opening the shop for the same twelve calendar months shows,
	// or 0 when the shop has transactions in more than one currency.
	Listed int
}

// Seed is what a link fills into the form for a new transaction. What does not exist is ignored.
type Seed struct {
	AccountID, CategoryID, EventID, TemplateID string

	MemberIDs []string
	Payee     string
	// Line is read as in Read, and fills in what the others leave empty.
	Line string
	// AmountText is a raw amount from a link, parsed in the currency of the chosen account when
	// Amount is nil.
	AmountText string
	Amount     *money.Money
	Day        time.Time
}

// Draft is a transaction as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// Amount is above zero, in the currency of the account. ComesIn says which way it goes. Nil is
	// an empty field.
	Amount  *money.Money
	ComesIn bool
	// MoneyBack marks an incoming payment as money back without a linked purchase so it takes a
	// spending category and lowers spending on its own day instead of counting as income.
	MoneyBack bool
	// Received is what arrives on the other side of a transfer between two currencies.
	Received   *money.Money
	Payee      string
	CategoryID string
	AccountID  string
	Day        time.Time
	Note       string
	Tags       []string
	// MemberIDs are the people it is for; none is everyone.
	MemberIDs []string
	EventID   string
	// NewEvent is an event that does not exist yet, instead of EventID. It is created on Day together with
	// the transaction, and its ID comes from kernel.NewID when the form opens. An event with this name is taken
	// instead when there is one.
	NewEvent *Choice
	Cleared  bool
	LeftOut  bool
	// Custom holds the values of the household's own fields by key.
	Custom map[string]any
}

// Edit is a changed transaction. Stamp is the one the form was opened with. FormStamp, when set,
// also covers the other side of a transfer and the entry's event, refund and purchase-group links.
type Edit struct {
	Draft
	Stamp     kernel.Stamp
	FormStamp kernel.Stamp
}

// Form is what the form for a transaction shows.
type Form struct {
	// Edit is filled in: for a new transaction the day is today, and the account the one of the
	// seed, else the member's default, else the household's, else the first one in use.
	Edit
	// Transfer says that it is one, between AccountID and OtherAccount. Paired says that both
	// sides of the transfer exist. Between two currencies Received is asked for. CanTransfer says
	// that an existing non-transfer can be turned into one.
	Transfer     bool
	Paired       bool
	CanTransfer  bool
	OtherAccount string
	TwoCurrency  bool
	// SeededAccount and SeededCategory report that the form's AccountID or CategoryID came from
	// the Seed passed to Form, so payee autofill must not overwrite them.
	SeededAccount  bool
	SeededCategory bool
	// Split says that the category is chosen by its parts and cannot be set here.
	Split bool
	// IsRefund says that this transaction is money back linked to its purchase, so spending
	// categories stay valid when ComesIn is true. OtherCurrencyRefund says that every refund link
	// on it is in another currency, so the link does not take it off the purchase and the Money
	// back switch stays offered.
	IsRefund            bool
	OtherCurrencyRefund bool
	// MatchedOn is the day of the statement it was matched with, or zero.
	MatchedOn time.Time
	// Payees are the last 50, the latest first.
	Payees []Payee
	// Accounts are those in use. For an existing transaction only those in its currency.
	Accounts []AccountChoice
	// Spending and Income are the categories for each direction, in the order of their tree.
	Spending, Income []Choice
	Members, Events  []Choice
	// Tags are all that the household uses. Those of the transaction are Draft.Tags.
	Tags         []string
	Fields       []customfields.Def
	HasTemplates bool
}

// Payee is somebody the household paid or was paid by, with how the last transaction was filed. Its
// category and account are empty when they are not in use any more.
type Payee struct {
	Name                  string
	CategoryID, AccountID string
	ComesIn               bool
}

// AccountChoice is an account for a transaction.
type AccountChoice struct {
	ID, Name string
	Currency string
}

// Reading is what was understood of a line. Amount is nil when there is none in it, above zero
// otherwise. Category is empty when none is suggested.
type Reading struct {
	Amount   *money.Money
	ComesIn  bool
	Payee    string
	Day      time.Time
	Category string
	Account  string
	// Problem is what has to be asked, and nil exactly when there is an Amount.
	Problem *kernel.Problem
}

// Filing is what the drawer to choose a category shows.
type Filing struct {
	Row
	CanEdit  bool
	BankText string
	// Same are the other transactions of this payee and direction without a category, up to today.
	Same []Ref
	// CanRule says that a rule for this payee can be added: it has a name, and no rule decides on it.
	CanRule bool
	// Categories are those for the direction, in the order of their tree. For money back also those
	// for spending.
	Categories []Choice
	// NoCategories says that the household has none at all, for either direction.
	NoCategories bool
	// Place, Of and NextID are its place in the review of the view, from 1. Place is 0 outside a
	// review; NextID is empty for the last one.
	Place, Of int
	NextID    string
}

// Categorized is a category for one transaction or several. RuleID comes from kernel.NewID when the
// payee should always be filed like this, and is empty otherwise.
type Categorized struct {
	Transactions []Ref
	CategoryID   string
	RuleID       string
}

// SplitLine is a part of a split as filled in on a form.
type SplitLine struct {
	// ID is unique within the split.
	ID         string
	CategoryID string
	MemberID   string
	// Amount is above zero in the direction of the transaction, and Share in hundredths of a percent.
	// Only the one that Split.ByShare asks for is read. Nil in one line is the rest.
	Amount *money.Money
	Share  *int
}

// Split is the parts of a transaction as filled in on a form.
type Split struct {
	Ref
	ByShare bool
	Lines   []SplitLine
}

// SplitForm is what the form for a split shows.
type SplitForm struct {
	Split
	CanEdit bool
	// Amount is the whole, above zero, and Payee who was paid.
	Amount money.Money
	Payee  string
	// AsBefore says that the lines are suggested from the last split with this payee.
	AsBefore bool
	IsSplit  bool
	// CanSplit reports that Split accepts this transaction (neither a transfer nor a correction).
	CanSplit   bool
	Categories []Choice
	Members    []Choice
}

// SplitCheck is what a split would save. Amounts has one for each line, in its order; shares are
// divided so that they add up to the transaction. Rest is what the empty line gets or, without one,
// what is missing, and Over what is too much. Neither is negative. Balanced says that Split accepts
// the amounts.
type SplitCheck struct {
	Amounts    []money.Money
	Rest, Over money.Money
	Balanced   bool
}

// Counterparts is where the money of a transaction may have gone or come from.
type Counterparts struct {
	Row
	CanEdit bool
	ComesIn bool
	// Likely are unpaired transactions of other accounts in the other direction, at most four days
	// apart (transferpair.Window), of exactly the same amount. Between currencies they are within 3%
	// of the saved rate; that is only an offer, and a person decides. Those whose text names the
	// other account come first, then the nearest day.
	Likely []Likely
	// Accounts are the other accounts in use, for a side that is not booked yet.
	Accounts []AccountChoice
}

// Likely is a transaction that may be the other side, Days from this one. SameAmount is not set
// between two currencies.
type Likely struct {
	Row
	Days       int
	SameAmount bool
}

// Pairing makes a transfer. Other is the transaction on the other side. Without it, NewID and
// AccountID say which one to create, on the same day; Received is what arrived there, above zero, and
// is required between currencies.
type Pairing struct {
	Transaction Ref
	Other       *Ref
	NewID       string
	AccountID   string
	Received    *money.Money
}

// LinkGroup is what a transaction can belong to, of one kind. A group without choices is left out.
type LinkGroup struct {
	Kind    LinkKind
	Choices []LinkChoice
}

// LinkChoice is one of them. Day is the due date of a bill or the day of a transaction.
type LinkChoice struct {
	RecordID string
	Name     string
	Day      time.Time
	Amount   *money.Money
	Likely   bool
}

// Link says that a transaction belongs to a record. RecordID and Due are those of LinkChoice or
// Belongs. Money back of another currency than the purchase is refused with ProblemLinkCurrency.
type Link struct {
	Transaction Ref
	Kind        LinkKind
	RecordID    string
	Due         time.Time
}

// Change is what to set on several transactions. Nil leaves a detail as it is. The other side of a
// transfer gets the same Cleared, LeftOut and members.
type Change struct {
	Transactions []Ref
	// CategoryID replaces the parts of splits. Empty is refused with ProblemCategory, because no
	// payment is left without one. Transfers and corrections keep having none, and a category for the
	// other direction is not set, except on money back that is linked to a purchase. NoticeSkipped counts both.
	CategoryID *string
	// MemberIDs that are empty and not nil stand for everyone.
	MemberIDs  []string
	AddTags    []string
	Cleared    *bool
	LeftOut    *bool
	MoneyBack  *bool
	Adjustment *bool
}

// ChangePreview is what a change would do. Of is how many transactions were chosen and Changed how
// many would be different.
type ChangePreview struct {
	Of, Changed int
	// Transfers and Direction would not get the category, because they are transfers or go the other
	// way. Splits would lose their parts, and Matched would open a match with a statement again.
	Transfers, Direction, Splits, Matched int
	// Categories and Members are what the form offers. Accounts are active accounts that can
	// receive a transfer when turning selected rows into transfers.
	Categories, Members []Choice
	Accounts            []AccountChoice
}

// Template is a transaction to start from. Amount is above zero, or nil when it has none.
type Template struct {
	ID, Name string
	Amount   *money.Money
	ComesIn  bool
	Category string
}
