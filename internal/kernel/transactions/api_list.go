// SPDX-License-Identifier: MIT

package transactions

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Page is what the page of transactions shows.
type Page struct {
	// Today is the household's day, From and To the first and last day of the view; zero when open.
	Today    time.Time
	From, To time.Time
	Currency string
	// CanEdit says whether the member may change anything. Members is set when there are two or
	// more, so that a page only then says whom a transaction is for.
	CanEdit bool
	Members bool
	// Empty means that the household has no transaction at all.
	Empty    bool
	Answer   Answer
	Concerns []Concern
	// Sorted is how many payments have the state Sorted, for all days and the same account and member. It is 0 during a
	// search and in a view of just these.
	Sorted int
	// About is the one account, budget, bill or event the view is about, or nil.
	About  *About
	Groups []Group
	// IDs are all matches in the order of the list, also those that were not returned.
	IDs []string
	// Count is how many match, a transfer once. Skipped is how many of them come before those that were
	// returned, and Left how many were not returned after them.
	Count, Skipped, Left int
	// Elsewhere is how many match a search on other days than those of the view; 0 without a search.
	Elsewhere int
	// Balances says that each row has the balance after it: one account, no other filter, by day.
	// DebtBalances says that those balances belong to a liability account (owed when zero or below).
	Balances     bool
	DebtBalances bool
	Choices      Choices
	Views        []SavedView
	// ActiveViewID is the saved view with exactly these filters, order and time, or empty.
	ActiveViewID string
}

// AboutKind is what a view can be about.
type AboutKind string

// The kinds.
const (
	AboutAccount AboutKind = "account"
	AboutBudget  AboutKind = "budget"
	AboutBill    AboutKind = "bill"
	AboutEvent   AboutKind = "event"
)

// About names the record a view is about.
type About struct {
	Kind AboutKind
	ID   string
	Name string
}

// Case is which sentence says what the transactions come to.
type Case string

// The cases. The kernel picks one; a page does not compare amounts to choose its words.
const (
	// NothingListed has no answer: nothing matches.
	NothingListed Case = "nothing"
	// Without a filter, over the days of the view.
	SpentAndIn Case = "both"
	OnlySpent  Case = "out"
	OnlyIn     Case = "in"
	// OnlyInKnown means money came in and spending is unknown for want of an exchange rate.
	OnlyInKnown Case = "in-only"
	// InAndBack means money came in and more came back for purchases than was spent.
	InAndBack Case = "in-back"
	// CameBack means that more came back for purchases than was spent, and nothing else came in.
	CameBack Case = "back"
	// CameBackKnown means that money came back and spending is unknown for want of an exchange rate.
	CameBackKnown Case = "back-only"
	// OnlyMoved means that there were transfers and nothing else that counts.
	OnlyMoved Case = "moved"
	// Uncounted means that transactions are listed but none counts.
	Uncounted Case = "uncounted"
	// OneAccount is one account and no other filter: Balance, In and Out.
	OneAccount Case = "account"
	// OneBudget and OneEvent are one of them and no other filter but the time.
	OneBudget Case = "budget"
	OneEvent  Case = "event"
	// Found is any other filter or a search. Found.. says what came of it.
	Found          Case = "found"
	FoundBoth      Case = "found-both"
	FoundSpent     Case = "found-out"
	FoundIn        Case = "found-in"
	FoundInBack    Case = "found-in-back"
	FoundBack      Case = "found-back"
	FoundBackKnown Case = "found-back-only"
)

// Span says how to name the days of an answer.
type Span string

// The spans.
const (
	// SoFar is the current calendar month, OneMonth any other.
	SoFar    Span = "now"
	OneMonth Span = "month"
	// Between is From to To, a year included.
	Between Span = "range"
	Always  Span = "all"
)

