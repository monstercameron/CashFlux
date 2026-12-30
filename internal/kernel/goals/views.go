// SPDX-License-Identifier: MIT

package goals

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// View says which goals a page is about. The filters add up.
type View struct {
	// MemberID keeps what is in the view of one member, as on Home: their goals and the shared ones, and
	// their money and that of the household. With Household it keeps only the shared goals, and all money.
	MemberID string
	// AccountID keeps the goals that have money set aside in an account.
	AccountID string
	// Finished adds the finished goals.
	Finished bool
	// CourseLimit caps how many drawn money goals have a non-active course (Finish) worked out by
	// Page. Zero means all of them; active goals always keep theirs because they share what is left.
	// A goal's course is always worked out when it is opened with Goal.
	CourseLimit int
}

// Page is what the goals page shows.
type Page struct {
	// Today is the household's day.
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// CanSetAside reports that a goal about money is there that is not finished, in any view.
	CanSetAside bool
	// HasFinished reports that the view has finished goals, shown or not.
	HasFinished bool
	// CanOrder reports two active goals or more, in any view.
	CanOrder bool
	// Members are the members of the household, by name, also those without a goal of their own.
	Members []Choice
	// Opening is nil when the view has no goal that is not finished.
	Opening *Opening
	// Concerns are the three worst, worst first.
	Concerns []Concern
	// Groups are in the order of the GroupKind constants, without empty ones. Within Look the late
	// ones come first, then by day; without a day in the order of the goals.
	Groups []Group
	// Places are the accounts with money for the goals of the view, by name, then the money that is
	// not tied to one.
	Places []Place
}

// Choice is something that can be picked by name.
type Choice struct{ ID, Name string }

// Case says which sentence answers the page. The first one that applies counts, in the order of the
// constants.
type Case string

// The cases of an opening.
const (
	// InAccount is the case of a view with an AccountID. Amount is what is set aside there and Free
	// what is free.
	InAccount Case = "account"
	// OverAccount is the same when more is set aside than the account holds, which is Balance.
	OverAccount Case = "accountOver"
	// OtherKinds means that no goal is about money. Done of Count goals are done.
	OtherKinds Case = "others"
	// AllReached means that all goals about money are reached.
	AllReached Case = "reached"
	// AllPaused means that the ones that are not reached are paused.
	AllPaused Case = "paused"
	// NoRate means that nothing could be counted. Amount.Missing names the currencies.
	NoRate Case = "noRate"
	// NoPlan means that no active goal has a part this month. Amount is what the active goals have,
	// Target what they need in all.
	NoPlan Case = "noPlan"
	// Done means that nothing is left to set aside this month. Amount is what was set aside since
	// the first of the month, for the goals of the view, less what was taken out. In this case and
	// in Open and Partly nothing counts in Amount that goes to a debt; that is Debts. Amount is zero when
	// only debts ask for money.
	Done Case = "done"
	// Lacking means that the goals still need more this month than is free, with what
	// they ask for a debt. Amount is the difference, as in Proposal.Lacking. In this case and the next two
	// Free is what is free for the view, as in Proposal.Free, in the household's currency; Amount.Missing
	// names what it leaves out.
	Lacking Case = "lacking"
	// Open means that nothing was set aside yet this month. Amount is what the goals still need.
	Open Case = "open"
	// Partly means that something was. Amount is what the goals still need.
	Partly Case = "partly"
)

// Opening is the answer of the page. Fields a case does not name are zero.
type Opening struct {
	Case           Case
	Amount, Target kernel.Total
	Free, Balance  money.Money
	// Debts is what the goals of the view still ask for this month that pay off a debt, or that may be
	// there for one while nobody has said so, in the four cases about this month. Nothing is set aside for
	// them.
	Debts kernel.Total
	// Spendable is what Home says can be spent for the same member, in the four cases about this month: Free
	// less what all goals of the view still ask for, and never below zero. A page that names
	// Free says that the goals are not taken off yet, or people take the two for one figure.
	Spendable money.Money
	// Member is the name of the member of the view; empty for everyone, for Household and in a view of one
	// account, where the goals of everybody count.
	Member string
	// Account is the name of the account of the view.
	Account     string
	Done, Count int
	// Behind is how many money goals in the view are late or behind.
	Behind int
}

// ConcernKind says what is wrong, worst first in the order of the constants.
type ConcernKind string

