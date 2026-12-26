// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
)

type recomputeGoalsAPI struct {
	goals.API
	saved atomic.Bool
}

func (r *recomputeGoalsAPI) SetAsideAll(ctx context.Context, plan goals.Plan) (kernel.Receipt, error) {
	receipt, err := r.API.SetAsideAll(ctx, plan)
	if err == nil {
		r.saved.Store(true)
	}
	return receipt, err
}

func TestSetAsideToastKeepsSavedAmountAfterRecompute(t *testing.T) {
	var api *recomputeGoalsAPI
	s := open(t, "/goals?open=aside", func(f *fake) {
		api = &recomputeGoalsAPI{API: f.API}
		f.API = api
		f.propose = func(p *goals.Proposal) {
			if api.saved.Load() {
				// Simulate post-commit refresh returning the original suggested total instead of what was typed.
				p.Total.Amount = usd(650_00)
			}
		}
	})
	s.drawerSays("Add $6.37 of round-ups to Japan trip", "In Rainy Day Savings")
	s.enter("Japan trip", "111.11")
	s.WaitFor("the kernel to be asked with typed amount", func() bool {
		s.api.mu.Lock()
		defer s.api.mu.Unlock()
		return slices.ContainsFunc(s.api.asked, func(a goals.ProposalAsk) bool { return a.Amounts["japan"] != nil && *a.Amounts["japan"] == usd(111_11) })
	})
	s.pressSubmit()
	s.WaitFor("the plan", s.api.called("all"))
	s.closes()
	s.WaitFor("saved toast", func() bool { return strings.Contains(s.Text(), " set aside") })
	if strings.Contains(s.Text(), "$650 set aside") {
		t.Fatalf("confirmation toast mutated to recomputed suggested amount $650: %s", s.Text())
	}
}
