// SPDX-License-Identifier: MIT

package settings

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Appearance is the section about how the app looks. Light or dark is not in it: that is a choice of
// the browser, made in the shell.
type Appearance struct {
	CanEdit bool
	Look    Look
	// Standard means that Look is the zero Look with a Scale of 100.
	Standard bool
	// Themes are the ready-made sets of colours to choose from, CashFlux's own first.
	Themes []Theme
	// Accent is that of the theme, which stands where Look.Accent is empty.
	Accent AccentColours
	// Colours are those in use: Look.Own, or the ones of the theme.
	Colours OwnColours
	// Accents are the colours to offer instead of Accent.
	Accents []string
	// Pages are the pages that can be left out of the menu, in its order.
	Pages []MenuPage
}

// AccentColours are an accent for both modes.
type AccentColours struct{ Light, Dark string }

// MenuPage is a page of the menu. ID is the one it has in internal/webui/pages.go.
type MenuPage struct {
	ID     string
	Hidden bool
}

// Look is everything about the look that belongs to the household. Colours are written as "#" and six
// hexadecimal digits.
type Look struct {
	// Theme is the ID of the ready-made colours everything stands on, empty for CashFlux's own.
	Theme string
	// Accent is the colour of buttons and links in both modes, or empty for that of the theme. The green that
	// an earlier version saved without anybody choosing it counts as empty.
	Accent string
	// Scale is the size of text in percent, 90 to 200.
	Scale int
	// Compact leaves less room between lines.
	Compact  bool
	Corners  Corners
	Typeface Typeface
	// Still switches movement off. The system's own wish for less movement always counts.
	Still bool
	// Own are the household's own colours, or nil for those of the theme.
	Own *OwnColours
}

// Corners is the shape of buttons and panels.
type Corners string

// The shapes.
const (
	CornersSoft   Corners = "" // the standard
	CornersSquare Corners = "square"
	CornersRound  Corners = "round"
)

// Typeface is the letters of the app.
type Typeface string

// The typefaces.
const (
	TypefaceCashFlux Typeface = "" // the standard
	TypefaceDevice   Typeface = "device"
	TypefaceSerif    Typeface = "serif"
)

// OwnColours are the household's own colours for both modes. The accent stands apart from them.
type OwnColours struct{ Light, Dark Palette }

// Palette is the colours of one mode.
type Palette struct{ Page, Panel, Text, Quiet, MoneyIn, Wrong string }

// Contrast is how easily one colour of a look can be read on the others.
type Contrast struct {
	Dark bool
	// Field is the colour's name in Palette in lower camel case, or "accent".
	Field string
	// Tenths is the lowest contrast with a colour it stands on, 79 for 7.9 to 1, cut and not rounded.
	Tenths int
	// Enough means at least 4.5 to 1 for texts and 3 to 1 for the accent.
	Enough bool
	// Better is the nearest colour that is Enough, by making it lighter or darker. It is empty when
	// the colour is Enough, or when no lightness will do: then the page or the panel has to change.
	Better string
}

// AlertKind is something the household can be told about.
type AlertKind string

// The kinds, in the order of the section. The values are the ids of the rules in notifications.
const (
	AlertBills    AlertKind = "default-bill-due"
	AlertBudgets  AlertKind = "default-budget"
	AlertLow      AlertKind = "default-low-balance"
	AlertShort    AlertKind = "default-runs-short"
	AlertLimit    AlertKind = "default-over-limit"
	AlertLarge    AlertKind = "default-large"
	AlertUnusual  AlertKind = "default-unusual"
	AlertPay      AlertKind = "default-paycheck"
	AlertPayLate  AlertKind = "default-pay-absent"
	AlertBalances AlertKind = "default-stale"
	AlertTasks    AlertKind = "default-task-reminder"
	AlertSummary  AlertKind = "default-digest"
	AlertBackup   AlertKind = "default-backup"
	AlertMissing  AlertKind = "missing-rate"
)

// Asks says which limit a kind of alert has.
type Asks string

// The limits.
const (
	AsksNothing Asks = ""
	AsksAmount  Asks = "amount" // AlertRule.Limit
	AsksDays    Asks = "days"   // AlertRule.Days, before it is due
	AsksRhythm  Asks = "rhythm" // AlertRule.Rhythm
)

// Rhythm is how often a summary or a reminder comes.
type Rhythm string

