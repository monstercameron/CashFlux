// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// lateReply is an answer that comes although nobody wants it any more, with a change in it.
const lateReply = "Too late."

// overtaken lets something happen while the service works on an answer. The service then answers all the
// same, as if nothing could stop it, and overtaken reports whether it was told to stop.
func (h *home) overtaken(during func()) (stopped *bool) {
	stopped = new(bool)
	h.service.answer = func(ctx context.Context, r aidesk.Talk, words func(string)) (aidesk.Answer, error) {
		words("Too")
		during()
		*stopped = ctx.Err() != nil
		return says(lateReply, call("add_task", `{"title":"Call the bank"}`))(ctx, r, words)
	}
	return stopped
}

// unused checks that a late answer stays without effect: it is Stopped and proposes nothing, no other
// request follows it, and what the service gets later does not hold it.
func (h *home) unused(t *testing.T, conversation, answer string) {
	t.Helper()
	got := h.message(t, conversation, answer)
	if got.State != Stopped || got.Proposal != nil || got.Problem != nil {
		t.Errorf("%+v", got)
	}
	kept := must(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (int, error) {
		names, err := kernel.Names(r, kernel.Values)
		n := 0
		for _, name := range names {
			if strings.HasPrefix(name, keyProposal) {
				n++
			}
		}
		return n, err
	}))(t)
	if kept != 0 || len(h.made) != 0 {
		t.Errorf("%d proposals are kept, and %d changes made", kept, len(h.made))
	}
	if len(h.service.asked) != 1 {
		t.Errorf("asked %d times", len(h.service.asked))
	}
	if got := h.spending(t); got.Open != 0 || got.Booked == 0 {
		t.Errorf("what was sent is not booked: %+v", got)
	}
	if err := h.RunDue(t.Context()); err != nil || len(h.service.asked) != 1 {
		t.Errorf("%v, asked %d times", err, len(h.service.asked))
	}
}

// Somebody takes the consent back, switches AI off or stops the answer while it is on its way.
func TestALateAnswerHasNoEffect(t *testing.T) {
	for name, c := range map[string]struct {
		share  Share
		during func(t *testing.T, h *home, stop func())
		// tells says that the request itself is ended by this area. Package ai ends one when AI is
		// switched off, and another device ends none.
		tells bool
	}{
		"nothing is allowed any more": {Totals, func(t *testing.T, h *home, _ func()) { must(h.Allow(t.Context(), "c", Nothing))(t) }, true},
		"only totals are allowed":     {Detail, func(t *testing.T, h *home, _ func()) { must(h.Allow(t.Context(), "c", Totals))(t) }, true},
		"taken back somewhere else": {Totals, func(t *testing.T, h *home, _ func()) {
			h.do(t, func(tx *kernel.Tx) error {
				talk, err := kernel.Require(tx, kernel.Conversations, "c")
				if err != nil {
					return err
				}
				talk.Share = string(Nothing)
				return kernel.Put(tx, kernel.Conversations, talk)
			})
		}, false},
		"AI is off":               {Totals, func(_ *testing.T, h *home, _ func()) { h.service.connection.State = Off }, false},
		"there is no service":     {Totals, func(_ *testing.T, h *home, _ func()) { h.service.connection.State = NoService }, false},
		"another service":         {Totals, func(_ *testing.T, h *home, _ func()) { h.service.connection.Address = "https://ai.example" }, false},
		"nobody knows about it":   {Totals, func(_ *testing.T, h *home, _ func()) { h.service.unknown = errDisk }, false},
		"the person presses Stop": {Detail, func(_ *testing.T, _ *home, stop func()) { stop() }, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t)
			before := h.service.connection
			h.put(t, "c", "q", unknownQuestion)
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			stopped := h.overtaken(func() { c.during(t, h, stop) })
			p := must(h.Preview(t.Context(), "q-a", c.share))(t)
			must(h.Send(ctx, Sending{MessageID: "q-a", Share: c.share, Stamp: p.Stamp}, nil))(t)
			if *stopped != c.tells {
				t.Errorf("the request was stopped: %v", *stopped)
			}
			h.service.connection, h.service.unknown = before, nil
			h.unused(t, "c", "q-a")
			// The next question has to be agreed to again, and goes without the late answer.
			h.service.answer = says("Because.")
			h.put(t, "c", "q2", unknownQuestion)
			if must(h.Conversation(t.Context(), "c"))(t).Share == Nothing {
				_, err := h.Send(t.Context(), Sending{MessageID: "q2-a", Share: c.share}, nil)
				isError(t, err, kernel.ErrConflict)
			}
			h.send(t, "q2-a", c.share)
			if text := sentText(h.service.asked[1]); len(h.service.asked) != 2 || strings.Contains(text, lateReply) {
				t.Errorf("asked %d times, the last time with %s", len(h.service.asked), text)
			}
		})
	}
}

