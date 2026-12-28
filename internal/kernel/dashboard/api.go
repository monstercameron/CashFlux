// SPDX-License-Identifier: MIT

// Package dashboard holds the business logic of the dashboard: its layout and figures.
//
// api.go holds the interface and the page's types, tiles.go the types of single tiles and board.go
// the arrangement; the other files build the views. The files named old_ serve the screen that the
// new page replaces, and are deleted with it.
package dashboard

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// API is everything a page can do with the dashboard.
type API interface {
	// Page returns what can be spent, what needs somebody, and the figures of every tile that is
	// shown.
	Page(ctx context.Context, view View) (Page, error)
	// WhatChanged explains what moved since the previous visit.
	WhatChanged(ctx context.Context, view ChangesView) (Changes, error)
	// Arrangement returns which tiles are shown, in which order and with which settings.
	Arrangement(ctx context.Context) (Arrangement, error)

	// Move puts a tile in a place of the arrangement, counted from zero with hidden tiles included.
	Move(ctx context.Context, tileID string, place int) (kernel.Receipt, error)
	// Resize changes how wide a tile is: Small, Half or Full. A standard tile cannot be small, and one
	// of the household's own takes only its OwnTile.Widths. A tile is as tall as its content, so the
	// height is 1.
	Resize(ctx context.Context, tileID string, width, height int) (kernel.Receipt, error)
	// SetHidden hides tiles or shows them again.
	SetHidden(ctx context.Context, tileIDs []string, hidden bool) (kernel.Receipt, error)
	// Focus replaces the tiles with a ready-made set, one of the Focus constants.
	Focus(ctx context.Context, focus string) (kernel.Receipt, error)
	// Configure replaces the settings of a tile, or of TileAttention, which says what Needs lists.
	// Empty settings restore the standard ones.
	Configure(ctx context.Context, tileID string, settings widgetcfg.Config) (kernel.Receipt, error)
	// AddTile puts a composed tile at the end of the dashboard. A tile that is there already changes in
	// its place.
	AddTile(ctx context.Context, tile NewTile) (kernel.Receipt, error)
	// RemoveTile takes a tile off the dashboard. A composed tile is deleted.
	RemoveTile(ctx context.Context, tileID string) (kernel.Receipt, error)
	// PinnedViews returns the ids of the saved views of transactions that show on the dashboard.
	PinnedViews(ctx context.Context) ([]string, error)
	// PinView puts a saved view of transactions at the end of the dashboard, under the given tile ID: "us:"
	// and a kernel.NewID. A view has one tile. One that is there already stays as it is, and shows
	// again when it was hidden.
	PinView(ctx context.Context, tileID, viewID, title string) (kernel.Receipt, error)
	// UnpinView deletes every tile of a saved view from the dashboard, hidden ones included. The view stays.
	UnpinView(ctx context.Context, viewID string) (kernel.Receipt, error)

	// DismissUnconfirmed hides the balances that need confirming now, until they are confirmed and
	// become old again.
	DismissUnconfirmed(ctx context.Context) (kernel.Receipt, error)
	// DismissSetup hides the getting-started steps for good.
	DismissSetup(ctx context.Context) (kernel.Receipt, error)
	// Visit records that the dashboard was opened. After a long enough absence, what changed is
	// counted from the visit before.
	Visit(ctx context.Context) (kernel.Receipt, error)
	// CaughtUp clears what changed.
	CaughtUp(ctx context.Context) (kernel.Receipt, error)
}

// View is what the person is looking at.
type View struct {
	// MemberID limits every figure to the records of one member and the shared ones. Empty is the
	// whole household.
	MemberID string
	// Tiles overrides the saved arrangement: the tiles to calculate, with their settings.
	Tiles map[string]widgetcfg.Config
}

// Page is what the dashboard shows.
type Page struct {
	Today time.Time
	// Empty is true while there are neither accounts nor transactions.
	Empty bool
	// CanEdit is false for a member who may only look.
	CanEdit   bool
	Members   []Member
	Spendable Spendable
	// Late is every payment that is late, whatever Needs lists.
	Late Late
	// Cash is how Spendable comes about day by day. It is nil when no account holds cash.
	Cash *CashLine
	// Needs is everything that deserves a look, worst first.
	Needs []Need
	Setup Setup
	Tiles Tiles
	// Own are the household's own tiles on the dashboard by tile, hidden ones included. One that cannot be
	// shown is Broken and takes nothing else away. When nothing of Studio can be read, only the pinned
	// views are here, and OwnFailed says why.
	Own       map[string]OwnTile
	OwnFailed error
}