// The kinds of concern.
const (
	// ConcernLate means that the day of a goal has passed and Amount is missing. A goal is not late on its
	// day.
	ConcernLate ConcernKind = "late"
	// ConcernOverbooked means that Amount is set aside in an account that holds only Free.
	ConcernOverbooked ConcernKind = "overbooked"
	// ConcernBehind means that the goal's part is Amount and only Free of what is left in a month reaches
	// it. What bills bring to a debt is in neither, here and in ConcernShared.
	ConcernBehind ConcernKind = "behind"
	// ConcernShared stands in place of several ConcernBehind. It means that Count goals of the view get
	// less than their part, because all active goals of the household together ask for Amount a month
	// and only Free is left. Both are in the household's currency. Goal.Concern stays ConcernBehind.
	ConcernShared ConcernKind = "shared"
	// ConcernUnrated means that Count goals are in no sum, for want of a rate for Currencies.
	ConcernUnrated ConcernKind = "unrated"
)

// Concern is something that needs a decision. Fields a kind does not name are zero.
type Concern struct {
	Kind ConcernKind
	// GoalID and Goal belong to ConcernLate and ConcernBehind, AccountID and Account to
	// ConcernOverbooked.
	GoalID, Goal       string
	AccountID, Account string
	Amount, Free       money.Money
	// Day is the goal's day.
	Day time.Time
	// NewDay belongs to ConcernLate: the last day of the month of Row.Finish. Zero when it gets nothing, and for the goal of a bill.
	NewDay time.Time
	// BillID is the recurring payment that made the goal, whose day and amount only change there.
	BillID     string
	Currencies []string
	Count      int
}

// GroupKind is a part of the list.
type GroupKind string

// The parts of the list.
const (
	// LookGroup holds goals that are Late, Behind or Unknown.
	LookGroup     GroupKind = "look"
	TrackGroup    GroupKind = "track"
	NoDayGroup    GroupKind = "noDay"
	PausedGroup   GroupKind = "paused"
	ReachedGroup  GroupKind = "reached"
	FinishedGroup GroupKind = "finished"
)

// Group is a part of the list with its goals.
type Group struct {
	Kind GroupKind
	Rows []Row
}

// Measure is how a goal is measured.
type Measure string

// The measures of a goal.
const (
	// Money is an amount to reach.
	Money Measure = "money"
	// Steps are the to-dos of the goal.
	Steps Measure = "steps"
	// Once is done or not.
	Once Measure = "once"
	// Checks are a number of check-ins in a rhythm.
	Checks Measure = "checks"
)

// Standing is where a goal stands today. There is one definition for the whole app. The first that
// applies counts, in the order of the constants.
type Standing string

// The standings of a goal.
const (
	// Finished means that a person put it away.
	Finished Standing = "finished"
	// Unknown means that an amount of it has no exchange rate.
	Unknown Standing = "unknown"
	// Reached means that it has its target, or that it is done.
	Reached Standing = "reached"
	// Paused means that it starts again after today.
	Paused Standing = "paused"
	// Late means that its day was before today.
	Late Standing = "late"
	// Behind means that what is left in a month does not reach its part, or that its part, when
	// a person set it, does not reach the target by its day.
	Behind Standing = "behind"
	// NoDay means that it has no day, so there is nothing to be in time for.
	NoDay Standing = "noDay"
	// OnTrack is every other goal with a day.
	OnTrack Standing = "track"
)

// ReadingKind says what the figure at the end of a row is.
type ReadingKind string

// The kinds of reading.
const (
	// ReadsMonth is what the goal still needs this month.
	ReadsMonth ReadingKind = "month"
	// ReadsDone means that it has what it needs this month.
	ReadsDone ReadingKind = "done"
	// ReadsShort is what a late goal is missing.
	ReadsShort ReadingKind = "short"
	// ReadsLacks is how much of the part of a goal that is behind is not left in a month: this month, or
	// the months after it when this month's part is there.
	ReadsLacks ReadingKind = "lacks"
	// ReadsToGo is what is missing for a goal without a part.
	ReadsToGo ReadingKind = "toGo"
	// ReadsUntil is the day a paused goal starts again.
	ReadsUntil ReadingKind = "until"
	// ReadsReached has no value.
	ReadsReached ReadingKind = "reached"
	// ReadsFinished is the day a goal was finished; zero when older versions did not keep it.
	ReadsFinished ReadingKind = "finished"
	// ReadsStreak is the number of check-ins in a row without a gap in the rhythm, two or more.
	ReadsStreak ReadingKind = "streak"
	// ReadsOpen is a goal that is not about money and not done.
	ReadsOpen ReadingKind = "open"
)

