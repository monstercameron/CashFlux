// SPDX-License-Identifier: MIT

package tasks

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/duedate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/taskboard"
	"github.com/monstercameron/CashFlux/internal/taskchecklist"
	"github.com/monstercameron/CashFlux/internal/tasksort"
	"github.com/monstercameron/CashFlux/internal/tasktree"
	"github.com/monstercameron/CashFlux/internal/taskview"
)

// The custom fields that hold the title of a task the app created.
const (
	titleKey  = "titleKey"
	titleArgs = "titleArgs"
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		all, err := kernel.List(r, kernel.Tasks)
		if err != nil {
			return Page{}, err
		}
		today := s.k.Today()
		rows, members, err := newRows(r, all, today)
		if err != nil {
			return Page{}, err
		}
		household, err := kernelread.Preferences(r)
		if err != nil {
			return Page{}, err
		}
		page := Page{Today: today, CanEdit: s.k.Allows(kernel.EditRecords), Members: members, WeekStart: household.WeekStartWeekday()}
		if page.About, err = about(r, view); err != nil {
			return Page{}, err
		}
		mine := ofMember(all, view.MemberID)
		page.Next = rows.next(mine)
		count := taskview.Count(mine, dateutil.FormatDate(today))
		page.Counts = Counts{Open: count.Open, Overdue: count.Overdue, DueToday: count.Today, Done: count.Done,
			Total: count.Total, DonePercent: count.DonePct}
		page.Standing = standing(page.Counts)
		shown := taskview.Select(mine, taskview.Filter{
			HideDone: view.HideDone, Priority: view.Priority, Search: view.Search,
			Link: string(view.Link), LinkID: view.LinkID, Quick: view.Lens, TodayISO: dateutil.FormatDate(today),
		})
		page.Matching = len(shown)
		page.Sections = rows.sections(all, shown, view)
		switch view.Layout {
		case Board:
			page.Columns = rows.board(shown, view.Group)
		case Calendar:
			page.Month, page.Days = rows.calendar(shown, view.Month)
		default:
			page.list(rows, shown, view)
		}
		saved, err := savedViews(r)
		if err != nil {
			return Page{}, err
		}
		page.views(saved, view)
		return page, nil
	})
}

func (p *Page) list(rows rows, shown []domain.Task, view View) {
	collapsed := make(map[string]bool, len(view.Collapsed))
	for _, id := range view.Collapsed {
		collapsed[id] = true
	}
	nodes, top := tasktree.Page(shown, tasksort.ParseMode(string(view.Sort)), view.Page, view.PageSize, collapsed)
	p.TopLevel, p.Page, p.Pages = top, 1, 1
	if view.PageSize > 0 {
		p.Pages = max(1, (top+view.PageSize-1)/view.PageSize)
		p.Page = min(max(1, view.Page), p.Pages)
	}
	for _, node := range nodes {
		row := rows.row(node.Task)
		row.Depth, row.Collapsed = node.Depth, collapsed[node.Task.ID]
		p.Rows = append(p.Rows, row)
	}
}

func standing(c Counts) Standing {
	switch {
	case c.Total == 0:
		return Empty
	case c.Overdue > 0:
		return Behind
	case c.Open == 0:
		return AllDone
	case c.DueToday > 0:
		return Busy
	default:
		return OnTrack
	}
}

// rows turns tasks into rows, looking up what they refer to once.
type rows struct {
	today time.Time
	names taskview.Snapshot
}

func newRows(r kernel.Reader, tasks []domain.Task, today time.Time) (rows, []Target, error) {
	in := taskview.SnapshotInput{Tasks: tasks, TodayISO: dateutil.FormatDate(today)}
	linked := make(map[LinkKind]bool)
	for _, task := range tasks {
		if task.RelatedID != "" {
			linked[task.RelatedType] = true
		}
	}
	var err error
	if in.Members, err = kernel.List(r, kernel.Members); err != nil {
		return rows{}, nil, err
	}
	for kind, load := range map[LinkKind]func() error{
		ToAccount:     func() (err error) { in.Accounts, err = kernel.List(r, kernel.Accounts); return err },
		ToBudget:      func() (err error) { in.Budgets, err = kernel.List(r, kernel.Budgets); return err },
		ToGoal:        func() (err error) { in.Goals, err = kernel.List(r, kernel.Goals); return err },
		ToTransaction: func() error {
			seen := make(map[string]bool)
			for _, task := range tasks {
				if task.RelatedType != ToTransaction || task.RelatedID == "" || seen[task.RelatedID] {
					continue
				}
				seen[task.RelatedID] = true
				txn, ok, err := kernel.Get(r, kernel.Transactions, task.RelatedID)
				if err != nil {
					return err
				}
				if ok {
					in.Transactions = append(in.Transactions, txn)
				}
			}
			return nil
		},
	} {
		if !linked[kind] {
			continue
		}
		if err := load(); err != nil {
			return rows{}, nil, err
		}
	}
	members := make([]Target, len(in.Members))
	for i, member := range in.Members {
		members[i] = Target{ID: member.ID, Name: member.Name}
	}
	return rows{today: today, names: taskview.BuildSnapshot(in)}, members, nil
}

