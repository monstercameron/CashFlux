// SPDX-License-Identifier: MIT

package tasks

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tasksort"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
)

// soonDays is how many days after today the Soon section reaches.
const soonDays = 7

// arrangement is how a view divides its list into sections.
func (v View) arrangement() Group {
	switch {
	case v.Layout == Board:
		return ByLevel
	case v.Layout == Calendar:
		return ""
	case v.Group == ByLevel, v.Group == InOrder:
		return v.Group
	default:
		return ByDay
	}
}

// sections divides the tasks a view shows, all being every task there is.
func (r rows) sections(all, shown []domain.Task, view View) []Section {
	by := view.arrangement()
	if by == "" {
		return nil
	}
	shown = listed(all, shown, by, strings.TrimSpace(view.Search) != "")
	keys := sectionKeys[by]
	open := make(map[string][]domain.Task, len(keys))
	wantDone := max(0, view.Done)
	var done []domain.Task
	doneCount := 0
	for i := range shown {
		task := shown[i]
		if task.Status == domain.StatusDone {
			doneCount++
			if wantDone > 0 {
				done = append(done, task)
			}
			continue
		}
		key := r.section(task, by)
		open[key] = append(open[key], task)
	}
	out := make([]Section, 0, len(keys)+1)
	for _, key := range keys {
		tasks := open[key]
		if by == InOrder {
			tasks = tasksort.OrderBy(tasks, tasksort.ModeManual)
		} else {
			slices.SortStableFunc(tasks, dueFirst)
		}
		out = append(out, Section{Key: key, Count: len(tasks), Rows: r.all(tasks)})
	}
	var doneRows []Row
	if wantDone > 0 && len(done) > 0 {
		slices.SortStableFunc(done, func(a, b domain.Task) int {
			return cmp.Or(b.DoneAt.Compare(a.DoneAt), b.Due.Compare(a.Due), cmp.Compare(a.Title, b.Title))
		})
		doneRows = r.all(done[:min(len(done), wantDone)])
	}
	return append(out, Section{Key: SectionDone, Count: doneCount, Rows: doneRows})
}

var sectionKeys = map[Group][]string{
	ByDay:   {SectionLate, SectionToday, SectionSoon, SectionLater, SectionSomeday},
	ByLevel: {string(High), string(Medium), string(Low)},
	InOrder: {SectionOpen},
}

func (r rows) section(task domain.Task, by Group) string {
	switch by {
	case InOrder:
		return SectionOpen
	case ByLevel:
		if task.Priority.Valid() {
			return string(task.Priority)
		}
		return string(Medium)
	}
	if task.Due.IsZero() {
		return SectionSomeday
	}
	switch compareDay(task.Due, r.today) {
	case -1:
		return SectionLate
	case 0:
		return SectionToday
	}
	if compareDay(task.Due, r.soonEnd) <= 0 {
		return SectionSoon
	}
	return SectionLater
}

// listed leaves out the steps a person finds in the drawer of a task that is listed itself. A
// step with a day of its own stays, except in the household's own order, and so does every step
// a search found. A finished task does not hide a step that is still open.
func listed(all, shown []domain.Task, by Group, searched bool) []domain.Task {
	if searched || !hasAnyParent(shown) {
		return shown
	}
	in := make(map[string]int, len(shown))
	for i := range shown {
		in[shown[i].ID] = i
	}
	// above returns the index in shown of the listed task a step is reached through.
	above := func(idx int) (int, bool) {
		task := shown[idx]
		if task.ParentID == "" || (by != InOrder && !task.Due.IsZero()) {
			return -1, false
		}
		parentIdx, ok := in[task.ParentID]
		if !ok {
			return -1, false
		}
		parent := shown[parentIdx]
		return parentIdx, parent.Status != domain.StatusDone || task.Status == domain.StatusDone
	}
	out := make([]domain.Task, 0, len(shown))
	for i := range shown {
		parent, ok := above(i)
		if !ok {
			out = append(out, shown[i])
			continue
		}
		// Old data may hold tasks that are steps of each other. Those hide nothing.
		cycle := false
		for steps, cur, more := 0, parent, true; more; steps++ {
			if steps > len(all) {
				cycle = true
				break
			}
			cur, more = above(cur)
		}
		if cycle {
			out = append(out, shown[i])
		}
	}
	return out
}

