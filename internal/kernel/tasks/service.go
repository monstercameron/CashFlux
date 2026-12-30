// SPDX-License-Identifier: MIT

package tasks

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/taskbulk"
	"github.com/monstercameron/CashFlux/internal/taskchecklist"
	"github.com/monstercameron/CashFlux/internal/tasksort"
	"github.com/monstercameron/CashFlux/internal/tasktree"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the tasks area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
}

func (s service) Add(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "tasks.add", func(tx *kernel.Tx) error {
		task := domain.Task{ID: draft.ID, ParentID: draft.ParentID, Status: domain.StatusOpen, Source: domain.SourceManual}
		problems, err := draft.Fields.onto(tx, &task)
		if err != nil {
			return err
		}
		if draft.ParentID != "" {
			if _, ok, err := kernel.Get(tx, kernel.Tasks, draft.ParentID); err != nil {
				return err
			} else if !ok {
				problems.Add("parentId", ProblemParent)
			}
		}
		if err := problems.Err(); err != nil {
			return err
		}
		return create(tx, task)
	})
}

// create adds a task at the end of the household's own order. A task that was submitted twice
// may have been moved or finished in between.
func create(tx *kernel.Tx, task domain.Task) error {
	all, err := kernel.List(tx, kernel.Tasks)
	if err != nil {
		return err
	}
	task.Order = lastPlace(all, task.ParentID)
	return kernel.Create(tx, kernel.Tasks, task, func(t *domain.Task) { t.Order, t.Status, t.DoneAt = 0, "", time.Time{} })
}

// lastPlace returns the order of a task that comes after all others with the same parent.
func lastPlace(all []domain.Task, parentID string) int {
	last, count := 0, 0
	for _, other := range all {
		if other.ParentID == parentID {
			count++
			last = max(last, other.Order)
		}
	}
	if parentID == "" && last == 0 {
		return 0 // nobody has put the list in an order of their own
	}
	if parentID == "" {
		return last + 1
	}
	return max(last, count) + 1
}

func (s service) Edit(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	return s.do(ctx, "tasks.edit", func(tx *kernel.Tx) error {
		task, err := kernel.RequireStamp(tx, kernel.Tasks, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		problems, err := edit.Fields.onto(tx, &task)
		if err != nil {
			return err
		}
		if err := problems.Err(); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Tasks, task)
	})
}

// onto checks the fields and writes them to a task. A link or an assignee that is gone may stay
// as it was, but it cannot be chosen.
func (f Fields) onto(tx *kernel.Tx, task *domain.Task) (kernel.Problems, error) {
	var problems kernel.Problems
	before := *task
	task.Title, task.Notes = strings.TrimSpace(f.Title), strings.TrimSpace(f.Notes)
	if task.Title == "" {
		problems.Add("title", ProblemTitle)
	}
	if task.Title != before.Title && before.Custom[titleKey] != nil {
		task.Custom = maps.Clone(before.Custom)
		delete(task.Custom, titleKey)
		delete(task.Custom, titleArgs)
	}
	if task.Priority = f.Priority; f.Priority == "" {
		task.Priority = Medium
	}
	if !task.Priority.Valid() {
		problems.Add("priority", ProblemPriority)
	}
	setDue(task, f.Due)
	if !task.Due.Equal(before.Due) {
		problems.CheckDay("due", task.Due)
	}
	if !task.Due.IsZero() {
		if f.Repeat != "" && !slices.Contains(cadences, f.Repeat) {
			problems.Add("repeat", ProblemRepeat)
		}
		if f.RemindDays < 0 {
			problems.Add("remindDays", ProblemReminder)
		}
		if f.Repeat != task.Recurrence {
			task.AnchorDay = 0
		}
		task.Recurrence, task.ReminderLeadDays = f.Repeat, f.RemindDays
	}
	if task.MemberID = f.MemberID; f.MemberID != before.MemberID {
		if ok, err := memberExists(tx, f.MemberID); err != nil {
			return problems, err
		} else if !ok {
			problems.Add("memberId", ProblemMember)
		}
	}
	task.RelatedType, task.RelatedID = f.LinkKind, f.LinkID
	if task.RelatedType == "" || task.RelatedType == Unlinked {
		task.RelatedType, task.RelatedID = Unlinked, ""
	} else if task.RelatedType != before.RelatedType || task.RelatedID != before.RelatedID {
		if _, ok, err := recordName(tx, task.RelatedType, task.RelatedID); err != nil {
			return problems, err
		} else if !ok {
			problems.Add("linkId", ProblemLink)
		}
	}
	return problems, nil
}

