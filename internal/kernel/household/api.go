// SPDX-License-Identifier: MIT

// Package household holds the business logic of members, roles, shared expenses and settling up.
package household

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with the people of the household and the costs they share.
//
// A shared cost says who paid and what part each person bears. A payment is money one person gave
// another to settle up. Neither is a transaction: accounts, budgets and reports do not know them.
// Every currency is settled on its own and nothing is ever converted, so an exchange rate can
// neither hide a debt nor bring a settled one back.
//
// People need ManageMembers to add, change and remove people, and EditRecords for everything else
// that writes. Others are refused with kernel.ErrForbidden. An id that belongs to nothing is
// kernel.ErrNotFound, and an edit on an old stamp kernel.ErrConflict. An input that is refused is a
// kernel.InvalidError whose Field is the name of the draft's field in lower camel case, for example
// "sharedBy" or "payerId", and "parts.<person id>" for one person's parts.
type API interface {
	// Page returns the people with their figures, and who owes whom.
	Page(ctx context.Context, view View) (Page, error)
	// Open returns the person, the cost or the payment with this id.
	Open(ctx context.Context, id string) (Details, error)

	// CostForm returns what the form for a cost shows. An empty id is a new cost: without a day, in
	// the household's currency, shared equally by everyone, paid by the person using the app, or by the
	// one used for new entries when nobody is known to use it. Its ID is empty and the page sets it.
	CostForm(ctx context.Context, costID string) (CostForm, error)
	// Parts returns what each person would bear if the draft were saved now, in the order of
	// CostForm.People. The parts add up to the amount exactly. It refuses what Split and EditCost
	// refuse, so there are no parts until the draft can be saved.
	Parts(ctx context.Context, draft CostDraft) ([]Part, error)
	// Split saves a new cost with the parts that Parts returns. Saving the same draft twice is
	// one cost.
	Split(ctx context.Context, draft CostDraft) (kernel.Receipt, error)
	// EditCost changes a cost. When the amount, the currency, the people who share it and the way
	// it is divided stay the same, every part stays as it was saved, to the cent.
	EditCost(ctx context.Context, edit CostEdit) (kernel.Receipt, error)
	// Pay records that a payment of Page.Payments was made, all of it or a part. A payment can be
	// made once: what is left of it afterwards is a new Debt with an id of its own. It is refused with
	// ProblemPaid when it was made already, also on another device, and with ProblemDebtChanged when
	// a cost or a payment has changed what is owed since.
	Pay(ctx context.Context, payment PaymentDraft) (kernel.Receipt, error)
	// RemoveEntry deletes a cost or a payment. What people owe is then as if it had never been.
	RemoveEntry(ctx context.Context, id string) (kernel.Receipt, error)
	// Export returns all costs and payments as a CSV file, oldest first. A cost has a line for each
	// person who bears a part of it, with the day, what it was for, who paid, that person, their part
	// and the currency. A payment has one line, from the person who paid to the one who got it.
	Export(ctx context.Context) (File, error)

	// PersonForm returns what the form for a person shows. An empty id is a new person, whose ID
	// is empty and set by the page. The first person starts as an owner, everybody else as an admin.
	PersonForm(ctx context.Context, personID string) (PersonForm, error)
	// AddPerson adds somebody to the end of the list. The first person is used for new entries.
	AddPerson(ctx context.Context, draft PersonDraft) (kernel.Receipt, error)
	// EditPerson changes somebody. What the draft does not hold, such as a color, stays.
	EditPerson(ctx context.Context, edit PersonEdit) (kernel.Receipt, error)
	// UseForNew makes this the one person whom new entries belong to at first.
	UseForNew(ctx context.Context, personID string) (kernel.Receipt, error)
	// Leaving returns what belongs to a person and what stands in the way of removing them.
	Leaving(ctx context.Context, personID string) (Leaving, error)
	// RemovePerson removes somebody and gives what is theirs to the heir, or to the household when
	// heirID is empty: accounts and percentages of accounts, budgets, goals, transactions, to-dos and
	// everything else that names them. It is one change, and undoing it brings all of it back. Costs
	// and payments stay as they are and keep the person's name. When the person was used for new
	// entries, the first owner of the list is from then on. It is refused with ProblemLastOwner,
	// ProblemOpenDebts, ProblemUnclear, and with ProblemPersonGone in "heirId".
	RemovePerson(ctx context.Context, personID, heirID string) (kernel.Receipt, error)

	// Using lists the people who can use the app on this device, in the order of the page, and says
	// who is using it now.
	Using(ctx context.Context) (Using, error)
	// Use makes a person the one who uses the app on this device, until somebody else is chosen, also
	// after a restart. pin is needed when User.AsksPIN, and refused with ProblemPINWrong in "pin" when it
	// is not theirs; nothing changes then. After five wrong ones in a row it is refused with
	// ProblemPINWait for a while, one minute at first and twice as long after each further one, up to an
	// hour. SetPIN and ClearPIN count the same tries. Anybody may call it. Nothing in the household
	// changes, so there is no receipt and nothing to undo.
	Use(ctx context.Context, personID, pin string) error

	// SetPIN sets or replaces the PIN asked for before somebody uses the app as this person on this
	// device. PINs stay on the device and are not records, so there is nothing to undo. An owner may
	// do it for everyone, others only for themselves. present is the PIN set now, needed when
	// PersonDetails.AsksPIN.
	SetPIN(ctx context.Context, personID, present, pin string) error
	// ClearPIN takes the PIN away. The same people may do it, with the same present PIN.
	ClearPIN(ctx context.Context, personID, present string) error
}

