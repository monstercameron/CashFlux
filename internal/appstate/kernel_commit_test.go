// SPDX-License-Identifier: MIT

package appstate

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

type spyUpkeep struct {
	settles int
}

func (s *spyUpkeep) Match(context.Context) error            { return nil }
func (s *spyUpkeep) Settle(context.Context, []string) error { s.settles++; return nil }

// AfterKernelCommit and AfterReversal tell transaction observers without calling settleLoans,
// because the kernel settles loan interest inside each command (R7-specialist-11-1, -2).
func TestAfterKernelCommitSkipsSettleLoans(t *testing.T) {
	for name, follow := range map[string]func(*App) error{
		"a command": func(a *App) error {
			return a.AfterKernelCommit([]store.RecordChange{{Table: "transactions", ID: "loan-interest-car-2026-05", After: []byte(`{}`)}})
		},
		"an undo": (*App).AfterReversal,
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(t, false)
			spy := &spyUpkeep{}
			a.upkeep = spy
			if err := a.store.PutTransaction(domain.Transaction{
				ID:        "loan-interest-car-2026-05",
				AccountID: "car",
				Date:      time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC),
				Desc:      "Interest, estimated",
				Amount:    money.New(-99_90, "USD"),
			}); err != nil {
				t.Fatal(err)
			}
			observed := 0
			a.OnTxnMutated(func() { observed++ })
			if err := follow(a); err != nil {
				t.Fatal(err)
			}
			if observed != 1 {
				t.Errorf("observed = %d, want 1", observed)
			}
			if spy.settles != 0 {
				t.Errorf("settleLoans called %d times after kernel %s, want 0", spy.settles, name)
			}
		})
	}
}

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