// Member is somebody whose figures can be shown alone.
type Member struct{ ID, Name string }

// SpendState says what the money there is has to say about the bills and goals to come.
type SpendState string

const (
	// Unknown means that no account holds money to spend, or that none that does has an exchange rate,
	// which Cash.Missing and Overdrawn.Missing then say.
	Unknown SpendState = "unknown"
	// Fine means that something is left to spend.
	Fine SpendState = "fine"
	// Spent means that nothing is left and nothing is missing.
	Spent SpendState = "spent"
	// KeepShort means that bills and goals are covered, nothing is left, and less stays than the household
	// wants to have at all times.
	KeepShort SpendState = "keepShort"
	// GoalsShort means that the bills are covered and what is set aside can stay, but there is less than
	// goals still ask for and than was shared out.
	GoalsShort SpendState = "goalsShort"
	// AsideShort means that the bills can only be paid with money that is set aside for goals.
	AsideShort SpendState = "asideShort"
	// Short means that the bills, late ones included, come to more than there is.
	Short SpendState = "short"
)

// Late are the payments whose day has passed and that nobody has dealt with. An item that is behind
// counts once. Total has also those charged to a card, which Spendable.Late leaves out.
type Late struct {
	Total kernel.Total
	Count int
}

// Spendable is what can be spent this month: Left is Cash without Overdrawn, Late, Bills, Aside,
// Goals, Planned and Keep. It is the same figure as the variable safe_to_spend.
type Spendable struct {
	State SpendState
	// Until is the last day whose bills count, the last of the month.
	Until time.Time
	// Cash is what the cash and savings accounts hold at the end of today.
	Cash kernel.Total
	// Overdrawn is what overdrawn cash accounts owe at the end of today, as a positive amount. It is
	// taken off Cash first, before bills and goals.
	Overdrawn kernel.Total
	// Late are the LateCount payments whose day has passed, an item that is behind once. Bills are the
	// BillCount payments due from today until then. BillsTotal is Late and Bills together. In both, what
	// somebody has dealt with does not count, nor what is charged to a card: it takes cash when the card
	// is paid. For one member they are the bills of the accounts they own or share, and the repeating
	// payments that name no account. A shared bill counts in full, not divided between the members.
	Late       kernel.Total
	LateCount  int
	Bills      kernel.Total
	BillCount  int
	BillsTotal money.Money
	// Aside is set aside for goals in the accounts of Cash, whoever owns the goal, for each account at
	// most what it holds.
	Aside kernel.Total
	// Goals is what goals with a target day still ask for this month. Setting it aside moves it to
	// Aside and leaves Left as it is. A shared goal counts in full.
	Goals kernel.Total
	// GoalsFlat is what Goals would be if no money grew. Nil when no goal asks for less because it counts
	// on growth. Growth is an estimate, so a page that explains Goals names this too.
	GoalsFlat *money.Money
	// Planned was shared out on Allocate and still has to be transferred out of Cash.
	Planned kernel.Total
	// Keep is what stays because the household wants to have an amount at all times, and at most what the
	// other lines leave, so Left is never below zero because of it. KeepLacking is what is missing of
	// that amount. Both are zero when nobody set one, and on the page of one member, whose cash is only a
	// part of it.
	Keep, KeepLacking money.Money
	// SpokenFor is Goals, Aside, Planned and Keep together: what the answer takes off beyond bills.
	SpokenFor money.Money
	Left      kernel.Total
	// Loose is what goals are said to have in these accounts without saying in which one. It may be
	// anywhere, so it is not taken off.
	Loose kernel.Total
	// Lacking is how much is missing: in KeepShort of the amount to keep, in GoalsShort for the goals and
	// what was shared out, in AsideShort of what is set aside, and in Short for overdrawn accounts and
	// bills. It is zero in the other states.
	Lacking money.Money
	// CardsOwed is what active credit cards in view owe today (not subtracted from Cash).
	CardsOwed kernel.Total
	// Daily is what can be spent every day until the next income, over the next saving.DaysAhead days.
	// It is planning.Cash.Daily, which has the same: DailyShort says that a later day ends below the
	// amount to keep. Nil without an income in reach, without anything due, and for one member.
	Daily *saving.Daily
	// After names bills due in the seven days after Until when Left does not cover them or no open
	// income arrives before the first of them. Nil otherwise.
	After *ComingAfter
	// Old are the accounts behind Cash whose balance nobody has confirmed for too long.
	Old []UnconfirmedRow
}

