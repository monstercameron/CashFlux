// SPDX-License-Identifier: MIT

// Package notifications holds the business logic of notifications and what raises them: the
// alerts of the Notifications page and the bell, their history, and the household's wins.
//
// An alert is raised once. It goes when what it says is no longer so, and dismissing it is final
// for as long as it is. What an alert says and its amount are those of the last Check, which is why
// Check runs after every change; how far away a due day is always counts from today.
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
	// Alerts returns every current alert, grouped by how much it matters.
	Alerts(ctx context.Context, view View) (Board, error)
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
	// Wake ends the hiding of Snooze.
	Wake(ctx context.Context, ids ...string) (kernel.Receipt, error)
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

// Kind says what an alert is about.
type Kind string

// The kinds of alerts.
const (
	BillDue       Kind = "billDue"
	BudgetOver    Kind = "budgetOver"
	BudgetNear    Kind = "budgetNear"
	BalanceOld    Kind = "balanceOld"
	BalanceLow    Kind = "balanceLow"
	Overdrawn     Kind = "overdrawn"
	RunsShort     Kind = "runsShort"
	OverLimit     Kind = "overLimit"
	LargeCharge   Kind = "largeCharge"
	UnusualCharge Kind = "unusualCharge"
	Paycheck      Kind = "paycheck"
	PayAbsent     Kind = "payAbsent"
	TaskDue       Kind = "taskDue"
	Summary       Kind = "summary"
	BackupDue     Kind = "backupDue"
	RateMissing   Kind = "rateMissing"
	// Posted is an alert that came through Post.
	Posted Kind = "posted"
)

// View chooses alerts.
type View struct {
	// MemberID keeps one member's alerts and the ones that are everyone's. Empty keeps all.
	MemberID string
	// Since is what counts as new. Zero means since the last visit. A page passes the LastVisit it
	// got first, so that the alerts stay new while the person looks at them.
	Since time.Time
}

// Board is all current alerts.
type Board struct {
	// Groups are the alerts that are not hidden, the most severe first. Empty ones are left out.
	Groups []Group
	// Hidden are the alerts that Snooze hides, by the day they come back.
	Hidden []Alert
	// Missing are the currencies without an exchange rate that alerts need, also when the alert about
	// it was dismissed. Some alerts may be missing then.
	Missing []string
	// Unseen is how many of the alerts in Groups came since the last visit, whatever View.Since says.
	// Before the first visit it is all of them.
	Unseen int
	// LastVisit is when the person last looked, or zero. Today is the household's day.
	LastVisit, Today time.Time
	Members          []Member
	// CanEdit is false for a member who may only look at the household's records.
	CanEdit bool
}

// Group is the alerts of one severity.
type Group struct {
	Severity Severity
	// Count is the number of alerts, not of entries.
	Count int
	// Entries are the most pressing first.
	Entries []KindEntry
}

// KindEntry is a single alert, or all of a kind when there are three or more. Critical alerts always
// stand alone, except to-dos.
type KindEntry struct {
	Kind   Kind
	Alerts []Alert
}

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
	Kind     Kind
	RuleID   string
	Severity Severity
	// Title and Body say what is up. What is due says how far away that is today.
	Title, Body Text
	// RaisedAt is on the clock of the household, whatever zone the computer is set to.
	RaisedAt time.Time
	// Due is the day something is due, or zero, and DaysLeft how far away it is.
	Due      time.Time
	DaysLeft int
	// Late means that Due has passed.
	Late bool
	// Amount is the bill, the charge, the pay or what an account will be short by or is over its limit by, above zero, or
	// the balance, in its own currency. For a
	// budget it is what it is over by or has left. It is nil for the other kinds.
	Amount *money.Money
	Read   bool
	// New means that it came since View.Since, Lens.Since or the last visit.
	New bool
	// HiddenUntil is when an alert that Snooze hides comes back, or zero.
	HiddenUntil time.Time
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
	// ID is the record's. For BillDue it is the bill's, which is "recurring:" and the id of an item or
	// the id of an account with a minimum payment, and for RateMissing it is the currency.
	ID string
	// Day is the due day of a bill or a to-do, and From and To are the first and the last day of a
	// Summary.
	Day, From, To time.Time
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
	// ToDebt means that ID is a debt, and a transfer to it pays the bill.
	ToDebt bool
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
	// Latest holds the alerts there are now, whatever they ask for, the newest first and ten at most.
	Latest []Alert
}

// Win is something that went well.
type Win struct {
	// Key names the win for Visit.
	Key  string
	Kind milestones.Kind
	// GoalID is the goal's id, and Month the first day of the month for BudgetsKept.
	GoalID string
	Month  time.Time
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
	// Limit is the most alerts to return. Zero returns all.
	Limit int
}

// History is what a search found.
type History struct {
	Alerts []Past
	// Found is how many the search found, whatever its Limit, and Total how many past alerts there are.
	Found, Total int
}

// Past is one past alert.
type Past struct {
	ID   string
	Kind Kind
	// About is what it was about. The record may be gone since.
	About    About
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
