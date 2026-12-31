// SPDX-License-Identifier: MIT

// Package duplicates holds the business logic of finding and resolving duplicate transactions.
//
// An entry is one transaction, or a transfer with both its sides. Entries form a group when they may
// be the same payment. What may be the same is decided in one place, internal/dedupe, for every area:
//
//   - Same account, day, amount and payee. The amount includes its sign and currency. The description
//     stands in for an empty payee. Capitals and extra spaces do not matter.
//   - An entry from a file and one that is not from a file, with the same account, amount and payee,
//     one to five days apart: a payment written down when it was made and booked by the bank later.
//     Each is paired with the nearest one that is left. Two entries from files, or two that both are
//     not, are never compared across days.
//   - An entry added by a bill and one from a file, with the same account and amount, at most five
//     days apart, whatever their payees: a bill is booked under its own name.
//   - Two transfers between the same two accounts, in the same direction, with the same amounts, at
//     most five days apart.
//   - A transfer and an entry from a file, with the same account and amount as one of its sides, at
//     most five days apart.
//
// Balance corrections are never looked at. Everything else is: income, transactions of archived
// accounts, those dated after today, and those of every member. A transaction is in one group at
// most; the first rule above that fits wins.
//
// Days are midnight in UTC. A command needs a member who may edit and is refused with
// kernel.ErrForbidden otherwise. It fails with kernel.ErrConflict when an entry changed since its
// stamp was read, or when the group no longer has exactly the entries that were named; nothing is
// written then.
package duplicates

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with duplicates.
type API interface {
	// Page returns the groups of the household. Each list has the newest first by Day, then the
	// larger amount in the household's currency, then by name; what has no exchange rate comes last
	// within its day.
	Page(ctx context.Context, view View) (Page, error)
	// Compare returns the group a transaction is in and what merging the ticked entries does. Any
	// entry and either side of a transfer finds the group, also one that was kept as separate. Nil
	// tickedIDs take the suggested ones; ids that are not in the group are ignored. It fails with
	// kernel.ErrNotFound when the transaction is gone or in no group.
	Compare(ctx context.Context, transactionID string, tickedIDs []string) (Comparison, error)
	// Merge makes one entry of the ticked ones, in one commit. The entry that stays is dated the day
	// that is right. It gets every tag, receipt, link and value that only another one had, and notes
	// that differ one below the other. A fund that paid for the payment more than once gets the rest
	// back. A match with a statement that one of them was part of is opened again. The entries of the
	// group that were not ticked are kept as separate from it. It is refused with ProblemFew when
	// fewer than two are ticked, and with ProblemRight when Right names an entry that is not ticked.
	// A question that Right leaves out takes Question.Chosen.
	Merge(ctx context.Context, merge Merge) (kernel.Receipt, error)
	// KeepApart records that the entries of a group are different payments, for every page and for
	// every member. No balance changes. A further entry that joins the group makes it ask again.
	// Doing it twice is no error and changes nothing. For a group with Group.Remembers it holds for the
	// two names as well: every such pair is in Page.Kept, until AskAgain or a merge of one of them.
	KeepApart(ctx context.Context, group []Entry) (kernel.Receipt, error)
	// AskAgain forgets that for the group of a transaction, and for its two names. It fails with kernel.ErrNotFound when the
	// transaction is in no group, and changes nothing when the group was not kept as separate.
	AskAgain(ctx context.Context, transactionID string) (kernel.Receipt, error)
}

// The problems Merge reports.
const (
	ProblemFew   = "duplicates.problem.few"
	ProblemRight = "duplicates.problem.right"
)

// View is what a page asks for.
type View struct {
	// DocumentID leaves only the groups with at least one entry from that import. Empty is all.
	DocumentID string
}

// Page is what the duplicates page shows.
type Page struct {
	// Today is the household's day, for writing dates as "Friday".
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// File is the name of the view's document. It is empty without one, and when it is gone.
	File string
	// Others is how many undecided groups the view's document leaves out.
	Others int
	Answer Answer
	// Likely are probably one payment. Unclear may all be real. Kept were kept as separate.
	Likely, Unclear, Kept []Group
}

