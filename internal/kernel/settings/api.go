// SPDX-License-Identifier: MIT

// Package settings holds the business logic of settings: how the household counts and looks, what it
// is told, and how its data is kept safe, synced, locked and taken in and out.
//
// These sentences hold for the whole package:
//
//   - What belongs to the household is in the dataset, the same on every device. It needs the right to
//     change the household's settings; others are refused with kernel.ErrForbidden, and CanEdit is
//     false for them. What belongs to the device (see Device) is open to whoever uses the device,
//     except where a sentence says otherwise.
//   - A command on one setting writes on top of whatever is saved and changes nothing else. Saving the
//     same value again changes nothing. Commands with a Stamp fail with kernel.ErrConflict when the
//     record changed since it was read.
//   - A refused input is a kernel.InvalidError whose Field is the name of the draft's field in lower
//     camel case, for example "worth". Nothing was changed then.
//   - A rate says what one unit of a currency is worth in the main currency: EUR 1.08 with USD as the
//     main currency means that €1 counts as $1.08. It is an exact fraction.
//   - Days are midnight of the household's calendar.
package settings

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/unusable"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// API is everything a page can do with settings. Each section of the page has a query of its own, so
// that one can fail while the others work.
type API interface {
	// Page returns what to say first and one line about each section.
	Page(ctx context.Context) (Page, error)

	// Unusable returns what is saved and cannot be right. Pages open without it, so the app names it above every
	// page. Checks has all of it too.
	Unusable(ctx context.Context) ([]Wrong, error)
	// Renew removes a saved choice or list that nobody can read, so that the usual one counts until somebody
	// chooses again. An Undo brings the text back. It fails with kernel.ErrNotFound for one that can be read.
	Renew(ctx context.Context, name string) (kernel.Receipt, error)

	// Currencies returns the main currency and the exchange rates.
	Currencies(ctx context.Context) (Currencies, error)
	// PreviewRate returns what a rate would do. It is refused as SetRate is.
	PreviewRate(ctx context.Context, draft RateDraft) (RateEffect, error)
	// SetRate saves a rate in place of the one there is. It is refused with ProblemCurrency at "code"
	// for an unknown currency or the main one, with ProblemRate at "worth" for what is not a number
	// above zero, and with ProblemDay at "day" for a day after today or none. Nothing is ever read as
	// zero, and a rate that is refused leaves the old one in place.
	SetRate(ctx context.Context, edit RateEdit) (kernel.Receipt, error)
	// RemoveRate deletes a rate. Amounts in that currency are then named as missing in every total.
	RemoveRate(ctx context.Context, code string, stamp kernel.Stamp) (kernel.Receipt, error)
	// LookUp asks the AI service for the rates of every currency in Currencies.Rates. Only the codes
	// and the main currency are sent. It saves nothing. It fails with ProblemOff when AI is off, with
	// ProblemUnreachable or ProblemKeyRefused when the service did not answer or refused the key, and with
	// ProblemAnswer when the answer cannot be read or is about another main currency.
	LookUp(ctx context.Context) ([]Proposal, error)
	// SaveProposals saves the rates of these proposals in one commit, each with its own day. It fails
	// with kernel.ErrConflict when the main currency or one of these rates changed since LookUp.
	SaveProposals(ctx context.Context, proposals []Proposal) (kernel.Receipt, error)
	// PreviewBase returns what another main currency would change. It is refused as SetBase is.
	PreviewBase(ctx context.Context, draft BaseDraft) (BaseChange, error)
	// SetBase changes the main currency in one commit: every rate is divided by the new one's, the old
	// main currency gets a rate, and the amounts in BaseChange.Amounts are converted once, half away
	// from zero; what would become nothing stays one of the smallest unit, because zero says that it is
	// not set. Accounts, transactions, budgets and what goals are to reach stay as they are, and so do
	// numbers in rules, workflows and formulas, which do not say what they count. Changing back gives the
	// same rates, to the last digit. It is refused with ProblemCurrency at "code" for an unknown
	// currency or the present one, and with ProblemRate at "worth" when there is no rate for it yet
	// and Worth is not a number above zero. While another rate can't be read it is refused with
	// ProblemUnread at "code", because nobody could say that rate in the new main currency. The stamp
	// is that of the preview the person saw.
	SetBase(ctx context.Context, draft BaseDraft, stamp kernel.Stamp) (kernel.Receipt, error)
	// Assumed returns the older amounts of budgets, bills, transfers still to be made and templates that do not say
	// their currency, with what each answer makes of them. It is empty when there are none.
	Assumed(ctx context.Context) (Assumed, error)
	// NameAssumed writes an answer into all of Assumed.Amounts, in one step. A currency that CashFlux does not know
	// is ProblemAnswerCurrency at "currency". An answer without Then that could mean two amounts is
	// ProblemAnswerThen at "then". Stamp is that of Assumed.
	NameAssumed(ctx context.Context, answer Answer, stamp kernel.Stamp) (kernel.Receipt, error)

	// Calendar returns how days are counted and written.
	Calendar(ctx context.Context) (Calendar, error)
	// SetWeekStart changes the first day of the week. Weekly budgets move with it, in one commit. What
	// is not one of the choices is refused here and in SetDateStyle with ProblemChoice.
	SetWeekStart(ctx context.Context, day WeekStart) (kernel.Receipt, error)
	// SetPayday sets a day on which pay came in. Budgets of two weeks count from it, forwards and
	// backwards. Zero means none, and they count from a fixed Monday.
	SetPayday(ctx context.Context, day time.Time) (kernel.Receipt, error)
	SetDateStyle(ctx context.Context, style DateStyle) (kernel.Receipt, error)
	// SetLanguage takes a tag of Calendar.Languages, else it is refused with ProblemLanguage.
	SetLanguage(ctx context.Context, tag string) (kernel.Receipt, error)

	// Fields returns the household's own fields.
	Fields(ctx context.Context) (Fields, error)
	// AddField adds a field at the end of its kind of record. It is refused with ProblemName at "name"
	// when that is empty or another field of the kind has it, with ProblemKey at "key" for a name in
	// formulas that is taken, reserved or not made of letters, digits and underscores, and with
	// ProblemChoices at "choices" when a choice has less than two different ones.
	AddField(ctx context.Context, draft FieldDraft) (kernel.Receipt, error)
	// EditField changes a field. For and Kind stay, whatever the draft says. It is refused as AddField
	// is, with ProblemKeyUsed at "key" when a formula uses the old name, and with ProblemChoiceUsed at
	// "choices" when a choice that a record has is missing.
	EditField(ctx context.Context, edit FieldEdit) (kernel.Receipt, error)
	// RemoveField deletes a field and its values in all records, in one commit. It is refused with
	// ProblemKeyUsed while a formula uses it.
	RemoveField(ctx context.Context, id string) (kernel.Receipt, error)

	// Appearance returns the look and which pages the menu shows.
	Appearance(ctx context.Context) (Appearance, error)
	// CheckLook returns how easily each colour of a look can be read, for both modes.
	CheckLook(ctx context.Context, look Look) ([]Contrast, error)
	// SetLook saves a look. It is refused with ProblemColour at the colour's field for what is not a
	// colour such as "#2e8b57", with ProblemFaint when a Contrast is not Enough, and with ProblemScale
	// at "scale" for a text size outside 90 to 200. An own colour's field is "light.text" or
	// "dark.moneyIn". A colour or size that an earlier version saved is no reason to refuse others.
	SetLook(ctx context.Context, look Look) (kernel.Receipt, error)
	// SetPageHidden takes a page out of the menu or puts it back. The page keeps its address. It is
	// refused with ProblemPage for a page that is not in Appearance.Pages.
	SetPageHidden(ctx context.Context, pageID string, hidden bool) (kernel.Receipt, error)

	// Alerts returns what the household is told about, and when.
	Alerts(ctx context.Context) (Alerts, error)
	// SwitchAlert turns one kind on or off and leaves its limit. ProblemFixed refuses a Fixed one.
	SwitchAlert(ctx context.Context, kind AlertKind, on bool) (kernel.Receipt, error)
	// SetAlert changes one kind. It is refused with ProblemLimit at "limit" for an amount that is
	// missing, not above zero or not in the main currency, with ProblemDays at "days" for less than 1
	// or more than 60, with ProblemChoice at "rhythm" for another one than those below, and with
	// ProblemMember at "memberID" for somebody who is not a member. Only the
	// fields that AlertRule.Asks names are looked at. Saving settles AlertRule.Doubt.
	SetAlert(ctx context.Context, edit AlertEdit) (kernel.Receipt, error)
	// SetQuiet sets the hours without messages. It is refused with ProblemQuiet at "until" when both
	// ends are the same.
	SetQuiet(ctx context.Context, quiet Quiet) (kernel.Receipt, error)
	// SetAge sets after how many days a balance of this kind of account counts as old. Zero days is
	// refused with ProblemDays: use AgeNever.
	SetAge(ctx context.Context, accountType string, days int) (kernel.Receipt, error)

	Device
}

