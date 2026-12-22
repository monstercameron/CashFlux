// SPDX-License-Identifier: MIT

package recurring

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringreview"
)

// View is what a page asks for: the days of its agenda, both included. They are at most 800, and end
// at most 800 days from now. When both are zero it is the month of today.
type View struct{ From, To time.Time }

// Page is everything the page shows, read at one moment. Totals are in the household's currency,
// Base.
type Page struct {
	Today   time.Time
	Base    string
	CanEdit bool
	// Items are all of them, also paused ones, the soonest due first.
	Items []Item
	// In is what the items in use bring in and Out what they cost, both above zero. Each figure is
	// the sum of what the items show.
	In, Out Regular
	// Kinds has the same for each kind there is an item of.
	Kinds []KindTotal
	// Overdue are the bills nobody has paid, one line for each: an item that is behind shows its
	// first open due date.
	Overdue []Due
	// ToPost counts the due dates that PostDue would book.
	ToPost   int
	Forecast Forecast
	Agenda   Agenda
	Review   Review
}

// Regular is an amount that comes back, by month and by year.
type Regular struct{ Month, Year kernel.Total }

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
)

// Item is one recurring item.
type Item struct {
	ID, Name string
	Kind     Kind
	// Amount is negative for what is paid.
	Amount  money.Money
	Cadence domain.RecurringCadence
	// NextDue is the first due date that is not dealt with. It may be in the past.
	NextDue time.Time
	// Month and Year are what the item comes to in the household's currency, with the sign of
	// Amount. Year is rounded once and Month is a twelfth of it. Both are nil without an exchange
	// rate.
	Month, Year *money.Money
	// Percent is the item's share of In or Out.
	Percent int
	// Risen is by how many percent the last price change raised it, 0 when it did not.
	Risen int

	AccountID, Account   string
	CategoryID, Category string
	BudgetID, Budget     string
	// DebtID is the account that the item pays off.
	DebtID, Debt string
	Provider     string

	Paused, PostsItself, PaidByBiller, SetAside bool
	// CancelledOn is when somebody said that it was cancelled. The app keeps watching for charges.
	CancelledOn time.Time
	// FormulaName is what formulas call the item, up to the name of the figure.
	FormulaName string
}

// DueState says what is known about a due date.
type DueState string

// The states of a due date.
const (
	// Open is today or later and not paid.
	Open DueState = "open"
	// Overdue has passed, and somebody has to act.
	Overdue DueState = "overdue"
	// Settled is paid: marked by somebody, booked by the app or matched to a transaction.
	Settled DueState = "settled"
	// Unconfirmed has passed without a payment that the app knows of, and nobody has to act: the
	// biller collects it, it is a minimum payment that a larger one may have covered, or it is from
	// before the first due date that somebody is asked about.
	Unconfirmed DueState = "unconfirmed"
)

// Due is one due date of an item, or of the minimum payment of a debt.
type Due struct {
	// BillID is what MarkPaid takes. It is empty for income.
	BillID string
	// ItemID is empty for a minimum payment without an item, and DebtID for what pays no debt.
	ItemID, DebtID string
	Name           string
	Day            time.Time
	State          DueState
	// Amount is negative for what is paid. Value is the same in the household's currency; nil
	// without an exchange rate.
	Amount money.Money
	Value  *money.Money
	// TransactionID is the payment, when one is matched, and Paid its amount.
	TransactionID string
	Paid          *money.Money

	PostsItself, PaidByBiller bool
}

// Forecast is how cash moves from today to the end of a stretch of time if everything that is
// known to be due is paid on its day. Start - Overdrawn + In - Out = End, and End is the last of Days.
type Forecast struct {
	// To is the last day.
	To time.Time
	// Start is the household's cash and savings, and Overdrawn what accounts of that kind are below
	// zero. All four are above zero. What is missing in them is left out of the forecast.
	Start, Overdrawn, In, Out kernel.Total
	End                       money.Money
	// Events are what is counted, by day. What is overdue is counted today.
	Events []Due
	// Days is the balance at the end of every day, starting with today.
	Days []Balance
	// Low is the first of the days with the lowest balance.
	Low Balance
	// Tight says whether Low is something to worry about.
	Tight Tightness
	// NextIncome is the first income in reach, zero when there is none.
	NextIncome time.Time
}

// Balance is the cash at the end of a day.
type Balance struct {
	Day    time.Time
	Amount money.Money
}

// Tightness says how close a forecast comes to running out.
type Tightness string

// The degrees of tightness, from the worst.
const (
	RunsOut Tightness = "runs-out"
	// BelowKeep is less than the household wants to keep at all times.
	BelowKeep Tightness = "below-keep"
	// Tight means that at least a quarter of the cash is used up at the lowest point.
	Tight Tightness = "tight"
	Calm  Tightness = "calm"
)

// Agenda is what is due in a stretch of time.
type Agenda struct {
	// From and To are both included.
	From, To time.Time
	Dues     []Due
	// ToPay is what is still open or overdue among them, above zero, and ToCome the income ahead.
	ToPay, ToCome kernel.Total
	// Days are the balances of the days from today on. Overdue bills count today, also when From
	// is later.
	Days []Balance
}

// Review is what the app noticed and somebody should look at.
type Review struct {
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
	// most seen, above zero. All are in the household's currency.
	Amount, Low, High money.Money
	// Changed reports one lasting change of the price, from Low to High or back, to Amount.
	Changed bool
	Rhythm  Rhythm
	// Cadence is the closest one an item can have.
	Cadence domain.RecurringCadence
	// Day is the day of the month it usually falls on, or of the week with Monday as 1 for weekly
	// rhythms. By is the latest it usually comes; it equals Day when it never comes late.
	Day, By            int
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
	out := Charge{ID: id, Name: f.Name, Amount: f.Amount, Cadence: f.Cadence, LastSeen: f.Last, AccountID: f.AccountID}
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