// Case is what the page says first.
type Case string

// The cases, the first that applies.
const (
	// Likely and Unclear mean that such groups are there; Count is how many, and First the first.
	Likely  Case = "likely"
	Unclear Case = "unclear"
	// Settled means that only groups that were kept as separate are left.
	Settled Case = "settled"
	None    Case = "none"
)

// Answer is the case and the figures to say it with. It is about the groups of the view.
type Answer struct {
	Case  Case
	Count int
	First Group
	// Extra is set for Likely.
	Extra Extra
}

// Extra is what the groups that are probably one payment do to the household's balances: the
// entries of each group beyond its first, dated today or before, over all accounts.
type Extra struct {
	// Total is in the household's currency and never negative. An amount without an exchange rate is
	// left out and its currency named.
	Total kernel.Total
	Off   Off
}

// Off is how the balances are wrong.
type Off string

// The ways to be off. Money that went out twice makes them too low, also on a card, where more is
// owed.
const (
	TooLow  Off = "low"
	TooHigh Off = "high"
	// Even means that they come out right, or that every entry is dated after today.
	Even Off = "even"
	// Unknown means that no amount could be converted.
	Unknown Off = "unknown"
)

// Group is entries that may be the same payment.
type Group struct {
	// ID is the id of its first entry. Any other id in it opens the group as well.
	ID string
	// Name is the payee of the entry whose values are suggested. It is empty for transfers.
	Name string
	// OtherName is the payee of the other entry, for a group of two that are called differently.
	OtherName string
	// Remembers means that KeepApart will not ask again about any two entries called Name and OtherName:
	// one that a bill added and one from a file, or one of these and one that was typed in. It is only set for
	// WhyBillDays, WhyBillTyped and WhyOtherName with two names.
	Remembers bool
	// AccountID and Account are where the money left or came in; for transfers, where it left.
	AccountID, Account string
	// ToID and To are set for two transfers, and are where the money went.
	ToID, To string
	// Day and LastDay are the first and the last day of the entries, usually the same.
	Day, LastDay time.Time
	// Amount is that of one entry, in the currency of the account. It is negative when money leaves
	// the account. For two transfers it is never negative.
	Amount money.Money
	// Entries come by day, then in the order they were added.
	Entries []Entry
	Why     Why
	// File and OtherFile are the names of the imports Why speaks of. A name is empty when the file
	// has none or is gone.
	File, OtherFile string
	// Statement is the day of the statement, for WhyMatched.
	Statement time.Time
}

// Entry is an entry as it was when the page read it.
type Entry struct {
	// TransactionID is the transaction, or the side of a transfer where the money left.
	TransactionID string
	// Stamp covers both sides of a transfer.
	Stamp kernel.Stamp
}

// Why says what the page knows about how the entries came to be there.
type Why string

// The reasons for a group that is Likely. Its entries have the same day, or two files have one line of the
// bank for them. WhyBillDays below can be Likely too, and has two days.
const (
	// WhyTypedAndFile is one typed in and one from File.
	WhyTypedAndFile Why = "typedAndFile"
	// WhyTwoFiles is one from File and one from OtherFile.
	WhyTwoFiles Why = "twoFiles"
	// WhyBillAndFile is one added by a bill and one from File.
	WhyBillAndFile  Why = "billAndFile"
	WhyBillAndTyped Why = "billAndTyped"
	// WhyAssistant is one added by the assistant and one that came another way.
	WhyAssistant Why = "assistant"
)

