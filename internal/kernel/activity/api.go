// SPDX-License-Identifier: MIT

// Package activity holds the business logic of the history of changes, undo and redo.
//
// A change is what one command did to the household's records, whoever or whatever ran it. It is
// recorded in the same commit as those records, so the history cannot disagree with them. Changes
// are kept for 12 months, and the values needed to undo them for 90 days.
package activity

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read and do. Every member may read all of it, viewers too. Changes that
// only concern a member's own view, such as folded groups, alerts read or the order of tiles, are
// not part of the history. Keys, passcodes and other secrets never are: a field without a FieldKey
// is counted and not named.
type API interface {
	// Page returns the changes that match the view, newest first. A member or a record nobody
	// knows matches nothing.
	Page(ctx context.Context, view View) (Page, error)
	// Change returns everything about one change, or kernel.ErrNotFound.
	Change(ctx context.Context, changeID string) (Details, error)
	// Plan works out what undoing a change would do today, or putting it back when it was undone.
	// It writes nothing. An unknown id gives kernel.ErrNotFound. A change whose State is neither
	// Possible nor Undone gives a plan that is Blocked.
	Plan(ctx context.Context, changeID string) (Plan, error)
	// Undo does what Plan said, in one commit that is a change of its own in the history. stamp is
	// the plan's: when the plan would come out differently by now, nothing is written and the error
	// is kernel.ErrConflict. A plan that is Blocked gives a kernel.InvalidError with ProblemBlocked.
	// Whoever may not run the command that made the change, or one of those in Plan.Also, gets
	// kernel.ErrForbidden. The other rules of the books hold as for every command.
	Undo(ctx context.Context, changeID string, stamp kernel.Stamp) (kernel.Receipt, error)
}

// ProblemBlocked says that a change cannot be undone or put back. Plan says why.
const ProblemBlocked = "activity.problem.blocked"

// View chooses changes. All parts of it have to match. The zero value chooses all of them.
type View struct {
	// MemberID keeps the changes this member made, the ones the assistant made for them and the
	// files they brought in. Rules, workflows and upkeep belong to no member.
	MemberID string
	// Record keeps the changes to one record, whatever else they changed. For a category it
	// includes its subcategories.
	Record Ref
	// Search is looked for in the names of all records a change touched, without regard to capitals
	// and accents, and in the text of changes recorded by earlier versions.
	Search string
	Group  Group
	Source SourceGroup
	// Days keeps the last days of the household's calendar, today included: 1 is today. 0 keeps all.
	Days int
	// Day keeps the changes of one day of the household's calendar, and zero keeps all. Nothing matches a
	// day on which nobody changed anything.
	Day time.Time
	// Limit is how many changes to return at least, when there are that many. The last day is never
	// cut in half, so there can be more. 0 means 50.
	Limit int
	// Before is an optional cursor for stable time-ordered paging across concurrent writes.
	Before *Cursor
}

// Page is a part of the history.
type Page struct {
	// Today is the household's day, for writing days as "Friday".
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Members are the household's members in its own order, for the filter.
	Members []Person
	Opening Opening
	// Days holds the changes, newest first. Changes without a date, which only earlier versions
	// recorded, stand last under the zero day.
	Days []Day
	// Matching is how many changes match the view, whether or not they are in Days.
	Matching int
	// HasOlder reports that a larger Limit or Next cursor would return more.
	HasOlder bool
	// Next is the cursor to pass as View.Before for the next page.
	Next *Cursor
	// Partial is true while the derived history index is still backfilling in the background.
	Partial bool
	// Lately counts the changes of each of the last 28 days, oldest first, today last. They match the
	// view except its Day, Days and Limit, so a day has as many changes here as in Days for that View.Day.
	Lately []DayCount
}

// DayCount is how many changes were made on a day, as many of them undoing others. Mine is how many
// the active member made, or zero when that is not known, as for the case Unsigned.
type DayCount struct {
	Day         time.Time
	Count, Mine int
}

// Day is the changes of one day of the household's calendar.
type Day struct {
	Day     time.Time
	Changes []Change
}

// Opening says what happened today. View.MemberID and View.Record rule it, the other parts of the
// view do not.
type Opening struct {
	Case Case
	// Count is the changes of today, or for OneRecord all that are kept. Undoing counts as a change.
	Count int
	// Mine is how many of them the active member made. It is 0 for Unsigned, where nobody knows.
	Mine int
	// Person is who made all of them for OnlyOne. For Quiet and Never it is the member of the view,
	// or nobody.
	Person Person
	// LastDay is the day of the newest change, for Quiet and OneRecord.
	LastDay time.Time
	// Record is the name of the record of the view, for OneRecord and Never.
	Record string
}