// cadences are all the ways a task can repeat; forms offer fewer.
var cadences = []Repeat{domain.CadenceDaily, Weekly, domain.CadenceBiweekly, domain.CadenceSemimonthly, Monthly, Quarterly, Yearly}

// setDue moves a task's due day. Without one there is nothing to repeat or to count back from.
func setDue(task *domain.Task, due time.Time) {
	if due.IsZero() {
		task.Due, task.Recurrence, task.ReminderLeadDays, task.AnchorDay = time.Time{}, "", 0, 0
		return
	}
	if due = dateutil.DayStart(due); !due.Equal(task.Due) {
		task.Due, task.AnchorDay = due, 0
	}
}

func memberExists(tx *kernel.Tx, id string) (bool, error) {
	if id == "" {
		return true, nil
	}
	_, ok, err := kernel.Get(tx, kernel.Members, id)
	return ok, err
}

// each runs change on every task in ids that still exists, in the order given, and saves the
// ones it reports as changed.
func (s service) each(ctx context.Context, name string, ids []string, change func(*kernel.Tx, *domain.Task) (bool, error)) (Outcome, error) {
	return s.several(ctx, name, func(tx *kernel.Tx) (int, error) {
		found, changed := false, 0
		for _, id := range unique(ids) {
			task, ok, err := kernel.Get(tx, kernel.Tasks, id)
			if err != nil {
				return 0, err
			}
			if !ok {
				continue
			}
			found = true
			yes, err := change(tx, &task)
			if err != nil {
				return 0, err
			}
			if !yes {
				continue
			}
			changed++
			if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
				return 0, err
			}
		}
		if !found {
			return 0, fmt.Errorf("%w: no such task", kernel.ErrNotFound)
		}
		return changed, nil
	})
}

func (s service) several(ctx context.Context, name string, plan func(*kernel.Tx) (int, error)) (Outcome, error) {
	var tasks int
	receipt, err := s.do(ctx, name, func(tx *kernel.Tx) error {
		n, err := plan(tx)
		tasks = n
		return err
	})
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{Receipt: receipt, Tasks: tasks}, nil
}

func unique(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func (s service) Complete(ctx context.Context, ids ...string) (Outcome, error) {
	var next time.Time
	out, err := s.each(ctx, "tasks.complete", ids, func(tx *kernel.Tx, task *domain.Task) (bool, error) {
		due, changed, err := complete(tx, task)
		if changed {
			next = due
		}
		return changed, err
	})
	if out.Tasks == 1 {
		out.Next = next
	}
	return out, err
}

func (s service) Reopen(ctx context.Context, ids ...string) (Outcome, error) {
	return s.each(ctx, "tasks.reopen", ids, reopen)
}

func (s service) Prioritize(ctx context.Context, priority Priority, ids ...string) (Outcome, error) {
	return s.each(ctx, "tasks.prioritize", ids, func(_ *kernel.Tx, task *domain.Task) (bool, error) {
		var problems kernel.Problems
		if !priority.Valid() {
			problems.Add("priority", ProblemPriority)
		}
		changed := task.Priority != priority
		task.Priority = priority
		return changed, problems.Err()
	})
}

func (s service) Assign(ctx context.Context, memberID string, ids ...string) (Outcome, error) {
	return s.each(ctx, "tasks.assign", ids, func(tx *kernel.Tx, task *domain.Task) (bool, error) {
		var problems kernel.Problems
		if ok, err := memberExists(tx, memberID); err != nil {
			return false, err
		} else if !ok {
			problems.Add("memberId", ProblemMember)
		}
		changed := task.MemberID != memberID
		task.MemberID = memberID
		return changed, problems.Err()
	})
}

func (s service) Reschedule(ctx context.Context, to When, ids ...string) (Outcome, error) {
	return s.each(ctx, "tasks.reschedule", ids, func(tx *kernel.Tx, task *domain.Task) (bool, error) {
		var problems kernel.Problems
		if !to.Valid() {
			problems.Add("when", ProblemWhen)
			return false, problems.Err()
		}
		before := task.Due
		due, _ := taskbulk.DueAfter(*task, to, tx.Today())
		setDue(task, due)
		return !task.Due.Equal(before), nil
	})
}

func (s service) RescheduleTo(ctx context.Context, day time.Time, ids ...string) (Outcome, error) {
	return s.each(ctx, "tasks.reschedule", ids, func(_ *kernel.Tx, task *domain.Task) (bool, error) {
		var problems kernel.Problems
		if day.IsZero() {
			problems.Add("day", ProblemWhen)
			return false, problems.Err()
		}
		if err := kernel.CheckDay("day", day); err != nil {
			return false, err
		}
		before := task.Due
		setDue(task, day)
		return !task.Due.Equal(before), nil
	})
}

func (s service) Remove(ctx context.Context, ids ...string) (Outcome, error) {
	return s.several(ctx, "tasks.remove", func(tx *kernel.Tx) (int, error) {
		doomed, err := withSteps(tx, ids)
		if err != nil {
			return 0, err
		}
		if len(doomed) == 0 {
			return 0, fmt.Errorf("%w: no such task", kernel.ErrNotFound)
		}
		for _, id := range doomed {
			if _, err := kernel.Delete(tx, kernel.Tasks, id); err != nil {
				return 0, err
			}
		}
		return len(doomed), nil
	})
}

// withSteps returns the ids that exist and those of every task below them.
func withSteps(r kernel.Reader, ids []string) ([]string, error) {
	all, err := kernel.List(r, kernel.Tasks)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		if !slices.ContainsFunc(all, func(t domain.Task) bool { return t.ID == id }) {
			continue
		}
		out = append(append(out, id), tasktree.Descendants(all, id)...)
	}
	return unique(out), nil
}

