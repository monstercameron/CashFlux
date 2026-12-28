// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// start has the household of these tests as its example.
type start struct {
	example    dashboard.API
	kept, open bool
	asked      atomic.Int32
}

func (s *start) Example(ctx context.Context) (dashboard.Page, error) {
	return s.example.Page(ctx, dashboard.View{})
}
func (s *start) OpenExample(context.Context) (kernel.Receipt, error) {
	s.asked.Add(1)
	return kernel.Receipt{}, nil
}
func (s *start) IsExample(context.Context) (bool, error) { return s.open, nil }
func (s *start) Kept() bool                              { return s.kept }

func (h home) with(t *testing.T, s *start) *webuitest.Screen {
	t.Helper()
	return h.Open(t, "/", "/", page.New(h.api, page.Commands{Start: s}), page.Copy)
}

// A new person finds both ways in, what Home says for the example, marked as one, and how far they are.
func TestTheFirstView(t *testing.T) {
	begin := &start{example: household(t).api}
	s := empty(t).with(t, begin)
	s.WaitFor("the invitation", has(s, "See what you can spend, after your bills and goals."))
	leads(t, s, "Set up in a few minutes", "/setup")
	s.WaitFor("the example", has(s, "Worked out for a made-up household."))
	for _, text := range []string{"Example", "Electricity", "0 of 4 done", "So that CashFlux knows what you have.", "Needs an account first",
		"You need no sign-up", "This version does not save yet"} {
		if !strings.Contains(s.Text(), text) {
			t.Errorf("%q is missing on the first view", text)
		}
	}
	leads(t, s, "Add an account", "/setup")
	leads(t, s, "Set a budget", "/budgets?open=new")
	for _, link := range s.QueryAll("a") {
		if link.Text() == "Add a transaction" {
			t.Error("a transaction can be added before there is an account")
		}
	}
	if len(s.QueryAll(`[data-showpiece="example"]`)) != 1 {
		t.Error("the picture of the example is missing")
	}
	s.Press("button", "Look around in a sample household")
	s.WaitFor("the example to be asked for", func() bool { return begin.asked.Load() == 1 })
}

// slowExample has the example only when the test lets it.
type slowExample struct {
	start
	gate chan struct{}
}

func (s *slowExample) Example(ctx context.Context) (dashboard.Page, error) {
	<-s.gate
	return s.start.Example(ctx)
}

// The first steps stand below the example on a phone. They were pushed down by 313 px, off the screen, when it came.
func TestTheFirstStepsStandStillWhileTheExampleIsWorkedOut(t *testing.T) {
	begin := &slowExample{start{example: household(t).api}, make(chan struct{})}
	h := empty(t)
	s := h.Open(t, "/", "/", page.New(h.api, page.Commands{Start: begin}), page.Copy)
	s.WaitFor("the first steps", has(s, "0 of 4 done"))
	if lines := len(s.QueryAll(`section [aria-busy="true"] [data-shape]`)); lines < 27 {
		t.Errorf("%d lines wait for the example, which is as high as 27", lines)
	}
	close(begin.gate)
	s.WaitFor("the example", has(s, "Worked out for a made-up household."))
}

func TestWhatIsSaidAboutTheData(t *testing.T) {
	s := empty(t).with(t, &start{example: household(t).api, kept: true})
	s.WaitFor("where it is", has(s, "Your data is stored on this device."))
	if strings.Contains(s.Text(), "does not save") {
		t.Error("the page says that nothing is kept")
	}
}

// The step after the first account can be taken, and what is done says so.
func TestStepsMoveOn(t *testing.T) {
	h := empty(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, checking(200000))
	s := h.with(t, &start{example: household(t).api})
	s.WaitFor("the steps", has(s, "1 of 4 done"))
	leads(t, s, "Add a transaction", "/transactions?open=new")
	if text := s.Text(); strings.Contains(text, "Needs an account first") || strings.Contains(text, "Look around in") {
		t.Errorf("Home speaks as if there were no account:\n%s", text)
	}
}

// Nobody takes the figures of the example for their own.
func TestTheExampleSaysThatItIsOne(t *testing.T) {
	s := household(t).with(t, &start{open: true})
	s.WaitFor("the notice", has(s, "You are looking at a sample household. Nothing here is yours."))
	leads(t, s, "Start with your own", "/setup")
}

// gatedStart holds IsExample until gate is closed so a test can verify Home never paints its body
// ahead of the sample-household notice (R7-13-7).
type gatedStart struct {
	start
	once   sync.Once
	called chan struct{}
	gate   chan struct{}
}

func (g *gatedStart) IsExample(ctx context.Context) (bool, error) {
	g.once.Do(func() { close(g.called) })
	select {
	case <-g.gate:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return g.open, nil
}

func TestExampleNoticeLoadsWithHomeData(t *testing.T) {
	begin := &gatedStart{start: start{open: true}, called: make(chan struct{}), gate: make(chan struct{})}
	h := household(t)
	s := h.Open(t, "/", "/", page.New(h.api, page.Commands{Start: begin}), page.Copy)
	defer func() {
		select {
		case <-begin.gate:
		default:
			close(begin.gate)
		}
	}()
	select {
	case <-begin.called:
	case <-time.After(2 * time.Second):
		t.Fatal("IsExample was not called during Home load")
	}
	s.Flush()
	if len(s.QueryAll("[data-showpiece]")) != 0 {
		t.Fatal("Home rendered its cash showpiece before IsExample finished, which causes a late notice shift")
	}
	close(begin.gate)
	s.WaitFor("notice and showpiece together", func() bool {
		return strings.Contains(s.Text(), "You are looking at a sample household.") && len(s.QueryAll("[data-showpiece]")) > 0
	})
}

// Empty Home's primary and secondary entry buttons carry their leading signs like every other button.
func TestWelcomeButtonsHaveSigns(t *testing.T) {
	s := empty(t).with(t, &start{example: household(t).api})
	s.WaitFor("the invitation", has(s, "See what you can spend, after your bills and goals."))
	for _, id := range []string{"#first", "#example"} {
		if len(s.QueryAll(id+" svg")) == 0 {
			t.Errorf("%s button is missing its leading sign", id)
		}
	}
}
