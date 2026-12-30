// SPDX-License-Identifier: MIT

package reports

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The files, the taxes and the old snapshots of the API.

// FileKind is a table to download.
type FileKind string

// The tables. Columns with amounts are plain numbers in the base currency, and one column says which
// currency that is and one which days.
//
// When the page has a time before, MonthsFile to IncomeFile have what it came to beside every amount, and
// its days in a last column, "daysBefore". The lists call it "before". MonthsFile has "monthBefore",
// "inBefore", "outBefore" and "keptBefore", and when an amount has no exchange rate it names the
// currencies that are left out under "missing" and "missingBefore".
const (
	MonthsFile     FileKind = "months"
	CategoriesFile FileKind = "categories"
	ShopsFile      FileKind = "shops"
	MembersFile    FileKind = "members"
	IncomeFile     FileKind = "income"
	// PaymentsFile has every transaction that counts, a split in its parts. Its sum is Out less In.
	PaymentsFile FileKind = "payments"
	// DeductionsFile and SalesFile are for the calendar year of FileRequest.Year. They ignore the view.
	DeductionsFile FileKind = "deductions"
	SalesFile      FileKind = "sales"
)

// FileRequest says which table. Headings are the names of its columns and kinds of line in the
// language of the person, by their codes; one without a name keeps its code.
type FileRequest struct {
	Kind     FileKind
	Year     int
	Headings map[string]string
}

// File is a file to download. Name has the kind and the days, and Data is safe to open in a
// spreadsheet: no text in it is taken for a formula.
type File struct {
	Name string
	MIME string
	Data []byte
}

// Tax is what a household needs for the taxes of one calendar year. A year that still runs ends
// today.
type Tax struct {
	Today time.Time
	// DefaultYear is the year Tax(0) opens on: the year before until its last payment day has
	// passed, then Today's year.
	DefaultYear int
	CanEdit     bool
	Span        Span
	// Deductible is what was spent under categories marked as deductible. Lines has it by line of the
	// tax form, in the order of the form, and what has no line last. They add up to it.
	Deductible kernel.Total
	Lines      []TaxLine
	// Sales is nil when no investment was sold and no loss comes over from an earlier year.
	Sales *Sales
	// Estimate is nil until the household has said which income has no tax taken out, and its rate.
	Estimate *Estimate
	// NoRules means that the app does not know the rules of this year, or that the household counts in
	// another currency than the dollar. There is no Estimate then, and nothing to enter for one.
	NoRules bool
	Draft   TaxDraft
	Stamp   kernel.Stamp
	// Income are the income categories to choose from, and DueDays the four days on which tax for
	// this year has to be sent. The last one is in the next year. LastDuePassed reports whether the
	// last of DueDays is before Today.
	Income        []Choice
	DueDays       []time.Time
	LastDuePassed bool
}

// TaxLine is a line of the form for income from a business.
type TaxLine struct {
	// Key says which line it is, whatever the year, and Code is its number on the form of this year,
	// such as "24b". Both are empty for categories without a line. Their names are in package
	// schedulec.
	Key, Code string
	Total     money.Money
	// Categories are those that belong to it, largest first.
	Categories []Line
}

// Sales are the investments that were sold.
type Sales struct {
	// Long were held for more than a year, Short for a year or less or since an unknown day.
	Long, Short []Sale
	// LongGain and ShortGain are their sums, below zero for a loss.
	LongGain, ShortGain money.Money
	// LeftOut are the sales whose gain nobody can know yet, and those in a retirement account. They are
	// in no list and in no sum.
	LeftOut []LeftOut
	// Unknown is how many of LeftOut have no known cost, and Missing are the currencies without an
	// exchange rate, whose sales are in the lists but in no sum.
	Unknown int
	Missing []string
	// LossesGoOver says that the law about losses that are deducted and go over to the next year applies:
	// it is in dollars. Without it Before, LossNow and LossLater are nil.
	LossesGoOver bool
	// Before is what comes over from earlier years, nil when nothing does.
	Before *LossBefore
	// LossNow is how much of a loss counts this year, and LossLater what goes over to the next. Both
	// are nil without a loss, after Before was taken off. Half as much counts when TaxDraft.Separate is set.
	LossNow, LossLater *money.Money
}

