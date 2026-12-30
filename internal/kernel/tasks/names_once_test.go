// SPDX-License-Identifier: MIT

package tasks

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// singleReads counts the records that are read one by one, by table.
type singleReads struct {
	kernel.Storage
	of map[string]int
}

func (s *singleReads) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	s.of[table]++
	return s.Storage.Get(ctx, at, table, id)
}

// TestTheNamesOfLinkedRecordsAreReadTogether shows that the page does not ask the store for every account,
// budget and goal a to-do is about, and says the same names as a look at each of them.
func TestTheNamesOfLinkedRecordsAreReadTogether(t *testing.T) {
	f := kerneltest.New(t)
	all := seedParityTasks(t, f)
	store := &singleReads{Storage: f.Store, of: map[string]int{}}
	k, err := kernel.New(kernel.Config{Storage: store, Clock: f.Clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}
	page, err := New(k).Page(t.Context(), View{Done: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"accounts", "budgets", "goals"} {
		if n := store.of[table]; n > 0 {
			t.Errorf("%d records of %s were read one by one", n, table)
		}
	}
	shown := map[string]Link{}
	for _, section := range page.Sections {
		for _, row := range section.Rows {
			shown[row.ID] = row.Link
		}
	}
	linked := 0
	_, err = kernel.Query(t.Context(), k, func(r kernel.Reader) (struct{}, error) {
		for _, task := range all {
			if task.RelatedID == "" || task.RelatedType == ToReview {
				continue
			}
			name, there, err := recordName(r, task.RelatedType, task.RelatedID)
			if err != nil {
				return struct{}{}, err
			}
			linked++
			if want := (Link{Kind: task.RelatedType, ID: task.RelatedID, Name: name, Missing: !there}); shown[task.ID] != want {
				t.Errorf("%s: the page says %+v, the record %+v", task.ID, shown[task.ID], want)
			}
		}
		return struct{}{}, nil
	})
	if err != nil || linked < 6 {
		t.Fatalf("%d linked to-dos, %v", linked, err)
	}
}
