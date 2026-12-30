// SPDX-License-Identifier: MIT

// Package tasks keeps the household's to-do list: tasks and their steps, repeating tasks,
// ready-made checklists, suggestions, and tasks that close by themselves.
//
// A repeating task has exactly one next task. Its id is made from the finished one's, so however
// often a task is completed, reopened and completed again, the series never forks.
package tasks

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/taskbulk"
	"github.com/monstercameron/CashFlux/internal/tasksort"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
)

// API is everything a page can do with tasks.
//
// Every command that takes several ids skips the ones that no longer exist and the ones it would
// not change; Outcome.Tasks says how many it did change. It fails with kernel.ErrNotFound only
// when none of them exists. kernel.Undo takes the whole command back.
type API interface {
	// Page returns the to-do list as one view of it shows.
	Page(ctx context.Context, view View) (Page, error)
	// Open returns one task for its form.
	Open(ctx context.Context, id string) (Details, error)
	// Read takes the day and the repeat out of a line a person typed, for the household's today.
	// Words it does not know stay in the title.
	Read(ctx context.Context, line string) (Reading, error)
	// Targets returns the records of a kind that a task can be linked to.
	Targets(ctx context.Context, kind LinkKind) ([]Target, error)
	// Suggestions returns tasks worth adding, apart from dismissed ones and ones already on the list.
	Suggestions(ctx context.Context) ([]Suggestion, error)
	// Checklists returns the ready-made checklists as they would be added today.
	Checklists(ctx context.Context) ([]Checklist, error)
	// RemovalSize counts the tasks Remove would delete, steps included.
	RemovalSize(ctx context.Context, ids ...string) (int, error)

	// Add creates a task, or a step when the draft has a parent.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// AddChecklist creates a checklist with all its steps.
	AddChecklist(ctx context.Context, draft ChecklistDraft) (Outcome, error)
	// Edit replaces a task's details.
	Edit(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// Complete marks tasks done and creates the next one of each repeating task, due on the
	// first day of its rhythm that is not past.
	Complete(ctx context.Context, ids ...string) (Outcome, error)
	// Reopen marks tasks as not done. The next task that Complete created is removed again,
	// unless it was changed or given steps since.
	Reopen(ctx context.Context, ids ...string) (Outcome, error)
	// Remove deletes tasks and every step below them.
	Remove(ctx context.Context, ids ...string) (Outcome, error)
	// Prioritize sets the priority of tasks.
	Prioritize(ctx context.Context, priority Priority, ids ...string) (Outcome, error)
	// Assign gives tasks to a member, or to nobody when memberID is empty.
	Assign(ctx context.Context, memberID string, ids ...string) (Outcome, error)
	// Reschedule moves the due day of tasks. A task without a due day no longer repeats.
	Reschedule(ctx context.Context, to When, ids ...string) (Outcome, error)
	// RescheduleTo moves tasks to one day.
	RescheduleTo(ctx context.Context, day time.Time, ids ...string) (Outcome, error)
	// Move puts a task in the place another one has in the household's own order.
	Move(ctx context.Context, id, targetID string) (kernel.Receipt, error)
	// Separate makes a step a task of its own, at the end of the household's own order, and takes its
	// own steps along. It also takes tasks apart that are steps of each other, which old data can have.
	Separate(ctx context.Context, id string) (kernel.Receipt, error)

	// AcceptSuggestion adds a suggested task under a new id and the wording the page showed.
	AcceptSuggestion(ctx context.Context, key, id, title string) (kernel.Receipt, error)
	// DismissSuggestion hides a suggestion for thirty days.
	DismissSuggestion(ctx context.Context, key string) (kernel.Receipt, error)

	// SaveView keeps a view under a name, replacing the one that has it.
	SaveView(ctx context.Context, name string, view View) (kernel.Receipt, error)
	// RemoveView forgets a saved view.
	RemoveView(ctx context.Context, name string) (kernel.Receipt, error)
}

// Priority says how important a task is.
type Priority = domain.TaskPriority

// The priorities.
const (
	High   = domain.PriorityHigh
	Medium = domain.PriorityMedium
	Low    = domain.PriorityLow
)

// Repeat says how often a task comes back.
type Repeat = domain.RecurringCadence

// How often a form offers to repeat a task. Empty means never.
const (
	Weekly    = domain.CadenceWeekly
	Monthly   = domain.CadenceMonthly
	Quarterly = domain.CadenceQuarterly
	Yearly    = domain.CadenceYearly
)

// LinkKind says what a task is about.
type LinkKind = domain.RelatedType

// The kinds of link. Unlinked in a View asks for tasks that are not about anything.
const (
	Unlinked      = domain.RelatedNone
	ToAccount     = domain.RelatedAccount
	ToBudget      = domain.RelatedBudget
	ToGoal        = domain.RelatedGoal
	ToTransaction = domain.RelatedTransaction
	ToReview      = domain.RelatedReviewQueue
)

// When names the day Reschedule moves tasks to.
type When = taskbulk.DueShift

// The days Reschedule offers. PushWeek adds a week to each task's own day.
const (
	Today     = taskbulk.ShiftToday
	Tomorrow  = taskbulk.ShiftTomorrow
	NextWeek  = taskbulk.ShiftNextWeek
	NextMonth = taskbulk.ShiftNextMonth
	PushWeek  = taskbulk.ShiftPushWeek
	NoDay     = taskbulk.ShiftClear
)

// Sort is the order of the list.
type Sort = tasksort.Mode

// The orders. ByHand is the one Move changes.
const (
	Smart      = tasksort.ModeSmart
	ByPriority = tasksort.ModePriority
	ByTitle    = tasksort.ModeAZ
	ByDue      = tasksort.ModeDue
	ByHand     = tasksort.ModeManual
)

// Lens narrows the list to what needs attention.
type Lens = tasksort.QuickView

// The lenses.
const (
	All      = tasksort.QuickAll
	DueToday = tasksort.QuickToday
	Overdue  = tasksort.QuickOverdue
)

// Layout is how the page arranges tasks.
type Layout string

// The layouts. An empty Layout is List.
const (
	List     Layout = "list"
	Board    Layout = "board"
	Calendar Layout = "calendar"
)

// Group is what the sections of the list and the columns of a board stand for.
type Group string

// The groups. ByDay is the list's own and InOrder the order Move changes; a board is always by
// level. ByStatus is for Columns only, where it is what an empty Group means.
const (
	ByDay    Group = "day"
	InOrder  Group = "order"
	ByStatus Group = "status"
	ByLevel  Group = "priority"
)

// The sections. A list by level has the priorities for keys instead. SectionSoon is tomorrow to
// seven days ahead. Every list ends with SectionDone.
const (
	SectionLate    = "overdue"
	SectionToday   = "today"
	SectionSoon    = "soon"
	SectionLater   = "later"
	SectionSomeday = "someday"
	SectionOpen    = "open"
	SectionDone    = "done"
)

// View is what the page is asked to show. The zero View is the whole list in smart order.
type View struct {
	Layout   Layout
	Lens     Lens
	Priority Priority // empty for any
	Link     LinkKind // empty for any
	LinkID   string   // empty for any
	// MemberID keeps that member's tasks and nobody's, in Counts, Standing and Next too. Empty
	// keeps all.
	MemberID string
	// Done is how many finished tasks Sections returns, the latest first.
	Done     int
	HideDone bool
	Search   string
	Sort     Sort
	// Page counts from 1 and PageSize counts top-level tasks; 0 shows them all. List only.
	Page, PageSize int
	// Collapsed holds the ids of tasks whose steps are hidden. List only.
	Collapsed []string
	// Group is how Sections and Columns divide the tasks.
	Group Group
	// Month is any day of the month the calendar shows; zero is the current one.
	Month time.Time
}

// Page is the to-do list as a View shows it.
type Page struct {
	Today time.Time
	// CanEdit is false for a member who may only look. They can still save views.
	CanEdit  bool
	Counts   Counts
	Standing Standing
	// WeekStart is the first day of the household's week.
	WeekStart time.Weekday
	// Next is the open task that is due first, whatever the filters. It is nil when none has a day.
	Next *Row
	// About is the record the view's LinkID names, or nil.
	About *Link
	// Sections hold every matching task once, empty sections included. A step stands on its own
	// when it has a day, when the task it belongs to is not in the list, or when it was searched
	// for; in the household's own order its day does not count. The calendar has none.
	Sections []Section
	// Matching is how many tasks the view's filters let through.
	Matching int
	// Rows is one page of the list, each task followed by its steps.
	Rows []Row
	// Page is the page Rows are from, Pages how many there are, TopLevel how many tasks are not
	// a step of another one shown.
	Page, Pages, TopLevel int
	// Columns is the board.
	Columns []Column
	// Month is the first day of the calendar's month, Days the days in it with something due.
	Month time.Time
	Days  []Day
	// Members are the people a task can be given to.
	Members []Target
	// SavedViews are in the order they were added. ActiveView is the name of the one on screen.
	SavedViews []SavedView
	ActiveView string
}

// Section is one part of the list. Count includes finished tasks that View.Done leaves out.
type Section struct {
	Key   string
	Count int
	Rows  []Row
}

// Counts are about every task of the view's member, whatever its other filters.
type Counts struct {
	Open, Overdue, DueToday, Done, Total, DonePercent int
}

// Standing sums the list up in one word.
type Standing string

// The standings, the first that applies.
const (
	Empty   Standing = "empty"
	Behind  Standing = "overdue"
	AllDone Standing = "allDone"
	Busy    Standing = "today"
	OnTrack Standing = "open"
)

// DueStatus says how a task's due day compares with today. A finished task has none.
type DueStatus string

// The due statuses.
const (
	DueNever DueStatus = ""
	DueLate  DueStatus = "overdue"
	DueNow   DueStatus = "today"
	DueLater DueStatus = "later"
)

// Row is one task in a list, on a board or on a calendar.
type Row struct {
	ID string
	Wording
	Notes      string
	Done       bool
	Priority   Priority
	Due        time.Time // zero when it has no due day
	DueStatus  DueStatus
	Repeat     Repeat
	RemindDays int
	// Depth is 0 for a top-level task, 1 for its steps and so on. List only.
	Depth int
	// Steps and StepsDone count the steps directly below the task.
	Steps, StepsDone int
	Collapsed        bool
	Link             Link
	// Parent is the task this one is a step of, or nil.
	Parent *Parent
	// AssigneeID is empty when the task is nobody's. Assignee is empty when they left.
	AssigneeID, Assignee string
	// ClosesItself is set for a task that waits for something to happen in the household's data.
	ClosesItself bool
}

// Wording is a task's title. A task the app created has a TitleKey to show in the reader's
// language instead of Title.
type Wording struct {
	Title     string
	TitleKey  string
	TitleArgs []any
}

// Parent is the task a step belongs to.
type Parent struct {
	ID string
	Wording
}

// Link is the record a task is about. Missing is set when that record is gone.
type Link struct {
	Kind    LinkKind // empty for none
	ID      string
	Name    string
	Missing bool
}

// Column is one lane of the board. Key is the Priority of a lane by level, and "open" or "done"
// of a lane by status.
type Column struct {
	Key  string
	Rows []Row
}

// Day is a day on which tasks are due.
type Day struct {
	Date time.Time
	Rows []Row
}

// SavedView is a View the household gave a name. When the View asked for has no Sort, views the
// old page saved are translated into sections.
type SavedView struct {
	Name string
	View View
}

// Target is a record a form offers to choose.
type Target struct {
	ID, Name string
	// Date and Amount tell transactions with the same payee apart. Only they have them.
	Date   time.Time
	Amount money.Money
}

// Fields are the details of a task a person fills in.
type Fields struct {
	Title string
	Notes string
	// Due is a calendar day, or zero. Repeat and RemindDays need it and are dropped without it.
	Due      time.Time
	Priority Priority // empty for Medium
	LinkKind LinkKind
	LinkID   string
	MemberID string
	Repeat   Repeat
	// RemindDays is how many days before Due to start reminding.
	RemindDays int
}

// Reading is what Read made of a line. Matched holds the words that became the day and the
// repeat; it is empty when there were none.
type Reading struct {
	Fields  Fields
	Matched string
}

// Draft is a new task as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// ParentID makes the task a step of another one.
	ParentID string
	Fields
}