// Reading is the figure at the end of a row.
type Reading struct {
	Kind   ReadingKind
	Amount money.Money
	Day    time.Time
	Count  int
}

// Row is a goal in the list.
type Row struct {
	ID, Name string
	Measure  Measure
	Standing Standing
	// PhotoID is the file shown with it, or empty. PhotoText says what is in the picture, for somebody
	// who cannot see it; empty when nobody wrote it.
	PhotoID, PhotoText string
	// Have and Target are in the goal's currency, and nil for goals that are not about money. Have
	// is also nil when it is Unknown.
	Have, Target *money.Money
	Reading      Reading
	// Day is zero for a goal without one.
	Day time.Time
	// Since is the day it was added, or that of its first entry. Zero when that is not known, and for
	// goals that are not about money.
	Since time.Time
	// Monthly is the month's part, and for a paused goal the one after the pause. Nil without one.
	Monthly *money.Money
	// Bills is what the bills for its debt bring in each month after this one, for a goal that pays one off,
	// also when Monthly is nil. It is part of Monthly and can be more. Only the rest has to be found, so
	// Finish counts it, and Reading and the concerns do not ask for it. Nil when that is nothing.
	Bills *money.Money
	// Later is what Monthly becomes with the next month, because purchases took Used out of the goal this
	// month: this month's part stays what it was, and what was spent is spread over the months after it.
	// Used is below zero when money came back, and Later is less than Monthly then. Finish counts both.
	// Both are nil otherwise, and for a goal with an amount a month of its own.
	Later, Used *money.Money
	// Growth is what the goal counts on a year, in hundredths of a percent, when Monthly is less because
	// of it, and Flat what Monthly would be without it. Growth is a hope and no payment, so a page that
	// shows Monthly says both. Zero and nil for a goal that names no growth, has no day, or has an amount
	// a month of its own.
	Growth int
	Flat   *money.Money
	// Finish is the first day of the month in which a goal about money is reached. An active one gets
	// its part of what is left in a month, after the goals before it, and what one of those no longer
	// needs goes to the next; the first payment is that of this month. A paused one gets its part from
	// the month in which the pause ends. Bills come in every month, also without a part and in a pause. It
	// counts the growth the goal names. Zero when that is never.
	// Order and Trial mean the same by it.
	Finish time.Time
	// Stops are the monthly amounts Trial offers, in order, and Now is the index of today's part.
	// NowOutcome is the outcome of today's part (matching Trial.Stops[Trial.Now].Outcome) so the
	// page can show the settled trial wording before Trial loads. Stops is nil when nothing can be tried.
	Stops      []money.Money
	Now        int
	NowOutcome Outcome
	// Percent is how much of the target is reached, rounded down, from 0 to 100.
	Percent int
	// Expected is where a goal about money with a day should be today to get there in equal steps
	// since it was added, from 1 to 100. Zero without a day, and when it is late, paused or reached.
	Expected int
	// Done of Count steps or check-ins. Once has a Count of 1.
	Done, Count int
	// Missing are the currencies without a rate, sorted.
	Missing []string
	// Pays is the debt it pays off. Have is then what was paid off since it began, worked out from the
	// debt, and it never lacks more than what is owed. Asks is the debt it looks like, while nobody has
	// said whether it pays that one off; API.AnswerDebt answers it. Until then Allocate gives the money to
	// the debt. One of them is nil, both for most goals.
	Pays, Asks *Debt
}

