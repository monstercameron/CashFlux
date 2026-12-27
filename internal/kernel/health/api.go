// SPDX-License-Identifier: MIT

// Package health holds the business logic of the financial health score and what drives it.
//
// It judges and changes nothing. What to do about the judgement is the business of fixplan.
//
// Rounding. A percentage is rounded to a whole percent and that of Worth to a tenth of one, half away
// from zero, and months are rounded down to a tenth. When that would put a figure on the other side of where it begins to be
// good, or show a change as none, it is rounded the other way: 36.2% is 37% and not a good 36%.
package health

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read. Every member may read all of it.
type API interface {
	// Page returns the judgement and everything it rests on, for the whole household at the end of
	// today. A factor that cannot be read or worked out is in NotCounted and is no error.
	Page(ctx context.Context) (Page, error)
}

// Page is how healthy the finances are.
//
// All amounts are in the base currency. Transactions dated after today count in none of them. An
// amount whose currency has no exchange rate is left out, and the currency is named in Missing.
//
// An average month is the average of Months: the last three whole calendar months, or as many as
// there are. A month is whole when it is over and records began on or before its first day.
type Page struct {
	Today time.Time
	// Empty means that there is no account in use. Then only Today and CanEdit are filled in.
	Empty bool
	// CanEdit is false for a member who may only look.
	CanEdit bool

	// Score is nil while there is too little to judge: no whole month, or fewer than two Factors.
	Score *Score
	// Ready is the day after the first whole month will be over, when that brings the first score.
	// It is zero when there is a score, and when waiting alone does not help.
	Ready time.Time
	// Bands are the ranges of the score, best first. They cover 0 to 100 without gaps.
	Bands []BandRange

	// Factors are the ones that count, in the order of the points they lost, most first, and in the
	// order of the FactorKind constants when they lost the same. What Score.Deducted took off counts
	// as lost by Kept. Without a Score they are the ones that are known, with Points and Of zero.
	Factors []Factor
	// NotCounted are the other factors, in the order of the constants. Factors and NotCounted
	// together name every kind once.
	NotCounted []NotCounted
	// Trials are what the score would be if one factor stood elsewhere and all else stayed the same, in
	// the order of Factors. There is none without a Score, for a factor that has all its points, and for
	// Kept and Payments without income, because no amount alone would move them.
	Trials []Trial

	// The evidence for Factors. Each is there exactly when its kind is in Factors, and nil otherwise.
	Kept     *Kept
	Reserve  *Reserve
	Payments *Payments
	Budgets  *Budgets
	Cards    *Cards
	Worth    *Worth
	// Months are the whole months the averages are from, oldest first, one to three. Without a whole
	// month there are none.
	Months []Month

	// History is the score at the end of each of the last eleven months and now, oldest first. Earlier
	// scores are worked out again from the records, with the budgets, limits and payments of today. A
	// month without a score is left out. With fewer than two scores to compare it is empty.
	History []Reading
	Change  Change

	// Shocks are what would happen if something went wrong, in the order of the ShockKind constants.
	// One that cannot be worked out is left out.
	Shocks []Shock
	Basis  Basis

	// Missing are all currencies left out of a figure of this page, sorted and without repeats.
	Missing []string
}

// Score is the judgement in one number.
//
// Every counted factor gets between 0 and 1 of its weight, and the weights of the counted ones are
// scaled to add up to 100. Shares become whole points by the largest remainder of what is lost, so
// that a factor that lost nothing shows all of its points.
type Score struct {
	// Points is the sum of the points of Factors less Deducted, from 0 to 100.
	Points int
	Band   Band
	// Gap is the first of Factors, the one that cost most. It is empty exactly when Points is 100.
	Gap FactorKind
	// Deducted is what was taken off on top because more goes out than comes in: 15, or less when
	// there were fewer points to take. It is zero otherwise.
	Deducted int
}

// Band is a range of the score with a name.
type Band string

// The bands, best first.
const (
	Excellent Band = "excellent" // from 80
	Good      Band = "good"      // from 60
	Fair      Band = "fair"      // from 40
	Weak      Band = "weak"      // from 25
	Critical  Band = "critical"  // below 25
)

// BandRange is a band with its lowest and highest score, both included.
type BandRange struct {
	Band     Band
	From, To int
}

// FactorKind is one of the things the score is made of. The weights add up to 100. Between the
// points of a scale the points are read off a straight line.
type FactorKind string