// Edit is a changed task. Stamp is the one the form was opened with.
type Edit struct {
	ID    string
	Stamp kernel.Stamp
	Fields
}

// Details is one task as its form shows it.
type Details struct {
	Edit
	// TitleKey and TitleArgs are as in Wording.
	TitleKey  string
	TitleArgs []any
	Done      bool
	DueStatus DueStatus
	// Steps is how many tasks would be removed along with it.
	Steps int
	// Row is the task as a list shows it, StepRows the steps directly below it in the
	// household's own order.
	Row      Row
	StepRows []Row
}

// Checklist is a ready-made list of steps. Key and the keys of its steps are copy keys.
type Checklist struct {
	Key   string
	Due   time.Time
	Steps []Step
}

// Step is one step of a Checklist.
type Step struct {
	Key string
	Due time.Time
}

// ChecklistDraft is a checklist to add. The page supplies the wording because a task keeps the
// title it was given.
type ChecklistDraft struct {
	// ID comes from kernel.NewID. The steps' ids are made from it.
	ID    string
	Key   string
	Title string
	// Steps holds one title per step, in order.
	Steps []string
}

// Suggestion is a task worth adding because of something in the household's data. Name and Count
// fill in the wording for Kind.
type Suggestion struct {
	Key  string
	Kind SuggestionKind
	Name string
	// Count is the number of transactions waiting for review.
	Count int
	Due   time.Time
	Link  Link
}

