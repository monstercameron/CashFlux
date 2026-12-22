// SPDX-License-Identifier: MIT

// Package notifications holds the business logic of notifications and what raises them: the
// alerts of the Notifications page and the bell, their history, and the household's wins.
//
// An alert is raised once. It goes when what it says is no longer so, and dismissing it is final
// for as long as it is.
package notifications

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/milestones"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

// API is what pages can read and do. Alerts are not financial records, so viewers get them and may
// sort through them too. Commands skip alerts that are already gone.
type API interface {
	// Page returns the alerts of a tab, grouped and in the order they are shown.
	Page(ctx context.Context, lens Lens) (Page, error)
	// Bell returns what the bell in the top bar shows.
	Bell(ctx context.Context) (Bell, error)
	// Wins returns the good news: goals reached, budgets kept, net worth and days without spending.
	Wins(ctx context.Context) ([]Win, error)
	// History returns past alerts, newest first, with those that were dismissed.
	History(ctx context.Context, search Search) (History, error)
	// Preview returns what a rule would raise today. It changes nothing.
	Preview(ctx context.Context, ruleID string) ([]Alert, error)

	// Check compares the alerts with the household's data and returns the new ones. It writes
	// nothing when nothing changed, so it can run after every change and on a timer.
	Check(ctx context.Context) (Raised, error)
	// Post adds an alert another part of the app wrote. It does nothing when the note is already
	// among the alerts or in the history.
	Post(ctx context.Context, note Note) (kernel.Receipt, error)
	// SetRead marks alerts as read or unread, in the history too.
	SetRead(ctx context.Context, read bool, ids ...string) (kernel.Receipt, error)
	// Snooze hides alerts until the start of the day that many days from today.
	Snooze(ctx context.Context, days int, ids ...string) (kernel.Receipt, error)
	// Dismiss removes alerts. They stay in the history.
	Dismiss(ctx context.Context, ids ...string) (Dismissed, error)
	// DismissAll removes every alert, the read and the snoozed ones too.
	DismissAll(ctx context.Context) (Dismissed, error)
	// Restore brings dismissed alerts back, whatever happened since.
	Restore(ctx context.Context, dismissed Dismissed) (kernel.Receipt, error)
	// Visit remembers that the person has seen the alerts there are now, and these wins.
	Visit(ctx context.Context, wins ...string) (kernel.Receipt, error)
	// ClearHistory empties the history. The alerts themselves stay.
	ClearHistory(ctx context.Context) (kernel.Receipt, error)
}

// Text is a sentence with its copy key, so that it can be shown in the person's language.
type Text = copytext.Text

// Why is the evidence behind an alert, in the figures of the moment it was raised.
type Why = notify.Reason

// Severity says how much an alert matters.
type Severity string

// The severities, from least to most severe.
const (
	Info     Severity = "info"
	Warning  Severity = "warning"
	Critical Severity = "critical"
)

// Tab is one of the two lists of current alerts.
type Tab string

const (
	// NeedsYou holds what asks for a decision or an action: warnings and critical alerts.
	NeedsYou Tab = ""
	// Watching holds the rest, such as summaries and paychecks.
	Watching Tab = "watching"
)

// Lens chooses alerts.
type Lens struct {
	Tab Tab
	// MemberID keeps one member's alerts and the ones that are everyone's. Empty keeps all.
	MemberID string
	// Severity keeps one severity. Empty keeps all.
	Severity Severity
	// Since is what counts as new. Zero means since the last visit. A page passes the LastVisit it
	// got first, so that the alerts stay new while the person looks at them.
	Since time.Time
}

// Page is one tab of the Notifications page.
type Page struct {
	Entries []Entry
	// Shown is how many alerts the lens lets through and InTab how many the tab holds.
	Shown, InTab int
	// Counts describes the tab for the chosen member, whatever the chosen severity.
	Counts Counts
	// NeedsYou and Watching are the sizes of the tabs.
	NeedsYou, Watching int
	// Snoozed is how many alerts are hidden for now, and Total how many there are with them.
	Snoozed, Total int
	// Unread holds the ids of the unread alerts among those counted, for marking all as read.
	Unread []string
	// LastVisit is when the person last looked, or zero.
	LastVisit time.Time
	Members   []Member
}