const (
	// KeptFactor is the part of what comes in that is kept. Weight 25; nothing at 0%, everything from
	// 20%, which is also where it is good. With nothing coming in it is nothing.
	KeptFactor FactorKind = "kept"
	// ReserveFactor is how long cash and savings last. Weight 25; nothing at 0 months, 25% at 1, 60% at
	// 3 and everything from 6. Good from 3.
	ReserveFactor FactorKind = "reserve"
	// PaymentsFactor is the part of what comes in that goes to debts. Weight 20; everything up to 15%,
	// half at 36%, nothing from 43%. Good up to 36%. Without debts it is everything, and with debts
	// and nothing coming in it is nothing.
	PaymentsFactor FactorKind = "payments"
	// BudgetsFactor is the part of the budgets that is kept. Weight 10; the part itself. Good when all
	// are kept.
	BudgetsFactor FactorKind = "budgets"
	// CardsFactor is the part of the card limits in use. Weight 10; everything up to 10%, 70% at 30%,
	// nothing from 80%. Good up to 30%.
	CardsFactor FactorKind = "cards"
	// WorthFactor is the change of net worth over six months. Weight 10; nothing at -10%, 40% at 2%,
	// 80% at 5%, everything from 10%. Good from 5%.
	WorthFactor FactorKind = "worth"
)

// Rating says how a factor does.
type Rating string

const (
	// OnTarget means that it is good.
	OnTarget Rating = "onTarget"
	// Short means that it has points, but is not good yet.
	Short Rating = "short"
	// NoPoints means that it has none.
	NoPoints Rating = "noPoints"
)

// Factor is one thing the score is made of. Its evidence is in the field of Page for its Kind.
type Factor struct {
	Kind FactorKind
	// Points are the ones it has out of Of. The Of of all Factors add up to 100.
	Points, Of int
	// Percent is the part of its points it has, and GoodFrom the part it has where it begins to be
	// good, both from 0 to 100.
	Percent, GoodFrom int
	// Level is where the thing itself stands on a bar from 0 to 100, and GoodLevel where it begins to be
	// good there. Kept, Payments and Cards are percentages of what comes in and of the limits, Budgets how
	// many of a hundred are kept, Reserve a part of six months, and Worth a part of a rise by 10%. More than
	// the bar can show is its end. Up to GoodLevel is the good side for Payments and Cards, and from
	// GoodLevel on for the others.
	Level, GoodLevel int
	Rating           Rating
	// Missing are the currencies left out of its evidence, sorted.
	Missing []string
}

// Trial is what one change would do to the score.
type Trial struct {
	Kind FactorKind
	// Stops go from today to where the factor has all its points. There are two to thirteen.
	Stops []Stop
	// Good is the place in Stops where the factor begins to be good, and 0 when it is good today.
	Good int
}

// Stop is the score with the factor of a Trial at Value. The first one is Page.Score.
type Stop struct {
	Points, Deducted int
	Band             Band
	// Parts are in the order of Factors, and their points less Deducted are Points. Rounding can move a
	// point between the other factors from one stop to the next.
	Parts []Part
	// Value is in tenths of a month for Reserve, in kept budgets for Budgets, and in hundredths of a
	// percent for the others. It is below zero when more goes out than comes in, or net worth fell.
	Value int64
	// Amount is the least that it takes to come here, never below zero: more kept a month, more cash,
	// less paid to debts a month, less owed on cards, or more net worth. Nil at the first stop and for
	// Budgets.
	Amount *money.Money
}

// Part is the points of one factor at a Stop.
type Part struct {
	Kind       FactorKind
	Points, Of int
}

// Reason says why a factor does not count.
type Reason string

const (
	// NoMonth means that there is no whole month of records yet. For kept, reserve and payments.
	NoMonth Reason = "noMonth"
	// NothingMoved means that nothing came in and nothing went out in Months. For kept.
	NothingMoved Reason = "nothingMoved"
	// NoSpending means that nothing had to be paid in Months. For reserve.
	NoSpending Reason = "noSpending"
	// NoPayments means that there are debts, but none has a payment entered. For payments.
	NoPayments Reason = "noPayments"
	// NoBudgets means that there is no budget with an amount to keep to. For budgets.
	NoBudgets Reason = "noBudgets"
	// NoCards means that there is no card in use. For cards.
	NoCards Reason = "noCards"
	// NoLimits means that there are cards, but none has a limit entered. For cards.
	NoLimits Reason = "noLimits"
	// NoStart means that records do not go back to Day. For worth.
	NoStart Reason = "noStart"
	// Below means that no more was owned than owed on Day, so that a percentage says nothing. For
	// worth.
	Below Reason = "below"
	// NoRate means that nothing is left without the amounts in Missing. For all.
	NoRate Reason = "noRate"
	// Unread means that the records could not be read or added up. For all.
	Unread Reason = "unread"
)

