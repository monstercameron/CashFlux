// SPDX-License-Identifier: MIT

// Package reports holds the business logic of reports, saved reports and exports.
//
// It looks back over any stretch of time and says what came in, what went out, where it went, and
// what changed.
//
// # What counts
//
// One definition holds for every figure of this package, and it is the one of the whole app:
//
//   - A transaction counts when it is dated within the time, first and last day included, and not
//     after today, matches the filters of the View, and is neither marked to be left out of reports
//     nor a transfer or a balance correction.
//   - Money going out is spent. Money coming in is income, except money back that is linked to its
//     purchase: that is taken off the purchase, on the day of the purchase. What came back beyond
//     the purchase is income.
//   - The parts of a split count one by one, by their own category and tags.
//   - Every payment is converted to the base currency once, and its parts share the result. One
//     without an exchange rate is in no figure, and the Missing of the total names its currency.
//
// Package counted decides all of this.
//
// All amounts are in the base currency unless a comment says otherwise. Every query may be asked by
// every member.
package reports

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read and do.
type API interface {
	// Page returns the report for a view.
	Page(ctx context.Context, view View) (Page, error)
	// Summary returns first-paint sections (without Went, Came, Findings, Steps or Rhythm).
	Summary(ctx context.Context, view View) (Page, error)
	// Section loads SectionReasons or SectionChart at version, or returns kernel.ErrStale.
	Section(ctx context.Context, view View, version kernel.Version, section Section) (Page, error)
	// Line returns what is behind one line of the report, by the Line.ID of a line or of a part, or by
	// FeesID, with the newest payments, as many as asked for. A line that nothing counts toward in this time has no
	// payments. ErrNotFound means that the id names nothing, or a record that is gone.
	Line(ctx context.Context, view View, lineID string, payments int) (Detail, error)
	// Table returns every category by month.
	Table(ctx context.Context, view View) (Table, error)
	// Full returns what the version for paper shows beyond Page and Table.
	Full(ctx context.Context, view View) (Full, error)
	// File returns the figures of a view as a table to download.
	File(ctx context.Context, view View, request FileRequest) (File, error)

	// Choose remembers the time and the comparison for the next visit of the active member. Viewers
	// may do it too.
	Choose(ctx context.Context, time Time, against Against) (kernel.Receipt, error)
	// SaveView keeps a view under a name for the active member, who may be a viewer. A view that has
	// the name already, without regard to case, is replaced and keeps its id. Without a name it is
	// refused with ProblemName.
	SaveView(ctx context.Context, viewID, name string, view View) (kernel.Receipt, error)
	// ForgetView deletes a saved view.
	ForgetView(ctx context.Context, viewID string) (kernel.Receipt, error)

	// Tax returns the taxes of a calendar year; 0 is the year whose next payment is due
	// (the year before until its last payment day has passed). Always for the whole household.
	Tax(ctx context.Context, year int) (Tax, error)
	// EditTax replaces what the household entered for a year. It needs the right to edit records and
	// is refused with ProblemRate, ProblemAmount, ProblemTooLarge or ProblemCategory.
	EditTax(ctx context.Context, edit TaxEdit) (kernel.Receipt, error)

	// Copies returns the snapshots that earlier versions of the app kept, newest first. No new ones
	// are made.
	Copies(ctx context.Context) ([]Copy, error)
	// RemoveCopy deletes one of them. It needs the right to edit records.
	RemoveCopy(ctx context.Context, copyID string) (kernel.Receipt, error)
}

// The problems commands report.
const (
	ProblemName = "reports.problem.name"
	// ProblemRate is a tax rate that is not above 0% and below 100%.
	ProblemRate = "reports.problem.rate"
	// ProblemAmount is an amount below zero.
	ProblemAmount = "reports.problem.amount"
	// ProblemTooLarge is an amount above money.MaxMinor.
	ProblemTooLarge = "reports.problem.tooLarge"
	// ProblemCategory is a category that is gone or is not for income.
	ProblemCategory = "reports.problem.category"
)

// Choice is a record to choose from.
type Choice struct{ ID, Name string }

// TimeKind is a way of saying which days a report covers.
type TimeKind string