// Page is what the page says first and what its index shows.
type Page struct {
	// Today is the household's day.
	Today time.Time
	// CanEdit is false for a member who may not change the household's settings.
	CanEdit bool
	Opening Opening
	// Alerts are what needs attention, worst first, three at most.
	Alerts  []Alert
	Summary Summary
}

// Opening is the answer.
type Opening struct {
	// Sample: the household is the sample one, and nothing else is said.
	Sample bool
	// Synced: sync is on and nothing is wrong with it. Changes may still be on their way.
	Synced bool
	// Backup is the day of the last backup that the browser took, or zero for none.
	Backup time.Time
}

// Alert is one thing that needs attention.
type Alert struct {
	Kind AlertAbout
	// Sync is set for AboutSync.
	Sync SyncState
	// Currency is the missing one for AboutMissingRate, the first by code when there are several.
	Currency string
	// Count is the accounts not counted for that currency, or zero when only something else needs its rate, the days since the last backup, or the
	// rates that are old.
	Count int
}

// AlertAbout says what needs attention.
type AlertAbout string

// What can need attention, worst first. A household with the sample has none.
const (
	// AboutSync comes with the states that wait for a person, see SyncState.Waits.
	AboutSync AlertAbout = "sync"
	// AboutMissingRate: a figure needs the rate of a currency that has none; see neededrates.
	AboutMissingRate AlertAbout = "missingRate"
	// AboutBackup: a reminder for backups is on and its time is over, or there are records and never
	// was a backup while sync is off. Count is zero in the second case.
	AboutBackup AlertAbout = "backup"
	// AboutAssumed: older amounts do not say their currency, see Assumed. Count is how many.
	AboutAssumed AlertAbout = "assumed"
	// AboutOldRates: rates in use are more than 30 days old. A rate without a day is not.
	AboutOldRates AlertAbout = "oldRates"
)

