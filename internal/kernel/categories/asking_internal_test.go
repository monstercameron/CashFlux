// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

func TestProposalsIgnoreUnknownWords(t *testing.T) {
	targets := []target{
		{id: "a", name: "Food", oldIcon: "other", stamp: kernel.Stamp("s1")},
		{id: "b", name: "Mystery", oldIcon: "other", stamp: kernel.Stamp("s2")},
	}
	got := proposalsFrom(targets, map[int]string{
		0: "Groceries",
		1: "NotInList",
	})
	if len(got) != 1 || got[0].ID != "a" || got[0].NewIcon != "groceries" || got[0].OldIcon != "other" {
		t.Fatalf("got %+v, want single valid proposal for a", got)
	}
}

// Whatever keeps the service from answering, a person reads what it was.
func TestAnAnswerThatDoesNotComeSaysWhy(t *testing.T) {
	blocked := func(why Blocked) error { return &aidesk.Refused{Blocked: why} }
	for err, code := range map[error]string{
		blocked(BlockedLimit): ProblemLimit, blocked(BlockedCost): ProblemCost, blocked(BlockedPrice): ProblemPrice,
		blocked(BlockedOffline): ProblemOffline, blocked(BlockedRefused): ProblemKey, blocked(BlockedOff): ProblemSettings,
		aidesk.ErrService: ProblemService, aidesk.ErrBusy: ProblemBusy, aidesk.ErrAnswer: ProblemAnswer,
	} {
		var invalid *kernel.InvalidError
		if got := notProposed(t.Context(), err); !errors.As(got, &invalid) || invalid.Problems[0].Code != code {
			t.Errorf("%v: got %v, want %s", err, got, code)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if got := notProposed(ctx, aidesk.ErrBusy); !errors.Is(got, context.Canceled) {
		t.Errorf("stopped by a person: got %v", got)
	}
}