// View says how much of the list of costs and payments to return.
type View struct {
	// History is how many costs and payments. 0 is 20.
	History int
}

// Page is what the household page shows.
type Page struct {
	// Today is the household's day.
	Today time.Time
	// CanEdit allows costs, payments and UseForNew, CanManage people. CanSplit is CanEdit with at
	// least two people to share a cost.
	CanEdit, CanManage, CanSplit bool
	Opening                      Opening
	// People are in the order in which they were added.
	People []Person
	// Shared is the net worth of accounts that belong to nobody in particular, with the rest of
	// accounts whose percentages do not reach 100. Worth is the household's net worth, the figure of
	// the net worth page. When nothing is missing, the people and Shared add up to it exactly.
	Shared, Worth kernel.Total
	// Unassigned is nil when every transaction of this month that counts names a person.
	Unassigned *Unassigned
	// Course is how this month went so far, and nil when nothing came in or went out.
	Course *Course
	// Payments are the payments that bring everyone to even: in the order of currencies with the
	// household's first, and the largest first in each. There are fewer of them in a currency than
	// people with a balance in it.
	Payments []Debt
	// Balances say how the payments come about: for each currency in the same order, everyone who
	// has a part in a cost or a payment in it. Net amounts of a currency add up to zero.
	Balances []Balance
	// Unclear are the costs whose saved parts make no sense, because they are in several currencies,
	// negative, or missing. While there are any, nobody can say who owes whom: Opening is Unclear, and
	// Payments and Balances are empty. They are in History as well.
	Unclear []Entry
	// History are the newest costs and payments, and Older how many there are beyond them.
	History []Month
	Older   int
}

// Opening is what to say first about the costs.
type Opening struct {
	Case Case
	// Count is the number of payments, and Largest the largest of them, or the only one. Amounts
	// of different currencies are compared at today's rates. When a rate for one of them is missing,
	// Largest is the first of Page.Payments.
	Count   int
	Largest Debt
	// Costs is how many costs these payments are for, and Since the day of the first of them: in each
	// currency those since everyone was last even in it. Since is zero when one of them has no day. For
	// One and Several.
	Costs int
	Since time.Time
	// Name is the one person there is, for Alone.
	Name string
	// LastSplit is the day of the newest cost, for Even.
	LastSplit time.Time
}

// Case is which of the answers applies. The first that fits in the order below does.
type Case string

// The cases.
const (
	// Nobody has been added yet.
	Nobody Case = "nobody"
	// Unclear means that Page.Unclear is not empty.
	Unclear Case = "unclear"
	// One payment makes everyone even, or several do.
	One     Case = "one"
	Several Case = "several"
	// Alone is one person, whether or not there are old costs.
	Alone Case = "alone"
	// Even means that costs were split and nobody owes anybody, NoCosts that none ever was.
	Even    Case = "even"
	NoCosts Case = "noCosts"
)

// Person is somebody in the household, with their figures in the household's currency.
type Person struct {
	ID, Name string
	// Role is what they may do. A person saved without one is an owner when they are used for new
	// entries, and an admin otherwise.
	Role domain.MemberRole
	// Default means that new entries belong to them at first. One person is, or nobody when there
	// is nobody.
	Default bool
	// Worth is their part of the household's net worth today, by the percentages of shared accounts.
	Worth kernel.Total
	// Month is what they spent and got since the first of this month, up to and including today.
	Month Flow
}

