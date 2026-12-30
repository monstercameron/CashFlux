// SPDX-License-Identifier: MIT

// Package networth holds the business logic of net worth and its history.
//
// The files named old_ serve the screen that the new page replaces, and are deleted with it.
package networth

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read and do.
type API interface {
	// Page returns everything the page shows.
	Page(ctx context.Context, view View) (Page, error)
	// Between explains the change from one day of the history to a later one.
	Between(ctx context.Context, stretch Stretch) (Change, error)
	// Choice returns how the page was last left.
	Choice(ctx context.Context) (Choice, error)
	// Choose remembers how the page is left.
	Choose(ctx context.Context, choice Choice) (kernel.Receipt, error)
}

// AllTime is the window that opens with the first record.
const AllTime = 0

// Windows are the lengths a window can have, in calendar months with the current one included.
func Windows() []int { return []int{1, 6, 12, 24, 60, AllTime} }

// The problems commands and queries report.
const (
	ProblemWindow = "networth.problem.window"
	// ProblemStretch is a stretch that does not end after it begins, or leaves the recorded history.
	ProblemStretch = "networth.problem.stretch"
	// ProblemBalance is an account whose balance cannot be worked out. Its argument is the name.
	ProblemBalance = "networth.problem.balance"
)

// View says what to show.
type View struct {
	// Months is the length of the window, one of Windows.
	Months int
	// Adjustment is the description the app gives to balance corrections, in the person's language.
	Adjustment string
	// MemberID shows the accounts that are in the view of one member, as on Home: theirs, those they own a part
	// of, and the household's, each in full. Empty, or the id of nobody, shows all accounts.
	MemberID string
}

// MemberChoice is a member of the household to choose.
type MemberChoice struct{ ID, Name string }

// Stretch is a part of the history, from the beginning of the day From to the beginning of the day To,
// as in Page.Points. To today means the end of today.
type Stretch struct {
	From, To time.Time
	// Adjustment and MemberID are as in View.
	Adjustment, MemberID string
}

// Change is what happened to net worth in a stretch. Over the window of a Page it has the same Start,
// Steps and Movers.
type Change struct {
	From, To time.Time
	// LastDay is the last day whose transactions are part of it: the day before To, or today.
	LastDay time.Time
	// Way is Up, Down or Same.
	Way Way
	// Start and End are net worth at both ends. The amounts of Steps lead from one to the other, and
	// so do the moves of Movers.
	Start, End money.Money
	// Missing are the currencies without an exchange rate in which there was money at one of the ends.
	Missing []string
	Steps   []Step
	// Movers have the balances of both ends. Checked and Old are about today.
	Movers []Account
}

// Turn says how an account changed over c: "now", "same", "crossed", "up" or "down".
// Up is more of what it is now, so a debt that grew went up; one that was on the other side before
// has crossed over.
func (c Change) Turn(a Account) string {
	switch {
	case c.Way == Started:
		return "now"
	case a.Move.IsZero():
		return "same"
	case !a.Start.IsZero() && a.Start.IsNegative() != a.Owed:
		return "crossed"
	case a.Move.IsNegative() == a.Owed:
		return "up"
	}
	return "down"
}

// Choice is what the page remembers.
type Choice struct {
	Months int
	// Full is the numbered document of the old screen instead of its overview.
	Full bool
}

