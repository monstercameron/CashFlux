// SPDX-License-Identifier: MIT

package tasks_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

// The other device can add a step to a task that this one deleted. The step goes on alone.
func TestForgetParents(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "whole", Title: "Move", Status: domain.StatusOpen},
		domain.Task{ID: "step", Title: "Pack", Status: domain.StatusOpen, ParentID: "whole"},
		domain.Task{ID: "late", Title: "Call", Status: domain.StatusOpen, ParentID: "gone"})
	change(t, f, func(tx *kernel.Tx) error { return tasks.ForgetParents(tx, map[string]bool{"gone": true}) })
	for _, task := range kerneltest.All(t, f, kernel.Tasks) {
		if want := map[string]string{"step": "whole"}[task.ID]; task.ParentID != want {
			t.Errorf("%s is a step of %q, want %q", task.ID, task.ParentID, want)
		}
	}
}
