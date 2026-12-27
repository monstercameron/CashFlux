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
	today       time.Time
	soonEnd     time.Time
	tasks       []domain.Task
	byID        map[string]int
	children    map[string]tasktree.ChildStat
	entityNames map[linkKey]string
	memberNames map[string]string
}

func newRows(r kernel.Reader, tasks []domain.Task, today time.Time) (rows, []Target, error) {
	out := rows{today: today, soonEnd: today.AddDate(0, 0, soonDays), tasks: tasks}
	wantedLinks, wantedMembers, hasParent := scanTaskRefs(tasks, &out)
	if hasParent {
		out.byID = make(map[string]int, len(tasks))
		for i := range tasks {
			out.byID[tasks[i].ID] = i
		}
	}
	rawMembers, err := kernel.List(r, kernel.Members)
	if err != nil {
		return rows{}, nil, err
	}
	members := make([]Target, len(rawMembers))
	if len(wantedMembers) > 0 {
		out.memberNames = make(map[string]string, len(wantedMembers))
	}
	for i, member := range rawMembers {
		members[i] = Target{ID: member.ID, Name: member.Name}
		if wantedMembers[member.ID] {
			if _, exists := out.memberNames[member.ID]; !exists {
				out.memberNames[member.ID] = member.Name
			}
		}
	}
	if len(wantedLinks) > 0 {
		if err := out.loadLinks(r, wantedLinks); err != nil {
			return rows{}, nil, err
		}
	}
	return out, members, nil
}

func scanTaskRefs(tasks []domain.Task, out *rows) (map[linkKey]bool, map[string]bool, bool) {
	var wantedLinks map[linkKey]bool
	var wantedMembers map[string]bool
	hasParent := false
	for i := range tasks {
		t := &tasks[i]
		if t.ParentID != "" {
			hasParent = true
			if out.children == nil {
				out.children = make(map[string]tasktree.ChildStat)
			}
			s := out.children[t.ParentID]
			s.Total++
			if t.Status == domain.StatusDone {
				s.Done++
			}
			out.children[t.ParentID] = s
		}
		if t.RelatedID != "" && t.RelatedType != "" && t.RelatedType != Unlinked && t.RelatedType != ToReview {
			if wantedLinks == nil {
				wantedLinks = make(map[linkKey]bool)
			}
			wantedLinks[linkKey{t.RelatedType, t.RelatedID}] = true
		}
		if t.MemberID != "" {
			if wantedMembers == nil {
				wantedMembers = make(map[string]bool)
			}
			wantedMembers[t.MemberID] = true
		}
	}
	return wantedLinks, wantedMembers, hasParent
}

func (r *rows) loadLinks(rd kernel.Reader, wanted map[linkKey]bool) error {
	r.entityNames = make(map[linkKey]string, len(wanted))
	var needAccount, needBudget, needGoal bool
	for k := range wanted {
		switch k.kind {
		case ToAccount:
			needAccount = true
		case ToBudget:
			needBudget = true
		case ToGoal:
			needGoal = true
		case ToTransaction:
			txn, ok, err := kernel.Get(rd, kernel.Transactions, k.id)
			if err != nil {
				return err
			}
			if ok {
				r.entityNames[k] = cmp.Or(txn.Payee, txn.Desc)
			}
		}
	}
	if needAccount {
		if err := resolveCollection(rd, kernel.Accounts, ToAccount, wanted, r.entityNames, func(a domain.Account) (string, string) { return a.ID, a.Name }); err != nil {
			return err
		}
	}
	if needBudget {
		if err := resolveCollection(rd, kernel.Budgets, ToBudget, wanted, r.entityNames, func(b domain.Budget) (string, string) { return b.ID, b.Name }); err != nil {
			return err
		}
	}
	if needGoal {
		if err := resolveCollection(rd, kernel.Goals, ToGoal, wanted, r.entityNames, func(g domain.Goal) (string, string) { return g.ID, g.Name }); err != nil {
			return err
		}
	}
	return nil
}

