// SPDX-License-Identifier: MIT

package investments

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Details say what a holding is.
type Details struct {
	Ticker, Name string // "ticker", "name"; one of them is needed
	Class        Class  // "class"
	// Fee is what the fund takes each year, in percent, nil when nobody has said. "fee", 0 to 100.
	Fee *Decimal
	// Industry and Region are in the household's own words. "industry", "region"
	Industry, Region string
	// Option says that Shares counts contracts, and that the price is that of one contract. A price
	// that is quoted for one share has to be multiplied by the shares of a contract, usually 100.
	Option bool // "option"
	// Expires is the last day of the option, zero when nobody says it. Without Option it is left out.
	Expires time.Time // "expires"
}

// Form is what the form for a holding offers.
type Form struct {
	Today time.Time
	// Accounts are the investment accounts by name, with the currency of each.
	Accounts []FormAccount
	// Industries and Regions are the words in use, by name.
	Industries, Regions []string
	// Edit is the holding as it is, and Account its account. Both are nil for a new one.
	Edit    *Edit
	Account *FormAccount
}

// FormAccount is an account a holding can be in.
type FormAccount struct{ ID, Name, Currency string }

// Draft is a new holding. Only AccountID, Shares and a name or a ticker have to be there.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID        string
	AccountID string // "account"
	Details
	Shares Decimal // "shares", more than zero
	// Paid is what all shares cost together, nil when it is not known, and zero when they were free.
	Paid *money.Money // "paid"
	// Price is that of one share on Priced. Without a price Priced is ignored; without Priced the
	// price is that of today. A day after today is ProblemFuture at "priced".
	Price  *Price // "price"
	Priced time.Time
	// Bought is the day all shares were bought, not after today. Without it they have none.
	Bought time.Time // "bought"
}

// Edit is a changed holding. The fields are those of Draft.
type Edit struct {
	HoldingID string
	// AccountID is where the holding belongs, "account". Empty leaves it where it is.
	AccountID string
	// Currency is the currency of the holding's amounts, filled in by Form. Edit ignores it.
	Currency string
	Details
	Shares Decimal
	Paid   *money.Money
	Stamp  kernel.Stamp
}

// Move is what happens to two accounts when a holding goes from one to the other. The balances stay as they
// are: when the shares really went to another broker, somebody has to enter new ones. Past sales stay in the
// account where they took place.
type Move struct {
	From, To MoveSide
}

// MoveSide is one of the two accounts.
type MoveSide struct {
	AccountID, Account string
	Balance            money.Money
	// Before and After are what its holdings are worth, in the currency of the account.
	Before, After HeldWorth
	// Behind says that the holdings are worth more than the balance afterwards, as in Page.Behind.
	Behind bool
}

// HeldWorth is what the holdings of an account are worth together. Its Missing are the currencies without a
// rate, and NoValue is how many holdings have no value because nobody has said their price or currency, or
// because it is an option that has expired. Neither is in the Amount.
type HeldWorth struct {
	kernel.Total
	NoValue int
}

// Purchase is a number of shares bought on a day.
type Purchase struct {
	// ID comes from kernel.NewID when the form opens.
	ID        string
	HoldingID string
	Day       time.Time   // "day", not after today
	Shares    Decimal     // "shares", more than zero
	Paid      money.Money // "paid", with fees; zero when they were free
	Note      string      // "note"
}

// PurchaseEdit is a changed purchase. A day after that of a sale that used it is ProblemRange.
type PurchaseEdit struct {
	Purchase
	Stamp kernel.Stamp
}

// Picking says which shares a sale takes first. The standard is OldestFirst.
type Picking string

// The ways to pick them. Among equals the oldest go first.
const (
	OldestFirst  Picking = "oldest"
	DearestFirst Picking = "dearest"
	NewestFirst  Picking = "newest"
)

// Order is a sale to record.
type Order struct {
	// ID comes from kernel.NewID when the form opens.
	ID        string
	HoldingID string
	Day       time.Time   // "day", not after today
	Shares    Decimal     // "shares", more than zero
	Received  money.Money // "received", after fees, not negative
	Pick      Picking     // "pick"
	Stamp     kernel.Stamp
}