func (s service) Move(ctx context.Context, id, targetID string) (kernel.Receipt, error) {
	return s.do(ctx, "tasks.move", func(tx *kernel.Tx) error {
		for _, needed := range []string{id, targetID} {
			if _, err := kernel.Require(tx, kernel.Tasks, needed); err != nil {
				return err
			}
		}
		if id == targetID {
			return nil
		}
		all, err := kernel.List(tx, kernel.Tasks)
		if err != nil {
			return err
		}
		changed, ok := tasksort.Reorder(all, id, targetID)
		if !ok {
			var problems kernel.Problems
			problems.Add("targetId", ProblemPlace)
			return problems.Err()
		}
		for _, task := range changed {
			if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s service) Separate(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.do(ctx, "tasks.separate", func(tx *kernel.Tx) error {
		task, err := kernel.Require(tx, kernel.Tasks, id)
		if err != nil || task.ParentID == "" {
			return err
		}
		all, err := kernel.List(tx, kernel.Tasks)
		if err != nil {
			return err
		}
		task.ParentID, task.Order = "", lastPlace(all, "")
		return kernel.Put(tx, kernel.Tasks, task)
	})
}

func (s service) AddChecklist(ctx context.Context, draft ChecklistDraft) (Outcome, error) {
	return s.several(ctx, "tasks.addChecklist", func(tx *kernel.Tx) (int, error) {
		lists := taskchecklist.Templates(tx.Today())
		i := slices.IndexFunc(lists, func(t taskchecklist.Template) bool { return t.Key == draft.Key })
		if i < 0 {
			return 0, fmt.Errorf("%w: checklist %q", kernel.ErrNotFound, draft.Key)
		}
		list := lists[i]
		var problems kernel.Problems
		if strings.TrimSpace(draft.Title) == "" {
			problems.Add("title", ProblemTitle)
		}
		if len(draft.Steps) != len(list.Steps) || slices.ContainsFunc(draft.Steps, func(s string) bool { return strings.TrimSpace(s) == "" }) {
			problems.Add("steps", ProblemSteps)
		}
		if err := problems.Err(); err != nil {
			return 0, err
		}
		task := func(id, parent, title string, due time.Time, order int) domain.Task {
			return domain.Task{ID: id, ParentID: parent, Title: strings.TrimSpace(title), Due: due, Order: order,
				Status: domain.StatusOpen, Priority: Medium, Source: domain.SourceManual}
		}
		if err := create(tx, task(draft.ID, "", draft.Title, list.Due, 0)); err != nil {
			return 0, err
		}
		for i, step := range list.Steps {
			id := fmt.Sprintf("%s-%d", draft.ID, i+1)
			if err := create(tx, task(id, draft.ID, draft.Steps[i], step.Due, i+1)); err != nil {
				return 0, err
			}
		}
		return len(list.Steps) + 1, nil
	})
}
