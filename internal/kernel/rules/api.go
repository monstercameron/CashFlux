// SPDX-License-Identifier: MIT

// Package rules files transactions by what they say, how much they are and which account they are
// in, and keeps the names a household has chosen for merchants.
//
// Each thing a rule does is decided by the first rule that fits and does that thing. That holds for
// transactions filed from now on; saved ones change only through FilePast or Draft.Past.
//
// Rules look neither at money moved between the household's own accounts nor at balance corrections,
// and no figure here counts them. A transaction dated after today counts nowhere, and a split counts
// as one transaction. The last 12 months are the days from Page.Since to today, both included.
//
// Every command needs kernel.EditRecords and is refused with kernel.ErrForbidden otherwise. It fails
// with kernel.ErrNotFound when a record is gone and with kernel.ErrConflict when it changed since its
// stamp was read. Submitting the same thing twice changes nothing the second time.
package rules

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// API is everything a page can do with rules and merchant names.
type API interface {
	// Page returns the rules in the order they run.
	Page(ctx context.Context, view View) (Page, error)
	// Rule returns one rule with the newest transactions it decided, limit of them at most.
	Rule(ctx context.Context, id string, limit int) (Details, error)
	// Form returns what the form shows: a rule to edit, or a new one filled in from the seed.
	Form(ctx context.Context, seed Seed) (Form, error)
	// Try says what a draft fits and what saving it would do. It needs a text or a limit, not yet
	// anything to do, and refuses the rest with the same problems as Add and Edit.
	Try(ctx context.Context, draft Draft) (Trial, error)
	// TryPast says what FilePast would do.
	TryPast(ctx context.Context, past Past) (PastTrial, error)

	// Add creates a rule right above the first one that would keep it from ever deciding anything,
	// else after all others.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Edit replaces a rule. It keeps its place.
	Edit(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Remove deletes a rule. What it has filed stays as it is.
	Remove(ctx context.Context, id string) (kernel.Receipt, error)
	// Move puts a rule right before another one, or after all others when beforeID is empty.
	Move(ctx context.Context, id, beforeID string) (kernel.Receipt, error)
	// FilePast uses one rule or all of them on saved transactions.
	FilePast(ctx context.Context, past Past) (kernel.Receipt, error)
	// Accept adds a suggested rule under the given id.
	Accept(ctx context.Context, key, id string) (kernel.Receipt, error)
	// Dismiss hides a suggestion for thirty days.
	Dismiss(ctx context.Context, key string) (kernel.Receipt, error)

	// Names returns the merchant names the household chose, by the name shown.
	Names(ctx context.Context, search string) (Names, error)
	// Name returns one of them, or what the form for a new one offers when the id is empty.
	Name(ctx context.Context, id string) (NameDetails, error)
	// TryName returns how many transactions a name changes the look of.
	TryName(ctx context.Context, name NameDraft) (int, error)
	// SaveName creates or changes a name. No transaction changes.
	SaveName(ctx context.Context, name NameDraft) (kernel.Receipt, error)
	// RemoveName deletes a name. Its transactions show the statement's again.
	RemoveName(ctx context.Context, id string) (kernel.Receipt, error)
}

// View says which rules to show.
type View struct {
	// Search looks in everything a row says about the rule.
	Search     string
	CategoryID string
}

// Page is what the page shows.
type Page struct {
	Today, Since time.Time
	CanEdit      bool
	Standing     Standing
	// Count is the number of all rules, Matching of those in the view.
	Count, Matching int
	Rules           []Row
	// Troubles is about all rules, worst first.
	Troubles []Trouble
	// Suggestions are the rules worth adding, best supported first.
	Suggestions []Suggestion
	// Categories are those that rules file into.
	Categories []Choice
}

// Case says which sentence answers the page's question.
type Case string

// The cases.
const (
	Some    Case = "some"
	Every   Case = "every"
	Nothing Case = "nothing" // no rule fits any transaction
	Waiting Case = "waiting" // there are rules and no transactions
	NoRules Case = "none"
)

// Standing says how much the rules do.
type Standing struct {
	Case Case
	// Covered of the Counted transactions get their category from a rule, whether or not somebody
	// changed it later. A category that is chosen because of its name alone does not count.
	Covered, Counted int
	// Uncategorized is how many of them have no category now, or a part without one.
	Uncategorized int
	// Fillable is how many of the Uncategorized get a category from FilePast with Fill and all rules.
	Fillable int
	// Ready is the number of suggestions.
	Ready int
	// Parts say where the categories come from, in the order of PartKind. Their Counts add up to
	// Counted, and none of them is 0.
	Parts []Part
}

// PartKind says where categories come from.
type PartKind string

// The sources, in the order of Standing.Parts.
const (
	PartRule   PartKind = "rule"   // one of the five rules that choose most, the biggest first
	PartOthers PartKind = "others" // the rest of the rules together
	PartHand   PartKind = "hand"   // no rule chooses it, and it has a category
	PartOpen   PartKind = "open"   // no rule chooses it, and it needs one
)

// Part is how many of the Counted transactions have their category from one source. PartRule and
// PartOthers together are Covered. Only the category counts, so a rule's Count may be less than its
// Row.Decided.
type Part struct {
	Kind PartKind
	// RuleID, Text and Category are those of the rule of a PartRule.
	RuleID, Text string
	Category     Choice
	// Rules is how many rules a PartOthers stands for.
	Rules int
	Count int
}

// Choice is a record to choose from, or one a rule names. A record that is Gone has no name.
type Choice struct {
	ID, Name string
	Gone     bool
}

// Row is one rule.
type Row struct {
	ID    string
	Stamp kernel.Stamp
	// Text is what a transaction has to say, "" when only the limits count. It is looked for at the
	// start of a word in the payee, in that without what a card processor adds, in the name it is
	// shown under and in the description. Older rules may also find it inside a word of the payee.
	Text   string
	Limits Limits
	Does   Does
	// Decided is how many transactions of the last 12 months it decides something about.
	Decided int
	Trouble *Trouble
	// Up, Down and Top are what to give to Move as beforeID, nil where it cannot go.
	Up, Down, Top *string
}

// Flow is the direction of the money a rule wants.
type Flow = rules.Flow

// The directions.
const (
	EitherWay = rules.EitherWay
	GoingOut  = rules.GoingOut
	ComingIn  = rules.ComingIn
)

// Limits are what a rule fits besides its text. Amounts have no sign; both ends are included.
type Limits struct {
	// Exact wants Text to be the merchant's whole name.
	Exact             bool
	Flow              Flow
	From, To          *money.Money
	Account           Choice
	FirstDay, LastDay time.Time
	// Kept are limits the form has no field for.
	Kept []Kept
}

// Kept is a limit the form has no field for. Its Text is the name of an account for KeptOther. The
// signed amount is above or below Amount, never equal to it.
type Kept struct {
	ID     string
	Kind   KeptKind
	Text   string
	Amount *money.Money
}

// KeptKind says what such a limit is about.
type KeptKind = rules.KeptKind

// The kinds.
const (
	KeptText    = rules.KeptText
	KeptDetail  = rules.KeptDetail
	KeptName    = rules.KeptName
	KeptUnlike  = rules.KeptUnlike
	KeptAbove   = rules.KeptAbove
	KeptBelow   = rules.KeptBelow
	KeptOther   = rules.KeptOther
	KeptUnknown = rules.KeptUnknown
)

// Does is what a rule does.
type Does struct {
	Category, Member, Pays Choice
	Tags                   []string
	Rename                 string
	Reviewed, LeaveOut     bool
	// MoneyBack is only there for a transaction: it came in and goes into a category for spending, so it counts
	// as money back and as income no longer.
	MoneyBack bool
}

// TroubleKind says what is wrong with a rule.
type TroubleKind string

// The troubles, worst first.
const (
	CategoryGone TroubleKind = "category"
	AccountGone  TroubleKind = "account"
	MemberGone   TroubleKind = "member"
	Unreadable   TroubleKind = "limit"
	Double       TroubleKind = "double"
	Hidden       TroubleKind = "hidden"
)

// Trouble is something wrong with a rule. Other is the rule above that is the same or hides it.
type Trouble struct {
	Kind           TroubleKind
	RuleID, Rule   string
	OtherID, Other string
}

// Suggestion is a rule worth adding: Agree of Seen transactions with this text are in the category.
type Suggestion struct {
	Key, Text   string
	Category    Choice
	Agree, Seen int
}

// Details is one rule with what it has done.
type Details struct {
	Row
	// Total is how many transactions it decides something about in all, and Last the day of the
	// newest.
	Total int
	Last  time.Time
	// Transactions are those of the last 12 months, newest first; Count is how many there are.
	Transactions []Transaction
	Count        int
}

// Transaction is one a rule decided.
type Transaction struct {
	ID, Payee string
	Day       time.Time
	Amount    money.Money
	// Category is the present one. A split has none of its own.
	Category Choice
	Split    bool
}

// Seed says what the form starts with.
type Seed struct {
	RuleID           string
	TransactionID    string
	Text, CategoryID string
}

// Draft is a rule as filled in on the form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID    string
	Stamp kernel.Stamp
	Text  string
	Exact bool
	Flow  Flow
	// From and To are in Currency.
	From, To          *money.Money
	Currency          string
	AccountID         string
	FirstDay, LastDay time.Time
	// Kept are the ids of the limits to keep.
	Kept []string
	// Category is an id, or the name of a new category.
	Category           string
	Tags               []string
	Rename             string
	MemberID           string
	PaysID             string
	Reviewed, LeaveOut bool
	// Past says what to do with saved transactions, all the way back.
	Past How
}

