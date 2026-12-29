// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

type heldAPI struct {
	recurring.API
	rev       *recurring.Review
	gate      chan struct{}
	mu        sync.Mutex
	payCalls  int
	trackIDs  []string
	skipCalls int
}

func (h *heldAPI) Review(ctx context.Context) (recurring.Review, error) {
	if h.rev != nil {
		return *h.rev, nil
	}
	return h.API.Review(ctx)
}

func (h *heldAPI) Pay(ctx context.Context, p recurring.Payment) (recurring.Paid, error) {
	h.mu.Lock()
	h.payCalls++
	first := h.payCalls == 1
	h.mu.Unlock()
	if first && h.gate != nil {
		<-h.gate
	}
	return h.API.Pay(ctx, p)
}

func (h *heldAPI) Track(ctx context.Context, ch recurring.Charge) (kernel.Receipt, error) {
	h.mu.Lock()
	h.trackIDs = append(h.trackIDs, ch.ID)
	first := len(h.trackIDs) == 1
	h.mu.Unlock()
	if first && h.gate != nil {
		<-h.gate
	}
	return h.API.Track(ctx, ch)
}

func (h *heldAPI) Skip(ctx context.Context, id string, due time.Time) (kernel.Receipt, error) {
	h.mu.Lock()
	h.skipCalls++
	first := h.skipCalls == 1
	h.mu.Unlock()
	if first && h.gate != nil {
		<-h.gate
	}
	return h.API.Skip(ctx, id, due)
}

func TestDoubleClickActionsRunOnce(t *testing.T) {
	t.Run("mark as paid", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		gate := make(chan struct{})
		api := &heldAPI{API: recurring.New(app.Kernel), gate: gate}
		s := app.Open(t, "/recurring", "/recurring", page.Page(api), page.Copy)
		s.WaitFor("power row", has(s, "City Power"))
		btn := s.Find("button", "Mark as paid: City Power")
		s.User.Click(btn)
		s.User.Click(btn)
		close(gate)
		s.WaitFor("paid toast", has(s, "City Power"))
		time.Sleep(150 * time.Millisecond)

		api.mu.Lock()
		calls := api.payCalls
		api.mu.Unlock()
		if calls != 1 {
			t.Fatalf("Pay called %d times on double click, want 1", calls)
		}
		for _, el := range s.QueryAll("[role=status], [role=alert]") {
			if txt := strings.TrimSpace(el.Text()); strings.Contains(txt, "already marked as paid") {
				t.Fatalf("unexpected contradictory toast: %q", txt)
			}
		}
	})

	t.Run("add finding creates one bill and allows adding another", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		gate := make(chan struct{})
		rev := recurring.Review{
			Count: 2,
			Found: []recurring.Found{
				{
					Signature: "sig-stream", Name: "StreamBox", Certainty: recurring.Likely,
					Amount: usd(-14_99), Low: usd(-14_99), High: usd(-14_99),
					Rhythm: "monthly", Cadence: domain.CadenceMonthly, Day: 10, Count: 3,
					AccountID: "checking", First: day(1, 10), Last: day(3, 10),
					Charges: []recurring.Seen{{TransactionID: "c1", Payee: "StreamBox", Day: day(3, 10), Amount: usd(-14_99)}},
				},
				{
					Signature: "sig-cloud", Name: "CloudBox", Certainty: recurring.Likely,
					Amount: usd(-9_99), Low: usd(-9_99), High: usd(-9_99),
					Rhythm: "monthly", Cadence: domain.CadenceMonthly, Day: 12, Count: 3,
					AccountID: "checking", First: day(1, 12), Last: day(3, 12),
					Charges: []recurring.Seen{{TransactionID: "c2", Payee: "CloudBox", Day: day(3, 12), Amount: usd(-9_99)}},
				},
			},
		}
		api := &heldAPI{API: recurring.New(app.Kernel), rev: &rev, gate: gate}
		s := app.Open(t, "/recurring", "/recurring?open=check", page.Page(api), page.Copy)
		s.WaitFor("findings shown", has(s, "StreamBox", "CloudBox"))
		btn := s.Find("button", "Add: StreamBox")
		other := s.Find("button", "Add: CloudBox")
		s.User.Click(btn)
		s.User.Click(btn)
		s.User.Click(other)
		close(gate)
		s.WaitFor("added toast", has(s, "CloudBox added"))
		time.Sleep(150 * time.Millisecond)

		all := kerneltest.All(t, app.Fixture, kernel.Recurring)
		streamCount, cloudCount := 0, 0
		for _, r := range all {
			switch r.Label {
			case "StreamBox":
				streamCount++
			case "CloudBox":
				cloudCount++
			}
		}
		api.mu.Lock()
		ids := append([]string(nil), api.trackIDs...)
		api.mu.Unlock()
		if len(ids) != 2 || streamCount != 1 || cloudCount != 1 {
			t.Fatalf("Track called %d times (%v); StreamBox=%d CloudBox=%d; want 2 calls, 1 each", len(ids), ids, streamCount, cloudCount)
		}
	})

	t.Run("skip absent income", func(t *testing.T) {
		items := append(bills(), item("latepay", "Freelance", 500_00, day(3, 5)))
		app := household(t, 2_380_00, items...)
		gate := make(chan struct{})
		api := &heldAPI{API: recurring.New(app.Kernel), gate: gate}
		s := app.Open(t, "/recurring", "/recurring?open=check", page.Page(api), page.Copy)
		s.WaitFor("absent shown", has(s, "Freelance"))
		btn := s.Find("button", "It did not come: Freelance")
		if btn == nil {
			t.Fatalf("skip button not found; page=%q", s.Text())
		}
		s.User.Click(btn)
		s.User.Click(btn)
		close(gate)
		s.WaitFor("skipped toast", has(s, "Freelance is left out this time"))
		time.Sleep(150 * time.Millisecond)

		api.mu.Lock()
		calls := api.skipCalls
		api.mu.Unlock()
		if calls != 1 {
			t.Fatalf("Skip called %d times on double click, want 1", calls)
		}
		for _, el := range s.QueryAll("[role=status], [role=alert]") {
			if txt := strings.TrimSpace(el.Text()); strings.Contains(txt, "is not due on") {
				t.Fatalf("unexpected error toast: %q", txt)
			}
		}
	})
}
