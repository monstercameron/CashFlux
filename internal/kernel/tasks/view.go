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
		page.Counts = countTasks(mine, today)
		page.Standing = standing(page.Counts)
		shown := selectTasks(mine, view, today)
		page.Matching = len(shown)
		page.Sections = rows.sections(all, shown, view)
		switch view.Layout {
		case Board:
			page.Columns = rows.board(shown, view.Group)
		case Calendar:
			page.Month, page.Days = rows.calendar(shown, view.Month, page.WeekStart)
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
	var collapsed map[string]bool
	if len(view.Collapsed) > 0 {
		collapsed = make(map[string]bool, len(view.Collapsed))
		for _, id := range view.Collapsed {
			collapsed[id] = true
		}
	}
	mode := tasksort.ParseMode(string(view.Sort))
	if !hasAnyParent(shown) {
		p.listFlat(rows, shown, mode, view.Page, view.PageSize, collapsed)
		return
	}
	nodes, top := tasktree.Page(shown, mode, view.Page, view.PageSize, collapsed)
	p.TopLevel, p.Page, p.Pages = top, 1, 1
	if view.PageSize > 0 {
		p.Pages = max(1, (top+view.PageSize-1)/view.PageSize)
		p.Page = min(max(1, view.Page), p.Pages)
	}
	if len(nodes) == 0 {
		return
	}
	p.Rows = make([]Row, len(nodes))
	for i, node := range nodes {
		row := rows.row(node.Task)
		row.Depth, row.Collapsed = node.Depth, collapsed[node.Task.ID]
		p.Rows[i] = row
	}
}

func (p *Page) listFlat(rows rows, shown []domain.Task, mode tasksort.Mode, page, pageSize int, collapsed map[string]bool) {
	ordered := tasksort.OrderBy(shown, mode)
	top := len(ordered)
	p.TopLevel, p.Page, p.Pages = top, 1, 1
	if pageSize > 0 {
		p.Pages = max(1, (top+pageSize-1)/pageSize)
		p.Page = min(max(1, page), p.Pages)
		start := min((p.Page-1)*pageSize, top)
		end := min(start+pageSize, top)
		ordered = ordered[start:end]
	}
	if len(ordered) == 0 {
		return
	}
	p.Rows = make([]Row, len(ordered))
	for i, task := range ordered {
		row := rows.row(task)
		row.Collapsed = collapsed[task.ID]
		p.Rows[i] = row
	}
}

func hasAnyParent(tasks []domain.Task) bool {
	for i := range tasks {
		if tasks[i].ParentID != "" {
			return true
		}
	}
	return false
}

func countTasks(tasks []domain.Task, today time.Time) Counts {
	var c Counts
	for i := range tasks {
		t := &tasks[i]
		c.Total++
		if t.Status == domain.StatusDone {
			c.Done++
			continue
		}
		c.Open++
		if t.Due.IsZero() {
			continue
		}
		switch compareDay(t.Due, today) {
		case -1:
			c.Overdue++
		case 0:
			c.DueToday++
		}
	}
	if c.Total > 0 {
		c.DonePercent = c.Done * 100 / c.Total
	}
	return c
}

func selectTasks(mine []domain.Task, view View, today time.Time) []domain.Task {
	if !view.HideDone && !view.Priority.Valid() && view.Search == "" && view.Link == "" && view.LinkID == "" &&
		(view.Lens == "" || view.Lens == All) {
		return mine
	}
	return taskview.Select(mine, taskview.Filter{
		HideDone: view.HideDone, Priority: view.Priority, Search: view.Search,
		Link: string(view.Link), LinkID: view.LinkID, Quick: view.Lens, TodayISO: dateutil.FormatDate(today),
	})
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
		today := s.k.Today()
		rowLookup, steps, descendants, err := openRows(r, all, task, today)
		if err != nil {
			return Details{}, err
		}
		words := wording(task)
		return Details{
			Edit: Edit{ID: id, Stamp: stamp, Fields: Fields{
				Title: task.Title, Notes: task.Notes, Due: calendarDay(task.Due), Priority: task.Priority,
				LinkKind: cmp.Or(task.RelatedType, Unlinked), LinkID: task.RelatedID, MemberID: task.MemberID,
				Repeat: task.Recurrence, RemindDays: task.ReminderLeadDays,
			}},
			TitleKey: words.TitleKey, TitleArgs: words.TitleArgs,
			Done: task.Status == domain.StatusDone, DueStatus: dueStatus(task, today),
			Steps: descendants,
			Row:   rowLookup.row(task), StepRows: rowLookup.all(tasksort.OrderBy(steps, tasksort.ModeManual)),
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