// Answer is what all matches come to, also those that were not returned.
type Answer struct {
	Case     Case
	Span     Span
	From, To time.Time
	Count    int
	// Spent is what was spent less the money that came back for it, In what came in, Moved what was
	// moved between own accounts, each transfer once, and Back by how much more came back than was
	// spent. None is negative, but for a budget. Transfers count in Moved alone.
	//
	// For OneAccount, In and Out are everything that entered and left the account, transfers and
	// what is left out of reports included and balance corrections not, in the account's currency.
	//
	// For OneBudget, Spent is the sum of matching payments and Aside is the part paid from what had
	// been set aside for smoothed bills (Budgets shows Spent minus Aside). For OneEvent, Spent is the
	// figure that Events gives for the same days. Spent is negative for a budget when more came back
	// than was spent.
	Spent, In, Out, Moved, Back kernel.Total
	// Net is In minus Spent (or In plus Back when refunds exceeded spending) when In and either
	// Spent or Back are non-zero and neither has missing exchange rates; nil otherwise. Positive
	// means more came in than went out; negative means more went out.
	Net *money.Money
	// Aside is the part of a budget's Spent that was paid from money set aside for bills spread over
	// months; nil when none applies.
	Aside *money.Money
	// Balance is what the account holds today, for OneAccount, or nil when it cannot be worked out.
	// It is never negative: Owed says it is owed on a debt (including zero), Favor says more was paid
	// than owed, Overdrawn says a non-debt account is below zero, and Worth says a property is valued.
	Balance   *money.Money
	Owed      bool
	Favor     bool
	Overdrawn bool
	Worth     bool
	// Also is the one more thing worth saying, the first that applies in the order of its kinds.
	// AlsoCount goes with AlsoLeftOut and AlsoLater, Missing with AlsoNoRate.
	Also      Also
	AlsoCount int
	// Uncounted is how many entries did not count as spending, income, or moved (left out of
	// reports, balance corrections, or dated after today). LeftOut and Later break out the
	// left-out and future-dated entries (an entry that is both counts in Later; LeftOut is 0 for
	// OneAccount, where left-out entries are in In and Out).
	Uncounted int
	LeftOut   int
	Later     int
	Missing   []string
}

// Also is something to add to an answer.
type Also string

// The kinds, in the order they are picked.
const (
	AlsoNothing Also = ""
	// AlsoNoRate means that amounts in the Missing currencies are not in the answer.
	AlsoNoRate Also = "rate"
	// AlsoParts means that only parts of some split transactions count.
	AlsoParts Also = "parts"
	// AlsoLeftOut and AlsoLater count what is listed and not in the answer.
	AlsoLeftOut Also = "left"
	AlsoLater   Also = "later"
)

// ConcernKind is something that needs a decision.
type ConcernKind string

// The kinds, in the order they are returned.
const (
	// ConcernLimit means that the spending of a saved view passed the limit that was set for it: View
	// has it, with its limit, and Spent is what was spent on its days. It comes once for each.
	ConcernLimit ConcernKind = "limit"
	// ConcernWaiting counts the transactions of Review for all days and the same account and member.
	ConcernWaiting ConcernKind = "waiting"
	// ConcernTwice counts the groups that were probably entered more than once, for all days: those of
	// duplicates.Page.Likely.
	ConcernTwice ConcernKind = "twice"
	// ConcernNoRate counts the listed transactions that have no exchange rate.
	ConcernNoRate ConcernKind = "rate"
	// ConcernUncompared counts transactions hidden by a Min or Max amount filter because they have
	// no exchange rate to compare against the household's currency.
	ConcernUncompared ConcernKind = "uncompared"
)

// Concern is one such thing. There are none during a search.
type Concern struct {
	Kind  ConcernKind
	Count int
	// Tiers says for ConcernWaiting why, in the order of the tiers of Review and without empty ones.
	// They add up to Count.
	Tiers   []TierCount
	Missing []string
	View    SavedView
	Spent   kernel.Total
}