// Summary is one fact for each section of the index.
type Summary struct {
	Currency string
	// Rates is how many currencies besides the main one have a rate.
	Rates     int
	WeekStart WeekStart
	Fields    int
	// AlertsOn of AlertsAll kinds are on.
	AlertsOn, AlertsAll int
	AI                  AIMode
	Backup              time.Time
	Sync                SyncState
	Locked              bool
	Workspaces          int
}

// Currencies is the section about money of other countries.
type Currencies struct {
	Today   time.Time
	CanEdit bool
	Base    string
	// Rates are the currencies in use and those with a rate: first those without one, then by code.
	Rates []Rate
	// Choices are all other currencies, by code, for adding a rate or changing the main one. Those
	// in Rates come first.
	Choices []string
	// CanLookUp: AI is on, the member may edit and Rates is not empty.
	CanLookUp bool
}

// Rate is what one unit of a currency is worth.
type Rate struct {
	Code string
	// Worth is nil when nobody has said it.
	Worth *money.Rate
	// Unread is what is stored in place of a rate that can't be read, from a later version or a damaged
	// file. Worth is nil then. It stays stored until SetRate or RemoveRate.
	Unread string
	// Day is the day the rate is of, or zero for an old one without a day.
	Day time.Time
	// Old means that Day is more than 30 days ago.
	Old bool
	// Accounts is how many accounts in use have this currency.
	Accounts int
	Stamp    kernel.Stamp
}

// RateDraft is a rate as filled in on a form.
type RateDraft struct {
	Code string
	// Worth is the number as typed. A comma and a point both separate the decimals: "1,08" is "1.08".
	// It has at most 12 digits before and 12 after them. Spaces are ignored.
	Worth string
	Day   time.Time
}

// RateEdit is a rate to save. Stamp is that of Rate, also for one without a value yet, and zero for a
// currency that is not in Currencies.Rates.
type RateEdit struct {
	RateDraft
	Stamp kernel.Stamp
}

// RateEffect says what a rate would mean.
type RateEffect struct {
	// Inverse is what one unit of the main currency is worth in this one.
	Inverse money.Rate
	// Held is the sum of the balances of the accounts in use in this currency, debts negative, and
	// Counts the same in the main currency with this rate. Accounts is how many there are.
	Held, Counts money.Money
	Accounts     int
}