// dueFirst orders open tasks by day, then by priority, then by title. No day comes last.
func dueFirst(a, b domain.Task) int {
	if never := a.Due.IsZero(); never != b.Due.IsZero() {
		if never {
			return 1
		}
		return -1
	}
	if !a.Due.IsZero() {
		if c := compareDay(a.Due, b.Due); c != 0 {
			return c
		}
	}
	return cmp.Or(cmp.Compare(level(a.Priority), level(b.Priority)), cmp.Compare(a.Title, b.Title), cmp.Compare(a.ID, b.ID))
}

func level(p Priority) int {
	switch p {
	case High:
		return 0
	case Low:
		return 2
	default:
		return 1
	}
}

// next returns the open task that is due first, or nil when none has a day.
func (r rows) next(tasks []domain.Task) *Row {
	var first *domain.Task
	for i, task := range tasks {
		if task.Status != domain.StatusDone && !task.Due.IsZero() && (first == nil || dueFirst(task, *first) < 0) {
			first = &tasks[i]
		}
	}
	if first == nil {
		return nil
	}
	row := r.row(*first)
	return &row
}

// ofMember keeps the tasks of one member and those that are nobody's.
func ofMember(tasks []domain.Task, memberID string) []domain.Task {
	if memberID == "" {
		return tasks
	}
	return slices.DeleteFunc(slices.Clone(tasks), func(t domain.Task) bool { return t.MemberID != "" && t.MemberID != memberID })
}

// about names the record a view is about, archived ones included.
func about(r kernel.Reader, view View) (*Link, error) {
	if view.LinkID == "" {
		return nil, nil
	}
	kinds := []LinkKind{view.Link}
	if view.Link == "" || view.Link == Unlinked {
		kinds = []LinkKind{ToAccount, ToBudget, ToGoal, ToTransaction}
	}
	for _, kind := range kinds {
		name, ok, err := recordName(r, kind, view.LinkID)
		if err != nil || ok {
			return &Link{Kind: kind, ID: view.LinkID, Name: name}, err
		}
	}
	return &Link{Kind: view.Link, ID: view.LinkID, Missing: true}, nil
}

func recordName(r kernel.Reader, kind LinkKind, id string) (string, bool, error) {
	switch kind {
	case ToAccount:
		v, ok, err := kernel.Get(r, kernel.Accounts, id)
		return v.Name, ok, err
	case ToBudget:
		v, ok, err := kernel.Get(r, kernel.Budgets, id)
		return v.Name, ok && v.EndedOn.IsZero(), err
	case ToGoal:
		v, ok, err := kernel.Get(r, kernel.Goals, id)
		return v.Name, ok, err
	case ToTransaction:
		v, ok, err := kernel.Get(r, kernel.Transactions, id)
		return cmp.Or(v.Payee, v.Desc), ok, err
	default:
		return "", kind == ToReview && id == tasksuggest.ReviewInboxRelatedID, nil
	}
}

// translated turns a view the old page saved into one this page shows. Its lens becomes the
// list by day, where what is late comes first, and finished tasks are always apart.
func (v View) translated() View {
	out := View{Layout: cmp.Or(v.Layout, List), Priority: v.Priority, Link: v.Link, Search: v.Search, MemberID: v.MemberID}
	switch {
	case out.Layout != List:
	case v.Sort == ByPriority || v.Sort == "" && v.Group == ByLevel:
		out.Group = ByLevel
	case v.Sort == ByHand || v.Sort == "" && v.Group == InOrder:
		out.Group = InOrder
	}
	out.Group = out.arrangement()
	return out
}