// Flow is spending and income over some days, by the household's one rule for both: lines of a split
// transaction count for their own person, a transaction of several people is divided equally, a
// refund of a purchase lowers spending, and transfers, later transactions and those left out of
// reports count as neither.
type Flow struct {
	// Spent and Income are nil when nothing counts as such. Spent is positive for money that was
	// spent, and negative when more came back.
	Spent, Income *kernel.Total
}

// Course is what came in and went out since the first of a month, added up day by day by the rule of
// Flow, in the household's currency.
type Course struct {
	// Days are all days up to and including today. Every list of amounts below has one for each.
	Days []time.Time
	// Parts are the people who got or spent something, in the order of the page, and last, with an
	// empty Who, what counts for nobody.
	Parts []CoursePart
	// Kept is what came in less what went out. The parts leave exactly that, each day.
	Kept []money.Money
	// Missing are the currencies without an exchange rate, whose amounts are left out.
	Missing []string
}

// CoursePart is the part of one person in a Course. No amount is below zero: when more came back than
// was spent so far, the difference is in In.
type CoursePart struct {
	Who     Who
	In, Out []money.Money
}

// Unassigned is what counts for no person, because nobody is set on the transactions.
type Unassigned struct {
	// Count is how many transactions of the days From to To, both included, have an amount
	// without a person.
	Count    int
	From, To time.Time
	Flow     Flow
}

// Who is a person in a cost or a payment.
type Who struct {
	ID string
	// Name is empty when the person was removed before CashFlux kept names.
	Name string
	// Left means that the person is no longer in the household.
	Left bool
}

// Debt is a payment that is to be made. Amount is positive.
type Debt struct {
	// ID follows from the two people, the currency and the costs and payments it rests on. It is
	// the same on every device, and a different one after anything about it has changed.
	ID       string
	From, To Who
	Amount   money.Money
}

// Balance is where a person stands in one currency.
type Balance struct {
	Who      Who
	Standing Standing
	// Open is what they owe or are owed, never negative. It is what they paid and gave, minus their
	// own parts and what they got.
	Open money.Money
	// Lines are what Open comes from, in the order of LineKind and without those of zero.
	Lines []Line
}

// Standing says which way money is owed.
type Standing string

// The standings.
const (
	IsEven Standing = "even"
	Owes   Standing = "owes"
	Owed   Standing = "owed"
	// Mixed is only used for all currencies together: money is owed in more than one.
	Mixed Standing = "mixed"
)

// Line is one of the sums behind a balance. Amount is positive.
type Line struct {
	Kind   LineKind
	Amount money.Money
}

// LineKind says what a sum is of.
type LineKind string

// The sums: costs they paid, their own parts of all costs, payments they made, and payments they got.
const (
	LinePaid LineKind = "paid"
	LinePart LineKind = "part"
	LineGave LineKind = "gave"
	LineGot  LineKind = "got"
)

// Month is the costs and payments of a calendar month, newest first. A day's own are in the
// order in which they were added, newest first.
type Month struct {
	First   time.Time
	Entries []Entry
}

// Entry is a cost or a payment.
type Entry struct {
	ID   string
	Kind EntryKind
	Day  time.Time
	// From paid. To got the payment and is empty for a cost.
	From, To Who
	// What the cost was for, as typed. It may be empty.
	What string
	// Amount is positive, and the zero value for a cost in Page.Unclear.
	Amount money.Money
}

// EntryKind tells costs from payments.
type EntryKind string

// The kinds.
const (
	Cost    EntryKind = "cost"
	Payment EntryKind = "payment"
)

// Details is one record. Exactly one field is not nil.
type Details struct {
	Person  *PersonDetails
	Cost    *CostDetails
	Payment *Entry
}

// CostDetails is a cost with everyone's part. The parts add up to its amount. A cost that is
// unclear has none and can only be removed.
type CostDetails struct {
	Entry
	// TransactionID is the payment this cost was split from, or empty when it was entered on its own.
	TransactionID string
	Unclear       bool
	Parts         []Part
}

// Part is what one person bears of a cost. It can be zero.
type Part struct {
	Who    Who
	Amount money.Money
}

