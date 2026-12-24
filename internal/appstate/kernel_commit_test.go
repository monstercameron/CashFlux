// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// What the app writes because of a command is marked, so that the undo key takes it back with the
// command instead of offering it as a change by the person.
func TestFollowUpsOfACommandAreMarked(t *testing.T) {
	for name, follow := range map[string]func(*App) error{
		"a command": func(a *App) error {
			return a.AfterKernelCommit([]store.RecordChange{{Table: "transactions", ID: "gone", Before: []byte(`{}`)}})
		},
		"an undo": (*App).AfterReversal,
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(t, false)
			a.OnTxnMutated(func() {
				if err := a.store.PutTask(domain.Task{ID: "follows", Title: "Follows"}); err != nil {
					t.Fatal(err)
				}
			})
			before, err := a.store.ChangeCursor()
			if err != nil {
				t.Fatal(err)
			}
			if err := follow(a); err != nil {
				t.Fatal(err)
			}
			_, groups, err := a.store.ChangeGroups(before)
			if err != nil || len(groups) != 1 || !groups[0].FollowsUp {
				t.Errorf("got %+v, %v", groups, err)
			}
		})
	}
}