// Goal is one goal with everything its drawer shows.
type Goal struct {
	Row
	// Today is the household's day, and CanEdit is false for a member who may only look.
	Today   time.Time
	CanEdit bool
	Form    Form
	// Owner, Account and Category are the names of what Form has the ids of. Owner is empty for a
	// shared goal.
	Owner, Account, Category string
	// Bill is the recurring payment that made the goal. Its form is over there.
	Bill *Choice

	// Left is what is missing to the target, Over what it has beyond it. One of them is nil, both
	// when that is Unknown.
	Left, Over *money.Money
	// Free is what is left of a month for a goal that is behind: of the month Reading is about.
	Free *money.Money
	// Extra is what a debt goal asks for each month on top of what bills already pay toward the debt,
	// or nil when there are no bills or no extra amount.
	Extra *money.Money
	// PausedUntil is zero when it is not paused, FinishedOn when it is not finished or not known.
	PausedUntil, FinishedOn time.Time
	// Concern is its own ConcernLate or ConcernBehind, or nil.
	Concern *Concern

	// Places is where the money is, accounts by name and what is not tied to one last.
	Places []Held
	// Holders are the accounts that can hold money for it: its usual one, then the one with most of
	// it, then by what is free, most first.
	Holders []Holder
	// Loose is what is not tied to an account, or nil.
	Loose *money.Money
	// Entries are the last twelve, latest first.
	Entries []Entry
	// MonthsMet of the last Months whole months, at most six and none from before it was added, had
	// at least the month's part they had then. A month in which it was paused does not count.
	MonthsMet, Months int

	// Past is what the goal had at the end of each month since its first entry, 24 at most, and
	// today. Ahead goes on from today to the end of each month until Finish, 120 at most. Needed is
	// the same with the amounts that reach the target by its day, and nil unless it is behind.
	Past, Ahead, Needed []DayAmount

	// Steps are the to-dos of a goal measured by steps, open ones first, in the order of To-do.
	Steps []Step
	// OpenSteps is how many open to-dos name the goal, whatever it is measured by.
	OpenSteps int
	// Budgets are those that save for it, by name.
	Budgets []Choice
}

// DayAmount is an amount on a day.
type DayAmount struct {
	Day    time.Time
	Amount money.Money
}

// Step is a to-do of a goal.
type Step struct {
	TaskID, Title string
	Done          bool
}

// Held is the part of a goal in one place. AccountID and Account are empty for what is not tied to
// an account. The amount is in the currency of the account.
type Held struct {
	AccountID, Account string
	Amount             money.Money
}

// Holder is an account that can hold money for a goal. All amounts are in its currency.
type Holder struct {
	AccountID, Account string
	Free               money.Money
	// Month is what the goal still needs this month and Left what it lacks in all. Nil when that is
	// nothing, or without an exchange rate.
	Month, Left *money.Money
}

// Place is an account with what goals have set aside there.
type Place struct {
	// AccountID and Account are empty for what goals with a usual account have, without being set aside
	// in any. A goal that names no account, or a debt it pays off, is not in it: nobody knows of such
	// money, and what was paid off is spent. Goal.Loose has it.
	AccountID, Account string
	// Amount is what the goals of the view have there; its parts are Goals.
	Amount kernel.Total
	// Free is what is free there, or nil when the money is not tied to an account.
	Free *money.Money
	// Over is how much more than the balance all goals have there, or nil.
	Over  *money.Money
	Goals []Share
}

// Share is what one goal has in a place.
type Share struct {
	GoalID, Goal string
	Amount       money.Money
}

// EntryKind says how an amount came to a goal or left it.
type EntryKind string

// The kinds of entry.
const (
	EntryAside   EntryKind = "aside"
	EntryRoundUp EntryKind = "roundUp"
	EntryOut     EntryKind = "out"
	// EntrySpent is a purchase in the goal's category, and EntryBack what came back when it was
	// deleted, changed or refunded.
	EntrySpent EntryKind = "spent"
	EntryBack  EntryKind = "back"
	// EntryBefore is what older versions wrote down as saved, and for a goal that pays off a debt what was
	// paid before it began.
	EntryBefore EntryKind = "before"
	// EntryPaid is a payment to the debt that the goal pays off, and EntryOwed what was added to that debt,
	// as interest is.
	EntryPaid EntryKind = "paid"
	EntryOwed EntryKind = "owed"
)

// Entry is an amount that was set aside or left a goal.
type Entry struct {
	// ID is there for old entries too.
	ID   string
	Kind EntryKind
	Day  time.Time
	// Account is empty when it was not tied to one. Payee belongs to EntrySpent and EntryBack.
	Account, Payee string
	// Amount is negative when it left the goal.
	Amount money.Money
	// CanTakeBack is true for EntryAside, EntryRoundUp and EntryBefore while all of the amount is
	// still set aside in its place.
	CanTakeBack bool
}