func (r rows) row(task domain.Task) Row {
	steps := r.names.Children[task.ID]
	row := Row{
		ID: task.ID, Wording: wording(task), Notes: task.Notes, Done: task.Status == domain.StatusDone,
		Priority: task.Priority, Due: calendarDay(task.Due), DueStatus: dueStatus(task, r.today),
		Repeat: task.Recurrence, RemindDays: task.ReminderLeadDays, Steps: steps.Total, StepsDone: steps.Done,
		AssigneeID: task.MemberID, Assignee: r.names.MemberNames[task.MemberID],
		ClosesItself: task.Resolve != nil && !task.Resolve.IsEmpty(),
	}
	if parent, ok := r.names.ByID[task.ParentID]; ok && task.ParentID != "" {
		row.Parent = &Parent{ID: parent.ID, Wording: wording(parent)}
	}
	if task.RelatedID != "" && task.RelatedType != Unlinked && task.RelatedType != "" {
		name, found := r.names.EntityName(task.RelatedType, task.RelatedID)
		row.Link = Link{Kind: task.RelatedType, ID: task.RelatedID, Name: name, Missing: !found}
	}
	return row
}

func (r rows) all(tasks []domain.Task) []Row {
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
	var out []Column
	for _, column := range taskboard.Columns(tasks, by) {
		out = append(out, Column{Key: column.Key, Rows: r.all(column.Tasks)})
	}
	return out
}

func (r rows) calendar(tasks []domain.Task, month time.Time) (time.Time, []Day) {
	if month.IsZero() {
		month = r.today
	}
	month = dateutil.MonthStart(month)
	due := taskview.ByDueDay(tasks)
	var out []Day
	for day := month; day.Month() == month.Month(); day = day.AddDate(0, 0, 1) {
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

func dueStatus(task domain.Task, today time.Time) DueStatus {
	if task.Status == domain.StatusDone || task.Due.IsZero() {
		return DueNever
	}
	switch calendarDay(task.Due).Compare(today) {
	case -1:
		return DueLate
	case 0:
		return DueNow
	default:
		return DueLater
	}
}

func (s service) Open(ctx context.Context, id string) (Details, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Details, error) {
		task, err := kernel.Require(r, kernel.Tasks, id)
		if err != nil {
			return Details{}, err
		}
		stamp, err := kernel.StampOf(r, kernel.Tasks, id)
		if err != nil {
			return Details{}, err
		}
		all, err := kernel.List(r, kernel.Tasks)
		if err != nil {
			return Details{}, err
		}
		rows, _, err := newRows(r, all, s.k.Today())
		if err != nil {
			return Details{}, err
		}
		steps := slices.DeleteFunc(slices.Clone(all), func(t domain.Task) bool { return t.ParentID != id || t.ID == id })
		words := wording(task)
		return Details{
			Edit: Edit{ID: id, Stamp: stamp, Fields: Fields{
				Title: task.Title, Notes: task.Notes, Due: calendarDay(task.Due), Priority: task.Priority,
				LinkKind: cmp.Or(task.RelatedType, Unlinked), LinkID: task.RelatedID, MemberID: task.MemberID,
				Repeat: task.Recurrence, RemindDays: task.ReminderLeadDays,
			}},
			TitleKey: words.TitleKey, TitleArgs: words.TitleArgs,
			Done: task.Status == domain.StatusDone, DueStatus: dueStatus(task, s.k.Today()),
			Steps: len(tasktree.Descendants(all, id)),
			Row:   rows.row(task), StepRows: rows.all(tasksort.OrderBy(steps, tasksort.ModeManual)),
		}, nil
	})
}

func (s service) Read(ctx context.Context, line string) (Reading, error) {
	return kernel.Query(ctx, s.k, func(kernel.Reader) (Reading, error) {
		read := duedate.Parse(line, s.k.Today())
		return Reading{Fields: Fields{Title: read.Title, Due: read.Due, Repeat: read.Cadence}, Matched: read.Matched}, nil
	})
}

func (s service) Targets(ctx context.Context, kind LinkKind) ([]Target, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Target, error) {
		switch kind {
		case ToAccount:
			return targets(r, kernel.Accounts, func(v domain.Account) (Target, bool) {
				return Target{ID: v.ID, Name: v.Name}, !v.Archived
			})
		case ToBudget:
			return targets(r, kernel.Budgets, func(v domain.Budget) (Target, bool) { return Target{ID: v.ID, Name: v.Name}, true })
		case ToGoal:
			return targets(r, kernel.Goals, func(v domain.Goal) (Target, bool) {
				return Target{ID: v.ID, Name: v.Name}, !v.Archived
			})
		case ToTransaction:
			return targets(r, kernel.Transactions, func(v domain.Transaction) (Target, bool) {
				return Target{ID: v.ID, Name: cmp.Or(v.Payee, v.Desc), Date: v.Date, Amount: v.Amount}, true
			})
		default:
			return nil, nil
		}
	})
}

// targets lists the records pick accepts, the latest first when they have a date, then by name.
func targets[T any](r kernel.Reader, c kernel.Collection[T], pick func(T) (Target, bool)) ([]Target, error) {
	records, err := kernel.List(r, c)
	if err != nil {
		return nil, err
	}
	var out []Target
	for _, record := range records {
		if target, ok := pick(record); ok {
			out = append(out, target)
		}
	}
	slices.SortStableFunc(out, func(a, b Target) int {
		return cmp.Or(b.Date.Compare(a.Date), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

func (s service) Checklists(ctx context.Context) ([]Checklist, error) {
	return kernel.Query(ctx, s.k, func(kernel.Reader) ([]Checklist, error) {
		var out []Checklist
		for _, template := range taskchecklist.Templates(s.k.Today()) {
			list := Checklist{Key: template.Key, Due: template.Due}
			for _, step := range template.Steps {
				list.Steps = append(list.Steps, Step(step))
			}
			out = append(out, list)
		}
		return out, nil
	})
}

func (s service) RemovalSize(ctx context.Context, ids ...string) (int, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (int, error) {
		doomed, err := withSteps(r, ids)
		return len(doomed), err
	})
}