// NotCounted is a factor that is not in the score.
type NotCounted struct {
	Kind   FactorKind
	Reason Reason
	// Day is what Worth.Day would be, for WorthFactor. Zero for the others.
	Day time.Time
	// Missing are the currencies without a rate, for NoRate.
	Missing []string
	// AccountID is the only card there is, for NoLimits. It is empty when there are several.
	AccountID string
}

// Item is a record with an amount.
type Item struct {
	ID, Name string
	Amount   money.Money
}

// Month is what came in and went out in one whole month, From its first To its last day. Transfers
// count as neither, a linked refund lowers spending, and split lines count by themselves. Kept is In
// less Out and may be negative.
type Month struct {
	From, To      time.Time
	In, Out, Kept money.Money
}

// KeptCase says how In and Out compare in an average month.
type KeptCase string

const (
	// Keeps means that no more goes out than comes in.
	Keeps KeptCase = "keeps"
	// Overspends means that more goes out than comes in.
	Overspends KeptCase = "overspends"
	// NothingIn means that nothing comes in and something goes out.
	NothingIn KeptCase = "nothingIn"
)

// Kept is what is left of the income of an average month.
type Kept struct {
	Case KeptCase
	// In and Out follow the rules of Month. Left is their difference and never negative: Case says
	// which of them is larger.
	In, Out, Left money.Money
	// Debts is what an average month paid to loans, and to cards beyond what was bought with them. It is not
	// in Out, because it was booked as transfers. Out and Debts together are Reserve.Month. Nil when nothing did.
	Debts *money.Money
	// Percent is Left as a part of In, in hundredths of a percent, for Keeps.
	Percent int
	// Short is how much more would have to be kept a month to be good, nil when it is good.
	Short *money.Money
	// Higher are at most three categories that cost more than usual, largest difference first.
	Higher []Habit
	// Bills is what the active repeating payments cost a month, as on Bills.
	Bills kernel.Total
}

// Habit is a main category, with its subcategories, whose average month Recent is at least 20 units of
// the base currency above Usual, the median of the last twelve whole months. It needs six of those.
// From and To are the days that Recent covers.
type Habit struct {
	CategoryID, Name string
	Recent, Usual    money.Money
	From, To         time.Time
}

// Reserve is how long cash and savings would last with nothing coming in.
type Reserve struct {
	// Cash is what can be spent now: checking, debit, savings and cash accounts in use, unless they are
	// left out by choice, locked or overdrawn. It is never negative.
	Cash money.Money
	// Month is what an average month takes out of the accounts: spending as in Month, loan payments, also
	// when they are booked as transfers, and what is paid to cards beyond what was bought with them.
	Month money.Money
	// Tenths is how long Cash lasts, in tenths of a month, and 0 without cash.
	Tenths int64
	// Short is how much more cash would be good, nil when it is good.
	Short *money.Money
	// Accounts add up to Cash, largest first.
	Accounts []Item
}

// PaymentsCase says whether debts can be compared with income.
type PaymentsCase string

const (
	// Pays means that there are debts and income.
	Pays PaymentsCase = "pays"
	// NoDebts means that nothing is owed.
	NoDebts PaymentsCase = "noDebts"
	// PaysFromNothing means that there are debts and nothing comes in.
	PaysFromNothing PaymentsCase = "paysFromNothing"
)

// Payments is what debts take of the income of an average month.
type Payments struct {
	Case PaymentsCase
	// Month is the sum of the smallest payments that debts ask for, and of the bills of debts for which nobody
	// saved one. Income is Kept.In.
	Month, Income money.Money
	// Percent is Month as a part of Income, in hundredths of a percent, for Pays.
	Percent int
	// Short is how much less a month would be good, nil when it is good and without income.
	Short *money.Money
	// Debts are the accounts in use on which something is owed, largest payment first.
	Debts []Debt
}

// Debt is a debt with its payment. Known is false when nobody entered one; Amount is then zero and the
// debt is not in Payments.Month.
type Debt struct {
	Item
	Known bool
}

// Budgets is how many budgets are kept. Budgets that only watch spending have no amount to keep to and
// do not count.
type Budgets struct {
	// Kept of Count budgets have spent no more than there is.
	Kept, Count int
	// Last means that they are judged for the period in which last month ended, because less than a
	// tenth of this month is over. Otherwise it is the period that runs now.
	Last bool
	// Month is the first day of the month that Budgets shows for it.
	Month time.Time
	// Over are the budgets that went over, largest first, with how much too much was spent.
	Over []Item
}