// The kinds of time. One that still runs ends today.
const (
	// LastUsed is the time the member chose last, or 12 months. It is the zero value.
	LastUsed TimeKind = ""
	// Month and Year are the calendar month and year of From.
	Month TimeKind = "month"
	Year  TimeKind = "year"
	// Months are the current calendar month and those before it, as many as Time.Months, at least 1.
	Months TimeKind = "months"
	// AllDays begin with the first transaction.
	AllDays TimeKind = "all"
	// Days are From to To. They are put in order when To is before From.
	Days TimeKind = "days"
)

// Time is which days a report covers.
type Time struct {
	Kind     TimeKind
	Months   int
	From, To time.Time
}

// Against is what a report is compared with. The other time has the same length: the same days of
// the month, or the last day of a month that is shorter.
type Against string

// The comparisons.
const (
	// AsUsual is TimeBefore for a month or less, and YearBefore for more. It is the zero value.
	AsUsual Against = ""
	// TimeBefore is the time just before: for a month or a year the calendar month or year before,
	// up to the same day while it runs; for others as many days as the report has.
	TimeBefore Against = "before"
	// YearBefore is the same days a year earlier.
	YearBefore Against = "year"
	Nothing    Against = "none"
)

// By is what the money that went out is listed by.
type By string

// The ways to list. A field of the household's own is FieldPrefix and its key.
const (
	// ByCategory adds subcategories to their parent. It is the zero value.
	ByCategory By = ""
	// ByShop goes by the name after the household's rules for names, without regard to case.
	ByShop By = "shop"
	// ByMember divides what belongs to several members in equal parts.
	ByMember By = "member"
	// ByTag puts what has several tags into one line of its own, so that nothing counts twice.
	ByTag By = "tag"
	// ByClass is everyday spending, bills, and what comes now and then.
	ByClass By = "class"
	// ByPayment has the 50 largest payments, and one line for all others.
	ByPayment By = "payment"

	FieldPrefix = "field:"
)

// None stands in MemberIDs for nobody in particular.
const None = "none"

// AccountKind is a kind of account.
type AccountKind = domain.AccountType

// View is what a page looks at. All filters have to match; within one list any of them is enough.
type View struct {
	Time    Time
	Against Against
	// AccountIDs, BankID and Kind are the account of a transaction, its bank and its kind.
	AccountIDs []string
	BankID     string
	Kind       AccountKind
	MemberIDs  []string
	By         By
	// MostChanged puts the largest change first, up or down alike, instead of the largest amount.
	MostChanged bool
}

// Page is a report.
type Page struct {
	Version kernel.Version // snapshot version for checking deferred sections
	Today   time.Time
	// Empty means that the household has no transaction at all. Then only Today and CanEdit are
	// filled in.
	Empty   bool
	CanEdit bool

	// Span is the time it covers, and Before the one it is compared with: nil when there is no
	// comparison, or when records begin after its first day.
	Span   Span
	Before *Span
	// Against is the comparison in use, never AsUsual.
	Against Against

	Answer Answer
	// In and Out are what came in and what was spent. Out is below zero only when View.MemberIDs picks
	// the lines of splits that take something off, and then the answer is NothingSpent. Kept is In
	// less Out, and KeptPercent its part of In, rounded to a whole number; nil when nothing came in.
	In, Out     kernel.Total
	Kept        money.Money
	KeptPercent *int
	// Parts says where Kept went. It is nil when the view asks for some accounts or people only.
	Parts *Parts
	// BeforeMissing are the currencies without an exchange rate in the time before. The comparison
	// leaves out what was spent in them.
	BeforeMissing []string
	// Checks put the answer in doubt. There are none when there is nothing to doubt.
	Checks []Check
	Basis  Basis

	// Steps divide the time: into days up to a month, months up to 24 of them, else years. They
	// cover it without gaps, oldest first, and add up to In and Out.
	Steps    []Step
	StepKind StepKind
	// Finished is how many of the Steps are over and lie wholly in the time and after the first
	// record. KeptIn is in how many of those more came in than went out.
	KeptIn, Finished int
	// Shares are where a hundred of the base currency went, of what came in, largest first: at most
	// ten categories, Others, and Kept or FromSavings. They come to exactly the hundred, FromSavings
	// being below zero. There are none when nothing came in.
	Shares []Share
	// Flow is where the money came from and where it went. It is nil when nothing came in and nothing
	// went out, and when either is below zero.
	Flow *Flow

	// Went lists Out by View.By, and Came lists In by category.
	Went, Came List
	// Ways are the ways to list that make sense here, in a fixed order. Name is that of a field of
	// the household's own.
	Ways []Way
	// Findings are at most six things worth knowing, the most important first.
	Findings []Finding
	Rhythm   Rhythm

	Choices Choices
	Views   []SavedView
	// ActiveViewID is the saved view with exactly this time, comparison and filters, or empty.
	ActiveViewID string
	// Copies is how many snapshots of earlier versions there are.
	Copies int
}