// ComingAfter is what is due in the seven days after Spendable.Until, named in the answer so that a
// bill right after month-end (such as rent on the 1st) is not hidden when nothing pays for it first.
type ComingAfter struct {
	Total kernel.Total
	Count int
	// First is the earliest of those bills (or the largest on the earliest day).
	First Bill
}

// CashLine plays the bills that Spendable takes off against the cash, up to Spendable.Until. It has no
// income, so that nobody spends what has not arrived: the last day is Left, Aside, Goals, Planned and
// Spendable.Keep together.
type CashLine struct {
	// Start is Spendable.Cash less Spendable.Overdrawn, before anything of the line is paid.
	Start kernel.Total
	// Past is what the same accounts held at the end of every day of this month before today, oldest
	// first. It begins with their first record when that is later, and is nil without such a day.
	Past []CashDay
	// Days is the balance at the end of every day, today first. What is late is taken off today.
	Days []CashDay
	// Moves are the payments in the order they are taken off.
	Moves []CashMove
	// Low is the first of the days with the lowest balance, and Tight whether it is one to worry about.
	// LowerBefore means that a day of Past ended with less.
	Low         CashDay
	Tight       dues.Tightness
	LowerBefore bool
	// Says is the first thing to know about the line, and About the day that it is about.
	Says  CashSays
	About CashDay
	// OnlyLate is the payment that is late when there is exactly one, else nil.
	OnlyLate *CashMove
	// Keep is the cash that the household wants to have at all times, zero when it did not say or
	// when the page is about one member.
	Keep money.Money
	// Missing are the currencies without an exchange rate. Their payments are in Moves and are not
	// taken off.
	Missing []string
}

// CashSays is the first thing to know about a CashLine.
type CashSays string

const (
	// CashRunsOut: About is the first day that ends below zero.
	CashRunsOut CashSays = "runsOut"
	// CashBelowKeep: About is the first day that ends with less than Keep, but not below zero.
	CashBelowKeep CashSays = "belowKeep"
	// CashNothingDue: no payment comes. About is the last day, as it is for CashLasts.
	CashNothingDue CashSays = "nothingDue"
	// CashLasts: every payment is covered.
	CashLasts CashSays = "lasts"
)

// CashDay is the balance at the end of a day.
type CashDay struct {
	Day    time.Time
	Amount money.Money
}

// CashMove is one payment of a CashLine. RecordID names the bill, as in Need.
type CashMove struct {
	RecordID, Name string
	// Day is the day it is taken off: today for one that was due before. Due is the day it is due, which
	// a link to record the payment has to name.
	Day, Due time.Time
	// Amount is below zero, in the currency of the bill.
	Amount money.Money
	// Late is one that is missing. The minimum payment of a debt is not Late while it can still be
	// booked, or when a part of it came in.
	Late bool
	// ToDebt is as in Need.
	ToDebt bool
}

// UnconfirmedRow is an account whose balance needs confirming.
type UnconfirmedRow struct {
	ID, Name string
	// Since is the day of the last confirmation, zero when there was none, and Days how long ago
	// that is, -1 when there was none.
	Since time.Time
	Days  int
}

// NeedKind says what somebody should look at. The comment names the fields that are set besides
// Kind, Level and Name.
type NeedKind string

