// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringreview"
)

// View is what a page asks for.
type View struct {
	// From and To are the days of its agenda, both included. They are at most 800, and end at most 800
	// days from now. When both are zero it is the month of today.
	From, To time.Time
	// The filters leave rows out of Ahead, Groups and Agenda, with what those add up to. They change
	// nothing else, and say no balances. AccountID is an account that pays or a debt that is paid.
	AccountID string
	// BudgetID is what counts towards one budget; NoBudget is what no budget counts.
	BudgetID string
	// Search looks at names, companies, categories and accounts.
	Search string
	Kind   Kind
	// SkipReview leaves Review empty so a page can render immediately and load Review separately.
	SkipReview bool
	// SkipGroups leaves Groups empty when the caller only renders Ahead or Calendar.
	SkipGroups bool
	// SkipAgenda leaves Agenda empty when the caller only renders Ahead or All.
	SkipAgenda bool
}

// NoBudget is the View.BudgetID of what no budget counts.
const NoBudget = "none"

// Page is everything the page shows, read at one moment. Totals are in the household's currency,
// Base.
type Page struct {
	Today   time.Time
	Base    string
	CanEdit bool
	// Opening answers whether the money reaches, for the whole household.
	Opening Opening
	// Needs is what somebody should look at now, the worst first.
	Needs []Need
	// Ahead is what is late and what comes up to Opening.Until.
	Ahead []Stretch
	// Groups are the items by what they are, the largest first in each.
	Groups []ItemGroup
	// WeekStart is the first day of a week.
	WeekStart time.Weekday
	// Empty reports that nothing is tracked, and CanSearch that there are enough items to look for one.
	Empty, CanSearch bool
	// Items are all of them, also paused ones, the soonest due first.
	Items []Item
	// In is what the items in use bring in and Out what they cost, both above zero. Each monthly
	// total is a twelfth of the summed yearly amounts, rounded once at the end.
	In, Out Regular
	// Kinds has the same for each kind there is an item of.
	Kinds []KindTotal
	// Overdue are the bills nobody has paid, one line for each: an item that is behind shows its
	// first open due date.
	Overdue []Due
	// Absent is the income that was due and has not come in, one line for each due date, the earliest first, and
	// AbsentTotal what it comes to: see dues.Book.Absent. Skip says that one did not come.
	Absent      []Due
	AbsentTotal kernel.Total
	// ToPost counts the due dates that PostDue would book.
	ToPost   int
	Forecast Forecast
	Agenda   Agenda
	Review   Review
}

// Regular is an amount that comes back, by month and by year.
type Regular = dues.Regular

// KindTotal is what the items of one kind in use come to, above zero.
type KindTotal struct {
	Kind  Kind
	Count int
	Regular
}

// Kind is what an item is to the household.
type Kind string

// The kinds. An item is a subscription when it reads as a service one could cancel, or when somebody
// confirmed that; rent, taxes and the like are commitments.
const (
	Income       Kind = "income"
	DebtPayment  Kind = "debt"
	Subscription Kind = "subscription"
	Commitment   Kind = "commitment"
	// Paused and Cancelled are only the kinds of an ItemGroup: an item stays what it was.
	Paused    Kind = "paused"
	Cancelled Kind = "cancelled"
)

// Opening says whether the money reaches up to the next income, but for at least 31 days.
type Opening struct {
	Case Case
	// Until is the last day it is about.
	Until time.Time
	// Late counts the bills nobody has paid.
	Late int
	// Low is the lowest balance and Short, with CaseRunsOut, the first one below zero, with its amount
	// above zero.
	Low, Short Balance
	// LowAfter and ShortAfter name the largest payment of those days, empty when there is none.
	LowAfter, ShortAfter string
	// Keep is what the household wants to have at all times.
	Keep money.Money
	// Missing are the currencies of amounts that are left out for want of an exchange rate.
	Missing []string
}

// Case picks the sentence of an Opening.
type Case string

// The cases, from the worst.
const (
	// CaseNoCash means that there is no account to pay from, or that none has an exchange rate, which
	// Missing then says. So nothing can be said.
	CaseNoCash    Case = "no-cash"
	CaseRunsOut   Case = "runs-out"
	CaseUnderKeep Case = "under-keep"
	// CaseTight means that at least a quarter of the cash is used up at the lowest point.
	CaseTight      Case = "tight"
	CaseEnough     Case = "enough"
	CaseNothingDue Case = "nothing-due"
)

