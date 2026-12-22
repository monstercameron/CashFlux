// SPDX-License-Identifier: MIT

package store_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestPutTasksAtomicRollsBackOnDuplicateID(t *testing.T) {
	t.Parallel()
	st, err := store.NewMemory()
	if err != nil {
		t.Fatalf("NewMemory: %v", err)
	}
	defer st.Close()

	original := domain.Task{ID: "task-1", Title: "original", Status: domain.StatusOpen}
	if err := st.PutTask(original); err != nil {
		t.Fatalf("PutTask: %v", err)
	}
	done := original
	done.Status = domain.StatusDone
	successor := domain.Task{ID: original.ID, Title: "successor", Status: domain.StatusOpen}
	if err := st.PutTasksAtomic(done, successor); err == nil {
		t.Fatal("PutTasksAtomic succeeded with duplicate IDs, want error")
	}
	got, ok, err := st.GetTask(original.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if !ok || got.Status != original.Status || got.Title != original.Title {
		t.Fatalf("task after failed atomic write = %+v (found %v), want original %+v", got, ok, original)
	}
}
