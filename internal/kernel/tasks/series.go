// SPDX-License-Identifier: MIT

package tasks

import (
	"reflect"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/taskrecur"
)

// complete finishes a task and creates the next one of its series, unless that one already
// exists. It reports whether the task was open.
func complete(tx *kernel.Tx, task *domain.Task) (bool, error) {
	if task.Status == domain.StatusDone {
		return false, nil
	}
	task.Status = domain.StatusDone
	next, ok := taskrecur.NextOccurrence(*task, taskrecur.NextID(task.ID), tx.Now())
	if !ok {
		return true, nil
	}
	if _, exists, err := kernel.Get(tx, kernel.Tasks, next.ID); err != nil || exists {
		return true, err
	}
	return true, kernel.Put(tx, kernel.Tasks, next)
}

// reopen makes a task open again and takes back the next one of its series, unless a person has
// changed that one: then both stay, and the person is told.
func reopen(tx *kernel.Tx, task *domain.Task) (bool, error) {
	if task.Status == domain.StatusOpen {
		return false, nil
	}
	task.Status = domain.StatusOpen
	created, ok := taskrecur.NextOccurrence(*task, taskrecur.NextID(task.ID), tx.Now())
	if !ok {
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
	if len(steps) > 1 || !untouched(*task, created, next) {
		tx.Notify(NoticeNextKept, next.Title)
		return true, nil
	}
	_, err = kernel.Delete(tx, kernel.Tasks, next.ID)
	return true, err
}

func untouched(from, created, next domain.Task) bool {
	if from.Due.IsZero() {
		next.Due = created.Due // it counted from the day the task was completed
	}
	created.Order = next.Order // moving it is not a change to its contents
	next.Due, created.Due = next.Due.UTC(), created.Due.UTC()
	return reflect.DeepEqual(created, next)
}