// Page is where the whole household stands at the end of today, and how it got there. All amounts
// are in the base currency unless they say otherwise. Accounts in LeftOut are part of no amount.
type Page struct {
	Today time.Time
	// Empty means there is no account in use in the view, and nothing below but CanEdit, Member and Members is
	// filled in.
	Empty bool
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Member is the name of the member of the view, empty for everyone.
	Member string
	// Members are the members of the household, by name.
	Members []MemberChoice
	Window  Window
	Answer  Answer

	Net kernel.Total
	// Missing are the currencies without an exchange rate in which there was money at one of Points or is now.
	// Start, Points and Steps leave it out. Net and both sides name only what is missing now.
	Missing []string
	// Start is net worth when the window opens. The amounts of Steps lead from there to Net, and so
	// do the moves of Movers.
	Start money.Money
	// Steps are the reasons for the change, largest first.
	Steps []Step
	// Movers are the accounts whose balance changed, largest change first.
	Movers []Account
	// Points is the history over the window, oldest first.
	Points []Point
	// Course is how Points ran.
	Course Course
	// Marks are the points before which net worth changed far more than it usually does between two
	// points, at most three, oldest first.
	Marks []Mark

	Own, Owe Side
	// DebtPercent is what is owed as a percentage of what is owned, nil when nothing is owned.
	DebtPercent *int64
	Reserve     Reserve

	// Counted is how many accounts are in the figures, and InUse how many there are.
	Counted, InUse int
	// Accounts are all accounts in use, by name.
	Accounts []Account
	// Converted are the currencies, sorted, that were converted to the base currency.
	Converted []string
	// Old are the accounts in the figures whose balance needs a check, longest unchecked first.
	Old []Account
	// LeftOut are the accounts in use that are not in the figures.
	LeftOut []Account
	// Largest is an account that is a third or more of everything owned, nil when there is none or
	// when nothing else is owned. LargestOld says that its balance needs a check, so that the whole
	// answer is in doubt.
	Largest    *Account
	LargestOld bool

	// Milestones and Next are about the whole history, whatever window is shown.
	//
	// Milestones are the round figures passed, the turns and the falls, newest first.
	Milestones []Milestone
	// Next is the round figure ahead, nil when none can be named. Stalled says that this is because
	// net worth has not been growing.
	Next    *Next
	Stalled bool
}

// Window is the time the page covers: From up to and including To, which is today. It does not
// begin before the first record.
type Window struct {
	Months   int
	From, To time.Time
}

// Way is how net worth compares with the opening of the window.
type Way string

const (
	// Up is more than then.
	Up Way = "up"
	// Down is less than then.
	Down Way = "down"
	// Same is as much as then.
	Same Way = "same"
	// Started means that the window opens today, so there is nothing to compare with yet.
	Started Way = "started"
	// NoRates means that no account that counts has an exchange rate.
	NoRates Way = "noRates"
	// NoneCounted means that every account is left out by choice.
	NoneCounted Way = "noneCounted"
)

// Answer says where the household stands and which way it is going.
type Answer struct {
	Way Way
	// Below is true when more is owed than owned.
	Below bool
	// Amount is net worth and Change the difference to the opening of the window. Neither is
	// negative: Below and Way say what they mean.
	Amount, Change money.Money
	// Reason is the largest step in the direction of Way, nil without one.
	Reason *Reason
}

// Reason is a step as a cause. Amount is not negative.
type Reason struct {
	Kind   StepKind
	Amount money.Money
}

// StepKind says why net worth changed.
type StepKind string

const (
	// Kept is what came in less what went out.
	Kept StepKind = "kept"
	// Market is what investments gained or lost, apart from money paid in or taken out.
	Market StepKind = "market"
	// Paid is what payments and refunds took off debts.
	Paid StepKind = "paid"
	// Borrowed is what charges, loans and interest added to debts.
	Borrowed StepKind = "borrowed"
	// Values are new values and corrected balances that somebody entered for other accounts.
	Values StepKind = "values"
	// Rounding are the cents lost or won by converting each account by itself.
	Rounding StepKind = "rounding"
)

// Step is one reason for the change. A negative amount made net worth smaller. The amounts of the
// accounts add up to it. Rounding belongs to no account.
type Step struct {
	Kind     StepKind
	Amount   money.Money
	Accounts []StepAccount
}

// StepAccount is what one account did in a step.
type StepAccount struct {
	AccountID, Name string
	Amount          money.Money
}

// Point is net worth when Day begins; the last point is now. There is one for the opening of the
// window and one for each month that begins in it, or for each day when the window is this month. A
// long history skips some months.
type Point struct {
	Day           time.Time
	Net, Own, Owe money.Money
}

// Unit is the time from one point of the history to the next.
type Unit string

const (
	// Day is one day.
	Day Unit = "day"
	// Month is one calendar month.
	Month Unit = "month"
	// Months are several, because a long history skips some.
	Months Unit = "months"
)

// Course is how net worth ran from one of Page.Points to the next. It has nothing in it when there is
// only one. The first and the last part can be shorter than a Unit: a history begins with its first
// record and ends today.
type Course struct {
	Unit Unit
	// Parts are the times between the points. Rises and Falls are how many of them ended higher or
	// lower, to the cent. The others stayed level.
	Parts, Rises, Falls int
	// Turn is the day of the point where net worth turned, and Way how it has gone since: Up or Down.
	// Both are empty unless it turned exactly once, so that all rises came before all falls or after
	// them. Level parts do not matter; at the turn itself they come before Turn.
	Way  Way
	Turn time.Time
}