// Proposal is a rate that the service gave.
type Proposal struct {
	Code string
	// Worth is one unit of Code in Base, as in Rate.
	Worth money.Rate
	Base  string
	// Now is the present rate, or nil.
	Now *money.Rate
	// Day is the day the service says the rate is of; today when it says a later one or none.
	Day time.Time
	// Far means that Worth is more than a tenth above or below Now. Such a rate needs a look first.
	Far   bool
	Stamp kernel.Stamp
}

// BaseDraft is another main currency.
type BaseDraft struct {
	Code string
	// Worth is what one unit of Code is worth in the present main currency, as typed. It is ignored
	// when there is a rate already.
	Worth string
}

// BaseChange is what another main currency changes.
type BaseChange struct {
	// Rates are all rates after the change, by code. Before is nil for the old main currency.
	Rates []RateMove
	// Amounts are what is kept in the main currency without naming it: settings, limits and plans. Each is there once, also when it is saved in several places.
	Amounts []AmountMove
	// Missing are the currencies in use that have no rate before or after.
	Missing []string
	// Stamp covers everything the preview was made of.
	Stamp kernel.Stamp
}

// RateMove is one rate before and after.
type RateMove struct {
	Code   string
	Before *money.Rate
	After  money.Rate
}

// AmountMove is one amount before and after.
type AmountMove struct {
	Kind AmountKind
	// Name is that of the saved view, the plan or the goal the amount belongs to, and empty for everything
	// a household has only once. Part is what a line of a plan is called.
	Name, Part    string
	Before, After money.Money
}

// AmountKind names an amount that is kept in the main currency. Its values are the constants of package
// mainmoney, which knows where each is saved. An amount that is not set is left out.
type AmountKind = mainmoney.Kind

// WeekStart is the first day of the week.
type WeekStart = prefs.WeekStart

// DateStyle is how days are written.
type DateStyle = prefs.DateStyle

// DateLong is the style with the name of the month, which applies until somebody chooses.
const DateLong = prefs.DateLong

// The first days there are, in the order to offer them.
const (
	WeekSunday   = prefs.WeekSunday
	WeekMonday   = prefs.WeekMonday
	WeekSaturday = prefs.WeekSaturday
)

// Calendar is the section about days.
type Calendar struct {
	Today      time.Time
	CanEdit    bool
	WeekStart  WeekStart
	Payday     time.Time
	DateStyle  DateStyle
	DateStyles []DateExample
	// Dates is how days are written for whoever uses the app: their own choice, else DateStyle.
	Dates DateStyle
	// Language is the tag in use, such as "en", and Languages those there are texts for.
	Language  string
	Languages []Language
}

// DateExample is a style and today written in it.
type DateExample struct {
	Style   DateStyle
	Example string
}

// Language is one the texts exist in. Name is in that language itself.
type Language struct{ Tag, Name string }

// FieldKind is what a field holds.
type FieldKind = customfields.FieldType

// The kinds of fields.
const (
	FieldText   = customfields.TypeText
	FieldNumber = customfields.TypeNumber
	FieldDate   = customfields.TypeDate
	FieldYesNo  = customfields.TypeBool
	FieldChoice = customfields.TypeSelect
)

// Fields is the section about the household's own fields.
type Fields struct {
	CanEdit bool
	// Records are the kinds of record that can have fields, always the same and in the same order:
	// "account", "transaction", "budget", "cover", "goal", "member".
	Records []string
	// Groups are the kinds that have some, in that order.
	Groups []FieldGroup
}

// FieldGroup is the fields of one kind of record, in the order the forms show them.
type FieldGroup struct {
	For    string
	Fields []Field
}

// Field is one of the household's own fields.
type Field struct {
	FieldDraft
	// Used is how many records have a value in it.
	Used int
	// InFormula means that a formula uses it, so its Key is fixed and it cannot be removed.
	InFormula bool
	Stamp     kernel.Stamp
}

// FieldDraft is a field as filled in on a form.
type FieldDraft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// For is one of Fields.Records.
	For  string
	Name string
	// Key is its name in formulas. An empty one is made from Name.
	Key  string
	Kind FieldKind
	// Choices are for FieldChoice. Empty and repeated ones are left out.
	Choices  []string
	Required bool
}

// FieldEdit is a changed field.
type FieldEdit struct {
	FieldDraft
	Stamp kernel.Stamp
}

// Wrong is something that is saved and cannot be right.
type Wrong = unusable.Thing

// WrongSaved is a saved choice or list that nobody can read. Renew puts the usual one in its place.
const WrongSaved = unusable.Saved

// WrongRate is an exchange rate that nobody can read or that can't be right. SetRate puts another in its place.
const WrongRate = unusable.Rate