// Counts counts alerts.
type Counts struct{ Critical, Warning, Info, Unread, New int }

// Entry is one row: a single alert, or several of the same rule that are shown as one.
type Entry struct {
	// RuleID is the rule of a group, and empty for a single alert.
	RuleID string
	Alerts []Alert
}

// Member is someone alerts can belong to.
type Member struct{ ID, Name string }

// Alert is one alert as it stands today.
type Alert struct {
	ID       string
	RuleID   string
	Severity Severity
	// Title and Body say what is up. What is due says how far away that is today.
	Title, Body Text
	RaisedAt    time.Time
	// Due is the day something is due, or zero, and DaysLeft how far away it is.
	Due      time.Time
	DaysLeft int
	Read     bool
	// MemberID is whose alert it is. Empty means everyone's.
	MemberID string
	// Link is the page the alert is about, or empty.
	Link   string
	About  About
	Action Action
	Why    Why
}

// About is the record an alert is about.
type About struct {
	Kind notify.TargetKind
	ID   string
	// Search finds a transaction in the ledger. It is empty when the transaction is gone.
	Search string
}

// The kinds of record an alert can be about.
const (
	AboutTransaction = notify.TargetTxn
	AboutAccount     = notify.TargetAccount
	AboutBudget      = notify.TargetBudget
	AboutTask        = notify.TargetTask
)

// Action is what settles an alert. The area that owns the record does it, and the next Check
// takes the alert away.
type Action struct {
	Kind notify.ResolveKind
	ID   string
	// Day is the due day of the payment.
	Day time.Time
}

// What an alert can be settled by.
const (
	NoAction       = notify.ResolveNone
	PayBill        = notify.ResolveBillPaid
	ConfirmBalance = notify.ResolveBalanceConfirmed
	CompleteTask   = notify.ResolveTaskDone
)

// Bell is what the bell shows.
type Bell struct {
	// New is how many alerts that need the person came since the last visit. Before the first
	// visit it is how many are unread.
	New int
	// NeedsYou holds the alerts that need the person, the most pressing first.
	NeedsYou []Alert
	// Critical is how many of them are critical.
	Critical int
}

// Win is something that went well.
type Win struct {
	// Key names the win for Visit.
	Key  string
	Kind milestones.Kind
	// Name is the goal's name. Amount is the net worth reached. Count is a number of days or budgets.
	Name   string
	Amount money.Money
	Count  int
	// New is true until the win was passed to Visit.
	New bool
}

// The kinds of wins.
const (
	GoalReached      = milestones.KindGoalReached
	NetWorthReached  = milestones.KindNetWorth
	DaysWithoutSpend = milestones.KindNoSpendStreak
	BudgetsKept      = milestones.KindKeptBudgets
)

// Search chooses past alerts. Text looks at their titles.
type Search struct {
	Text     string
	Severity Severity
}

// History is what a search found.
type History struct {
	Alerts []Past
	// Total is how many past alerts there are.
	Total int
}

// Past is one past alert.
type Past struct {
	ID       string
	Severity Severity
	Title    Text
	Link     string
	RaisedAt time.Time
	Read     bool
}

// Raised is what a Check found.
type Raised struct {
	Receipt kernel.Receipt
	// New holds the alerts the person has not been told about.
	New []Alert
	// Quiet is true during the household's quiet hours, when nothing may pop up.
	Quiet bool
}

// Note is an alert written elsewhere.
type Note struct {
	// ID tells the note from every other one. It must not contain "@".
	ID          string
	Severity    Severity
	Title, Body Text
}

// Dismissed is what a dismissal removed.
type Dismissed struct {
	Receipt kernel.Receipt
	// Count is how many alerts were removed.
	Count int
	items []notifyfeed.Item
}

// Problem codes.
const (
	ProblemDays = "notifications.problem.days"
	ProblemNote = "notifications.problem.note"
)