// The reasons for a group that is Unclear, the first that applies.
const (
	// WhyMatched means that all of them are part of the match with one statement.
	WhyMatched Why = "matched"
	// WhyBills means that each of them paid a bill of its own.
	WhyBills Why = "bills"
	// WhyTransfers is two transfers. WhyTransferAndFile is a transfer and an entry from File.
	WhyTransfers       Why = "transfers"
	WhyTransferAndFile Why = "transferAndFile"
	// WhyDays is one from File and one that is not, on days that differ. WhyBillDays is the same with
	// one that was added by a bill, and also covers a bill whose name differs from the payee. It is
	// Likely when the names agree, the first paid a due date and no other due date of the bill lies
	// within five days of the one from File.
	WhyDays     Why = "days"
	WhyBillDays Why = "billDays"
	// WhyOtherName is one that was typed in and one from File, with two names. WhyBillTyped is one that a bill added
	// and one that was typed in, with two names or on days that differ.
	WhyOtherName Why = "otherName"
	WhyBillTyped Why = "billTyped"
	// WhySameFile means that all came from File.
	WhySameFile Why = "sameFile"
	// WhyTyped means that all were typed in.
	WhyTyped Why = "typed"
	// WhyMixed is three or more that did not all come the same way.
	WhyMixed   Why = "mixed"
	WhyUnknown Why = "unknown"
)

// Comparison is one group in full, and what merging the ticked entries of it does.
type Comparison struct {
	Group
	// Today and CanEdit are as in Page.
	Today   time.Time
	CanEdit bool
	// Likely and Kept say which list of Page the group is in; neither means Unclear.
	Likely, Kept bool
	// Copies are the entries, in the order of Entries.
	Copies []Copy
	// Lines are the details of all copies side by side, whichever are ticked, in the order of the
	// Field constants. A field in which none of them says anything has no line, FieldReports has
	// one only when a copy is left out of reports, and FieldMoneyBack has one only when a copy is
	// marked as money back.
	Lines []Line
	// Ticked are the entries everything below is about, in the order of Entries.
	Ticked []string
	// Effects has one for each account whose balance changes, where the money left first. It is empty
	// below two ticks.
	Effects []Effect
	// Funds get money back that they paid more than once.
	Funds []Fund
	// Questions are what the ticked entries disagree about, in the order of the Field constants.
	Questions []Question
	// Carried is what only some of the ticked entries know and the one that stays will have, in the
	// order of the CarriedKind constants.
	Carried []Carried
	// Shared is what every ticked entry has and the one that stays keeps, in the same order. It leaves
	// out the values of fields and the receipts, which Lines and Carried say.
	Shared []Carried
}

// Line is one detail of the copies.
type Line struct {
	Field Field
	// Label is the name of a field the household added.
	Label string
	// Values has one for each of Copies, in that order. An empty one says nothing.
	Values []Value
	Match  Match
}

// Match says how the copies compare in one detail. What is the same is decided as for Questions: a
// line that is not MatchSame is a question or something carried once all copies are ticked.
type Match string

// The ways to compare.
const (
	// MatchSame also covers a description that only says less than another one.
	MatchSame    Match = "same"
	MatchDiffers Match = "differs"
	// MatchSome means that nothing contradicts, but that some of them say less or nothing.
	MatchSome Match = "some"
)

// Copy is one entry of a group.
type Copy struct {
	Entry
	Day time.Time
	// Transfer means that the entry is a transfer with both its sides.
	Transfer bool
	Source   domain.TxnSource
	// File is the name of the import it came from, empty when it has none or is gone.
	File string
	// Cleared means that it is ticked as cleared. Statement is the day of the statement it was
	// matched with, zero without one.
	Cleared   bool
	Statement time.Time
}

// EffectCase is how to say what happens to a balance.
type EffectCase string

// The cases, the first that applies.
const (
	// Unworkable means that the balance is not known, for example because an entry of the account is
	// in a currency without an exchange rate. Only Change and Higher are set.
	Unworkable EffectCase = "unknown"
	// Planned means that every entry that goes away is dated after today. The balance today stays,
	// and changes on From.
	Planned EffectCase = "planned"
	// Holds is an account with money before and after, and one that is empty. Owes is one with a debt
	// before and after, or a debt that ends at zero.
	Holds EffectCase = "holds"
	Owes  EffectCase = "owes"
	// Turns is an account that goes from one to the other. Before and After have their sign.
	Turns EffectCase = "turns"
)

