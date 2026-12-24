// SPDX-License-Identifier: MIT

package tasks

import (
	"reflect"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/taskrecur"
)

// complete finishes a task and creates the next one of its series, unless that one already
// exists. It reports whether the task was open and the day the next one is due.
func complete(tx *kernel.Tx, task *domain.Task) (time.Time, bool, error) {
	if task.Status == domain.StatusDone {
		return time.Time{}, false, nil
	}
	task.Status, task.DoneAt = domain.StatusDone, tx.Now()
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
	return next.Due, true, kernel.Put(tx, kernel.Tasks, next)
}

// reopen makes a task open again and takes back the next one of its series, unless a person has
// changed that one: then both stay, and the person is told.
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
	steps, err := withSteps(tx, []string{next.ID})
	if err != nil {
		return false, err
	}
	if counted {
		created.Due = next.Due // it counted from a day nobody wrote down
	}
	if len(steps) > 1 || !untouched(created, next) {
		tx.Notify(NoticeNextKept, next.Title)
		return true, nil
	}
	_, err = kernel.Delete(tx, kernel.Tasks, next.ID)
	return true, err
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
