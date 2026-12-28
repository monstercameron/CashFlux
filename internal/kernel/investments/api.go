// SPDX-License-Identifier: MIT

// Package investments holds the business logic of holdings, purchases, sales, gains and fees. api.go
// has what pages can read, forms.go what they send.
package investments

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// API is what pages can read and do. Every member may read all of it. Every command needs
// kernel.EditRecords.
//
// Investment accounts are the ones of kind accountkind.Invested that are not archived. An id that
// belongs to no record is kernel.ErrNotFound, and so is the id of an account of another kind.
//
// CashFlux fetches no prices: every price is one that somebody typed or imported. What an account is
// worth is its balance and never a sum of prices. Only a new balance, a dividend and money paid in
// or taken out change it. A purchase or a sale turns cash of the account into shares or back, so it
// changes no balance and books no transaction.
//
// Amounts of a holding, a purchase or a sale are in the currency of its account, unless SetCurrency said
// otherwise. Older holdings and sales in accounts of another currency than the household's do not say
// what theirs is. They are Unclear until SetCurrency says so: they count in no gain, mix or fee, and
// every command on such a holding but Remove is ProblemUnclear at "currency". Sums over several
// accounts are in the base currency, at the rates of today. Transactions dated after today count in
// none of them. A problem names the field it is about with the name in quotes beside the field.
type API interface {
	// Page returns everything the page shows.
	Page(ctx context.Context, view View) (Page, error)
	// Holding returns one holding. One that was sold out or deleted is kernel.ErrNotFound.
	Holding(ctx context.Context, holdingID string) (Holding, error)
	// Sale returns one sale, also when its holding is gone.
	Sale(ctx context.Context, saleID string) (Sale, error)
	// Prices returns the prices of everything held, to go through with the broker at hand.
	Prices(ctx context.Context) (Prices, error)
	// Form returns what the form for a holding offers and shows. An empty id is a new holding.
	Form(ctx context.Context, holdingID string) (Form, error)

	// Add creates a holding.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Edit replaces the details of a holding, its shares and what was paid. Purchases with a day keep
	// theirs, so the difference goes to the shares without one. Fewer shares, or less money, than
	// those purchases have is ProblemPurchases at "shares" or "paid".
	//
	// With another account it moves what is still held there as it is, leaving past sales and dividends
	// in the old account, and keeps its id. No balance changes and nothing is booked. The two accounts
	// need the same currency, else it is ProblemOtherAccount at "account". A holding of the same security
	// that is there already stays beside it.
	Edit(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// PreviewMove says what Edit would do with that other account. It refuses what Edit refuses
	// about it, and the account the holding is in already.
	PreviewMove(ctx context.Context, holdingID, accountID string) (Move, error)
	// Remove deletes a holding with its purchases, for one that was entered by mistake. Its sales and
	// the transactions of its dividends stay. A sale of it can no longer be taken back.
	Remove(ctx context.Context, holdingID string) (kernel.Receipt, error)

	// SetPrices records what securities cost on a day, for every holding of each. It is all or
	// nothing. A day after today is ProblemFuture at "day", a price below zero ProblemNegative at
	// "price", and a day before that of the price on record ProblemOlder at "day" with that day.
	SetPrices(ctx context.Context, day time.Time, prices ...NewPrice) (kernel.Receipt, error)
	// ConfirmPrices records that prices are still right on a day. The same days are refused as in
	// SetPrices. A security without a price is ProblemNoPrice.
	ConfirmPrices(ctx context.Context, day time.Time, securityIDs ...string) (kernel.Receipt, error)

	// PreviewBuy says what Buy would leave, or EditPurchase for a purchase that exists. It refuses
	// what they refuse.
	PreviewBuy(ctx context.Context, purchase Purchase) (Outcome, error)
	// Buy adds a purchase to a holding: its shares and what they cost.
	Buy(ctx context.Context, purchase Purchase) (kernel.Receipt, error)
	// EditPurchase replaces a purchase, and changes the holding by the difference.
	EditPurchase(ctx context.Context, edit PurchaseEdit) (kernel.Receipt, error)
	// RemovePurchase takes a purchase off a holding, with its shares and what they cost. The last
	// shares of a holding cannot go this way: that is ProblemLast.
	RemovePurchase(ctx context.Context, holdingID, purchaseID string) (kernel.Receipt, error)

	// PreviewSell says what Sell would do. It refuses what Sell refuses, but not an old Stamp.
	PreviewSell(ctx context.Context, order Order) (Outcome, error)
	// Sell records a sale. Shares without a day of purchase count as the oldest. Only shares bought
	// on or before the day can be sold: more than those is ProblemTooMany at "shares", with how many
	// there were. A holding of which nothing is left leaves the lists, its sales stay.
	Sell(ctx context.Context, order Order) (kernel.Receipt, error)
	// TakeBack deletes a sale and gives the shares and their cost back to the purchases they came
	// from. A holding that was sold out is there again as it was. A sale that Sale.CanTakeBack denies
	// is ProblemKeeps.
	TakeBack(ctx context.Context, saleID string) (kernel.Receipt, error)

	// RecordIncome books a dividend: an income transaction in the account of a holding, linked to it.
	// A dividend needs an income category; without one it is refused with ProblemCategory at "category".
	RecordIncome(ctx context.Context, income Income) (kernel.Receipt, error)

	// PreviewImport reads a table from a broker and says what Import would do. It never guesses: a
	// column it cannot place, or that could be a total as well as an amount per share, is Unsure.
	PreviewImport(ctx context.Context, file Import) (ImportPreview, error)
	// Import does what the preview with that Stamp said, in one step. When it would do anything else
	// by now it is kernel.ErrConflict, and with an Unsure column ProblemColumns at "columns".
	Import(ctx context.Context, file Import) (kernel.Receipt, error)

	// SetCurrency says what the amounts of the Unclear holdings and sales of an account are, with one of its
	// Readings. It accepts every currency, and changes nothing at all when none is unclear. A currency CashFlux
	// does not know is ProblemUnknown at "currency". An answer without Then that could mean two amounts is
	// ProblemThen at "then".
	SetCurrency(ctx context.Context, accountID string, answer Answer) (kernel.Receipt, error)

	// SetTargets saves how much of each class the household wants. Together they must be 100%, else
	// ProblemTargets at "targets" with the sum. None at all, or only empty
	// ones, removes the targets.
	SetTargets(ctx context.Context, targets []Target) (kernel.Receipt, error)

	// ReadIndex reads the days and values of an index and says how much of it was understood.
	ReadIndex(ctx context.Context, index Index) (IndexPreview, error)
	// SetIndex saves the index to compare with, in place of the one before. It belongs to the
	// household. Fewer than two days that can be read is ProblemIndex at "table".
	SetIndex(ctx context.Context, index Index) (kernel.Receipt, error)
	// RemoveIndex deletes it.
	RemoveIndex(ctx context.Context) (kernel.Receipt, error)
}

// The problems commands and queries report. What follows the code is its argument.
const (
	ProblemView           = "investments.problem.view"      // two filters, or Months that are not one of Windows
	ProblemBalance        = "investments.problem.balance"   // the name of an account whose balance cannot be worked out
	ProblemMissing        = "investments.problem.missing"   // a field that has to be filled in
	ProblemName           = "investments.problem.name"      // neither a name nor a ticker
	ProblemNegative       = "investments.problem.negative"  // an amount below zero
	ProblemPositive       = "investments.problem.positive"  // zero or less where there must be something
	ProblemRange          = "investments.problem.range"     // too large, or outside what the field allows
	ProblemCurrency       = "investments.problem.currency"  // the currency of the account, when it is another one
	ProblemCategory       = "investments.problem.category"  // a dividend without an income category that exists
	ProblemFuture         = "investments.problem.future"    // a day after today
	ProblemOlder          = "investments.problem.older"     // the day of the price on record
	ProblemPurchases      = "investments.problem.purchases" // the Decimal or money.Money the purchases have
	ProblemNoPrice        = "investments.problem.noPrice"   // the name of a security that has none
	ProblemLast           = "investments.problem.lastShares"
	ProblemTooMany        = "investments.problem.tooMany" // the Decimal that could be sold
	ProblemKeeps          = "investments.problem.keeps"
	ProblemColumns        = "investments.problem.columns"
	ProblemTargets        = "investments.problem.targets" // the Decimal they add up to, in percent
	ProblemIndex          = "investments.problem.index"
	ProblemIndexDuplicate = "investments.problem.indexDuplicate"
	ProblemUnclear        = "investments.problem.unclear" // nobody has said in which currency the amounts are
	ProblemWrong          = "investments.problem.wrong"   // the name of a holding whose numbers cannot be right
	ProblemUnknown        = "investments.problem.unknownCurrency"
	// NoticeSplit says that more shares at the same cost were taken for a split of shares: every purchase kept
	// its day and its cost, and got its part of the new shares.
	NoticeSplit = "investments.notice.split"

	// ProblemThen is an answer that could mean two amounts: Answer.Then says which.
	ProblemThen         = "investments.problem.then"
	ProblemOtherAccount = "investments.problem.otherAccount"
	ProblemTable        = "investments.problem.table" // there is no table, or it is longer than 20,000 lines
)

// Decimal is an exact number in hundred-millionths: 1.5 is 150000000. It counts shares, which come in
// fractions, and it is the scale of a Price and of a yearly fee in percent.
type Decimal int64

// DecimalPlaces is how many decimals a Decimal has.
const DecimalPlaces = 8

// String writes d with a point and no more decimals than it needs, such as "1.5".
func (d Decimal) String() string { return quantity.Decimal(d).String() }

// Unit is what a holding is counted in.
type Unit string

// The units. NoUnit is for bonds, cash and everything nobody has said the type of.
const (
	SharesUnit    Unit = "shares"
	CoinsUnit     Unit = "coins"
	ContractsUnit Unit = "contracts"
	NoUnit        Unit = ""
)

// Price is what one share costs, in hundred-millionths of the main unit of a currency, so it can be
// finer than a cent. A price of zero is known: the share is worth nothing.
type Price struct {
	Units    Decimal
	Currency string
}

// AllTime is the window that opens with the first record of the accounts shown.
const AllTime = 0

// Windows are the lengths a window can have, in months up to today. They are those of net worth.
func Windows() []int { return []int{1, 6, 12, 24, 60, AllTime} }

// Household is the member id for what belongs to the household and not to one member.
const Household = "none"

// View says what to show. At most one of the ids is set; without one it is everything.
type View struct {
	AccountID string
	// GroupID is one of the household's own groups of accounts.
	GroupID string
	// MemberID shows the accounts of one member, or of the Household.
	MemberID string
	// Months is the length of the window, one of Windows. It opens on the same day of the month, that
	// many months ago, or on the last day of a shorter month.
	Months int
	// Adjustment is the description the app gives a corrected balance in the person's language, as in
	// networth.View. Older corrections can only be told by it.
	Adjustment string
}

// Page is how the accounts of the View are doing at the end of today.
type Page struct {
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Empty means the household has no investment account and no recorded sales. Then only Today and
	// CanEdit are filled in.
	Empty bool
	// Scopes are the filters to offer.
	Scopes Scopes
	// Name is that of the account, group or member in the View. It is empty without a filter and for
	// the Household.
	Name string

	Opening Opening
	// Behind are the accounts whose holdings are worth more than their balance, at most three, the
	// largest gap in the base currency first. An account without an exchange rate comes last.
	Behind []Behind
	// Unclear are the accounts shown with holdings or sales whose currency nobody knows, by name.
	Unclear []Unclear
	// Wrong are the holdings shown whose numbers cannot be right, by name. They count in no total and no share.
	Wrong []Choice

	// From is the day whose end opens the window. It is not before the first record of the accounts
	// shown.
	From time.Time
	// Points is the history, oldest first: one for From, one for the last day of each month between
	// From and today, and one for today. In a window of one month there is one for each day. It is
	// empty when Result is nil.
	Points []Point
	// Result is what happened in the window. It is nil when it cannot be worked out: ResultMissing
	// then names the currencies without a rate, and is empty when the window opens today.
	Result        *Result
	ResultMissing []string
	// Index is the comparison with the household's index. IndexName is the name of that index, empty
	// when there is none. Index is nil without one, without a Result, and when the index has no value
	// on or before From or none after it.
	Index     *Comparison
	IndexName string

	// Total is the balances of the accounts that count.
	Total kernel.Total
	// Accounts are the ones that count, largest balance first, then the ones that do not.
	Accounts []Account
	// ByGain are all holdings of the accounts that count, from the largest gain in the base currency
	// to the largest loss. Those whose gain or rate is unknown follow, by name.
	ByGain []Row

	Mix  Mix
	Fees Fees
	// Sales are all sales in the accounts of the view, including archived accounts and accounts that do
	// not count (unless a single account is chosen), by calendar year, the latest first.
	Sales []SaleYear
}

// Scopes are the filters that make sense for this household. A list with nothing to choose from is
// empty.
type Scopes struct {
	// Members are all members once one of them owns an investment account, also those without one, with the Household as an entry without a name.
	// It is empty when there are fewer than two entries.
	Members []Choice
	// Groups are the household's groups with an investment account in them, in their own order.
	Groups []Choice
	// Accounts are all investment accounts by name. It is empty when there is only one.
	Accounts []Choice
}

// Choice is a record to choose.
type Choice struct{ ID, Name string }

// Way says what the opening is about.
type Way string

const (
	// Up is a gain since the shares were bought.
	Up Way = "up"
	// Down is a loss.
	Down Way = "down"
	// Same is neither.
	Same Way = "same"
	// NoCost means there are holdings, and for none both cost and price are known.
	NoCost Way = "noCost"
	// NoHoldings means that nothing has been entered but balances.
	NoHoldings Way = "noHoldings"
	// NoRates means that no account that counts has an exchange rate.
	NoRates Way = "noRates"
	// NoneOwned means that the member of the view owns no investment account and no part of one.
	NoneOwned Way = "noneOwned"
	// NoneCounted means that every account shown is left out of the household's totals by choice.
	NoneCounted Way = "noneCounted"
)

// Opening is the first thing to say. Way is the last constant above that fits.
type Opening struct {
	Way Way
	// Worth is the balances of the accounts that count. Without a filter it is the same figure as
	// Investments on the pages of accounts and net worth.
	Worth kernel.Total
	// Gain is what the holdings of accounts that count are worth less what they cost, over all with
	// both a cost and a price. It is never negative: Way says which way it went. Its Missing are the
	// currencies left out.
	Gain kernel.Total
	// Unknown is how many of those holdings are not in Gain because cost or price is missing, or
	// because it is an option that has expired.
	Unknown int
	// LastYear is Result.Earned for a window of 12 months. It is only there with NoHoldings, and nil
	// when it cannot be worked out. Months is how many calendar months it covers, 1 to 12: fewer when
	// the first record is later.
	LastYear *money.Money
	Months   int
	// Prices is how many securities are held in the accounts shown, and OldPrices how many of them
	// have no price or one that is Old.
	Prices, OldPrices int
	// OldBalances is how many of the accounts shown have a balance that needs confirming, by the same
	// rule as on the page of accounts.
	OldBalances int
}

// WholePercent is 100% as the Percent of a Target is counted, in hundredths of a percent. No target is above it.
const WholePercent = 10_000

// Against reports that a result of another time went the other way than the gain at the top, which counts from the
// day each holding was bought. Next to each other the two look wrong until somebody says so. An answer that leaves a
// currency out is compared with nothing.
func (o Opening) Against(earned money.Money) bool {
	return len(o.Worth.Missing) == 0 && (o.Way == Up && earned.IsNegative() || o.Way == Down && earned.IsPositive())
}

// Behind is an account whose holdings are worth more than its balance.
type Behind struct {
	AccountID, Account string
	Balance, Holdings  money.Money
}

// Account is an investment account with what it holds.
type Account struct {
	ID, Name string
	// Counted is false for an account that is left out of net worth by choice. It is part of no total
	// and no share.
	Counted bool
	// Balance is in the account's own currency. InBase is nil without an exchange rate, and when the
	// currency is the base currency.
	Balance money.Money
	InBase  *money.Money
	// Cash is the balance less what the holdings are worth: money that waits, and holdings without a
	// price, a currency or a rate. It is nil when the holdings are worth more than the balance.
	// CashMissing names currencies of holdings without an exchange rate, and CashNoValue counts
	// holdings with no known value included in Cash.
	Cash        *money.Money
	CashMissing []string
	CashNoValue int
	// Rows are the holdings, the largest value first, those without a price last and by name.
	Rows []Row
}

// Row is a holding in a list.
type Row struct {
	ID, Name, Ticker   string
	AccountID, Account string
	// Currency is the currency of the holding's amounts, empty when Unclear.
	Currency string
	Shares   Decimal
	// Unit is what Shares counts. Price is for one of them, so for an option it is that of a contract.
	Unit Unit
	// Expires is the last day of an option, zero when nobody has said it. Expired is true from the day
	// after. Price, Value and Gain are nil then: what became of it only a person can say.
	Expires time.Time
	Expired bool
	// Unclear says that nobody knows in which currency its amounts are. All of them are nil then.
	Unclear bool
	// Wrong says that its numbers cannot be right, such as shares or a price below zero in a file that somebody
	// changed. Shares is zero then and means nothing, the amounts are nil, and it can only be removed.
	Wrong bool
	// Price is nil when nobody has entered one. Priced is its day, zero when that is not known. Old is
	// true for a price of more than 30 days ago, or of an unknown day.
	Price  *Price
	Priced time.Time
	Old    bool
	// Value is shares times price, rounded once. Cost is what was paid, nil when nobody has said, and
	// zero when it was free. Gain is Value less Cost, nil unless both are known.
	Value, Cost, Gain *money.Money
	// Percent is Gain as a percentage of Cost, rounded, without a sign. It is nil without a gain and
	// when the cost is zero.
	Percent *int64
}

// Holding is everything about one holding.
type Holding struct {
	Row
	Details Details
	Today   time.Time
	CanEdit bool
	// Each is Cost for one share, nil without a cost. It is rounded to the smallest unit of the
	// currency, and has more places when it is below one main unit.
	Each *Price
	// Purchases are those with a day, latest first.
	Purchases []Bought
	// Undated are the shares that no purchase explains, and UndatedCost what they cost, nil when that
	// is not known. Nobody has said when they were bought.
	Undated     Decimal
	UndatedCost *money.Money
	// Explained is how many shares the purchases add up to when that is more than Shares, which
	// contradicts them. It is nil otherwise.
	Explained *Decimal
	// Paid is what the holding paid out.
	Paid Payouts
	// Sales are the sales of this holding, latest first.
	Sales []Sold
	Stamp kernel.Stamp
}

// Bought is a purchase as it stands: without the shares that were sold since.
type Bought struct {
	Purchase
	// CostUnknown says that nobody has said what it cost. Paid is zero then and means nothing.
	CostUnknown bool
	// Long says that the shares are held for more than a year: today is after the same day of the next
	// year. From the last day of February it is Mar 1 or later.
	Long  bool
	Stamp kernel.Stamp
}

// Payouts is what a holding paid out.
type Payouts struct {
	// Year is the income of the last 12 months, today included, in the currency of the account. What was
	// paid into accounts of another currency is not in it.
	Year money.Money
	// Tenths is Year in tenths of a percent of what the shares cost that are held now. It is nil when
	// the cost is not known, zero or in another currency, and when shares were bought or sold in those
	// 12 months, because then the two do not belong together.
	Tenths *int64
	// Rows are the latest ten, latest first.
	Rows []Payout
	// LastCategoryID is the income category of the latest dividend of this holding that still exists,
	// empty when there is none.
	LastCategoryID string
	// Categories are the household's income categories, by name.
	Categories []Choice
}

// Payout is one payment and its transaction.
type Payout struct {
	TransactionID string
	Day           time.Time
	Amount        money.Money
}

// Sold is a sale in a list.
type Sold struct {
	ID, HoldingID, Name string
	AccountID, Account  string
	Day                 time.Time
	Shares              Decimal
	// Unit is what Shares counts.
	Unit Unit
	// Unclear says that nobody knows in which currency its amounts are. Received is zero then and means
	// nothing.
	Unclear bool
	// Wrong says that the stored number of shares cannot be right. Shares is zero then and means nothing.
	Wrong    bool
	Received money.Money
	// Gain is what was received less what the shares cost, negative for a loss, and nil when the cost
	// is not known.
	Gain *money.Money
}

// SaleYear is the sales of a calendar year, latest first. Gain is the sum of those that are known,
// and Unknown counts the others.
type SaleYear struct {
	Year    int
	Gain    kernel.Total
	Unknown int
	Rows    []Sold
}

// Sale is one sale with where its shares came from.
type Sale struct {
	Sold
	Today   time.Time
	CanEdit bool
	Parts   Parts
	// Used are the purchases the shares came from, in the order they were used. It is empty for a sale
	// from before CashFlux kept them. Their shares, amounts and gains add up to the sale's.
	Used []Used
	// CanTakeBack is false when Used is empty, when a later sale used shares of the same purchases,
	// when one of those was changed since, and when the holding was deleted.
	CanTakeBack bool
}

// Parts are the gain of a sale by how long the shares were held. They add up to the gain. All are nil
// when the cost is not known, and a part without shares is nil.
type Parts struct {
	// Long is for shares held for more than a year on the day of the sale, Short for the others, and
	// Undated for shares nobody has given a day of purchase for.
	Long, Short, Undated *money.Money
}

// Used is a part of a purchase that was sold.
type Used struct {
	// Bought is zero for shares without a day.
	Bought   time.Time
	Long     bool
	Shares   Decimal
	Received money.Money
	Gain     *money.Money
}

// Mix says what the accounts that count are invested in.
type Mix struct {
	// By are the splits that say something: SplitClass when there is a holding with a value, the
	// others once a holding has a word for them.
	By []Split
	// Targets are what the household wants, one for each of Classes, in that order. HasTargets is
	// false when it has said nothing.
	Targets    []Target
	HasTargets bool
}

// SplitKind is a way to divide the investments.
type SplitKind string

// The ways to divide them.
const (
	SplitClass    SplitKind = "class"
	SplitIndustry SplitKind = "industry"
	SplitRegion   SplitKind = "region"
)

// OptionsPart is the Part.ID of the options in SplitClass, whatever they are on. It is none of Classes,
// so it has no target and a holding cannot be put into it.
const OptionsPart = "options"

// Split is one division, largest part first and what is not invested last. Its percentages add up to
// 100, and so do its parts to the balances that count. An account whose holdings are worth more than
// its balance counts with its holdings instead.
type Split struct {
	Kind  SplitKind
	Parts []Part
}

// PartKind says what a part stands for.
type PartKind string

const (
	// Named is the class or the word in Part.ID. Words that differ only in case or in spaces around
	// them are one part, written as in the largest holding.
	Named PartKind = "named"
	// Unnamed are the holdings nobody has sorted.
	Unnamed PartKind = "unnamed"
	// Uninvested is Account.Cash of all accounts, and the only part no holding belongs to.
	Uninvested PartKind = "uninvested"
)

// Part is a part of a division.
type Part struct {
	Kind    PartKind
	ID      string
	Value   kernel.Total
	Percent int64
	// Off is how far the part is above its target in percentage points, negative below it, and Move
	// the amount that would have to go out, negative for in. Both are nil in a split without targets
	// and for a part that is not Named or has no target.
	Off  *int64
	Move *money.Money
}

// Fees is what the funds take each year without sending a bill, in the accounts that count.
type Fees struct {
	// Yearly is value times fee over all holdings that have both, rounded once for each.
	Yearly kernel.Total
	// Rows are those holdings, the dearest first.
	Rows []Fee
	// Missing are the holdings without a fee entered, the largest value first and the ones without a value
	// last. Only their HoldingID and Name are filled in. A fee of zero is entered.
	Missing []Fee
	// Unknown is how many those are.
	Unknown int
	// Unpriced are the holdings with a fee and without a price, by name. What they take is not known and is not in
	// Yearly.
	Unpriced []Fee
}

// Fee is what one holding costs in a year.
type Fee struct {
	HoldingID, Name string
	// Percent is the fee in percent, so 0.03% is 3000000.
	Percent Decimal
	// Yearly is empty in Fees.Unpriced.
	Yearly money.Money
}