const (
	// NeedOverdrawn is an account below zero: RecordID, Amount.
	NeedOverdrawn NeedKind = "overdrawn"
	// NeedShort is an account with cash that will be below zero at the end of a day soon, unless money is
	// moved into it: RecordID, Amount too little, Day.
	NeedShort NeedKind = "short"
	// NeedOverLimit is a card that owes more than its limit: RecordID, Amount too much.
	NeedOverLimit NeedKind = "overLimit"
	// NeedOver is a budget that is used up and more: RecordID, Amount too much, and DaysLeft in its
	// period after today.
	NeedOver NeedKind = "over"
	// NeedBillLate is a payment whose day has passed: RecordID, Amount, Day, Missed. RecordID names the
	// bill, which is a repeating payment ("recurring:" and its id) or a debt (the id of the account).
	NeedBillLate NeedKind = "billLate"
	// NeedBill is a payment that is due soon, with the same fields but Missed.
	NeedBill NeedKind = "bill"
	// NeedIncome are the Count payments of an income that were due and have not come in: see dues.Book.Absent. They
	// are one need, with the Amount that they come to, zero when an exchange rate is missing. A single one has
	// RecordID, Name and Day too.
	NeedIncome NeedKind = "income"
	// NeedTaskLate is a to-do whose day has passed: RecordID, Day.
	NeedTaskLate NeedKind = "taskLate"
	// NeedTaskDue is a to-do for today or soon: RecordID, Day.
	NeedTaskDue NeedKind = "taskDue"
	// NeedTask is an important to-do without a day that is near: RecordID.
	NeedTask NeedKind = "task"
	// NeedNear is a budget that is nearly used up: RecordID, Amount left, and DaysLeft to live on
	// it with today included.
	NeedNear NeedKind = "near"
	// NeedBalances are Count balances that nobody has confirmed for too long.
	NeedBalances NeedKind = "balances"
	// NeedRate is a currency without an exchange rate. Name is its code.
	NeedRate NeedKind = "rate"
	// NeedStatement is an account whose statement is only partly checked: RecordID.
	NeedStatement NeedKind = "statement"
	// NeedImport is an unfinished import of Count transactions.
	NeedImport NeedKind = "import"
	// NeedReview are Count transactions waiting for a review.
	NeedReview NeedKind = "review"
	// NeedCopies are Count payments that are probably there more than once, the ones that Duplicates
	// calls likely. It is about the household and not in the view of one member.
	NeedCopies NeedKind = "copies"
)

// NeedLevel says how pressing something is. Lower is worse.
type NeedLevel int

const (
	// Wrong is something that has gone wrong.
	Wrong NeedLevel = iota
	// Now is something to decide today.
	Now
	// Soon is something to know about.
	Soon
)

// Need is one thing that deserves a look.
type Need struct {
	Kind           NeedKind
	Level          NeedLevel
	RecordID, Name string
	Amount         money.Money
	Day            time.Time
	DaysLeft       int
	Count          int
	// Missed counts the later due dates of a late bill that have passed and are open too.
	Missed int
	// Household marks what is about the household's to-dos and not about money.
	Household bool
	// ToDebt marks a bill that is no repeating payment but what a debt asks for: a transfer to the
	// account RecordID pays it.
	ToDebt bool
}

// Setup is the progress through the getting-started steps.
type Setup struct {
	// Account is done with an account that is not archived.
	Account, Transaction, Budget, Goal bool
	Dismissed                          bool
	// AllArchived is true when the household has accounts and every one is archived. Account is open
	// then, and the page offers to bring one back as well as to add one, even when Dismissed.
	AllArchived bool
}

// Done reports whether every step has been taken.
func (s Setup) Done() bool { return s.Account && s.Transaction && s.Budget && s.Goal }

// Comparison says how an amount compares with an earlier one.
type Comparison string

const (
	// NotCompared means that there is nothing to compare with, or that an exchange rate is missing.
	NotCompared Comparison = ""
	// Less means that the later amount is the smaller one.
	Less Comparison = "less"
	// More means that the later amount is the larger one.
	More Comparison = "more"
	// Same means that both are the same.
	Same Comparison = "same"
)

// compare tells how later compares with earlier, and by how much.
func compare(earlier, later money.Money) (Comparison, money.Money, error) {
	change, err := later.Sub(earlier)
	switch {
	case err != nil:
		return NotCompared, money.Money{}, err
	case change.IsNegative():
		change, err = change.NegChecked()
		return Less, change, err
	case change.IsPositive():
		return More, change, nil
	}
	return Same, change, nil
}

// The problems commands and queries report.
const (
	ProblemTile     = "dashboard.problem.tile"
	ProblemOrder    = "dashboard.problem.order"
	ProblemFocus    = "dashboard.problem.focus"
	ProblemReminder = "dashboard.problem.reminder"
	ProblemPeriod   = "dashboard.problem.period"
)