// Group is a part of the list.
type Group struct {
	// ID is the day as 2026-12-22, or the id of the category or account, the name of the shop, or
	// None, GroupTransfers or GroupCorrections. GroupLater holds what is dated after today and comes
	// first; ByAmount and a table have GroupAll.
	ID string
	// Name is empty for a day, for None and for the groups below.
	Name string
	Day  time.Time
	// Count is how many transactions the group has, Left how many of them were not returned.
	// OpenCount is how many transactions opening the group's filter matches when Left > 0.
	Count, Left, OpenCount int
	// Total is what the group comes to, negative when more was spent. Transfers and everything else
	// that does not count are not in it.
	Total kernel.Total
	Rows  []Row
}

// The groups that are not about a record.
const (
	GroupLater = "later"
	GroupAll   = "all"
	// GroupTransfers and GroupCorrections are what needs no category and names no shop, in a list by
	// category or by shop. No shop can be called that.
	GroupTransfers   = "#transfers"
	GroupCorrections = "#corrections"
)

// Mark is what a row says about itself, the first that applies in this order.
type Mark string

// The marks.
const (
	NoMark Mark = ""
	// MarkLater is dated after today, MarkPart is one or more parts of Row.Of.
	MarkLater Mark = "later"
	MarkPart  Mark = "part"
	// MarkUneven is a split whose parts do not add up to it, by Row.Loose or Row.Excess.
	MarkUneven Mark = "uneven"
	// MarkBack means that Row.Back came back for this purchase, that this is money back for one,
	// or that this incoming entry is marked as money back without a linked purchase.
	MarkBack Mark = "back"
	// MarkTwice was probably entered more than once, and nobody said that it was not.
	MarkTwice    Mark = "twice"
	MarkUnpaired Mark = "unpaired"
	// MarkHigh is Row.Times what this payee usually costs, a whole number of 2 or more.
	MarkHigh    Mark = "high"
	MarkLeftOut Mark = "left"
	// MarkFound says that the search matched in the note, Row.Matched.
	MarkFound Mark = "found"
)

// Row is a transaction in a list. A transfer is one row, the side the money left, unless the view is
// about one account; then it is the side of that account.
type Row struct {
	Ref
	// Payee is who was paid or paid, as the household names it; empty when nobody is named. For a
	// transfer it is empty, and Other is the account on the other side.
	Payee string
	Day   time.Time
	// Amount is as booked, in the account's currency, or what the matching parts of a split come to;
	// Of is then the whole transaction. Rows of one currency and nothing that came back add up to
	// the answer. A transfer has no sign unless the view is about one account.
	Amount money.Money
	Of     *money.Money
	// Back is how much came back for this purchase, or how much of this money back belongs to a
	// purchase. It counts there and not here. Above zero.
	Back *money.Money
	// MoneyBack says that this incoming entry is marked as money back without a linked purchase,
	// so it lowers spending on its own day instead of counting as income.
	MoneyBack bool
	Flow      Flow
	// CategoryID and Category are empty without one and for a split; Parts then counts its lines.
	CategoryID, Category string
	// CategoryIcon is the name of the glyph for Category.
	CategoryIcon string
	Parts        int
	// Loose is what of a split is in none of its parts, and Excess by how much the parts are more than
	// the whole. At most one is set, above zero, and both are nil when the parts add up.
	Loose, Excess      *money.Money
	AccountID, Account string
	Other              string
	// Arrives says that money came into Account from Other on this side of a transfer, regardless
	// of how Amount is signed. It is false for payments and corrections.
	Arrives bool
	// Members are the names of the people it is for; empty is everyone. ForOthers says that they are
	// named and are not simply the ones the account belongs to, so that a list has to say it.
	// ForHousehold says that the household itself (domain.GroupOwnerID) shares ownership, for example
	// after a co-owner left. Money that only moves is for nobody.
	Members      []string
	ForOthers    bool
	ForHousehold bool
	Mark         Mark
	Times        int
	Matched      string
	Cleared      bool
	LeftOut      bool
	// NoCategory says that it is a payment that should have a category and has none, or that a part of a
	// split one has none.
	NoCategory bool
	// ByItself says that the app filed it, when it arrived in a file or a picture or with FileOld, and that
	// nobody has confirmed or changed the category since.
	ByItself bool
	// Waiting says that Review has it. Suggested is the category it would get, or nil.
	Waiting   bool
	Suggested *Suggestion
	// CanCategorize reports that Categorize accepts this row (neither a transfer nor a correction).
	CanCategorize bool
	// CanAccept reports that Accept accepts this row: an app-filed payment, or a waiting row whose
	// category is set or that may be a transfer.
	CanAccept bool
	// CanUnfile reports that Unfile accepts this row (same as ByItself).
	CanUnfile bool
	// CanEndTransfer reports that EndTransfer turns this row back into a payment.
	CanEndTransfer bool
	// CanTransfer reports that MakeTransfer and Counterparts accept this row.
	CanTransfer bool
	// CanMakeTemplate reports that SaveTemplate accepts this row.
	CanMakeTemplate bool
	// Balance is what the account held after it, with Page.Balances; nil when it is not known.
	Balance *money.Money
}

