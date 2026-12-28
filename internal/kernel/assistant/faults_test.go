// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	autorules "github.com/monstercameron/CashFlux/internal/rules"
)

var errDisk = errors.New("the disk is gone")

// disk is a storage whose reads fail from one of them on.
type disk struct {
	kernel.Storage
	// left is how many reads still work, and below zero all of them do. failed says that one did not.
	left   int
	failed bool
	// shift advances the visible version between fault injections so the kernel's table and raw caches
	// start cold for every read under test.
	shift kernel.Version
}

func (d *disk) cold() { d.shift += 1000 }

func (d *disk) read() error {
	if d.left == 0 {
		d.failed = true
		return errDisk
	}
	d.left--
	return nil
}

func (d *disk) Version(ctx context.Context) (kernel.Version, error) {
	v, err := d.Storage.Version(ctx)
	return v + d.shift, err
}

func (d *disk) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	if err := d.read(); err != nil {
		return nil, err
	}
	return d.Storage.List(ctx, at-d.shift, table)
}

func (d *disk) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	// The kernel looks up who did something for the history, which goes on without the name.
	if table == "members" {
		return d.Storage.Get(ctx, at-d.shift, table, id)
	}
	if err := d.read(); err != nil {
		return nil, err
	}
	return d.Storage.Get(ctx, at-d.shift, table, id)
}

func (d *disk) Commit(ctx context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	next, err := d.Storage.Commit(ctx, base-d.shift, changes)
	return next + d.shift, err
}

// Whichever read fails, the person hears of it. No figure is worked out from a part of the records, and
// nothing is sent.
func TestReadsThatFail(t *testing.T) {
	for name, do := range map[string]func(h *home, finding, proposal string) error{
		"page":         func(h *home, _, _ string) error { _, err := h.Page(t.Context(), View{}); return err },
		"insights":     func(h *home, _, _ string) error { _, err := h.Insights(t.Context()); return err },
		"automations":  func(h *home, _, _ string) error { _, err := h.Automations(t.Context()); return err },
		"conversation": func(h *home, _, _ string) error { _, err := h.Conversation(t.Context(), "c-p"); return err },
		"explain":      func(h *home, _, _ string) error { _, err := h.Explain(t.Context(), "p-a"); return err },
		"proposal":     func(h *home, _, id string) error { _, err := h.Proposal(t.Context(), id); return err },
		"starter":      func(h *home, id, _ string) error { _, err := h.Starter(t.Context(), AboutFinding, id); return err },
		"dismiss":      func(h *home, id, _ string) error { _, err := h.Dismiss(t.Context(), id); return err },
		"judge":        func(h *home, _, _ string) error { _, err := h.Judge(t.Context(), "food|2026-03", OneTime); return err },
		"decline":      func(h *home, _, id string) error { _, err := h.Decline(t.Context(), id); return err },
		"check":        func(h *home, _, _ string) error { _, err := h.SetCheck(t.Context(), FoundLarge, false); return err },
		"digest":       func(h *home, _, _ string) error { _, err := h.SetDigest(t.Context(), Weekly); return err },
		"allow": func(h *home, _, _ string) error {
			_, err := h.Allow(t.Context(), string(HelperWeek), Totals)
			return err
		},
		"remove":        func(h *home, _, _ string) error { _, err := h.Remove(t.Context(), "c-p"); return err },
		"see totals":    func(h *home, _, _ string) error { _, err := h.Preview(t.Context(), "q-a", Totals); return err },
		"see detail":    func(h *home, _, _ string) error { _, err := h.Preview(t.Context(), "q-a", Detail); return err },
		"see rules":     func(h *home, _, _ string) error { _, err := h.Preview(t.Context(), "rules-a", Detail); return err },
		"see a finding": func(h *home, _, _ string) error { _, err := h.Preview(t.Context(), "found-a", Detail); return err },
		"see a helper": func(h *home, _, _ string) error {
			_, err := h.Preview(t.Context(), string(HelperBills), Detail)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, d, finding, proposal := onDisk(t)
			fails(t, h, d, func() error { return do(h, finding, proposal) }, nil)
		})
	}
}

// Every question that the device answers says when its records cannot be read.
func TestAnswersNeedEveryRecord(t *testing.T) {
	h, d, _, _ := onDisk(t)
	for _, text := range []string{"what can we spend", "what did we spend on groceries this month", "what bills are due", "how are the budgets",
		"how is the trip goal", "what are my subscriptions", "what is our net worth", "what is the balance of everyday", "how much cash do we have",
		"what are my tasks", "is anything unusual"} {
		fails(t, h, d, func() error {
			_, err := h.Ask(t.Context(), Question{ID: "n-" + text, AnswerID: "a-" + text, ConversationID: "c-" + text, Text: text})
			return err
		}, nil)
	}
}