// Outcome is what a purchase or a sale would leave.
type Outcome struct {
	// Left and Cost are the shares held afterwards and what they cost, nil when that is not known.
	Left Decimal
	Cost *money.Money
	// Gain and Parts are those of a sale. Gain is nil when the cost is not known.
	Gain  *money.Money
	Parts Parts
}

// Income is a dividend to book.
type Income struct {
	// ID is that of the new transaction. It comes from kernel.NewID when the form opens.
	ID          string
	HoldingID   string
	Day         time.Time   // "day", not after today
	Amount      money.Money // "amount", more than zero
	CategoryID  string      // "category", an income category
	Description string      // in the person's language, such as "Dividend from VTI"
	Note        string      // "note"
}

// Prices are the prices of everything held, once for each security. Unclear holdings and expired
// options are not among them.
type Prices struct {
	Today   time.Time
	CanEdit bool
	// Rows start with the securities without a price, then the oldest price first.
	Rows []Quote
	// Behind is as on the page, but over all accounts and without a limit.
	Behind []Behind
}

// Quote is the price of one security. Holdings are the same security when ticker, currency and kind of
// account agree, because a coin and a fund can have the same ticker. The kinds here are accounts for
// crypto and all others. A holding without a ticker is a security of its own.
// So is every option, whose ticker is often that of the shares it is about.
type Quote struct {
	SecurityID   string
	Name, Ticker string
	Currency     string
	// HoldingIDs are the holdings it is the price of.
	HoldingIDs []string
	// Price is the newest one any of them has, and Priced its day. Old is as in Row.
	Price  *Price
	Priced time.Time
	Old    bool
}

// NewPrice is a price somebody typed.
type NewPrice struct {
	SecurityID string
	// Price is "price". Its currency is that of the Quote.
	Price Price
	// Shown is the price the person saw. When another one is on record by now it is
	// kernel.ErrConflict. Nil means that there was none.
	Shown *Price
}

// Target is how much of a class the household wants, in hundredths of a percent. Nil is none.
type Target struct {
	Class   Class
	Percent *int
}

// Index is a series of values to compare with. Table has a day, such as 2026-12-18, and a value in
// each line, separated by a comma, a semicolon, a tab or spaces. Days can be in any order, and the
// later line counts for a day that is there twice. "name", "table"
type Index struct{ Name, Table string }

// IndexPreview is what was read of an index. Unread are the lines with neither a day and a value above
// zero nor titles.
type IndexPreview struct {
	Days     int
	From, To time.Time
	Unread   int
}

// Import is a table with the holdings of one account.
type Import struct {
	// ID comes from kernel.NewID when the form opens. The ids of new holdings are made from it.
	ID        string
	AccountID string    // "account"
	Day       time.Time // "day", that of the prices, not after today
	// Table is the text of the file, with columns separated by commas, semicolons or tabs. "table"
	Table string
	// Columns say what a column means, by its Index, where the person decided. The others are read by
	// their titles.
	Columns map[int]ColumnUse
	// LeaveOut are the lines to leave out.
	LeaveOut []int
	// GoneIDs are holdings that are not in the file and that the household no longer has. They are
	// deleted as by Remove. The others that are not in the file stay as they are.
	GoneIDs []string
	// NotSplitIDs are holdings with ImportRow.Split of which the person says that the shares were not split.
	// The purchases stay as they are then, and the shares that they do not explain have no day.
	NotSplitIDs []string
	// Stamp is that of the preview the person agreed to. PreviewImport ignores it.
	Stamp kernel.Stamp
}

// ColumnUse is what a column of a table means.
type ColumnUse string