// Effect is what merging does to the balance of one account today, in its currency.
type Effect struct {
	AccountID, Account string
	Case               EffectCase
	// Before and After are never negative for Owes, where they are what is owed.
	Before, After money.Money
	// Change is never negative. Higher means more money or less debt after merging.
	Change money.Money
	Higher bool
	// From is set for Planned: the first day the balance changes.
	From time.Time
	// Reopens is the day of the statement whose match is opened again, zero when none is.
	Reopens time.Time
	// SetByHand is the day somebody last typed in the balance of the account, when that was on or
	// after the day of an entry that goes away. The balance was right then and has to be checked.
	SetByHand time.Time
}

// Fund is a goal that gets money back, in its currency.
type Fund struct {
	GoalID, Name string
	Back         money.Money
}

// Field is a detail of a transaction. A field the household added is "custom:" and its id.
type Field string

// The fields two entries can disagree about.
const (
	FieldDay Field = "day"
	// FieldDescription is the payee and the description, as one text.
	FieldDescription Field = "description"
	FieldCategory    Field = "category"
	FieldMembers     Field = "members"
	FieldGoal        Field = "goal"
	FieldHolding     Field = "holding"
	FieldBill        Field = "bill"
	FieldReports     Field = "reports"
	FieldMoneyBack   Field = "moneyBack"
)

// The fields that are only in Lines, because merging keeps them all.
const (
	FieldNote     Field = "note"
	FieldTags     Field = "tags"
	FieldReceipts Field = "receipts"
)

// Question is a field for which the ticked entries have different values. An entry without a value
// does not disagree, except that being left out of reports is a value.
type Question struct {
	Field Field
	// Label is the name of a field the household added.
	Label   string
	Options []Option
	// Chosen is the transaction id of the first option: that of the entry from a file for the day, and
	// for the rest that of the entry a person typed in or looked at.
	Chosen string
}

// Option is one value and the ticked entries that have it.
type Option struct {
	TransactionIDs []string
	Value          Value
}

// Value is a value to show. Exactly one of Text, Names, Day, On and Count is set.
type Value struct {
	Text string
	// Names are records: a category, the members it was for, a goal, a holding or a bill, or the tags.
	// With Split they are the categories of the parts of a split.
	Names []string
	Split bool
	Day   time.Time
	On    *bool
	// Count is how many receipts there are.
	Count int
}

// CarriedKind is a kind of thing that is kept.
type CarriedKind string

// The kinds.
const (
	// CarriedValue is a value for Field that only some of the entries have.
	CarriedValue CarriedKind = "value"
	// CarriedNote is a note; each note that differs is one.
	CarriedNote CarriedKind = "note"
	CarriedTag  CarriedKind = "tag"
	// CarriedReceipts is how many receipts one entry has, in Count.
	CarriedReceipts CarriedKind = "receipts"
	CarriedCleared  CarriedKind = "cleared"
	// CarriedEvent, CarriedBill and CarriedDebt are the event it is part of, the bill it paid and the
	// debt it was a payment on, by name in Value.Text.
	CarriedEvent CarriedKind = "event"
	CarriedBill  CarriedKind = "billPaid"
	CarriedDebt  CarriedKind = "debt"
	// CarriedRefund is a refund of Amount that is linked to it.
	CarriedRefund CarriedKind = "refund"
	// CarriedOrder means that it is counted as one purchase with other transactions.
	CarriedOrder CarriedKind = "order"
	// CarriedStatement is the match with a statement that the entry that stays is still part of after
	// merging, with the day of the statement in Value.Day. Effect.Reopens is one that is opened again.
	CarriedStatement CarriedKind = "statement"
)

// Carried is one thing that is kept, with the entries it comes from.
type Carried struct {
	Kind CarriedKind
	// Field and Label are as in Question, for CarriedValue.
	Field Field
	Label string
	Value Value
	Count int
	// Amount is never negative.
	Amount         money.Money
	TransactionIDs []string
}

// Merge is which entries of a group are one payment.
type Merge struct {
	// Group is every entry of the group as the page read it.
	Group []Entry
	// TickedIDs are the transaction ids of the entries to merge.
	TickedIDs []string
	// Right is the transaction id of the entry whose value is right, by field.
	Right map[Field]string
}