// LossBefore is the loss that comes over from earlier years, as far as their sales are in CashFlux.
type LossBefore struct {
	// Short is of what was held for a year or less, and Long of what was held for longer. Both are zero or more.
	Short, Long money.Money
	// Missing are the currencies without an exchange rate among the earlier sales, and Unknown is how many
	// of those have a gain that nobody can know yet. What they brought is not in the loss.
	Missing []string
	Unknown int
}

// SaleGap says why a sale is in no sum.
type SaleGap string

const (
	// CostUnknown means that nobody has said what some of the shares cost.
	CostUnknown SaleGap = "costUnknown"
	// CurrencyUnclear means that an older version kept the sale without its currency, and that its
	// account is not in the household's.
	CurrencyUnclear SaleGap = "currencyUnclear"
	// InRetirement means that it was sold inside a retirement account. Tax asks for what is taken out of
	// such an account, not for its sales: a gain is not taxed and a loss cannot be deducted.
	InRetirement SaleGap = "retirement"
)

// LeftOut is a sale that is in no sum.
type LeftOut struct {
	ID, Name string
	Day      time.Time
	Why      SaleGap
}

// Sale is one of them. Gain is what it brought beyond what it cost.
type Sale struct {
	ID, Name string
	Day      time.Time
	Gain     money.Money
	// Undated says that part or all of the short-term gain came from shares without a purchase day.
	Undated bool
}

// Estimate is how much tax to send during the year, by the rules of the United States for that year.
type Estimate struct {
	// Income is what came in under the chosen categories this year so far, and Deductions what
	// Deductible says. YearTax is Draft.Rate of the difference, carried on evenly to the end of the
	// year, never below zero.
	Income, Deductions, YearTax money.Money
	// DaysPassed and DaysInYear are how many days of the year had passed when YearTax was scaled.
	DaysPassed, DaysInYear int
	// Enough is EnoughPercent (90) of YearTax, the current-year target before comparing with Safe.
	Enough        money.Money
	EnoughPercent int
	// Missing are the currencies without an exchange rate. What came in or was spent in them is not in
	// the estimate.
	Missing []string
	// Safe is SafePercent of last year's tax: 100, or 110 after an income above the limit of the
	// rules. Sending that much avoids a penalty. It is nil when last year's tax is not known.
	Safe        *money.Money
	SafePercent int
	// Payment is which of the four quarterly payments DueDay is (1..4), and DueShare is the target
	// share due by DueDay before subtracting Sent.
	Payment  int
	DueShare money.Money
	Sent     money.Money
	// Due is what is still to be sent by DueDay, the next of the four days: the part due by then of
	// the smaller of 90% of YearTax and Safe, less Sent, and never below zero.
	Due    money.Money
	DueDay time.Time
}

// Scaled reports that YearTax carries a part of the year on to the end of it.
func (e Estimate) Scaled() bool { return e.DaysPassed > 0 && e.DaysPassed < e.DaysInYear }

// PartDue reports that only a part of the target is due by DueDay, which is DueShare. The last payment asks for all
// of it.
func (e Estimate) PartDue() bool { return e.Payment > 0 && e.Payment < quarters }

// quarters is how many payments a year has.
const quarters = 4

// TaxDraft is what a household enters for a year.
type TaxDraft struct {
	Year int
	// IncomeCategoryIDs is the income that has no tax taken out. Without any there is no estimate.
	IncomeCategoryIDs []string
	// Rate is the tax rate in hundredths of a percent.
	Rate *int
	// LastTax and LastIncome are the tax and the income of the year before; nil when not known, or
	// when the return was not for all twelve months.
	LastTax, LastIncome *money.Money
	// Separate says that a married person files a return of their own, for which the limit of
	// Estimate.SafePercent is lower.
	Separate bool
	// Sent is what was sent for each of the four days.
	Sent [4]*money.Money
}

// TaxEdit is a changed draft. Stamp is the one the form was opened with.
type TaxEdit struct {
	TaxDraft
	Stamp kernel.Stamp
}

// Copy is a snapshot an earlier version of the app kept. Its figures are those of that day.
type Copy struct {
	// Name says which time and accounts it was about, in the words of that day.
	ID, Name string
	Kept     time.Time
	In, Out  money.Money
	// Left is In less Out.
	Left              money.Money
	Categories, Shops []Line
}
