// SPDX-License-Identifier: MIT

package tasks

import (
	"reflect"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/taskrecur"
	"github.com/monstercameron/CashFlux/internal/tasktree"
)

// complete finishes a task and creates the next one of its series with its steps, unless that one already
// exists. It reports whether the task was open and the day the next one is due.
func complete(tx *kernel.Tx, task *domain.Task) (time.Time, bool, error) {
	if task.Status == domain.StatusDone {
		return time.Time{}, false, nil
	}
	task.Status, task.DoneAt = domain.StatusDone, tx.Now()
	if err := kernel.Put(tx, kernel.Tasks, *task); err != nil { // it comes first: the change is about this one
		return time.Time{}, false, err
	}
	next, ok := taskrecur.NextOccurrence(*task, taskrecur.NextID(task.ID), task.DoneAt)
	if !ok {
		return time.Time{}, true, nil
	}
	if existing, exists, err := kernel.Get(tx, kernel.Tasks, next.ID); err != nil {
		return time.Time{}, false, err
	} else if exists {
		if existing.Status == domain.StatusDone {
			existing.Due = time.Time{}
		}
		return calendarDay(existing.Due), true, nil
	}
	steps, err := below(tx, task.ID)
	if err != nil {
		return time.Time{}, false, err
	}
	copies, going := taskrecur.NextSteps(*task, next, steps)
	return next.Due, true, putAll(tx, slices.Concat([]domain.Task{next}, copies, going))
}

func putAll(tx *kernel.Tx, tasks []domain.Task) error {
	for _, task := range tasks {
		if err := kernel.Put(tx, kernel.Tasks, task); err != nil {
			return err
		}
	}
	return nil
}

// below returns the steps of a task and theirs, each after the one it is a step of.
func below(r kernel.Reader, id string) ([]domain.Task, error) {
	all, err := kernel.List(r, kernel.Tasks)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.Task, len(all))
	for _, task := range all {
		byID[task.ID] = task
	}
	var out []domain.Task
	for _, step := range tasktree.Descendants(all, id) {
		out = append(out, byID[step])
	}
	return out, nil
}

// reopen makes a task open again and takes back the next one of its series, unless a person has
// changed that one or its steps: then both stay, and the person is told.
func reopen(tx *kernel.Tx, task *domain.Task) (bool, error) {
	if task.Status == domain.StatusOpen {
		return false, nil
	}
	created, repeats := taskrecur.NextOccurrence(*task, taskrecur.NextID(task.ID), finishedAt(tx, *task))
	counted := task.DoneAt.IsZero() && task.Due.IsZero()
	task.Status, task.DoneAt = domain.StatusOpen, time.Time{}
	if !repeats {
		return true, nil
	}
	next, exists, err := kernel.Get(tx, kernel.Tasks, created.ID)
	if err != nil || !exists {
		return true, err
	}
	if counted {
		created.Due = next.Due // it counted from a day nobody wrote down
	}
	made, back, err := nextSteps(tx, *task, created)
	if err != nil {
		return false, err
	}
	if made == nil || !untouched(created, next) {
		tx.Notify(NoticeNextKept, next.Title)
		return true, nil
	}
	for _, id := range append(made, next.ID) {
		if _, err := kernel.Delete(tx, kernel.Tasks, id); err != nil {
			return false, err
		}
	}
	return true, putAll(tx, back)
}

// nextSteps looks at the steps of the next task of a series. made are the ids of those that were made with it, nil when
// somebody has changed one or added another. back are those that repeat by themselves, as they go back to the task before.
func nextSteps(tx *kernel.Tx, task, next domain.Task) (made []string, back []domain.Task, err error) {
	before, err := below(tx, task.ID)
	if err != nil {
		return nil, nil, err
	}
	now, err := below(tx, next.ID)
	if err != nil {
		return nil, nil, err
	}
	copies, _ := taskrecur.NextSteps(task, next, before)
	made = []string{}
	parents := map[string]string{next.ID: task.ID}
	for _, step := range before {
		parents[taskrecur.StepID(task.ID, next.ID, step.ID)] = step.ID
	}
	for _, step := range now {
		parent, direct := parents[step.ParentID]
		i := slices.IndexFunc(copies, func(copied domain.Task) bool { return copied.ID == step.ID })
		switch {
		case i >= 0 && untouched(copies[i], step):
			made = append(made, step.ID)
		case i >= 0, direct && step.Recurrence == "":
			return nil, nil, nil
		case direct:
			step.ParentID = parent
			back = append(back, step)
		}
	}
	return made, back, nil
}

// finishedAt is when a task was finished. Before that was recorded, the next task was always one
// step after the due day, which is what a task finished on its due day gets.
func finishedAt(tx *kernel.Tx, task domain.Task) time.Time {
	switch {
	case !task.DoneAt.IsZero():
		return task.DoneAt
	case !task.Due.IsZero():
		return task.Due
	default:
		return tx.Now()
	}
}

func untouched(created, next domain.Task) bool {
	created.Order = next.Order // moving it is not a change to its contents
	next.Due, created.Due = next.Due.UTC(), created.Due.UTC()
	return reflect.DeepEqual(created, next)
}
