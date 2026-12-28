// SPDX-License-Identifier: MIT

// Package setup holds the business logic of the first-run setup: what CashFlux has to know before it
// can say what a household can spend, and which of it is known.
//
// The setup asks and other areas store: an account is added with accounts.Add, pay and bills with
// recurring.Add, people with the household's own command. This area only keeps the currency, which
// steps somebody passed over, and the categories a new household can start with.
package setup

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// API is what pages can read and do.
type API interface {
	// Page returns the steps and what the forms of the setup offer. Anybody may read it.
	Page(ctx context.Context, view View) (Page, error)
	// IsSample is Page.Sample for whoever needs nothing else of it.
	IsSample(ctx context.Context) (bool, error)
	// SetCurrency saves the household's currency together with the first day of its week, in one
	// commit, and records that somebody has chosen them. Saving what is chosen already changes nothing.
	// What budgets have saved for single weeks moves with the day.
	// It never touches an exchange rate or an amount: with one of them the currency is fixed. It is refused with
	// ProblemCurrency at "currency" for a code that is not in Page.Currencies, with ProblemWeekStart at
	// "weekStart" for another day than the three there are, and with ProblemCurrencyFixed at "currency"
	// when Page.CurrencyFixed is set and the code is not the one saved: then rates and amounts have to be
	// converted, which settings.SetBase does. It needs the right to change the household's settings.
	SetCurrency(ctx context.Context, code string, weekStart WeekStart) (kernel.Receipt, error)
	// Skip passes over a step, so that Page.Next goes on after it. Nothing else is saved. A step that is
	// done or skipped already is left as it is. It is refused with ProblemStep for a step that is not in
	// Page.Steps. It needs the right to edit records.
	Skip(ctx context.Context, step Step) (kernel.Receipt, error)
	// AddCategories adds what somebody picked from Page.Starters, under the names they gave it, in one
	// commit that can be undone. A name that a category has already, wherever that is and without regard
	// to case and spaces, is not added again. Once a category of the set is there, whatever it is called
	// by now, nothing is added, so doing it twice changes nothing.
	// It is refused with ProblemNoCategory when nothing is picked and with ProblemStarter for a Key that
	// is not in the set or is there twice. An empty name is refused with ProblemCategoryName and one that
	// is given twice with ProblemCategoryTwice, both at the Key. It needs the right to edit records.
	AddCategories(ctx context.Context, picked []Starter) (kernel.Receipt, error)
	// StartOwn removes the sample household with everything that was added to it, in one commit that can
	// be undone, and leaves an empty household without a member. The preferences of the device stay.
	// mark is the Mark of Page.Own as the person was told: when something else is theirs by now, it is
	// refused with ProblemOwn, so that nobody loses something they were not told about. The household is
	// large, so the receipt is likely to say OnlyNow: the page says so before. It is refused with
	// ProblemNoSample when Page.Sample is not set. It needs the right to change the household's settings.
	StartOwn(ctx context.Context, mark string) (kernel.Receipt, error)
	// LoadSample puts the sample household into an empty one, in one commit that can be undone. It is
	// refused with ProblemNotEmpty when anything was recorded or anybody has a name, so it never takes
	// the place of what somebody entered. It needs the right to change the household's settings.
	LoadSample(ctx context.Context) (kernel.Receipt, error)
}

// View is what the page knows about the person.
type View struct {
	// Languages are the ones the browser prefers, first choice first, such as "en-US" or "de". Only
	// their region counts, and the first that has one decides. It suggests a currency and a first day
	// of the week while nobody has chosen them.
	Languages []string
}

// Page is everything the setup shows, read at one moment.
type Page struct {
	// Today is the household's day.
	Today time.Time
	// CanEdit is false for a member who may only look. Such a member has no steps.
	CanEdit bool
	// Sample is set while the household is the sample one, whatever was added to it since. Its steps
	// are not to be shown: the records are not the person's own.
	Sample bool
	// Own is what people have made of the sample household. It goes when the sample goes.
	Own Own
	// Steps are those this member may do, in the order to ask them. A member who may not change the
	// settings has no Currency, and one who may not manage members no People.
	Steps []StepState
	// Next is the step to open: the first that is neither done nor skipped. While there is no account
	// it is never later than Accounts, even if that one was skipped, because without an account Home has
	// nothing to say. It is empty when nothing is left.
	Next Step
	// Ahead are the first steps of Home and Help that are still open, in their order. The definition is
	// the one those two use; adding an account is left out, since Steps has it.
	Ahead []FirstStep

	// Currency is the one saved, once somebody has chosen it, here or in the settings, or it is fixed.
	// One that is not the preset of a new household counts as chosen too: older versions left no mark.
	// Before that it is the one of the region, or empty when the languages name no region.
	Currency string
	// CurrencyFixed is set once an amount is recorded anywhere in the household, in any currency, a limit
	// is set or an exchange rate is typed.
	CurrencyFixed bool
	// Currencies are the codes to choose from: Currency first, then the others by code.
	Currencies []string
	// WeekStart is the first day of the week that is saved, or, while neither it nor the currency was
	// chosen, that of the region. Without a region it is Sunday.
	WeekStart WeekStart

	// Kinds are the kinds of account to offer, in the order every picker has, a checking account first.
	Kinds []Kind
	// PayRhythms and BillRhythms are how often money can come in and go out. The first is the usual one:
	// every two weeks for pay, every month for bills. The others go from often to rare.
	PayRhythms  []Rhythm
	BillRhythms []Rhythm
	// PaidInto are the accounts pay can go to, which are those of cash and savings, and PaidFrom the ones
	// a bill can be paid from, which adds the cards. Both are in use: the household's default account
	// first, then checking and debit accounts, then other cash, each by name. Cards come last, also when
	// one is the default account.
	PaidInto []Choice
	PaidFrom []Choice

	// Pay and Bills are the recurring items in use that bring money in and that cost money, also those
	// entered elsewhere, the soonest due first. Paused ones are left out.
	Pay   []Regular
	Bills []Regular
	// Starters are the categories to offer, all of them to be picked at first. There are none once the
	// household has a category, and none for a member who may only look.
	Starters []Starter
	// People are the members, in the order of the household page. The one that every new household
	// starts with is not among them until somebody has given them a name.
	People []Person
	// Unnamed is the id of that member, and empty when there is none. The first name typed is theirs.
	Unnamed string
}