// Case says which sentence an Opening is.
type Case string

// The cases of an Opening. The first one that is true applies.
const (
	// Empty means there is no history at all.
	Empty Case = ""
	// Never means that the view's member or record has no changes.
	Never Case = "never"
	// OneRecord means that the view is about one record.
	OneRecord Case = "record"
	// Quiet means that nothing changed today.
	Quiet Case = "quiet"
	// OnlyYou means that the active member made all changes of today.
	OnlyYou Case = "you"
	// OnlyOne means that one other member made all of them.
	OnlyOne Case = "one"
	// Unsigned means that nobody can tell how many of them the active member made: some do not say who
	// made them, or it is not known who is using the app.
	Unsigned Case = "unsigned"
	// Mixed means that the active member made some of them.
	Mixed Case = "mixed"
	// Others means that the active member made none of them.
	Others Case = "others"
)

// Change is one command in a list.
type Change struct {
	ID string
	// Command is its name, such as "budgets.cover". It is empty for earlier versions.
	Command string
	// At is when it was made, in the household's time zone, and Day the day that falls on. On a
	// change that arrived by sync they are those of the device that made it. At is zero when only the
	// day is known, and both are when not even that is.
	At, Day time.Time
	// By is the member it belongs to as described at View.MemberID, or nobody. Nobody can also mean
	// that it is not known: say nothing about who it was then.
	By     Person
	Source Source
	Action Action
	// Kind and Name are those of the record the change was about: the one its command wrote first.
	// Name is as it was afterwards, or before when the record was removed. It is empty when the
	// record has none, such as a setting. For earlier versions it is the text they recorded.
	//
	// Putting a payment into an event, or taking it out, changes the payment, and so does linking it
	// with a refund, an order or a due date. When a command did nothing else, Kind is Transaction,
	// Action is Changed and Name is what the payment is called today.
	Kind Kind
	Name string
	// Records is how many records of that kind it changed, at least 1.
	Records int
	// Fields are the named details of that record that changed, the most telling first: an amount
	// before a note. There is at most one here and FieldCount says how many there are.
	Fields     []Field
	FieldCount int
	State      State
	// Final is the copy key of the sentence that says why its command has no undo and what to do
	// instead. It is empty unless State is Fixed, and also when only its values are missing.
	Final string
	// Undone says who undid it, and is nil unless State is Undone or UndoneForGood.
	Undone *Undoing
}

// Undoing is who undid a change, and when. At and Day are as in Change.
type Undoing struct {
	By      Person
	At, Day time.Time
}

// Person is a member. The zero value is nobody. The name is the one of today, or for somebody who
// has left the one they had. Somebody an earlier version knew by name only has no ID.
type Person struct {
	ID, Name string
	// You marks the active member.
	You bool
}

// Source says how a change came about.
type Source string

// The sources of a change.
const (
	ByHand      Source = ""
	ByRule      Source = "rule"
	ByWorkflow  Source = "workflow"
	ByAssistant Source = "assistant" // proposed by the assistant, approved by Change.By
	ByImport    Source = "import"    // from a file that Change.By brought in
	ByItself    Source = "app"       // upkeep, such as booking a bill on its day
)

// SourceGroup is a choice of sources to filter by.
type SourceGroup string

// The groups of sources. Rules holds rules and workflows.
const (
	AnySource SourceGroup = ""
	Hand      SourceGroup = "hand"
	Rules     SourceGroup = "rule"
	Assistant SourceGroup = "assistant"
	Import    SourceGroup = "import"
	App       SourceGroup = "app"
)

// Action says what a change did to the record it was about.
type Action string

// The actions.
const (
	Added   Action = "added"
	Changed Action = "changed"
	Removed Action = "removed"
	// Undid and PutBack are changes made by Undo. Kind and Name are those of the change that was
	// undone or put back.
	Undid   Action = "undid"
	PutBack Action = "putBack"
)

// State says whether a change can be undone.
type State string

