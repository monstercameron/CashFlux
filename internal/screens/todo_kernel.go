// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// withTasks calls the to-do area of the kernel. It returns the wording of what went wrong, or ""
// when it worked. The kernel saves and redraws by itself.
func withTasks(run func(ctx context.Context, api tasks.API) error) string {
	host, err := uistate.Kernel()
	if err == nil {
		err = run(context.Background(), host.Tasks)
	}
	if err != nil {
		return uistate.KernelProblem(err)
	}
	return ""
}

// setTaskDone completes a task or opens it again.
func setTaskDone(taskID string, done bool) string {
	return withTasks(func(ctx context.Context, api tasks.API) error {
		if done {
			_, err := api.Complete(ctx, taskID)
			return err
		}
		_, err := api.Reopen(ctx, taskID)
		return err
	})
}

// removeTask asks before deleting a task along with its steps. onDone gets "" once it is gone,
// or the wording of what went wrong.
func removeTask(taskID, name string, onDone func(problem string)) {
	uistate.ConfirmModal(uistate.T("todo.deleteConfirm", name), true, func(ok bool) {
		if !ok {
			return
		}
		onDone(withTasks(func(ctx context.Context, api tasks.API) error {
			_, err := api.Remove(ctx, taskID)
			return err
		}))
	})
}

// addTaskChecklist adds a ready-made checklist in the reader's language.
func addTaskChecklist(key string) {
	var title string
	var added tasks.Outcome
	problem := withTasks(func(ctx context.Context, api tasks.API) error {
		lists, err := api.Checklists(ctx)
		if err != nil {
			return err
		}
		for _, list := range lists {
			if list.Key != key {
				continue
			}
			title = uistate.T(key, list.Due.Format("Jan 2006"))
			draft := tasks.ChecklistDraft{ID: kernel.NewID(), Key: key, Title: title}
			for _, step := range list.Steps {
				draft.Steps = append(draft.Steps, uistate.T(step.Key))
			}
			added, err = api.AddChecklist(ctx, draft)
			return err
		}
		return nil
	})
	if problem != "" {
		uistate.PostNotice(problem, true)
		return
	}
	uistate.PostKernelUndo(uistate.T("todo.checklistAdded", title, added.Tasks-1), added.Receipt)
}

// taskStamp identifies the version of a task a form was opened with.
func taskStamp(taskID string) (stamp kernel.Stamp) {
	if taskID == "" {
		return ""
	}
	_ = withTasks(func(ctx context.Context, api tasks.API) error {
		details, err := api.Open(ctx, taskID)
		stamp = details.Stamp
		return err
	})
	return stamp
}