// Own is what people have entered in the sample household and that is still there. What the app did by
// itself does not count, nor does what was undone.
type Own struct {
	// Added is how many records they added, and Changed how many of the sample they changed, those that
	// were changed along with another included.
	Added, Changed int
	// Unknown is set when the history does not go back to the day the sample was loaded. Then there can
	// be more than Added and Changed say, and a page names no number.
	Unknown bool
	// Mark stands for exactly these records. It is empty outside the sample household.
	Mark string
}

// WeekStart is the first day of a week: "sunday", "monday" or "saturday".
type WeekStart = prefs.WeekStart

// Rhythm is how often money comes in or goes out.
type Rhythm = domain.RecurringCadence

// Step is one question of the setup.
type Step string

// The steps, in the order they are asked. Bills come before pay, because they change what can be spent
// this month and pay does not. A step is done when the household has answered it here or anywhere else
// in the app.
const (
	// Currency is done when somebody has chosen the currency, or when it is fixed: then there is nothing
	// left to choose here.
	Currency Step = "currency"
	// Accounts is done when there is an account that is not archived.
	Accounts Step = "accounts"
	// Bills is done when Page.Bills has an item.
	Bills Step = "bills"
	// Pay is done when Page.Pay has an item.
	Pay Step = "pay"
	// Categories is done when there is a category. It counts as skipped in a household without one that
	// has transactions, budgets or rules: that is in use, was brought along or came from another device,
	// and nobody is asked there. The step can still be opened.
	Categories Step = "categories"
	// People is done with the second member. Somebody who lives alone skips it.
	People Step = "people"
)

// StepState is a step and how far it is.
type StepState struct {
	Step Step
	Done bool
	// Skipped is set when somebody passed over the step, or nobody is to be asked, and it is not done.
	Skipped bool
	// Count is how many there are: accounts in use, items of Page.Pay or Page.Bills, categories, or
	// members. It is zero for Currency.
	Count int
}

// FirstStep is one of the things that make CashFlux useful, as Home counts them.
type FirstStep string

// The first steps besides an account. Each is done as soon as there is one record.
const (
	FirstTransaction FirstStep = "transaction"
	FirstBudget      FirstStep = "budget"
	FirstGoal        FirstStep = "goal"
)

// Kind is a kind of account to offer.
type Kind struct {
	Type domain.AccountType
	Asks Asks
	// Turns says that the balance can be on the other side: cash and savings can be overdrawn, and a
	// debt can be in the person's favor. accounts.Start.Owed is true for AsksOwed, and the opposite
	// when the person turns the balance round.
	Turns bool
}

// Asks is what the form asks about the balance of a kind of account.
type Asks string

// What the form can ask. The amount is always typed without a sign.
const (
	// AsksHeld: how much is in it, for cash, savings and investments.
	AsksHeld Asks = "held"
	// AsksWorth: what it is worth, for homes, cars and everything else that is owned.
	AsksWorth Asks = "worth"
	// AsksOwed: how much is owed, for cards and loans.
	AsksOwed Asks = "owed"
)

// Choice is an account to choose for pay or a bill.
type Choice struct {
	AccountID string
	Name      string
	// Currency is the one the amount is typed in.
	Currency string
}

// Regular is money that comes in or goes out again and again.
type Regular struct {
	ID   string
	Name string
	// Amount is above zero, for pay and for bills, in the currency of the item.
	Amount money.Money
	// Next is the day it is due next. It is in the past for a bill nobody has paid.
	Next  time.Time
	Every Rhythm
}

// Starter is a category to offer to a household that has none.
type Starter struct {
	// Key says which one it is, whatever name it gets.
	Key  string
	Name string
	// Income says that it is for money that comes in. AddCategories goes by the Key and not by this.
	Income bool
}

// Person is a member of the household.
type Person struct {
	ID   string
	Name string
}

// The problems commands report.
const (
	ProblemCurrency      = "setup.problem.currency"
	ProblemCurrencyFixed = "setup.problem.currencyFixed"
	ProblemWeekStart     = "setup.problem.weekStart"
	ProblemStep          = "setup.problem.step"
	ProblemNoCategory    = "setup.problem.noCategory"
	ProblemStarter       = "setup.problem.starter"
	ProblemCategoryName  = "setup.problem.categoryName"
	ProblemCategoryTwice = "setup.problem.categoryTwice" // with the name
	ProblemOwn           = "setup.problem.own"
	ProblemNoSample      = "setup.problem.noSample"
	ProblemNotEmpty      = "setup.problem.notEmpty"
)