// Span is a time with its first and last day, both included.
type Span struct {
	Time     Time
	From, To time.Time
	// Running means that the calendar month or year of the time is not over, so that it ends today,
	// and for Page.Before that it ends on the same day.
	Running bool
	// Days is how many days it has.
	Days int
}

// ChangeWay says how an amount compares with the one before.
type ChangeWay string

// The ways. Two amounts are the same when they differ by less than one whole unit of the currency.
const (
	More ChangeWay = "more"
	Less ChangeWay = "less"
	Same ChangeWay = "same"
	// Fresh is a line that nothing counted toward before.
	Fresh ChangeWay = "new"
)

// Change is a difference to the time before. By is never below zero.
type Change struct {
	Way ChangeWay
	By  money.Money
}

// Case says which sentence answers where the money went.
type Case string

// The cases. The first that applies is the answer.
const (
	// NoRates: something was spent, but not one amount of it could be converted.
	NoRates Case = "noRates"
	// NothingSpent: nothing went out, or all of it came back.
	NothingSpent Case = "nothing"
	Compared     Case = "compared"
	// Alone: there is nothing to compare with.
	Alone Case = "alone"
)

// Because is what to say after the answer.
type Because string

// The reasons. The first that applies is given, and none when there is no list.
const (
	// LeavesOut: amounts are missing, see Page.In, Page.Out and Page.BeforeMissing.
	LeavesOut Because = "missing"
	// NothingCameIn: there was no income.
	NothingCameIn Because = "noIncome"
	// Overspent: Answer.Difference more went out than came in.
	Overspent Because = "over"
	// Grew and Fell: Answer.Line is the category that changed most in the direction of the whole.
	Grew Because = "grew"
	Fell Because = "fell"
	// Largest: Answer.Line is the largest category.
	Largest Because = "largest"
)

// Answer is where the money went, in short.
type Answer struct {
	Case Case
	// Amount is what was spent.
	Amount money.Money
	// Change is that of Amount, for Compared.
	Change  Change
	Because Because
	// Difference and Line are filled in where Because says so.
	Difference money.Money
	Line       Line
}

// CheckKind is something that puts the figures in doubt.
type CheckKind string

const (
	// Transfers are Count payments that look like one side of a transfer between accounts of the
	// household and are not linked. Amount is what they add to Out. They are the ones Transactions
	// has in its review.
	Transfers CheckKind = "transfers"
	// Uncategorized is Amount spent without a category, from 5% of Out. Percent is its part of Out,
	// rounded to a whole number.
	Uncategorized CheckKind = "uncategorized"
)

// Check is a doubt and how much it is about.
type Check struct {
	Kind    CheckKind
	Count   int
	Amount  money.Money
	Percent int
}

// Basis is what the figures rest on.
type Basis struct {
	// Transactions is how many count, a split once, and Accounts how many they are from.
	Transactions, Accounts int
	// Transfers, LeftOut and Later are not counted though they match the filters: transfers between
	// accounts, each once; transactions marked to be left out, with what they come to regardless of
	// sign; and those of the time that are dated after today.
	Transfers     int
	LeftOut       int
	LeftOutAmount kernel.Total
	Later         int
	// Corrected is how many times the balance of an account was set right, which is neither income nor
	// spending, and CorrectedAmount what that added to the balances: negative when they went down.
	Corrected       int
	CorrectedAmount kernel.Total
	// CheckedThrough is the last day up to which every account that counts was compared with a
	// statement; zero when one never was.
	CheckedThrough time.Time
	// Converted are the currencies that were converted, sorted.
	Converted []string
}