// Why says where a suggestion comes from.
type Why string

// The reasons.
const (
	// WhyBefore means that Count transactions of this payee are filed there.
	WhyBefore Why = "before"
	// WhyRule means that the rule for Text says so.
	WhyRule Why = "rule"
	// WhyKnown means that the payee is on the app's own list of shops.
	WhyKnown Why = "known"
	// WhySmart means that the service for categories is sure of it, see AskSmart.
	WhySmart Why = "smart"
)

// Suggestion is a category for a transaction.
type Suggestion struct {
	CategoryID, Category string
	Why                  Why
	Count                int
	Text                 string
	// Sure is set for a rule of the household, and when somebody filed three or more transactions of
	// the payee there and none is anywhere else.
	Sure bool
}

// Choices are what the filters offer: only what transactions of the household use, by name.
// Categories are in the order of their tree.
type Choices struct {
	Accounts, Banks, Categories, Members, Budgets, Bills, Events []Choice

	Kinds   []AccountKind
	Tags    []string
	Sources []Source
	// Uneven says that there is a split whose parts do not add up, so that the state is worth offering.
	Uneven bool
}

// AccountKind is a kind of account, such as checking.
type AccountKind = domain.AccountType

// Source is where a transaction came from. It is empty when nobody noted it.
type Source = domain.TxnSource

// The sources: entered by hand, read from a file, read from a picture, made by something that
// repeats, and entered by the assistant.
const (
	SourceManual    = domain.TxnSourceManual
	SourceImported  = domain.TxnSourceImported
	SourceScanned   = domain.TxnSourceScanned
	SourceRecurring = domain.TxnSourceRecurring
	SourceAssistant = domain.TxnSourceAssistant
)

// SavedView is a view with a name. A saved ThisMonth is the month in which it is used. From and To
// of its time are filled in.
type SavedView struct {
	ID, Name string
	View     View
	// Limit is the amount from which its owner wanted to be told, above zero in the household's
	// currency, or nil.
	Limit *money.Money
}

// SavedAnswer is a saved view and what it comes to. When it was asked for one member, that member is in
// the View, so that a link to it leads to the same answer. Limit is nil then, because it was set for
// the view as it was saved.
type SavedAnswer struct {
	SavedView
	Answer Answer
}

// Review is what needs a decision: transactions up to today that have no category or were marked for
// a second look, payments that may be transfers, splits that do not add up, and transfers without
// their other side. Not in it are those that were looked at or put off, transfers that are complete,
// and balance corrections.
type Review struct {
	CanEdit bool
	// Count is how many transactions there are and Ready how many of them have a suggestion.
	Count, Ready int
	// FirstID is where to start going through them one at a time, in the order of the tiers.
	FirstID string
	// Tiers holds every waiting shop grouped by tier, unpaged, in the order of the tiers.
	Tiers []Tier
	// Rows is the flat, sorted and paged list of waiting shops, ordered by View.Sort and View.Down.
	// SortUsual keeps the tier order.
	Rows []ReviewRow
	// ShopCount is how many shops match across all pages; Skipped is how many come before Rows.
	ShopCount, Skipped int
	// Sure holds the filing choices for every TierSure merchant so the page can file them all at
	// once, and SureCount is the total number of transactions across Sure.
	Sure      []Categorized
	SureCount int
	// SeveralPayments says that at least one waiting shop has more than one transaction.
	SeveralPayments bool
	// Members says that at least one waiting shop names people other than its account's owners.
	Members bool
	Choices Choices
	// NoCategories says that the household has no category at all, so nothing can be filed yet.
	NoCategories bool
}