// PersonDetails is everything about one person.
type PersonDetails struct {
	Person
	// LastMonth is the whole calendar month before this one.
	LastMonth Flow
	// LastFrom is the day of the household's first transaction when that was after the first of that
	// month, so that LastMonth is only about a part of it. It is zero otherwise.
	LastFrom time.Time
	// Debts are those of Page.Payments with this person, in the same order. Standing is about all of
	// them, and Open is their sum when it is Owes or Owed.
	Debts    []Debt
	Standing Standing
	Open     money.Money
	// Accounts, Budgets and Goals count what is theirs and not archived, Tasks their open to-dos.
	// SharedAccounts and SharedBudgets count the household's shared accounts (not archived) and
	// shared budgets that also open when following those links.
	Accounts, Budgets, Goals, Tasks int
	SharedAccounts, SharedBudgets   int
	// Fields are the household's own fields for people, and Custom this person's values by key.
	Fields []customfields.Def
	Custom map[string]any
	// HasPIN says whether a PIN is set on this device. CanSetPIN allows SetPIN and ClearPIN, and
	// AsksPIN means that they need the present one.
	HasPIN, CanSetPIN, AsksPIN bool
}

// CostDraft is a cost as filled in on a form.
type CostDraft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// Amount has to be positive and in Currency, which has to be one of CostForm.Currencies.
	Amount   *money.Money
	Currency string
	// PayerID is who paid. They need not share the cost.
	PayerID string
	// SharedBy are the people who share it, in any order. At least one of them has to bear a part
	// and not be the payer.
	SharedBy []string
	How      Division
	// Parts are the parts of the people in SharedBy, for ByParts: a person with 2 bears twice as much
	// as one with 1. Each is from 0 to 1000, one that is missing or nil is 1, and at least one has to be
	// above 0. Entries of other people are ignored.
	Parts map[string]*int
	// Day is the day it was paid, not after today. The zero value is today.
	Day time.Time
	// What it was for. It may be empty, and has at most 200 characters.
	What string
	// TransactionID is the payment this cost was split from, if any. Splitting a payment that is
	// already split is refused with ProblemAlreadySplit.
	TransactionID string
}

// Division says how a cost is divided. What cannot be divided evenly goes out in the smallest unit of
// the currency, one to a person, and the order is that of CostForm.People.
type Division string

// The divisions.
const (
	// Equally gives what is left over to the first people in the order.
	Equally Division = "equally"
	// ByParts gives it to the people whose exact part was cut the most, and to the first of them
	// when it is the same.
	ByParts Division = "parts"
	// AsSaved keeps every part as it was saved. It is only for a cost that was divided neither
	// equally nor by parts CashFlux still knows, and is refused with ProblemDivision when the amount,
	// the currency or the people in SharedBy have changed.
	AsSaved Division = "saved"
)

// CostEdit is a changed cost. Stamp is the one the form was opened with.
type CostEdit struct {
	CostDraft
	Stamp kernel.Stamp
}

// CostForm is what the form for a cost shows.
type CostForm struct {
	// Edit is the cost as it stands. A cost that is unclear cannot be edited and is ErrNotFound here.
	Edit CostEdit
	// People are those of the household in the order of the page, then those who left and are part
	// of this cost.
	People []Who
	// Currencies are the household's own, then those of its accounts and costs by code.
	Currencies []string
	// AsSaved offers that division.
	AsSaved bool
}

// PaymentDraft is a payment as filled in on a form.
type PaymentDraft struct {
	DebtID string
	// Amount is nil for all of it. Otherwise it is positive, in the currency of the debt and not more
	// than is owed.
	Amount *money.Money
	// Day is when it was paid, not after today. The zero value is today.
	Day time.Time
}

// PersonDraft is a person as filled in on a form.
type PersonDraft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// Name is needed. Spaces around it are cut off, and nobody else in the household may have it,
	// in capitals or not.
	Name string
	Role domain.MemberRole
	// AccountID is the account their new entries start on, and empty for the household's.
	AccountID string
	// DateStyle is one of PersonForm.DateStyles, and empty for the household's.
	DateStyle string
	// Custom holds the values of the household's own fields by key.
	Custom map[string]any
}

// PersonEdit is a changed person. Stamp is the one the form was opened with.
type PersonEdit struct {
	PersonDraft
	Stamp kernel.Stamp
}

// PersonForm is what the form for a person shows.
type PersonForm struct {
	Edit PersonEdit
	// Accounts are those a transaction can be entered on, by name, and the one chosen now.
	Accounts []Choice
	// DateStyles are the values of prefs.DateStyle.
	DateStyles []string
	Fields     []customfields.Def
}

// Choice is something that can be picked by name.
type Choice struct{ ID, Name string }

// Using says who uses the app on this device.
type Using struct {
	// PersonID is empty until somebody was chosen, and when the one who was chosen has left. When
	// there is only one person, it is that person.
	PersonID string
	People   []User
	// Locked means that nothing can be changed until somebody is chosen, because nobody is and an owner
	// has a PIN on this device.
	Locked bool
}

