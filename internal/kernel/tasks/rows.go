// SPDX-License-Identifier: MIT

package tasks

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/taskboard"
	"github.com/monstercameron/CashFlux/internal/tasklink"
	"github.com/monstercameron/CashFlux/internal/tasktree"
	"github.com/monstercameron/CashFlux/internal/taskview"
)

type linkKey struct {
	kind LinkKind
	id   string
}

// rows turns tasks into rows, looking up what they refer to once.
type rows struct {
	today, soonEnd time.Time
	tasks          map[string]*domain.Task
	steps          map[string]tasktree.ChildStat
	members        map[string]string
	links          map[linkKey]string
}

// newRows is for rows of some of all tasks. Only what those refer to is looked up.
func newRows(r kernel.Reader, all, some []domain.Task, today time.Time) (rows, error) {
	out := rows{
		today: today, soonEnd: today.AddDate(0, 0, soonDays), steps: tasktree.ChildStats(all),
		tasks: make(map[string]*domain.Task, len(all)), members: map[string]string{}, links: map[linkKey]string{},
	}
	for i := range all {
		out.tasks[all[i].ID] = &all[i]
	}
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return rows{}, err
	}
	for _, member := range members {
		out.members[member.ID] = member.Name
	}
	return out, out.findNames(r, some)
}

// findNames looks up the names of what the tasks are about. Accounts, budgets and goals are few, and every
// page has them at hand: they are read together, and not one after another from the store. Of the
// payments, which are many, only those that are needed are read.
func (r rows) findNames(from kernel.Reader, some []domain.Task) error {
	wanted := map[LinkKind]map[string]bool{}
	for i := range some {
		if kind, id := some[i].RelatedType, some[i].RelatedID; id != "" {
			if wanted[kind] == nil {
				wanted[kind] = map[string]bool{}
			}
			wanted[kind][id] = true
		}
	}
	for kind, ids := range wanted {
		found := func(id, name string) {
			if ids[id] {
				r.links[linkKey{kind, id}] = name
			}
		}
		if err := eachName(from, kind, ids, found); err != nil {
			return err
		}
	}
	return nil
}

// eachName hands over the names of the records of a kind, those of ids among them.
func eachName(r kernel.Reader, kind LinkKind, ids map[string]bool, found func(id, name string)) error {
	switch kind {
	case ToAccount:
		return kernel.EachRef(r, kernel.Accounts, func(a *domain.Account) error { found(a.ID, a.Name); return nil })
	case ToBudget:
		return kernel.EachRef(r, kernel.Budgets, func(b *domain.Budget) error { found(b.ID, b.Name); return nil })
	case ToGoal:
		return kernel.EachRef(r, kernel.Goals, func(g *domain.Goal) error { found(g.ID, g.Name); return nil })
	}
	for id := range ids {
		name, there, err := recordName(r, kind, id)
		if err != nil {
			return err
		}
		if there {
			found(id, name)
		}
	}
	return nil
}

func (r rows) row(task domain.Task) Row {
	steps := r.steps[task.ID]
	row := Row{
		ID: task.ID, Wording: wording(task), Notes: task.Notes, Done: task.Status == domain.StatusDone,
		Priority: task.Priority, Due: calendarDay(task.Due), DueStatus: dueStatus(task, r.today),
		Repeat: task.Recurrence, RemindDays: task.ReminderLeadDays, Steps: steps.Total, StepsDone: steps.Done,
		AssigneeID: task.MemberID, Assignee: r.members[task.MemberID],
		ClosesItself: task.Resolve != nil && !task.Resolve.IsEmpty(),
	}
	if parent := r.tasks[task.ParentID]; parent != nil {
		row.Parent = &Parent{ID: parent.ID, Wording: wording(*parent)}
	}
	if task.RelatedID != "" && task.RelatedType != Unlinked && task.RelatedType != "" {
		name, found := r.links[linkKey{task.RelatedType, task.RelatedID}]
		if task.RelatedType == ToReview {
			name, found = tasklink.EntityName(task.RelatedType, task.RelatedID, nil, nil, nil, nil)
		}
		row.Link = Link{Kind: task.RelatedType, ID: task.RelatedID, Name: name, Missing: !found}
	}
	return row
}

func (r rows) all(tasks []domain.Task) []Row {
	if len(tasks) == 0 {
		return nil
	}
	out := make([]Row, len(tasks))
	for i, task := range tasks {
		out[i] = r.row(task)
	}
	return out
}

func (r rows) board(tasks []domain.Task, group Group) []Column {
	by := taskboard.GroupByStatus
	if group == ByLevel {
		by = taskboard.GroupByPriority
	}
	cols := taskboard.Columns(tasks, by)
	out := make([]Column, len(cols))
	for i, column := range cols {
		out[i] = Column{Key: column.Key, Rows: r.all(column.Tasks)}
	}
	return out
}

func (r rows) calendar(tasks []domain.Task, month time.Time, weekStart time.Weekday) (time.Time, []Day) {
	if month.IsZero() {
		month = r.today
	}
	month = dateutil.MonthStart(month)
	due := taskview.ByDueDay(tasks)
	gridStart := dateutil.WeekStart(month, weekStart)
	var out []Day
	for i := range 42 {
		day := gridStart.AddDate(0, 0, i)
		if tasks := due[dateutil.FormatDate(day)]; len(tasks) > 0 {
			out = append(out, Day{Date: day, Rows: r.all(tasks)})
		}
	}
	return month, out
}

func wording(task domain.Task) Wording {
	w := Wording{Title: task.Title}
	w.TitleKey, _ = task.Custom[titleKey].(string)
	if args, ok := task.Custom[titleArgs].([]any); ok && w.TitleKey != "" {
		w.TitleArgs = slices.Clone(args)
	}
	return w
}

// calendarDay drops the time of day that older versions stored with some due days.
func calendarDay(due time.Time) time.Time {
	if due.IsZero() {
		return time.Time{}
	}
	return dateutil.DayStart(due)
}

func compareDay(a, b time.Time) int {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return cmp.Or(cmp.Compare(ay, by), cmp.Compare(am, bm), cmp.Compare(ad, bd))
}

func dueStatus(task domain.Task, today time.Time) DueStatus {
	if task.Status == domain.StatusDone || task.Due.IsZero() {
		return DueNever
	}
	switch compareDay(task.Due, today) {
	case -1:
		return DueLate
	case 0:
		return DueNow
	default:
		return DueLater
	}
}