// The meanings. Of a cost it matters whether it is for one share or for all.
const (
	NotUsed         ColumnUse = "unused"
	TickerColumn    ColumnUse = "ticker"
	NameColumn      ColumnUse = "name"
	SharesColumn    ColumnUse = "shares"
	PriceColumn     ColumnUse = "price"
	CostColumn      ColumnUse = "cost"
	CostShareColumn ColumnUse = "costPerShare"
	ClassColumn     ColumnUse = "class"
	IndustryColumn  ColumnUse = "industry"
	RegionColumn    ColumnUse = "region"
	// CurrencyColumn has the currency of a line. Lines in another one than the account are left out.
	CurrencyColumn ColumnUse = "currency"
)

// ColumnUses returns all of them, in the order pages offer them.
func ColumnUses() []ColumnUse {
	return []ColumnUse{NotUsed, TickerColumn, NameColumn, SharesColumn, PriceColumn, CostColumn, CostShareColumn, ClassColumn, IndustryColumn, RegionColumn, CurrencyColumn}
}

// ImportPreview is what an import would do. A row finds its holding in the account by ticker, or by
// name when it has none; case and spaces around the words do not matter. An option is only found by its
// name, and never gets its price from a file: files quote options for one share or for one contract,
// and do not say which.
type ImportPreview struct {
	Columns []Column
	// Unsure means that the person has to say what a column is before there can be any rows.
	Unsure bool
	// New, Changed and Same are in the order of the file. A cell that is empty changes nothing. The
	// price on record with a later day is a change: the file says that it is still right.
	New, Changed, Same []ImportRow
	// Missing are the holdings of the account that are not in the file, by name.
	Missing []ImportRow
	// LeftOut are the lines that cannot be used, and those in Import.LeaveOut.
	LeftOut []SkippedLine
	// Count is how many holdings Import would add, change or delete.
	Count int
	Stamp kernel.Stamp
}

// Column is a column of the table. Sample is the first value in it that is not empty.
type Column struct {
	Index         int
	Title, Sample string
	Use           ColumnUse
	Unsure        bool
}

// ImportRow is a holding in the preview. Before is nil for a new one, After for a missing one.
type ImportRow struct {
	// Line counts from 1 with the titles included. It is 0 for a missing holding. A holding can be on
	// several lines, one for each purchase: Lines are all of them, and what they say is added up.
	Line  int
	Lines []int
	// HoldingID is empty for a new one.
	HoldingID     string
	Name, Ticker  string
	Before, After *Amounts
	// Fewer is how many shares fewer the file has, zero when it does not. Import takes over the number
	// of the file and records no sale.
	Fewer Decimal
	// Split says that the file has another number of shares at the same cost, which is what a split of shares, or
	// putting them together, looks like. Every purchase then keeps its day and its cost and gets its part of the
	// new shares, unless the holding is in Import.NotSplitIDs. The page asks.
	Split bool
}

// Amounts are what a table can say about a holding. Price and Cost are nil when they are not known, and what
// nobody has said about the rest is empty. Whatever an import changes differs between Before and After, so
// that the page can show it.
type Amounts struct {
	Shares           Decimal
	Price            *Price
	Cost             *money.Money
	Name, Ticker     string
	Class            Class
	Industry, Region string
}

// SkipReason says why a line is left out.
type SkipReason string

const (
	// ByChoice is a line in Import.LeaveOut.
	ByChoice SkipReason = "choice"
	// NoShares is a line without a number of shares.
	NoShares SkipReason = "noShares"
	// NoName is a line with neither ticker nor name.
	NoName SkipReason = "noName"
	// NotANumber is a line with a cell that cannot be read as a number, which is in Text. That holds
	// for a comma that could stand for decimals or for thousands.
	NotANumber SkipReason = "number"
	// SumLine is a line that adds up the others.
	SumLine SkipReason = "total"
	// Twice is a holding that was in an earlier line with another price, or a line that fits several
	// holdings of the account.
	Twice SkipReason = "twice"
	// OtherCurrency is a line in another currency than that of the account, or one for a holding that is
	// kept in another one. That currency is in Text.
	OtherCurrency SkipReason = "currency"
)

// SkippedLine is a line that is left out. Name is what it is about, empty when it does not say.
type SkippedLine struct {
	Line       int
	Name, Text string
	Reason     SkipReason
}