// StepKind is the length of a step.
type StepKind string

// The lengths.
const (
	Daily   StepKind = "days"
	Monthly StepKind = "months"
	Yearly  StepKind = "years"
)

// Step is a part of the time.
type Step struct {
	ID                    string // day, month or year: "2026-11-04", "2026-11" or "2026"
	From, To              time.Time
	Running               bool
	In, Out, Kept         money.Money
	InMissing, OutMissing []string
}

// LineKind says what a line stands for when that is no record with a name.
type LineKind string

// The kinds. A line with a Name has none.
const (
	Named LineKind = ""
	// NoValue is what has no category, shop, member, tag or value of a field.
	NoValue     LineKind = "none"
	SeveralTags LineKind = "severalTags"
	// NoRate are amounts of one currency that has no exchange rate. The amount is in that currency
	// and in no total, and there is no share and no change.
	NoRate LineKind = "noRate"
	// Others is everything that has no line of its own.
	Others LineKind = "others"
	// The classes of ByClass.
	Everyday   LineKind = "flex"
	Bills      LineKind = "fixed"
	NowAndThen LineKind = "non-monthly"
	// Yes and No are the values of a field that is one or the other.
	Yes LineKind = "yes"
	No  LineKind = "no"
	// Two lines of Page.Shares.
	KeptMoney   LineKind = "kept"
	FromSavings LineKind = "savings"
	// The ends of Flow for the four Parts.
	ToDebts    LineKind = "toDebts"
	ToSavings  LineKind = "toSavings"
	ToThings   LineKind = "toThings"
	ToAccounts LineKind = "toAccounts"
)

// Parts are what was kept, by where it is now. They come to Page.Kept to the cent, and each can be below
// zero: whoever buys with a card and pays next month has more debts and more in the accounts.
//
// Each part is what came in on accounts of its kind less what went out there, and the transfers into
// them less those out of them. So a card that was paid in full adds nothing to Debts, nor does interest,
// and a transfer that came back is as if it had never been. Balances that somebody typed, new market values and
// transfers that are left out of reports are in no part.
type Parts struct {
	// Debts is by how much the debts went down.
	Debts money.Money
	// Saved is on accounts for savings, investments, retirement and crypto.
	Saved money.Money
	// Things is on accounts for property, vehicles and what is neither. It is zero for most people.
	Things money.Money
	// Left is on all other accounts, those that are gone included.
	Left money.Money
	// Missing are the currencies, sorted, of transfers that are in no part because neither side has an
	// exchange rate. The parts come to Kept without them, but the money lies elsewhere.
	Missing []string
}

// FeesID asks Line for the bank fees and interest that were charged.
const FeesID = "fees"

// Line is one line of a list.
type Line struct {
	// ID is the id of a category, or says what it is: "shop:…", "member:…", "tag:…", "class:…",
	// "field:…". The lines of income begin with "in:". What has no category is None, and what has no
	// shop, member, tag or value has nothing after the colon. It is empty for Others and NoRate, and
	// for ByPayment, where TransactionID says what it is.
	//
	// The id of a part begins with that of its line: "food/shop:corner cafe" is what was spent on food
	// at that shop, "member:nora/food" what Nora spent on food, and "food/." what belongs to food and to
	// none of its subcategories. Pass ids on as they are: a "/" in a name is written differently.
	ID   string
	Name string
	Kind LineKind
	// Amount is what was spent or came in. It is below zero only when a split has a line that takes
	// something off, such as a deposit returned on a grocery receipt.
	Amount money.Money
	// Percent is its part of the total, from 0 to 100, rounded so that the lines of a list come to
	// 100. It is nil for NoRate, and for all lines of the list when one of them is below zero.
	Percent *int
	// Change is nil when there is nothing to compare with, and for ByPayment, Others and NoRate.
	Change *Change
	// TransactionID, Day and Account are filled in by ByPayment.
	TransactionID string
	Day           time.Time
	Account       string
}

// List is all lines and their sum. Everything that counts is in exactly one of them, so they add up
// to Total. Lines of kind NoRate come last. What fell to zero is in it as well, when compared.
type List struct {
	Total kernel.Total
	Lines []Line
}

