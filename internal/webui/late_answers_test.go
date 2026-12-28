// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// late holds one question of a form back until a newer one has its answer, as a slow computer can.
type late struct {
	holds             atomic.Bool
	asked, goOn, over chan struct{}
}

func newLate() *late {
	return &late{asked: make(chan struct{}), goOn: make(chan struct{}), over: make(chan struct{})}
}

func answered[T any](l *late, answer func() (T, error)) (T, error) {
	if !l.holds.CompareAndSwap(true, false) {
		return answer()
	}
	defer close(l.over)
	close(l.asked)
	<-l.goOn
	return answer()
}

type lateBudgets struct {
	budgets.API
	*late
}

func (l lateBudgets) CoverOffer(ctx context.Context, ask budgets.CoverAsk) (budgets.CoverOffer, error) {
	return answered(l.late, func() (budgets.CoverOffer, error) { return l.API.CoverOffer(ctx, ask) })
}

func (l lateBudgets) AdjustPreview(ctx context.Context, by budgets.Adjustment) (budgets.AdjustPreview, error) {
	return answered(l.late, func() (budgets.AdjustPreview, error) { return l.API.AdjustPreview(ctx, by) })
}

type lateGoals struct {
	goals.API
	*late
}

func (l lateGoals) Outcome(ctx context.Context, ask goals.OutcomeAsk) (goals.Outcome, error) {
	return answered(l.late, func() (goals.Outcome, error) { return l.API.Outcome(ctx, ask) })
}

type lateRules struct {
	rules.API
	*late
}

func (l lateRules) Try(ctx context.Context, d rules.Draft) (rules.Trial, error) {
	return answered(l.late, func() (rules.Trial, error) { return l.API.Try(ctx, d) })
}

type lateSettings struct {
	settings.API
	*late
}

func (l lateSettings) CheckLook(ctx context.Context, look settings.Look) ([]settings.Contrast, error) {
	return answered(l.late, func() ([]settings.Contrast, error) { return l.API.CheckLook(ctx, look) })
}

// Two changes come from elsewhere, one right after the other, while a form is open. The question that the first of them
// asked is answered last. The form goes on to say what the second answer said, not only when somebody types again.
func TestALateAnswerChangesNothingInAForm(t *testing.T) {
	for address, slow := range map[string]func(*apphost.Host, *late){
		"/budgets?cover=b-groc":                  func(h *apphost.Host, l *late) { h.Budgets = lateBudgets{h.Budgets, l} },
		"/budgets?cover=all":                     func(h *apphost.Host, l *late) { h.Budgets = lateBudgets{h.Budgets, l} },
		"/budgets?open=adjust&by=500":            func(h *apphost.Host, l *late) { h.Budgets = lateBudgets{h.Budgets, l} },
		"/goals?edit=g-trip":                     func(h *apphost.Host, l *late) { h.Goals = lateGoals{h.Goals, l} },
		"/rules?edit=r1":                         func(h *apphost.Host, l *late) { h.Rules = lateRules{h.Rules, l} },
		"/settings?view=appearance&open=colours": func(h *apphost.Host, l *late) { h.Settings = lateSettings{h.Settings, l} },
	} {
		t.Run(address, func(t *testing.T) {
			c, l := followed(t, nil), newLate()
			slow(c.host, l)
			s := c.open(t, address, "en")
			want := s.said() + s.holds()
			another := func(n int) {
				c.elsewhere(t, change{"a to-do", func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Tasks, domain.Task{ID: fmt.Sprint("late", n), Title: "Call the bank"})
				}})
			}
			l.holds.Store(true)
			another(1)
			<-l.asked
			another(2)
			s.settle()
			close(l.goOn)
			<-l.over
			// What a late answer did wrong it did a moment after it came. Without this a fault could be missed, and
			// nothing right fails.
			time.Sleep(20 * time.Millisecond)
			s.settle()
			if was := s.said() + s.holds(); was != want {
				t.Errorf("after a late answer:\n%s", differs(was, want))
			}
		})
	}
}