// A request whose answer cannot be kept is not lost: what it can have cost stays set aside.
func TestSendingWhenReadsFail(t *testing.T) {
	sent := func(h *home) error {
		h.service.asked = nil
		h.service.answer = says("Here.", call("set_category", `{"payment":"p1","category":"Fun"}`), call("merge_payments", `{"payments":["p1","p2"]}`),
			call("move_money", `{"from":"a1","to":"a2","amount":"5","day":"2026-03-18"}`), call("set_aside", `{"goal":"g1","account":"a2","amount":"20"}`))
		_, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Detail}, nil)
		return err
	}
	h, d, _, _ := onDisk(t)
	fails(t, h, d, func() error { return sent(h) }, func() {
		if len(h.service.asked) > 0 {
			if got := h.spending(t); got.Open == 0 {
				t.Errorf("%+v", got)
			}
			// It is given up on after a while, and can be sent again.
			h.Clock.Set(h.Clock.Now().Add(2 * aibudget.OpenFor))
		}
	})
	if got := h.message(t, "c", "q-a"); got.Proposal == nil || got.Proposal.Count != 4 {
		t.Errorf("%+v", got)
	}
}

// onDisk is a household with a rule, a finding, a proposal and questions that wait for the service.
func onDisk(t *testing.T) (h *home, d *disk, finding, proposal string) {
	t.Helper()
	d = &disk{left: -1}
	h = household(t, func(c *kernel.Config) { d.Storage, c.Storage = c.Storage, d })
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain())
	kerneltest.Seed(t, h.Fixture, kernel.Rules, autorules.Rule{ID: "r", Match: "fish", SetCategoryID: "food"})
	finding = h.found(t)[0].ID
	proposal = h.propose(t, "p", Detail, call("set_category", `{"payment":"p1","category":"Fun"}`)).ID
	h.put(t, "c", "q", unknownQuestion)
	must(h.Preview(t.Context(), "c", Detail))(t)
	must(h.Allow(t.Context(), "c", Detail))(t)
	for id, about := range map[string][2]string{"rules": {AboutRules, ""}, "found": {AboutFinding, finding}} {
		must(h.Ask(t.Context(), Question{ID: id, AnswerID: id + "-a", ConversationID: "c-" + id, Text: "And now?", About: about[0], AboutID: about[1]}))(t)
	}
	return h, d, finding, proposal
}

// fails does something again and again, each time with one more read that works, until all of them do.
// Each time before that it has to fail with what went wrong. after is called when it did.
func fails(t *testing.T, h *home, d *disk, do func() error, after func()) {
	t.Helper()
	for n := 0; ; n++ {
		d.cold()
		d.left, d.failed = n, false
		asked := len(h.service.asked)
		err := do()
		d.left = -1
		if !d.failed {
			if err != nil || n == 0 {
				t.Errorf("%v with %d reads", err, n)
			}
			return
		}
		if !errors.Is(err, errDisk) {
			t.Fatalf("%v when read %d fails", err, n+1)
		}
		if after != nil {
			after()
		} else if len(h.service.asked) != asked {
			t.Errorf("something was sent when read %d failed", n+1)
		}
	}
}

// The service cannot be reached for what it is, for example because the device cannot read its settings.
func TestConnectionsThatFail(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	h.service.unknown = errDisk
	for name, do := range map[string]func() error{
		"page":         func() error { _, err := h.Page(t.Context(), View{}); return err },
		"conversation": func() error { _, err := h.Conversation(t.Context(), "c"); return err },
		"automations":  func() error { _, err := h.Automations(t.Context()); return err },
		"preview":      func() error { _, err := h.Preview(t.Context(), "q-a", Totals); return err },
		"send":         func() error { _, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals}, nil); return err },
		"workflow":     func() error { _, err := h.AskWorkflow(t.Context(), "w", "And now?"); return err },
		"ask": func() error {
			_, err := h.Ask(t.Context(), Question{ID: "r", AnswerID: "r-a", ConversationID: "c", Text: unknownQuestion})
			return err
		},
	} {
		if err := do(); !errors.Is(err, errDisk) || len(h.service.asked) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}