func resolveCollection[T any](r kernel.Reader, c kernel.Collection[T], kind LinkKind, wanted map[linkKey]bool, names map[linkKey]string, idName func(T) (string, string)) error {
	list, err := kernel.List(r, c)
	if err != nil {
		return err
	}
	for _, item := range list {
		id, name := idName(item)
		key := linkKey{kind, id}
		if wanted[key] {
			if _, exists := names[key]; !exists {
				names[key] = name
			}
		}
	}
	return nil
}

func openRows(r kernel.Reader, all []domain.Task, task domain.Task, today time.Time) (rows, []domain.Task, int, error) {
	out := rows{today: today, soonEnd: today.AddDate(0, 0, soonDays), tasks: all}
	var steps []domain.Task
	parentIdx := -1
	hasAnyChild := false
	for i := range all {
		t := &all[i]
		if task.ParentID != "" && t.ID == task.ParentID {
			parentIdx = i
		}
		if t.ParentID != "" {
			hasAnyChild = true
			if t.ParentID == task.ID && t.ID != task.ID {
				steps = append(steps, *t)
			}
		}
	}
	if parentIdx >= 0 {
		out.byID = map[string]int{task.ParentID: parentIdx}
	}
	descendants := 0
	if hasAnyChild {
		out.children = tasktree.ChildStats(all)
		if out.children[task.ID].Total > 0 {
			descendants = len(tasktree.Descendants(all, task.ID))
		}
		if len(steps) > 0 {
			if out.byID == nil {
				out.byID = make(map[string]int, 1)
			}
			for i := range all {
				if all[i].ID == task.ID {
					out.byID[task.ID] = i
				}
			}
		}
	}
	if err := out.resolveDirect(r, task, steps); err != nil {
		return rows{}, nil, 0, err
	}
	return out, steps, descendants, nil
}

func (r *rows) resolveDirect(rd kernel.Reader, task domain.Task, steps []domain.Task) error {
	resolveOne := func(t domain.Task) error {
		if t.MemberID != "" {
			if _, seen := r.memberNames[t.MemberID]; !seen {
				member, ok, err := kernel.Get(rd, kernel.Members, t.MemberID)
				if err != nil {
					return err
				}
				if ok {
					if r.memberNames == nil {
						r.memberNames = make(map[string]string)
					}
					r.memberNames[t.MemberID] = member.Name
				}
			}
		}
		if t.RelatedID != "" && t.RelatedType != Unlinked && t.RelatedType != "" && t.RelatedType != ToReview {
			key := linkKey{t.RelatedType, t.RelatedID}
			if _, seen := r.entityNames[key]; !seen {
				name, ok, err := recordName(rd, t.RelatedType, t.RelatedID)
				if err != nil {
					return err
				}
				if ok {
					if r.entityNames == nil {
						r.entityNames = make(map[linkKey]string)
					}
					r.entityNames[key] = name
				}
			}
		}
		return nil
	}
	if err := resolveOne(task); err != nil {
		return err
	}
	for _, step := range steps {
		if err := resolveOne(step); err != nil {
			return err
		}
	}
	return nil
}

func (r rows) row(task domain.Task) Row {
	steps := r.children[task.ID]
	row := Row{
		ID: task.ID, Wording: wording(task), Notes: task.Notes, Done: task.Status == domain.StatusDone,
		Priority: task.Priority, Due: calendarDay(task.Due), DueStatus: dueStatus(task, r.today),
		Repeat: task.Recurrence, RemindDays: task.ReminderLeadDays, Steps: steps.Total, StepsDone: steps.Done,
		AssigneeID: task.MemberID, Assignee: r.memberNames[task.MemberID],
		ClosesItself: task.Resolve != nil && !task.Resolve.IsEmpty(),
	}
	if task.ParentID != "" && r.byID != nil {
		if idx, ok := r.byID[task.ParentID]; ok {
			parent := r.tasks[idx]
			row.Parent = &Parent{ID: parent.ID, Wording: wording(parent)}
		}
	}
	if task.RelatedID != "" && task.RelatedType != Unlinked && task.RelatedType != "" {
		var name string
		var found bool
		if task.RelatedType == ToReview {
			name, found = tasklink.EntityName(task.RelatedType, task.RelatedID, nil, nil, nil, nil)
		} else {
			name, found = r.entityNames[linkKey{task.RelatedType, task.RelatedID}]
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
