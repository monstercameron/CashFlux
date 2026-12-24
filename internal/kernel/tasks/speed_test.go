// SPDX-License-Identifier: MIT

package tasks_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

func seedManyTasks(tb testing.TB, f *kerneltest.Fixture, count int) {
	tb.Helper()
	today := f.Today()
	priorities := []domain.TaskPriority{domain.PriorityHigh, domain.PriorityMedium, domain.PriorityLow}
	rows := make([]domain.Task, count)
	for i := range count {
		status := domain.StatusOpen
		var doneAt time.Time
		if i%5 < 2 {
			status = domain.StatusDone
			doneAt = today.AddDate(0, 0, -(i % 90))
		}
		rows[i] = domain.Task{
			ID:       fmt.Sprintf("t%04d", i),
			Title:    fmt.Sprintf("Task %d", i+1),
			Status:   status,
			Priority: priorities[i%len(priorities)],
			Due:      today.AddDate(0, 0, (i%90)-30),
			DoneAt:   doneAt,
		}
	}
	kerneltest.Seed(tb, f, kernel.Tasks, rows...)
}

func TestTwoThousandTasksAllViews(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	seedManyTasks(t, f, 2000)
	api := tasks.New(f.Kernel)
	for _, layout := range []tasks.Layout{tasks.List, tasks.Board, tasks.Calendar} {
		page, err := api.Page(t.Context(), tasks.View{Layout: layout, PageSize: 50, Done: 20})
		if err != nil {
			t.Fatalf("layout %q: %v", layout, err)
		}
		if page.Counts.Total != 2000 || page.Counts.Done != 800 || page.Counts.Open != 1200 {
			t.Fatalf("layout %q: got counts %+v, want total=2000 done=800 open=1200", layout, page.Counts)
		}
	}
}