// Need is something to look at now.
type Need struct {
	Kind NeedKind
	// ID is an account, or the item that still charges when there is one with that name.
	ID, Name string
	// Cause names the payment after which an account runs short.
	Cause string
	// Amount is by how much it runs short, in the currency of the account, or what was charged.
	Amount kernel.Total
	// Day is when it runs short, or when the subscription was cancelled.
	Day time.Time
}

// NeedKind is what a Need is about.
type NeedKind string

// The kinds of needs, from the worst.
const (
	// AccountOverdrawn is an account that pays a bill and is already below zero today.
	AccountOverdrawn NeedKind = "account-overdrawn"
	AccountShort     NeedKind = "account-short"
	// ChargingAgain is a subscription that still charges after it was cancelled.
	ChargingAgain NeedKind = "still-charging"
)

// Stretch is a part of what is ahead.
type Stretch struct {
	Kind StretchKind
	// Income names the income that ends it, with StretchUntilIncome. It comes on To and is the first
	// row of the next stretch.
	Income   string
	From, To time.Time
	// Count is how many payments ToPay adds up. ByHand is how many of them wait for a person to pay
	// or record them. What is charged to a card or another account outside the household's cash is
	// among Dues only.
	Count  int
	ByHand int
	ToPay  kernel.Total
	Dues   []Due
}

// StretchKind says what bounds a Stretch.
type StretchKind string

// The kinds of stretches, in their order.
const (
	StretchLate        StretchKind = "late"
	StretchUntilIncome StretchKind = "until-income"
	StretchAfterIncome StretchKind = "after-income"
	// StretchPlain is everything that is not late, when no income is known.
	StretchPlain StretchKind = "plain"
)

// ItemGroup is what the items of one kind come to, above zero. Paused and Cancelled say what theirs
// would, which counts in no total.
type ItemGroup struct {
	Kind Kind
	Regular
	Items []Item
}

// Item is one recurring item.
type Item struct {
	ID, Name string
	Kind     Kind
	// Amount is negative for what is paid.
	Amount  money.Money
	Cadence domain.RecurringCadence
	// NextDue is the first due date that is not dealt with. It is in the past only when somebody has to
	// act on it, and zero when the item was cancelled before or has nothing more to pay (Waits).
	NextDue time.Time
	// Month and Year are what the item comes to in the household's currency, with the sign of
	// Amount. Year is rounded once and Month is a twelfth of it. Both are nil without an exchange
	// rate.
	Month, Year *money.Money
	// Percent is the item's share of In or Out.
	Percent int
	// Risen is by how many percent the last price change raised it. It is 0 when it did not, and from
	// twelve months after the first charge at that price on.
	Risen int

	AccountID, Account   string
	CategoryID, Category string
	// Budgets are those that count the item, the one that fits it best first.
	Budgets []Choice
	// DebtID is the account that the item pays off.
	DebtID, Debt string
	Provider     string

	Paused, PostsItself, PaidByBiller, SetAside bool
	// Waits says why nothing is due although the item is in use. It counts in no total then.
	Waits Wait
	// Minimum is set on the minimum payment of a debt that no item pays. Its ID is the debt, and it is
	// changed there.
	Minimum bool
	// CancelledOn is when somebody said that it was cancelled. The app keeps watching for charges.
	CancelledOn time.Time
	// FormulaName is what formulas call the item, up to the name of the figure.
	FormulaName string
}

// InUse reports whether the item counts: it is not paused and was not cancelled.
func (i Item) InUse() bool { return !i.Paused && i.CancelledOn.IsZero() }

// counts reports whether the item is part of a total.
func (i Item) counts() bool { return i.InUse() && i.Waits == "" }

// Wait says why an item waits.
type Wait = dues.Wait

// The reasons.
const (
	// WaitsPaidOff is the bill of a debt on which nothing is owed.
	WaitsPaidOff = dues.WaitsPaidOff
	// WaitsArchived is the bill of a debt that is archived.
	WaitsArchived = dues.WaitsArchived
	// WaitsEnds is the bill of a debt that its other bills pay off before it is due.
	WaitsEnds = dues.WaitsEnds
)