// Form is what the form shows.
type Form struct {
	Draft      Draft
	Merchants  []Choice
	Accounts   []Choice
	Members    []Choice
	Categories []CategoryChoice
	Currencies []string
	Kept       []Kept
}

// CategoryChoice is a category by its path.
type CategoryChoice struct {
	ID, Path string
	Kind     domain.CategoryKind
}

// How says what may change on saved transactions. Reviewed and split ones never do.
type How string

// The ways.
const (
	Leave How = ""
	// Fill sets a category, a member and a bill where there is none, and adds tags.
	Fill How = "fill"
	// Change also replaces the category and the description, marks as reviewed and leaves out.
	Change How = "change"
)

// Since says how far back to go.
type Since string

// The spans. The last 12 months are this one until today and the eleven before it.
const (
	Always           Since = ""
	ThisYear         Since = "year"
	LastTwelveMonths Since = "12"
)

// Past is a pass over saved transactions, with one rule or, without an id, with all of them.
type Past struct {
	RuleID string
	Since  Since
	How    How
}

// Trial says what a draft fits and does.
type Trial struct {
	// Fits is how many transactions of the last 12 months it fits, and Names up to three merchants.
	Fits  int
	Names []string
	// Fitting are the Fits, newest first, all of them.
	Fitting []Transaction
	// Above is the text of the rule it goes above.
	Above string
	Past  PastTrial
}