// ReviewRow is one waiting shop in the flat Review.Rows list.
type ReviewRow struct {
	Merchant
	Tier TierKind
}

// OldFiled is what FileOld did. Filed is how many payments got a category, and Left how many wait for one.
type OldFiled struct {
	Receipt     kernel.Receipt
	Filed, Left int
}

// TierKind is how far the app can help.
type TierKind string

// The tiers, in the order they are returned. An empty one is left out.
const (
	TierSure     TierKind = "sure"
	TierUnsure   TierKind = "unsure"
	TierCheck    TierKind = "check"
	TierOpen     TierKind = "open"
	TierTransfer TierKind = "transfer"
	TierBroken   TierKind = "broken"
)

// TierCount is how many transactions a tier has.
type TierCount struct {
	Kind  TierKind
	Count int
}

// Tier is a part of the review.
type Tier struct {
	Kind  TierKind
	Count int
	// Merchants are sorted by how many transactions they have, then by name.
	Merchants []Merchant
}

// Merchant is one payee with everything of it that waits in a tier. A split that does not add up is one
// of its own.
type Merchant struct {
	// ID is unique within the review.
	ID           string
	Payee        string
	Transactions []Ref
	From, To     time.Time
	// Total is what they come to, negative for money out.
	Total     kernel.Total
	Suggested *Suggestion
	// Category is the current category when waiting rows are already filed, ByItself reports that
	// CashFlux chose it without anyone checking yet, Times is 2 or more when the payment is
	// unusually high for its payee, and CanAccept reports that Accept accepts these waiting rows.
	Category  string
	ByItself  bool
	Times     int
	CanAccept bool
	// Account is where the money of TierTransfer may have gone. The next three say what is
	// wrong in TierBroken: the other side, the sum of the parts, or the category of a part is missing.
	Account    string
	Unpaired   bool
	Unbalanced bool
	Unfiled    bool
	// Loose and Excess are those of Row, for an unbalanced one.
	Loose, Excess *money.Money
	// Accounts are the distinct account names of Transactions, sorted by name.
	Accounts []string
	// Members are the distinct member names when ForOthers is true, sorted by name.
	// ForHousehold says that the household itself (domain.GroupOwnerID) shares ownership.
	Members      []string
	ForOthers    bool
	ForHousehold bool
}

// Calendar is a month by days.
type Calendar struct {
	// Month is its first day. WeekStart is the household's first day of the week. Days and Weeks
	// cover the six drawn weeks starting on the week of Month; days outside the month carry their
	// own payments and each week total adds up all seven of its days.
	Month       time.Time
	WeekStart   time.Weekday
	Days, Weeks []DaySum
	// Chosen are the transactions of View.Days, newest day first.
	Chosen []Row
	// ChosenTotal is the sum of the transactions of View.Days, by the rules of DaySum.
	ChosenTotal kernel.Total
	// ChosenDays holds the sum for each chosen day that has transactions, newest day first.
	ChosenDays []DaySum
}

// DaySum is what a day or a week came to. Transfers are not in it.
type DaySum struct {
	Day   time.Time
	Count int
	// Total is In less Spent plus Back.
	Total kernel.Total
	// Spent is what was spent less what came back of it, and never below zero. In is income.
	// Back is by how much money back exceeded spending on that day or week.
	Spent, In, Back kernel.Total
}

// File is a file to download.
type File struct {
	Name string
	MIME string
	Data []byte
}