// Mark is a change worth pointing out. It happened between the point before and the one of Day.
type Mark struct {
	Day time.Time
	// Way is Up or Down.
	Way Way
	// Reason is the largest step in that direction.
	Reason Reason
}

// Side is everything owned or everything owed, as amounts that are not negative. The balance decides
// the side and not the kind of account: an overpaid card is owned and an overdrawn account owed.
type Side struct {
	Total kernel.Total
	// Parts are the kinds that have an amount, in the order of accountkind.All. Their percentages
	// add up to 100.
	Parts []Part
}

// Part is one kind of account on one side, with its accounts, largest first.
type Part struct {
	Kind     accountkind.Kind
	Amount   money.Money
	Percent  int64
	Accounts []Account
}

// Exclusion says why an account is not in the figures.
type Exclusion string

const (
	// ByChoice means that somebody chose not to count it.
	ByChoice Exclusion = "byChoice"
	// NoRate means that its currency has no exchange rate.
	NoRate Exclusion = "noRate"
)

// Account is one account on the balance sheet.
type Account struct {
	ID, Name string
	Kind     accountkind.Kind
	// Owed is the side it is on. Debt reports whether the account is a liability, so a balance on
	// the owned side above zero is in the household's favor.
	Owed bool
	Debt bool
	// Held is the balance in the account's own currency, and Worth in the base currency. Neither is
	// negative. Percent is the part of its side.
	Held, Worth money.Money
	Percent     int64
	// Start and End are what it added to net worth when the window opened and what it adds now, so
	// money owed is negative. Flow is the money that moved in between and Adjusted what changed
	// because somebody entered a balance or a value. Start, Flow and Adjusted add up to End, and
	// Flow and Adjusted to Move.
	Start, Flow, Adjusted, End, Move money.Money
	// Stated reports that the balance is what somebody entered and not the sum of transactions.
	Stated bool
	// Checked is the day the balance was last confirmed, zero when never. Old means it needs a check.
	Checked time.Time
	Old     bool
	// LeftOut is empty for an account that is in the figures. Without an exchange rate only Held is
	// known.
	LeftOut Exclusion
}

// InFavor reports whether a debt has more paid than owed.
func (a Account) InFavor() bool {
	if !a.Debt || a.Owed {
		return false
	}
	if a.LeftOut != "" {
		return a.Held.IsPositive()
	}
	return a.Worth.IsPositive()
}

// Reserve says how long cash and savings would last.
type Reserve struct {
	// Cash is what can be spent now.
	Cash money.Money
	// Missing lists the currencies, sorted, of spendable cash accounts or spending that lack an
	// exchange rate.
	Missing []string
	// Spending is what an average month costs, taken from the last Months whole months, up to three.
	// Loan payments booked as transfers are in it, and what is paid to cards beyond what was bought with
	// them: that money leaves the accounts too. For one member it is what left the accounts in the view,
	// whoever spent it, because Cash is what is in those.
	Spending kernel.Total
	Months   int
	// Tenths is how long the cash lasts, in tenths of a month. Known is false without spending to
	// compare with.
	Tenths int64
	Known  bool
}

// MilestoneKind says what happened.
type MilestoneKind string

const (
	// Passed is a round figure reached: Amount. From is the figure reached before that and Months
	// how long it took, both zero for the first one.
	Passed MilestoneKind = "passed"
	// Above is the turn to more owned than owed.
	Above MilestoneKind = "above"
	// Below is the turn to more owed than owned.
	Below MilestoneKind = "below"
	// Back is a round figure lost again: Amount.
	Back MilestoneKind = "back"
	// High is the highest net worth so far: Amount.
	High MilestoneKind = "high"
	// Fall is a fall of a tenth or more: From the figure before to Amount.
	Fall MilestoneKind = "fall"
)

// Milestone is something in the history worth remembering. Months are compared, so Day is the last
// day of the month in which it happened, or today.
type Milestone struct {
	Kind         MilestoneKind
	Day          time.Time
	Amount, From money.Money
	Months       int
}

// Next is the round figure ahead. It is an estimate: that net worth goes on changing by PerMonth, the
// average of the last Average months whatever caused it, and gets to Amount in Months.
type Next struct {
	Amount, PerMonth money.Money
	Months, Average  int
}
