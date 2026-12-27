// SPDX-License-Identifier: MIT

package planning

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Assumptions are what an estimate of retirement rests on. Nil means that nobody has said; zero is an
// answer.
type Assumptions struct {
	Stamp kernel.Stamp
	// Year is the calendar year in which work ends, from this one to 100 years ahead.
	Year *int
	// Added is saved each year until then and stays the same amount. Spent is a year's spending
	// afterwards in today's money, and rises with prices. Neither is below zero.
	Added, Spent *money.Money
	// Return is the yearly growth of the savings, and Inflation that of prices, both above -100% and up to 100%.
	Return, Inflation *int
}

// RetirementState says how much there is to say.
type RetirementState string

const (
	// RetirementNoAccount means that no account in use is for retirement. Then only Today and CanEdit are filled in.
	RetirementNoAccount RetirementState = "noAccount"
	// RetirementNoRate means that a retirement account has no exchange rate. Now is there, and nothing
	// that lies ahead is worked out, because it would look like the whole.
	RetirementNoRate RetirementState = "noRate"
	// RetirementNoYear means that nobody said when work ends. Now and Used are there.
	RetirementNoYear RetirementState = "noYear"
	// RetirementNoSpending means that nobody said what is spent afterwards. Everything about the time
	// before is there.
	RetirementNoSpending RetirementState = "noSpending"
	// RetirementShort means that the money ends before Horizon years have passed.
	RetirementShort RetirementState = "short"
	// RetirementLasts means that it does not.
	RetirementLasts RetirementState = "lasts"
)

// Retirement is what the savings for retirement become and how long they last.
//
// Until work ends the savings grow by Return each year, and then Added is put in. Afterwards a year's
// spending, at the prices of that year, is taken out first and the rest grows. Each year is rounded once.
// Today's money is an amount divided by what prices have risen until then.
//
// Nobody knows the last dollar of an estimate, so End, Needed, Then, KeptYear, the amounts of Years after
// today and the same in Lower are whole numbers of Step. State, LastsYears, Reach and Futures rest on the
// exact amounts.
type Retirement struct {
	Today   time.Time
	CanEdit bool
	State   RetirementState
	// Now is what the retirement accounts in use hold today, to the cent.
	Now kernel.Total
	// Step is what the estimates are rounded to: 1,000 of the currency's main unit when End is 100,000 or
	// more, and 100 below. From 10 million on it is ten times as much with every further zero, and below
	// 1,000 a single unit. Without a year it goes by Now.
	Step money.Money
	// Used are the assumptions of this answer, with the ones nobody has given filled in: Added nothing,
	// Return 7% and Inflation 3%. Year and Spent stay nil. Saved are the saved ones, filled in alike,
	// and Differs says that Used are others.
	Used, Saved Assumptions
	Differs     bool
	// CountsFromToday means that the saved plan is from before plans had a year. It says how many years
	// are left, and Year is counted from the current one, so it keeps moving until somebody saves a year.
	CountsFromToday bool
	// End is what there is when work ends, in today's money.
	End money.Money
	// LastsYears is how many whole years of spending are paid for in full, at most Horizon.
	LastsYears, Horizon int
	// Years are the ends of all years from today until the money ends or Horizon years after work ends,
	// in today's money, starting with today. WorkEnds is the day of End among them.
	Years    []DayAmount
	WorkEnds time.Time
	// Needed is the larger of Spent divided by NeededShare and the smallest amount that lasts Horizon
	// years under Used.Return and Used.Inflation, in today's money. NeededBy says which of the two set
	// it. Reach says when the savings get there, and ReachYear the calendar year of ReachLater.
	Needed      *money.Money
	NeededShare int
	NeededBy    NeededBy
	Reach       Reach
	ReachYear   int
	// Futures is in how many of 100 simulated futures the money lasts for Horizon years, rounded down,
	// and Simulated how many were worked out. The same input gives the same answer. Nil without Spent.
	Futures   *int
	Simulated int
	// Likely holds, for each of Years, the lower and upper amount in today's money from the same
	// simulation as Futures, rounded once. Before work ends From and To equal Years. Nil without Futures.
	Likely []Range
	// Then is End in the money of the year work ends.
	Then *Then
	// KeptYear is what the household kept of its income in the last twelve whole months after spending and
	// payments to debts, as in the Pace of a purchase. What moved to a retirement account is part of it.
	// It is rounded down. Nil with fewer months of records, when nothing is left, and when part of it has
	// no exchange rate.
	KeptYear *money.Money
	// Lower is the same with savings that grow less. Nil without a year, and when Used.Return is not
	// above Lower.Return.
	Lower *LowerReturn
}

// Range is what the futures of a year lie between: 10 of 100 end below From and 10 above To.
type Range struct{ From, To money.Money }

// LowerReturn is an estimate with a Return of 4% a year, in hundredths of a percent like Assumptions.Return.
// The other fields are as in Retirement.
type LowerReturn struct {
	Return     int
	End        money.Money
	LastsYears int
	Years      []DayAmount
}

// NeededBy says which rule set Retirement.Needed.
type NeededBy string

// The rules that can set Retirement.Needed.
const (
	// NeededByShare means Spent divided by NeededShare is at least what lasting Horizon years takes.
	NeededByShare NeededBy = "share"
	// NeededByHorizon means lasting Horizon years under Return and Inflation takes more than Spent
	// divided by NeededShare.
	NeededByHorizon NeededBy = "horizon"
)

// Reach says when the savings are enough to stop working.
type Reach string

// The answers to when the savings are enough.
const (
	ReachNow   Reach = "now"
	ReachLater Reach = "later"
	ReachNever Reach = "never"
)

// Then is what the savings are made of when work ends. Now, Added and Growth add up to Total. Growth is
// below zero when the savings lose. All are rounded, Now too.
type Then struct{ Total, Now, Added, Growth money.Money }