// SuggestionKind says why a task is suggested.
type SuggestionKind = tasksuggest.Kind

// The reasons for a suggestion.
const (
	StaleAccount    = tasksuggest.KindStaleAccount
	ReviewWaiting   = tasksuggest.KindUnreviewed
	OverspentBudget = tasksuggest.KindOverspentBudget
)

// Outcome is the result of a command on several tasks.
type Outcome struct {
	kernel.Receipt
	// Tasks is how many tasks changed, steps included, not counting next tasks that were created.
	Tasks int
	// Next is the day the next task is due when Complete finished exactly one repeating task.
	Next time.Time
}

// The problems commands report.
const (
	ProblemTitle     = "tasks.problem.title"
	ProblemPriority  = "tasks.problem.priority"
	ProblemRepeat    = "tasks.problem.repeat"
	ProblemReminder  = "tasks.problem.reminder"
	ProblemLink      = "tasks.problem.link"
	ProblemMember    = "tasks.problem.member"
	ProblemParent    = "tasks.problem.parent"
	ProblemPlace     = "tasks.problem.place"
	ProblemSteps     = "tasks.problem.steps"
	ProblemWhen      = "tasks.problem.when"
	ProblemViewName  = "tasks.problem.viewName"
	ProblemViewsFull = "tasks.problem.viewsFull"
)

// The notices commands and reactions give.
const (
	// NoticeDoneForYou says a task closed by itself. Its argument is the title.
	NoticeDoneForYou = "tasks.notice.doneForYou"
	// NoticeNextKept says a reopened task's next one stays because it was changed. Its argument
	// is the title.
	NoticeNextKept = "tasks.notice.nextKept"
)
