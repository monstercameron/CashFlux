// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

const cent = aicost.PerCent

// limited has a picture to read, a limit for the month in dollars, and a service that can cost so much.
func limited(t *testing.T, limit float64, atMost int64, priced bool) (home, *helper) {
	t.Helper()
	h, s := newHome(t).withService()
	if _, err := h.s.Read(t.Context(), "photo", File{Name: "receipt.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	h.limit(limit)
	s.terms.AtMost, s.terms.Priced = atMost, priced
	return h, s
}

func (h home) limit(dollars float64) {
	h.Helper()
	h.ok(h.s.do(h.Context(), "test.limit", func(tx *kernel.Tx) error {
		settings, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		settings.AISpendCapUSD = dollars
		return kernel.PutSettings(tx, settings)
	}))
}

// spent is what reading files cost this month, in billionths of a dollar, and how often it was booked.
func (h home) spent() (cost int64, calls int) {
	h.Helper()
	settings, err := kernel.Query(h.Context(), h.Kernel, kernel.Settings)
	if err != nil {
		h.Fatal(err)
	}
	for _, use := range aispend.NewLedger(settings.AISpend).Month(h.Kernel.Now()).ByFeature {
		if use.Feature != spentOn {
			h.Errorf("booked under %q", use.Feature)
		}
		cost, calls = cost+int64(use.CostUSD*aicost.PerDollar+0.5), calls+use.Calls
	}
	return cost, calls
}

// The limit decides before anything is offered, and says which way it is in the way.
func TestTheLimitForTheMonth(t *testing.T) {
	for name, c := range map[string]struct {
		limit  float64
		atMost int64
		priced bool
		want   Blocked
	}{
		"no limit":              {0, 900 * cent, true, ""},
		"no limit and no price": {0, 0, false, ""},
		"it fits exactly":       {0.05, 5 * cent, true, ""},
		"it can be more":        {0.05, 5*cent + 1, true, BlockedCost},
		"no price":              {0.05, 0, false, BlockedPrice},
	} {
		h, s := limited(t, c.limit, c.atMost, c.priced)
		if o := h.offer("photo", AskRead); o.Blocked != c.want || (o.Agreed == "") != (c.want != "") || len(s.got) != 0 {
			t.Errorf("%s: got %+v", name, o)
		}
	}
}

// What was agreed to is not sent when the limit does not allow it any more.
func TestTheLimitIsAskedAgainBeforeSending(t *testing.T) {
	h, s := limited(t, 0.10, 5*cent, true)
	agreed := h.offer("photo", AskRead).Agreed
	h.limit(0.04)
	_, err := h.s.ReadWithService(t.Context(), "photo", agreed)
	refused(t, err, ProblemCost)
	if cost, calls := h.spent(); len(s.got) != 0 || cost != 0 || calls != 0 || !h.review("photo").Unread {
		t.Errorf("%d requests, %d booked %d times", len(s.got), cost, calls)
	}
}

func TestWhatAnAnswerCostIsBooked(t *testing.T) {
	broken := errors.New("broken")
	for name, c := range map[string]struct {
		reached      bool
		tokens, cost int64
		err          error
		answer       string
		want         int64
		calls        int
	}{
		"counted":                      {true, 1200, 2 * cent, nil, photo, 2 * cent, 1},
		"not counted":                  {true, 0, 0, nil, photo, 5 * cent, 1},
		"counted, and of no use":       {true, 1200, 2 * cent, nil, "I cannot read this.", 2 * cent, 1},
		"broke off":                    {true, 0, 0, broken, "", 5 * cent, 1},
		"the service was not reached":  {false, 0, 0, aidesk.ErrOffline, "", 0, 0},
		"the key was not accepted":     {false, 0, 0, aidesk.ErrKey, "", 0, 0},
		"trouble before any work":      {false, 0, 0, aidesk.ErrBusy, "", 0, 0},
		"trouble after it had started": {true, 0, 0, aidesk.ErrBusy, "", 5 * cent, 1},
	} {
		h, s := limited(t, 0.10, 5*cent, true)
		s.reached, s.tokens, s.cost, s.err, s.answer = c.reached, c.tokens, c.cost, c.err, c.answer
		// While a request is under way, what it can cost is taken.
		s.before = func() {
			s.terms.AtMost = 5*cent + 1
			if o := h.offer("photo", AskRead); o.Blocked != BlockedCost {
				t.Errorf("%s: a second one is %+v while the first is under way", name, o)
			}
		}
		_, err := h.s.ReadWithService(t.Context(), "photo", h.offer("photo", AskRead).Agreed)
		if (err == nil) != (c.err == nil && c.answer == photo) {
			t.Errorf("%s: %v", name, err)
		}
		if cost, calls := h.spent(); cost != c.want || calls != c.calls {
			t.Errorf("%s: booked %d in %d, want %d in %d", name, cost, calls, c.want, c.calls)
		}
	}
}

// Somebody who stops waiting still pays for what the service may have done.
func TestAStoppedRequestIsBooked(t *testing.T) {
	h, s := limited(t, 0.10, 5*cent, true)
	stopped, stop := context.WithCancel(t.Context())
	s.before, s.reached, s.err = stop, true, context.Canceled
	if _, err := h.s.ReadWithService(stopped, "photo", h.offer("photo", AskRead).Agreed); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if cost, calls := h.spent(); cost != 5*cent || calls != 1 {
		t.Errorf("booked %d in %d", cost, calls)
	}
}

// Once the month's limit is reached, nothing more is offered or sent.
func TestWhenTheLimitIsReached(t *testing.T) {
	h, s := limited(t, 0.05, 5*cent, true)
	h.ok(h.s.do(t.Context(), "test.book", func(tx *kernel.Tx) error {
		return aibudget.Book(tx, spentOn, 1000, 5*cent, true)
	}))
	if o := h.offer("photo", AskRead); o.Blocked != BlockedLimit || o.Agreed != "" || len(s.got) != 0 {
		t.Errorf("got %+v", o)
	}
}

// An answer that arrives after the request was given up on and booked at its most is still read, and not booked twice.
func TestALateAnswerAfterSettlingIsStillRead(t *testing.T) {
	h, s := limited(t, 0.20, 5*cent, true)
	s.reached, s.tokens, s.cost, s.answer = true, 1200, 2*cent, photo
	s.before = func() {
		h.Clock.Set(h.Kernel.Now().Add(aibudget.OpenFor + time.Minute))
		h.ok(h.s.do(t.Context(), "test.settle", func(tx *kernel.Tx) error {
			if err := aibudget.Begin(tx, aibudget.Request{ID: "other", Feature: spentOn, AtMost: cent, Priced: true}); err != nil {
				return err
			}
			return aibudget.End(tx, "other", aibudget.Outcome{Reached: false})
		}))
	}
	if _, err := h.s.ReadWithService(t.Context(), "photo", h.offer("photo", AskRead).Agreed); err != nil {
		t.Fatalf("got %v", err)
	}
	if h.review("photo").Unread {
		t.Error("the late answer was not read")
	}
	if cost, calls := h.spent(); cost != 5*cent || calls != 1 {
		t.Errorf("booked %d in %d, want %d in 1", cost, calls, 5*cent)
	}
}