// DueState says what is known about a due date.
type DueState = dues.State

// The states of a due date.
const (
	// Open is today or later and not paid.
	Open = dues.Open
	// Overdue has passed, and somebody has to act.
	Overdue = dues.Overdue
	// Waiting is the payment of a debt that has passed and is not late: it can still be booked, or only a
	// part of it came in.
	Waiting = dues.Waiting
	// Settled is paid: marked by somebody, booked by the app or matched to a transaction.
	Settled = dues.Settled
	// Skipped is left out by somebody: nothing is paid for it, and the next one comes as always.
	Skipped = dues.Skipped
	// Unconfirmed has passed without a payment that the app knows of, and nobody has to act.
	Unconfirmed = dues.Unconfirmed
	// Nothing has nothing to pay: the debt that it pays is paid off, or is by then with what is due before.
	Nothing = dues.Nothing
	// Entered is a transaction that is already entered for a later day.
	Entered = dues.Entered
)

// Due is one due date of an item or of the minimum payment of a debt, or a transaction that is entered
// for a later day.
type Due struct {
	dues.Due
	// Account names the account it moves.
	Account string
	// Way is how somebody can say that it is paid; empty when there is nothing to say.
	Way PayWay
	// TakenBack is set when the item books itself and somebody took the booking of this due date back.
	// The app leaves it to them now.
	TakenBack bool
	// Ask is set when somebody should act now: it is late, or due within a week and paid by hand.
	Ask bool
	// Dearer is set when the item costs more than before.
	Dearer bool
	// Left is what is left of the household's cash at the end of the day, on the last row of each day
	// from today on. It is nil when a filter hides rows, and from the first amount without an exchange
	// rate on.
	Left *money.Money
	// Over is by how much the payment was more than expected.
	Over *money.Money
	// Matched is set when the payment is a transaction that was matched to the due date, which Unmatch
	// takes apart. One that Pay booked is not: deleting the transaction makes the date due again.
	Matched bool
}

// NewPrice reports whether a payment can become the expected amount from now on: it is for an item, in the currency
// of the item, and not what was expected anyway.
func (d Due) NewPrice(paid money.Money) bool {
	expected, err := d.Amount.AbsChecked()
	return err == nil && d.ItemID != "" && paid.IsPositive() && paid.Currency == expected.Currency && paid != expected
}

// PayWay is how somebody says that a due date is paid.
type PayWay string

// The ways to pay.
const (
	// PayNow is one Pay with nothing to fill in.
	PayNow PayWay = "now"
	// PayAsk needs an account, or an amount in the currency of the account.
	PayAsk PayWay = "ask"
	// PayTransfer is the minimum payment of a debt, which is a transfer to it.
	PayTransfer PayWay = "transfer"
)

// Forecast is how cash moves from today to the end of a stretch of time if everything that is
// known to be due is paid on its day. Start - Overdrawn + In - Out = End, and End is the last of Days.
type Forecast struct {
	// To is the last day.
	To time.Time
	// Start is the household's cash and savings, and Overdrawn what accounts of that kind are below
	// zero. All four are above zero. What is missing in them is left out of the forecast.
	Start, Overdrawn, In, Out kernel.Total
	End                       money.Money
	// Events are what is counted, by day. What is overdue is counted today, once for each item.
	Events []Due
	// OutsideCash are the dues that move other accounts, such as cards, and are not counted.
	OutsideCash []Due
	// Days is the balance at the end of every day, starting with today.
	Days []Balance
	// Low is the first of the days with the lowest balance.
	Low Balance
	// Tight says whether Low is something to worry about.
	Tight Tightness
	// NextIncome is the first income in reach, zero when there is none.
	NextIncome time.Time
}

// StopsAt is the first payment without an exchange rate. From its day on nobody knows the balance. It is nil when
// there is none.
func (f Forecast) StopsAt() *Due {
	return f.first(func(d Due) bool { return d.Value == nil })
}

// Income is the first income in reach, or nil.
func (f Forecast) Income() *Due {
	return f.first(func(d Due) bool { return d.Amount.IsPositive() && d.Day.Equal(f.NextIncome) })
}

func (f Forecast) first(is func(Due) bool) *Due {
	if i := slices.IndexFunc(f.Events, is); i >= 0 {
		return &f.Events[i]
	}
	return nil
}