// Cards is how much of the card limits is in use.
type Cards struct {
	// Owed and Limits are the sums of the cards with a limit. A card that was overpaid counts as zero.
	Owed, Limits money.Money
	// Percent is Owed as a part of Limits, in hundredths of a percent.
	Percent int
	// Short is how much less owed would be good, nil when it is good.
	Short *money.Money
	// Cards are the cards in use, the one with the largest part of its limit in use first and those
	// without a limit last.
	Cards []Card
}

// Card is a card with what is owed on it, never negative. Limit is nil when nobody entered one, and
// the card is then not in the sums.
type Card struct {
	Item
	Limit *money.Money
}

// Way says how a figure compares with an earlier one.
type Way string

const (
	// NotCompared means that there is no earlier one.
	NotCompared Way = ""
	// Up is more than before.
	Up Way = "up"
	// Down is less than before.
	Down Way = "down"
	// Same is as much as before.
	Same Way = "same"
)

// Worth is net worth now and six months ago. Before is above zero.
type Worth struct {
	// Day is the first day of the month five months before this one, the day on which Net worth opens
	// its window of six months, and Before the net worth when that day began.
	Day         time.Time
	Before, Now money.Money
	Way         Way
	// Percent is the change as a part of Before, in hundredths of a percent and never negative.
	Percent int
	// Short is how much more net worth now would be good, nil when it is good.
	Short *money.Money
}

// Reading is the score on a day: the last of a month, or today.
type Reading struct {
	Day    time.Time
	Points int
}

// Change compares Score with the one at the end of last month. Points is the difference and never
// negative. Way is NotCompared, and Points zero, when either is missing.
type Change struct {
	Way    Way
	Points int
}

// ShockKind is something that could go wrong.
type ShockKind string

const (
	// PayCut is less income. It needs income and something to pay in an average month.
	PayCut ShockKind = "pay"
	// Bill is a bill that nobody expected. It needs something to pay in an average month.
	Bill ShockKind = "bill"
	// Rates are higher rates on cards. It needs a card.
	Rates ShockKind = "rates"
)

// Shock is something that could go wrong, in several sizes, smallest first.
type Shock struct {
	Kind  ShockKind
	Sizes []Outcome
	// Standard is the place in Sizes of the one to show first.
	Standard int
	// Missing are the currencies left out of what the outcomes start from, sorted: without the cash in
	// them a household lasts longer and has to owe less than the outcomes say, and with the cards in them
	// more interest is added.
	Missing []string
}

// OutcomeCase says what would happen.
type OutcomeCase string

const (
	// Spares means that Amount a month would still be left over. For PayCut.
	Spares OutcomeCase = "spares"
	// Lasts means that cash would make up for the difference for Tenths. For PayCut.
	Lasts OutcomeCase = "lasts"
	// NoCash means that there is no cash to make up for it. For PayCut.
	NoCash OutcomeCase = "noCash"
	// Leaves means that Amount of the cash would be left. For Bill.
	Leaves OutcomeCase = "leaves"
	// Owes means that Amount of the bill would become debt. For Bill.
	Owes OutcomeCase = "owes"
	// CostsMore means that cards would cost Amount more a month and Year a year. For Rates.
	CostsMore OutcomeCase = "costsMore"
	// OwesNothing means that nothing is owed on cards. For Rates.
	OwesNothing OutcomeCase = "owesNothing"
)

// Outcome is what one size of a shock would do.
type Outcome struct {
	// Percent is how much less comes in, 10, 20, 30 and 50, for PayCut, and how many points higher the
	// rates are, 3, 5 and 10, for Rates. The second size is the standard one.
	Percent int
	// Bill is the size of a Bill: four round amounts near a quarter, a half, one and two months of
	// Basis.Spending. The second is the standard one.
	Bill money.Money
	Case OutcomeCase
	// Amount is never negative.
	Amount money.Money
	// Tenths is in tenths of a month, rounded down.
	Tenths int64
	// Interest is what Amount would cost in the first month at the average rate of the cards, for Owes.
	// It is nil when no card has a rate.
	Interest *money.Money
	// Year is twelve times the exact interest behind Amount, for CostsMore, and rounded by itself.
	Year money.Money
}

// Basis is what Shocks rest on. A part that no shock needed may be zero.
type Basis struct {
	// Income is Kept.In, Spending is Reserve.Month and Cash is Reserve.Cash.
	Income, Spending, Cash money.Money
	// Owed is what is owed on all cards, with those that have no limit.
	Owed money.Money
}