// PastTrial says what a pass over saved transactions does.
type PastTrial struct {
	// Changes is how many change, and Replaced how many of them go to another category.
	Changes, Replaced int
	// Categories is in how many categories they are now, 0 below three.
	Categories int
	// Fillable is how many Fill would change, whatever How says.
	Fillable int
	// List are the Changes, newest first, all of them.
	List []Changed
}

// Changed is a saved transaction that a pass changes. Transaction is the one there is now, and Does
// holds only what becomes different: a category, member or bill it gets, the tags that are added, the
// new description, and whether it becomes reviewed or left out.
type Changed struct {
	Transaction Transaction
	Does        Does
}

// Names are the merchant names the household chose.
type Names struct {
	CanEdit         bool
	Count, Matching int
	Names           []NameRow
}

// NameRow is one chosen name.
type NameRow struct {
	ID           string
	Raw, Shown   string
	Transactions int
}

// NameDetails is one chosen name with its history.
type NameDetails struct {
	Draft     NameDraft
	Earlier   []EarlierName
	Merchants []Choice
}

// EarlierName is what a merchant was called until a day.
type EarlierName struct {
	Name  string
	Until time.Time
}

// NameDraft is a chosen name as filled in on the form.
type NameDraft struct {
	ID    string
	Stamp kernel.Stamp
	// Raw is the name on statements; it cannot change afterwards.
	Raw, Shown string
}

// The problems Add, Edit, Try and SaveName report, with the field and the arguments.
const (
	ProblemLimits    = "rules.problem.limits"    // text: neither a text nor a limit
	ProblemDoes      = "rules.problem.does"      // category: it would do nothing
	ProblemAmount    = "rules.problem.amount"    // from or to: below zero
	ProblemTooLarge  = "rules.problem.tooLarge"  // from or to: exceeds money.MaxMinor
	ProblemCurrency  = "rules.problem.currency"  // from or to: not in Draft.Currency
	ProblemOrder     = "rules.problem.order"     // to: below from; from
	ProblemLastDay   = "rules.problem.lastDay"   // lastDay: before the first day; that day
	ProblemKept      = "rules.problem.kept"      // kept: a limit that cannot be read is kept
	ProblemCategory  = "rules.problem.category"  // category: gone
	ProblemAccount   = "rules.problem.account"   // account: gone
	ProblemMember    = "rules.problem.member"    // member: gone
	ProblemPays      = "rules.problem.pays"      // pays: gone
	ProblemRaw       = "rules.problem.raw"       // raw: missing
	ProblemShown     = "rules.problem.shown"     // shown: missing
	ProblemNameTaken = "rules.problem.nameTaken" // raw: it has a name; that name
)