// KnownDays are the Days whose balance counts everything.
func (f Forecast) KnownDays() []Balance {
	stop := f.StopsAt()
	if stop == nil {
		return f.Days
	}
	if i := slices.IndexFunc(f.Days, func(b Balance) bool { return !b.Day.Before(stop.Day) }); i >= 0 {
		return f.Days[:i]
	}
	return f.Days
}

// Opens is the height at which a line of the days starts. Start leaves out what is overdrawn, so with an overdrawn
// account it is the end of today.
func (f Forecast) Opens() money.Money {
	if days := f.KnownDays(); len(days) > 0 && !f.Overdrawn.Amount.IsZero() {
		return days[0].Amount
	}
	return f.Start.Amount
}

// Balance is the cash at the end of a day.
type Balance = dues.Balance

// Tightness says how close a forecast comes to running out.
type Tightness = dues.Tightness

// The degrees of tightness, from the worst.
const (
	RunsOut = dues.RunsOut
	// BelowKeep is less than the household wants to keep at all times.
	BelowKeep = dues.BelowKeep
	// Tight means that at least a quarter of the cash is used up at the lowest point.
	Tight = dues.Tight
	Calm  = dues.Calm
)

// Agenda is what is due in a stretch of time.
type Agenda struct {
	// From and To are both included.
	From, To time.Time
	Dues     []Due
	// ToPay is what still leaves the household's cash among them, above zero, and ToCome what still
	// comes in. What is charged to a card or another account is in neither.
	ToPay, ToCome kernel.Total
	// Days are the balances of the days from today on. Overdue bills count today, also when From
	// is later.
	Days []Balance
	// ByDay has every day from From to To.
	ByDay []AgendaDay
}

// AgendaDay is one day of an agenda.
type AgendaDay struct {
	Day  time.Time
	Dues []Due
	// Balance is what is left at the end of the day; nil for days before today and as for Due.Left.
	Balance *money.Money
}

// Detail is everything about one item, or about the minimum payment of a debt.
type Detail struct {
	Item
	// Bill is the due date to act on: the one that is late, or else the next one. It is nil when there is none.
	Bill *Due
	// Ahead are the next three due dates from today on, and Past the last six that were paid or skipped, newest first.
	Ahead, Past []Due
	// Movable says on which days its next payment can be put; nil when it cannot be moved.
	Movable *Movable
	// Price, Stopped, Charging and CardOffer are what the app noticed about it.
	Price     *PriceRise
	Stopped   *Stopped
	Charging  *StillCharging
	CardOffer *CardOffer
	// PaidMore is what was paid the last time when that was more than expected, above zero and in the currency of the
	// item, so that it can become the expected amount. It is nil when Price already says that the item costs more.
	PaidMore *money.Money
	// Since is the day of the first payment known in the last four years, and Lowest the lowest of them.
	Since  time.Time
	Lowest *money.Money
	// Payments is how many transactions are joined to the item by link, booking or match.
	Payments int
	// GoalID is the goal that saves for it.
	GoalID, Goal string
}

// Coming are the due dates in the order in which they need somebody: the one that has passed and is still open, and
// then the next ones.
func (d Detail) Coming() []Due {
	if d.Bill == nil || d.Bill.State == Open {
		return d.Ahead
	}
	return append([]Due{*d.Bill}, d.Ahead...)
}

// Movable are the days on which the payment that is due on Due can be put instead, both included.
type Movable struct{ Due, From, To time.Time }

// Choices are what the form and the filters offer, by name.
type Choices struct {
	// Accounts are those that one can pay from.
	Accounts, Categories, Budgets []Choice
	// Debts are the loans and cards that a bill can pay.
	Debts []Choice
	// Companies are those of the items.
	Companies []string
	Base      string
}

// Choice is something to pick. Currency is empty for a category.
type Choice struct{ ID, Name, Currency string }

// LaterDay is a bill that would leave more in the account if it were due later.
type LaterDay struct {
	ItemID, Name string
	Day, New     time.Time
	// Gain is by how much the lowest balance would be higher.
	Gain money.Money
}