// What does not take anything back leaves a request alone.
func TestARequestThatIsStillWanted(t *testing.T) {
	for name, during := range map[string]func(t *testing.T, h *home){
		"more is allowed":      func(t *testing.T, h *home) { must(h.Allow(t.Context(), "c", Detail))(t) },
		"the same is allowed":  func(t *testing.T, h *home) { must(h.Allow(t.Context(), "c", Totals))(t) },
		"another conversation": func(t *testing.T, h *home) { must(h.Allow(t.Context(), "other", Nothing))(t) },
		"a helper":             func(t *testing.T, h *home) { must(h.Allow(t.Context(), string(HelperWeek), Nothing))(t) },
		"something that is not there": func(t *testing.T, h *home) {
			_, err := h.Allow(t.Context(), "", Nothing)
			isError(t, err, kernel.ErrNotFound)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t)
			h.put(t, "c", "q", unknownQuestion)
			h.put(t, "other", "q2", unknownQuestion)
			stopped := h.overtaken(func() { during(t, h) })
			if got := h.send(t, "q-a", Totals); *stopped || got.State != Done || got.Proposal == nil {
				t.Errorf("stopped: %v, %+v", *stopped, got)
			}
		})
	}
}

// A helper that is switched off, or may see nothing any more, does not leave the answer it waits for.
func TestALateAnswerOfAHelper(t *testing.T) {
	week := string(HelperWeek)
	for name, c := range map[string]struct {
		id     string
		often  Often
		during func(t *testing.T, h *home)
		tells  bool
	}{
		"nothing is allowed any more": {week, Weekly, func(t *testing.T, h *home) { must(h.Allow(t.Context(), week, Nothing))(t) }, true},
		"it is switched off":          {week, Weekly, func(t *testing.T, h *home) { must(h.SetHelper(t.Context(), week, Never))(t) }, true},
		"it is switched off somewhere else": {week, Weekly, func(t *testing.T, h *home) {
			h.do(t, func(tx *kernel.Tx) error {
				return setHelper(tx, week, func(agreed *smart.Helper) { agreed.Often = string(Never) })
			})
		}, false},
		"its workflow is gone": {workflowHelper + "w", WithWorkflow, func(t *testing.T, h *home) {
			h.do(t, func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Workflows, "w"); return err })
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t)
			kerneltest.Seed(t, h.Fixture, kernel.Workflows, workflow.Workflow{ID: "w", Name: "Friday", Actions: []workflow.Action{{Kind: workflow.ActionAgentRun, Prompt: "How are we?"}}})
			must(h.Allow(t.Context(), c.id, Totals))(t)
			must(h.SetHelper(t.Context(), c.id, c.often))(t)
			stopped := h.overtaken(func() { c.during(t, h) })
			if c.often == WithWorkflow {
				must(h.AskWorkflow(t.Context(), "w", "And now?"))(t)
			} else {
				h.Clock.Set(h.Clock.Now().AddDate(0, 0, 7))
				if err := h.RunDue(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if *stopped != c.tells {
				t.Errorf("the request was stopped: %v", *stopped)
			}
			left := must(h.Page(t.Context(), View{}))(t).Conversations
			if len(left) != 1 {
				t.Fatalf("%+v", left)
			}
			h.unused(t, left[0].ID, must(h.Conversation(t.Context(), left[0].ID))(t).Messages[1].ID)
		})
	}
}

// A conversation that is removed takes its request with it.
func TestRemovingEndsTheRequest(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	stopped := h.overtaken(func() { must(h.Remove(t.Context(), "c"))(t) })
	p := must(h.Preview(t.Context(), "q-a", Totals))(t)
	_, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals, Stamp: p.Stamp}, nil)
	isError(t, err, kernel.ErrNotFound)
	if !*stopped || len(h.service.asked) != 1 {
		t.Errorf("stopped: %v, asked %d times", *stopped, len(h.service.asked))
	}
}

// noted is told of every command that is done.
type noted func(command string)

func (n noted) Committed(_ context.Context, receipt kernel.Receipt) { n(receipt.Command) }

// Who stops, or takes the consent back, between "Send" and the request sends nothing and pays nothing.
func TestStoppedBeforeItWasSent(t *testing.T) {
	for name, during := range map[string]func(h *home, stop func()) error{
		"the person presses Stop":     func(_ *home, stop func()) error { stop(); return nil },
		"nothing is allowed any more": func(h *home, _ func()) error { _, err := h.Allow(context.Background(), "c", Nothing); return err },
	} {
		t.Run(name, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var h *home
			h = household(t, func(c *kernel.Config) {
				c.Observers = append(c.Observers, noted(func(command string) {
					if command != "assistant.send" {
						return
					}
					if err := during(h, stop); err != nil {
						t.Error(err)
					}
				}))
			})
			h.put(t, "c", "q", unknownQuestion)
			p := must(h.Preview(t.Context(), "q-a", Totals))(t)
			got, err := h.Send(ctx, Sending{MessageID: "q-a", Share: Totals, Stamp: p.Stamp}, nil)
			if err != nil || got.State != Stopped || got.Proposal != nil {
				t.Errorf("%+v, %v", got, err)
			}
			if spent := h.spending(t); len(h.service.asked) != 0 || spent.Booked != 0 || spent.Open != 0 {
				t.Errorf("asked %d times, %+v", len(h.service.asked), spent)
			}
		})
	}
}