// The rhythms.
const (
	Weekly  Rhythm = "weekly"
	Monthly Rhythm = "monthly"
)

// Alerts is the section about what the household is told.
type Alerts struct {
	CanEdit bool
	// Base is the currency of the limits.
	Base  string
	Rules []AlertRule
	Quiet Quiet
	// Members are the people an alert can be for. Empty with fewer than two.
	Members []Member
	Ages    []Age
	// Outside is whether this device shows alerts when CashFlux is not in front.
	Outside Permission
}

// AlertRule is one kind of alert.
type AlertRule struct {
	Kind AlertKind
	On   bool
	// Fixed means that it is always on and has nothing to set: AlertMissing.
	Fixed bool
	Asks  Asks
	// Limit is never nil when Asks is AsksAmount: a kind without a saved one has its standard, which
	// is worth about $500, $100 or $50 in the main currency, as a round amount.
	Limit  *money.Money
	Days   int
	Rhythm Rhythm
	// Doubt is what a limit saved by an earlier version was probably meant to be, or nil. Such a
	// version read every currency as if it had cents. Limit is what counts until somebody saves one.
	Doubt *money.Money
	// MemberID and Member are whose entries it looks at. Empty is everybody's.
	MemberID, Member string
	Stamp            kernel.Stamp
}

// AlertEdit is a changed alert.
type AlertEdit struct {
	Kind     AlertKind
	On       bool
	Limit    *money.Money
	Days     int
	Rhythm   Rhythm
	MemberID string
	Stamp    kernel.Stamp
}

// Quiet is the hours without messages, every day, in the household's time zone. From and Until are
// minutes after midnight, 0 to 1439. An Until before From is on the next day, and the minute Until is
// not quiet any more. While On is false the hours are kept and do nothing.
type Quiet struct {
	On          bool
	From, Until int
}

// Member is somebody alerts can be for.
type Member struct{ ID, Name string }

// Age says after how many days a balance is old.
type Age struct {
	// AccountType is the kind as in accounts. Only kinds that an account in use has are listed.
	AccountType string
	// Days is AgeNever, one of AgeChoices, or another number that an earlier version allowed.
	Days int
}

// AgeNever is Age.Days for balances that never get old.
const AgeNever = -1

// AgeChoices are the days to offer besides AgeNever.
func AgeChoices() []int { return []int{7, 14, 30, 60, 90, 180, 365} }

// Permission is whether the browser may show messages.
type Permission string

// The permissions.
const (
	PermissionOff     Permission = ""        // it is switched off here; the browser may, or can be asked
	PermissionOn      Permission = "on"      // it may and does
	PermissionRefused Permission = "refused" // the browser refuses until the person changes that there
	PermissionNone    Permission = "none"    // this browser cannot do it
)

// The problems of the household's settings.
const (
	ProblemCurrency   = "settings.problem.currency"
	ProblemRate       = "settings.problem.rate"
	ProblemUnread     = "settings.problem.unread" // its argument is the currency, a string
	ProblemDay        = "settings.problem.day"
	ProblemLanguage   = "settings.problem.language"
	ProblemName       = "settings.problem.name"
	ProblemKey        = "settings.problem.key"
	ProblemKeyUsed    = "settings.problem.keyUsed"
	ProblemChoices    = "settings.problem.choices"
	ProblemChoiceUsed = "settings.problem.choiceUsed" // its argument is the choice, a string
	ProblemColour     = "settings.problem.colour"
	ProblemFaint      = "settings.problem.faint"
	ProblemScale      = "settings.problem.scale"
	ProblemPage       = "settings.problem.page"
	ProblemFixed      = "settings.problem.fixed"
	ProblemLimit      = "settings.problem.limit"
	// ProblemLimitTooHigh has as its argument the highest limit, a money.Money.
	ProblemLimitTooHigh = "settings.problem.limitTooHigh"
	ProblemAILimit      = "settings.problem.aiLimit"
	ProblemAIPrice      = "settings.problem.aiPrice"
	ProblemDays         = "settings.problem.days"
	ProblemMember       = "settings.problem.member"
	ProblemQuiet        = "settings.problem.quiet"
	// ProblemChoice refuses, at its field, a value that is not one of those there are.
	ProblemChoice = "settings.problem.choice"
	// ProblemTooLong and ProblemTooMany have as their argument the most there may be, an int.
	ProblemTooLong = "settings.problem.tooLong"
	ProblemTooMany = "settings.problem.tooMany"
)