// Moved is how cash moves when one bill is paid on Day and all the others when they are due.
type Moved struct {
	Day time.Time
	// Days are the same days as Forecast.Days, and Low is the first of them with the lowest balance.
	Days []Balance
	Low  Balance
	Case Case
	// Gain is by how much the lowest balance is higher than when the bill is paid on its day, or today
	// when it is late; negative when it is lower.
	Gain money.Money
}

// Review is what the app noticed and somebody should look at.
type Review struct {
	// Count is how many entries wait for somebody, without Weak and Dismissed.
	Count int
	// Found are repeating charges and pay that are not tracked yet, the surest first. Weak are
	// those that are more likely habits, such as groceries.
	Found, Weak []Found
	// Missing are the currencies without an exchange rate. Charges in them were not looked at.
	Missing []string
	// Dismissed are what somebody said does not repeat.
	Dismissed []recurringreview.Dismissed
	// Prices are items that cost more than expected.
	Prices []PriceRise
	// Charging are subscriptions that still charge after they were cancelled.
	Charging []StillCharging
	// Stopped are items without a payment for at least two periods.
	Stopped []Stopped
	// CardOffers are bills without an account whose payments were all made with one card.
	CardOffers []CardOffer
}

// Certainty is how sure the app is that something repeats.
type Certainty string

// The degrees of certainty.
const (
	Likely   Certainty = "likely"
	Possible Certainty = "possible"
	Unlikely Certainty = "unlikely"
)

// Rhythm is how often something was seen. It is finer than what an item can have.
type Rhythm string

// The rhythms besides those of domain.RecurringCadence.
const (
	EveryFourWeeks Rhythm = "every-4-weeks"
	TwiceAYear     Rhythm = "twice-a-year"
)

// Found is something that repeats. Charge turns it into what Track takes.
type Found struct {
	// Signature is what Dismiss takes.
	Signature, Name string
	Certainty       Certainty
	// Amount is the usual amount, negative for what is paid. Low and High are the least and the
	// most seen, above zero. All are in the currency of the charges, or in the household's when they
	// are in several.
	Amount, Low, High money.Money
	// Changed reports one lasting change of the price, from Low to High or back, to Amount.
	Changed bool
	Rhythm  Rhythm
	// Cadence is the closest one an item can have.
	Cadence domain.RecurringCadence
	// Day is the day of the month it usually falls on, or of the week with Monday as 1 for weekly
	// rhythms. By is the latest it usually comes; it equals Day when it never comes late.
	Day, By int
	// MonthDays are the two days of what comes twice a month, empty for the 1st and the 15th.
	MonthDays          domain.MonthDays
	Count              int
	First, Last        time.Time
	AccountID, Account string
	// Charges are the transactions behind it, the oldest first.
	Charges []Seen
}

// Seen is one transaction behind a finding, as it was booked.
type Seen struct {
	TransactionID, Payee string
	Day                  time.Time
	Amount               money.Money
}

// Charge returns what Track takes to turn a finding into the item id.
func (f Found) Charge(id string) Charge {
	out := Charge{ID: id, Name: f.Name, Amount: f.Amount, Cadence: f.Cadence, LastSeen: f.Last, AccountID: f.AccountID,
		MonthDays: f.MonthDays}
	if f.Cadence.Months() > 0 {
		out.Day = f.Day
	}
	for _, c := range f.Charges {
		out.TransactionIDs = append(out.TransactionIDs, c.TransactionID)
	}
	return out
}

// PriceRise is an item that cost more than expected several times in a row. Prices are above zero
// and in the item's currency, as AcceptPrice and QuestionPrice take them.
type PriceRise struct {
	ItemID, Name string
	Old, New     money.Money
	// Times is how many payments in a row were higher.
	Times int
	// BudgetID is the budget the item counts towards; empty when there is none that could be
	// raised. Accepting the price can raise it from Now to After.
	BudgetID, Budget string
	Now, After       money.Money
}

// StillCharging is a subscription that charges although it was cancelled.
type StillCharging struct {
	Name        string
	CancelledOn time.Time
	Count       int
	Total       kernel.Total
	Last        time.Time
}

// Stopped is an item without a payment for some time.
type Stopped struct {
	ItemID, Name string
	Last         time.Time
	// Missed is how many payments did not come.
	Missed int
}

// CardOffer is a bill without an account whose payments were all made with one card.
type CardOffer struct {
	ItemID, Name string
	CardID, Card string
	Count        int
}