// Share is a part of a hundred, in whole units of the base currency.
type Share struct {
	Line      Line
	OfHundred money.Money
}

// Flow is the way of the money, always by category. From and To each add up to Through, which is the
// larger of In and Out. No line is below zero: what is goes into Others.
type Flow struct {
	// From has at most five sources of income, Others, and FromSavings when more went out than came in.
	From []Line
	// To has at most ten categories, Others, and what was kept when more came in than went out: a line
	// for each of the Parts that is above zero, or KeptMoney when there is only one or when one is below zero.
	//
	// Percent is the part of Through. Change compares Others with everything else that was spent or came
	// in before, and what was kept or missing with the same before.
	To []Line
	// Few is To for a small screen, with at most five categories. With five or fewer it is the same.
	Few     []Line
	Through money.Money
}

// Way is a way to list what went out.
type Way struct {
	By   By
	Name string
}

// FindingKind is something worth knowing.
type FindingKind string

// The kinds.
const (
	// Fees is what bank fees and interest cost: Amount. Line has them under FeesID.
	Fees FindingKind = "fees"
	// Dearest is the finished step in which most went out: Step and Amount. It needs three of them.
	Dearest FindingKind = "dearest"
	// Biggest is the largest payment: Name, Day, Amount and TransactionID.
	Biggest FindingKind = "biggest"
	// BillShare is the part of Out that is bills: Percent, from a quarter.
	BillShare FindingKind = "bills"
	// FreeDays is on how many days nothing was spent: Count.
	FreeDays FindingKind = "freeDays"
	// Deductible is what can be deducted from the taxes of the year in which the time ends: Amount
	// and Year.
	Deductible FindingKind = "deductible"
	// Event is something the household noted in this time and spent money on: Name, Day, EventID, and
	// in Amount what went out in this time on its transactions. Those without an exchange rate are not
	// in it; Out names their currencies.
	Event FindingKind = "event"
)

// Finding is one of them. Only the fields named with its kind are filled in.
type Finding struct {
	Kind          FindingKind
	Name          string
	Amount        *money.Money
	Step          Step
	Day           time.Time
	Count         int
	Percent       int
	Year          int
	TransactionID string
	EventID       string
}

// Rhythm is when money is spent. Payments are those that went out, a split once, each less what came
// back for it. One that came back in full is none.
type Rhythm struct {
	Payments int
	// Average is their sum divided by their number, and Middle the one in the middle by size, the
	// smaller of two. Both are zero without payments.
	Average, Middle money.Money
	// FreeDays is on how many days there was none, from the first record on.
	FreeDays int
	// Weekdays has all seven, the household's first day of the week first.
	Weekdays []Weekday
	// Busiest is the weekday on which most was spent; the first of several.
	Busiest time.Weekday
}

// Weekday is what was spent on one day of the week.
type Weekday struct {
	Day    time.Weekday
	Amount money.Money
}

// Choices are the filters there are. A list with fewer than two is empty, because there is nothing
// to choose. Archived accounts are among them while they have transactions.
type Choices struct {
	Members, Banks, Accounts []Choice
	// Kinds are the kinds of account the household has, in the order of the Accounts page.
	Kinds []AccountKind
}

// SavedView is a view with a name.
type SavedView struct {
	ID, Name string
	View     View
}

// Table is what came in and went out by step.
type Table struct {
	// Columns are months, up to 12 of them, else years, at most the last 12. They hold the days of the
	// view only, so that a row adds up to its Total unless years were cut off.
	Columns []Step
	Cut     bool
	// Rows are the categories of what was spent, then those of what came in.
	Rows []TableRow
	// Totals are In, Out and Kept of all Rows, in this order.
	In, Out, Kept TableRow
}

// TableRow is a category, or a total. One of kind NoRate is in its own currency and in no total.
type TableRow struct {
	Line Line
	// Income says that it came in.
	Income bool
	Cells  []money.Money
	Total  money.Money
}

// Full is what the version for paper adds.
type Full struct {
	Table Table
	// Lists has what went out in all Ways except ByPayment and that of the page, with the 25 largest
	// lines of each and Others.
	Lists []WayList
}

// WayList is a list and what it goes by.
type WayList struct {
	Way  Way
	List List
}