// User is somebody who can use the app on this device.
type User struct {
	ID, Name string
	Role     domain.MemberRole
	// AsksPIN means that Use needs their PIN.
	AsksPIN bool
}

// Leaving is what belongs to a person, archived or not, by name.
type Leaving struct {
	ID, Name       string
	Accounts       []Holding
	Budgets, Goals []string
	// Transactions names them, Tasks are their open to-dos.
	Transactions, Tasks int
	// Nothing means that there is nothing to pass on.
	Nothing bool
	// Heirs are the other people, in the order of the page.
	Heirs []Choice
	// Debts are the payments of Page.Payments with this person. They have to be made first.
	Debts []Debt
	// LastOwner means that nobody else is an owner.
	LastOwner bool
	// Unclear means that Page.Unclear is not empty, so that nobody can say whether the person still
	// owes something. It stands in the way as well.
	Unclear bool
}

// Holding is a person's part of an account. Percent is 100 when it is all theirs.
type Holding struct {
	Name    string
	Percent int
}

// File is a file to download. Name is in English and has no path.
type File struct {
	Name, MIME string
	Data       []byte
}

// The problems commands report. Those with an argument name it.
const (
	ProblemAmount   = "household.problem.amount"   // missing, zero or negative
	ProblemTooLarge = "household.problem.tooLarge" // exceeds money.MaxMinor
	// ProblemCurrency is a currency that is not among the choices, or an amount in another one.
	ProblemCurrency = "household.problem.currency"
	ProblemPayer    = "household.problem.payer"    // nobody chosen
	ProblemSharedBy = "household.problem.sharedBy" // nobody chosen
	// ProblemOnlyPayer means that the payer would bear all of it, so there is nothing to settle.
	ProblemOnlyPayer = "household.problem.onlyPayer"
	// ProblemSplitTooSmall means the amount is too small to give anyone besides the payer a share.
	ProblemSplitTooSmall = "household.problem.splitTooSmall"
	// ProblemPartsRange is a number of parts below 0 or above 1000, ProblemPartsNone that all are 0,
	// in the field of the first person.
	ProblemPartsRange = "household.problem.partsRange"
	ProblemPartsNone  = "household.problem.partsNone"
	ProblemDivision   = "household.problem.division"
	ProblemFutureDay  = "household.problem.futureDay"
	ProblemLong       = "household.problem.long" // the most characters allowed
	// ProblemPersonGone is a person who is no longer in the household and was not part of the cost.
	ProblemPersonGone = "household.problem.personGone"
	// ProblemAlreadySplit means the payment was already split with the household.
	ProblemAlreadySplit = "household.problem.alreadySplit"
	// ProblemTransactionGone means the payment named by TransactionID does not exist.
	ProblemTransactionGone = "household.problem.transactionGone"

	ProblemPaid        = "household.problem.paid"
	ProblemDebtChanged = "household.problem.debtChanged"
	ProblemTooMuch     = "household.problem.tooMuch" // what is owed, as money.Money

	ProblemName      = "household.problem.name"
	ProblemNameTaken = "household.problem.nameTaken" // the name
	ProblemRole      = "household.problem.role"
	// ProblemLastOwner has the name of the only owner, who can neither go nor become anything else.
	ProblemLastOwner = "household.problem.lastOwner"
	// ProblemOpenDebts has the name of the person who still owes or is owed something.
	ProblemOpenDebts = "household.problem.openDebts"
	// ProblemUnclear means that the costs in Page.Unclear have to be corrected first.
	ProblemUnclear   = "household.problem.unclear"
	ProblemAccount   = "household.problem.account" // the account is gone or put away
	ProblemDateStyle = "household.problem.dateStyle"
	ProblemCustom    = "household.problem.custom" // the label of the field "custom.<key>"

	// ProblemPINShort has the fewest characters allowed, which is 4. ProblemPINSimple is one that
	// repeats a character or counts up or down.
	ProblemPINShort  = "household.problem.pinShort"
	ProblemPINSimple = "household.problem.pinSimple"
	ProblemPINWrong  = "household.problem.pinWrong" // of "present"
	ProblemPINWait   = "household.problem.pinWait"  // the minutes until the next try
)

// The notices commands give.
const (
	// NoticePaymentChanged says that a split payment changed and its shared cost was left as saved.
	NoticePaymentChanged = "household.notice.paymentChanged"
	// NoticePaymentDeleted says that a split payment was deleted and its shared cost stays unlinked.
	NoticePaymentDeleted = "household.notice.paymentDeleted"
)