// The states of a change. The first one that is true applies.
const (
	// EarlierVersion means that only texts were recorded, so it cannot be undone. When it was undone
	// nevertheless, by the version that made it, it is UndoneForGood.
	EarlierVersion State = "earlier"
	// Reversal means that it undid or put back another change, from where it can be reversed.
	Reversal State = "reversal"
	// Undone means that it was undone and can be put back.
	Undone State = "undone"
	// UndoneForGood means that it was undone and its values are no longer kept.
	UndoneForGood State = "undoneForGood"
	// Fixed means that its command cannot be undone, such as restoring a backup, or that it changed
	// too much or something secret, so that its values were not kept.
	Fixed State = "fixed"
	// TooOld means that its values are no longer kept.
	TooOld State = "tooOld"
	// NotAllowed means that the active member may not run the command that made it.
	NotAllowed State = "notAllowed"
	// Possible means that it can be undone, unless Plan finds something in the way.
	Possible State = "possible"
)

// Kind is a kind of record.
type Kind string

// The kinds of records. Other holds every kind without a name of its own, so none is left out.
const (
	Transaction Kind = "transaction"
	Account     Kind = "account"
	Bill        Kind = "bill" // everything that repeats
	Budget      Kind = "budget"
	Goal        Kind = "goal"
	ToDo        Kind = "todo"
	Event       Kind = "event"
	Category    Kind = "category"
	Rule        Kind = "rule"
	Workflow    Kind = "workflow"
	File        Kind = "file"
	Member      Kind = "member"
	Setting     Kind = "setting" // exchange rates too
	CustomPage  Kind = "page"
	Tile        Kind = "tile"
	Figure      Kind = "figure"
	Merchant    Kind = "merchant"
	CustomField Kind = "field"
	Other       Kind = "other"
)

// Group is a choice of kinds to filter by. A change matches when any of its records is of the group.
type Group string

// The groups of kinds. Every kind is in exactly one.
const (
	Everything   Group = ""
	Transactions Group = "transaction"
	Accounts     Group = "account"
	Bills        Group = "bill"
	Budgets      Group = "budget"
	Goals        Group = "goal"
	ToDos        Group = "todo"
	Categories   Group = "category"  // categories, rules and workflows
	Files        Group = "file"      // files
	Household    Group = "household" // members and settings
	AnythingElse Group = "other"     // events, pages and other records
)

// Ref points to a record. The zero value points to nothing.
type Ref struct {
	Kind Kind
	ID   string
}

// Field is one detail of a record, before and after a change. A value is money.Money, money.Rate, a
// time.Time that is a day, int, bool or string, where a record that is pointed to is given by its
// name. Nil means that there was nothing: Before on a record that was added, Now on one that was
// removed, and either on a detail that was empty.
type Field struct {
	Key         FieldKey
	Now, Before any
}

// FieldKey names a detail. It is the end of a copy key.
type FieldKey string

// The details a page can name.
const (
	FieldAmount      FieldKey = "amount" // for a budget its limit
	FieldBalance     FieldKey = "balance"
	FieldOpening     FieldKey = "opening"
	FieldName        FieldKey = "name"
	FieldFormulaName FieldKey = "formulaName"
	FieldPayee       FieldKey = "payee"
	FieldDay         FieldKey = "day"
	FieldDue         FieldKey = "due"
	FieldTargetDay   FieldKey = "targetDay"
	FieldTarget      FieldKey = "target"
	FieldAside       FieldKey = "aside" // what is set aside for a goal in accounts
	FieldCategory    FieldKey = "category"
	FieldSplit       FieldKey = "split" // the number of parts
	FieldAccount     FieldKey = "account"
	FieldToAccount   FieldKey = "toAccount"
	FieldMember      FieldKey = "member"
	FieldRole        FieldKey = "role"
	FieldNote        FieldKey = "note"
	FieldTags        FieldKey = "tags" // joined with commas
	FieldCleared     FieldKey = "cleared"
	FieldInReports   FieldKey = "inReports"
	FieldPeriod      FieldKey = "period"  // a cadence, such as "monthly"
	FieldRepeats     FieldKey = "repeats" // a cadence, such as "monthly"
	FieldPriority    FieldKey = "priority"
	FieldDone        FieldKey = "done"
	FieldRate        FieldKey = "rate" // interest for a year
	FieldExchange    FieldKey = "exchange"
	FieldCreditLimit FieldKey = "creditLimit"
	FieldMinimum     FieldKey = "minimum"
	FieldArchived    FieldKey = "archived"
	FieldCurrency    FieldKey = "currency"
	FieldEvent       FieldKey = "event" // of a payment
)

// Details is everything about one change.
type Details struct {
	Change Change
	// Today is the household's day.
	Today time.Time
	// Open is the record the change was about, or nothing when it no longer exists.
	Open Ref
	// Fields are all named details that changed, in the order described at Change, and OtherFields
	// how many more there were without a name.
	Fields      []Field
	OtherFields int
	// Records are the other records it changed, 20 at most, in the order they were written.
	// MoreRecords is how many there are beyond them.
	Records     []Item
	MoreRecords int
	// Reversed is the id of the change it undid or put back, for State Reversal.
	Reversed string
	// Later are the changes to the same record since, newest first, 20 at most.
	Later []Change
}

// Item is one record within a change. Fields holds at most one, as in Change.
type Item struct {
	ID     string
	Action Action
	Kind   Kind
	Name   string
	Fields []Field
}

// Plan is what Undo would do.
type Plan struct {
	// Stamp goes back to Undo.
	Stamp  kernel.Stamp
	Change Change
	// PutsBack is true when the change was undone, so Undo puts it back.
	PutsBack bool
	// Today is the household's day.
	Today time.Time
	// Effect is what happens to the record the change was about: Removed, Added when it comes back,
	// or Changed. Records is how many records of all kinds are written.
	Effect  Action
	Records int
	// Fields are the named details of that record that will differ. Now is the value of today and
	// Before the one it gets.
	Fields []Field
	// Also are the changes that go with it, newest first. When undoing they are every later change,
	// not yet undone, that wrote one of the same records or points to a record that would be gone,
	// and so on from those. When putting back they are the changes that were undone together with it.
	Also []Change
	// Balances are the accounts whose balance of today becomes different, in the order of Accounts.
	// Transactions dated after today change none. Unknown are the names of the accounts among them
	// whose balance cannot be worked out.
	Balances []Balance
	Unknown  []string
	// Reopens are the statements that have to be matched again, because a transaction matched with
	// them changes.
	Reopens []Statement
	// Blocked says why Undo would refuse, or is NotBlocked. BlockedBy is the name of the record or
	// change in the way, or empty when there is none to name.
	Blocked   Reason
	BlockedBy string
	// Broken says what would be wrong after it when Blocked is BreaksRule.
	Broken kernel.Problem
}

// Reason is why a plan cannot be carried out.
type Reason string

// The reasons.
const (
	NotBlocked Reason = ""
	// Unavailable means that the State of the change does not allow it.
	Unavailable Reason = "unavailable"
	// InUse means that a record that stays would point to one that is gone, and the change that made
	// it do so can no longer be undone, or was made by an earlier version.
	InUse Reason = "inUse"
	// ChangedSince means that a record changed in a way that is not in the history, or by a change
	// that can no longer be undone.
	ChangedSince Reason = "changedSince"
	// BreaksRule means that records would no longer go together in a way that a form would refuse as well, or that
	// an account, a transfer or a split would no longer add up.
	BreaksRule Reason = "rule"
)

// DebtSide says on which side of zero a debt balance stands.
type DebtSide string

const (
	// NotDebt means the account is not a debt.
	NotDebt DebtSide = ""
	// SideOwed means money is owed.
	SideOwed DebtSide = "owed"
	// SideFavor means more was paid than owed.
	SideFavor DebtSide = "favor"
	// SideZero means nothing is owed and nothing is in your favor.
	SideZero DebtSide = "zero"
)

// Balance is an account's balance of today, now and after Undo, as the Accounts page shows it.
type Balance struct {
	AccountID, Account string
	// Now and After are in the currency of the account. When Owed is true they are what is owed,
	// and not negative. When Debt is true and Owed is false they are stated-signed (positive is in
	// your favor, negative is owed).
	Now, After money.Money
	Owed       bool
	Debt       bool
	// TypedIn is the day the balance was last typed in by hand, when that was after the change.
	// Undoing makes such a balance differ from what was typed.
	TypedIn time.Time
}

// NowSide says which side of zero Now stands on.
func (b Balance) NowSide() DebtSide { return balanceSide(b.Debt, b.Owed, b.Now) }

// AfterSide says which side of zero After stands on.
func (b Balance) AfterSide() DebtSide { return balanceSide(b.Debt, b.Owed, b.After) }

func balanceSide(debt, owed bool, amount money.Money) DebtSide {
	if owed {
		return SideOwed
	}
	if !debt {
		return NotDebt
	}
	switch {
	case amount.IsNegative():
		return SideOwed
	case amount.IsPositive():
		return SideFavor
	default:
		return SideZero
	}
}

// Statement is a match with a bank statement.
type Statement struct {
	AccountID, Account string
	Day                time.Time
}
