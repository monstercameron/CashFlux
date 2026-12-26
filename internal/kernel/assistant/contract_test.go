// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestContractEmptyHousehold(t *testing.T) {
	ctx := t.Context()
	h := &home{Fixture: kerneltest.New(t), service: &fakeService{answer: says("Hello from service.")}}
	h.service.connection = aidesk.Connection{State: Ready, Name: "OpenAI", Address: "https://api.openai.com/v1", Model: "small", Price: &aidesk.Price{In: 100, Out: 1000}}
	h.API = NewWith(h.Kernel, Outside{
		Talker: h.service,
		Make:   func(context.Context, Planned) error { return nil },
	})

	// All queries on an empty household return clean empty values or ErrNotFound.
	page := must(h.Page(ctx, View{}))(t)
	if !page.Empty || !page.CanEdit || page.Findings != 0 || page.First != nil || page.Total != 0 {
		t.Fatalf("Page empty = %+v", page)
	}
	if _, err := h.Conversation(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Conversation empty = %v, want ErrNotFound", err)
	}
	if st := must(h.Starter(ctx, AboutHealth, ""))(t); st.Kind != StartHealth {
		t.Errorf("Starter(AboutHealth) empty = %+v", st)
	}
	if _, err := h.Starter(ctx, AboutBudget, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Starter(AboutBudget) empty = %v, want ErrNotFound", err)
	}
	if facts := must(h.Answer(ctx, "what is our net worth"))(t); len(facts) == 0 {
		t.Errorf("Answer empty = %+v", facts)
	}
	if prev := must(h.Preview(ctx, string(HelperWeek), Totals))(t); prev.Share != Totals {
		t.Errorf("Preview(HelperWeek) empty = %+v", prev)
	}
	if _, err := h.Preview(ctx, "missing", Totals); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Preview(missing) empty = %v, want ErrNotFound", err)
	}
	if _, err := h.Explain(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Explain empty = %v, want ErrNotFound", err)
	}
	if _, err := h.Proposal(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Proposal empty = %v, want ErrNotFound", err)
	}
	ins := must(h.Insights(ctx))(t)
	if !ins.Empty || !ins.CanEdit || len(ins.Findings)+len(ins.Shifts)+len(ins.Habits) != 0 {
		t.Fatalf("Insights empty = %+v", ins)
	}
	auto := must(h.Automations(ctx))(t)
	if !auto.CanEdit || len(auto.Senders) == 0 || auto.On != 0 {
		t.Fatalf("Automations empty = %+v", auto)
	}

	// Commands on an empty household either succeed cleanly or return ErrNotFound.
	asked := must(h.Ask(ctx, Question{ID: "q1", AnswerID: "a1", ConversationID: "c1", Text: "why is the sky blue"}))(t)
	if asked.Needs != Totals {
		t.Fatalf("Ask empty needs = %s, want Totals", asked.Needs)
	}
	must(h.Preview(ctx, "c1", Totals))(t)
	must(h.Allow(ctx, "c1", Totals))(t)
	prev := must(h.Preview(ctx, "a1", Totals))(t)
	if _, err := h.Allow(ctx, "missing", Totals); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Allow(missing) empty = %v, want ErrNotFound", err)
	}
	msg := must(h.Send(ctx, Sending{MessageID: "a1", Share: Totals, Stamp: prev.Stamp}, nil))(t)
	if msg.State != Done {
		t.Errorf("Send empty = %+v", msg)
	}
	if _, err := h.Explain(ctx, "a1"); err != nil {
		t.Errorf("Explain(a1) empty = %v", err)
	}
	if _, err := h.Approve(ctx, Approval{ProposalID: "missing", ChangeIDs: []string{"x"}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Approve empty = %v, want ErrNotFound", err)
	}
	if _, err := h.Decline(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Decline empty = %v, want ErrNotFound", err)
	}
	if _, err := h.Rename(ctx, Title{ConversationID: "missing", Title: "Renamed"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Rename(missing) empty = %v, want ErrNotFound", err)
	}
	if _, err := h.Remove(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Remove(missing) empty = %v, want ErrNotFound", err)
	}
	conv := must(h.Conversation(ctx, "c1"))(t)
	must(h.Rename(ctx, Title{ConversationID: "c1", Title: "Empty talk", Stamp: conv.Stamp}))(t)
	must(h.Remove(ctx, "c1"))(t)
	if r, err := h.Dismiss(ctx, "missing"); err != nil || r.Changed() {
		t.Errorf("Dismiss(missing) empty = %+v, %v", r, err)
	}
	if _, err := h.Judge(ctx, "missing|2026-03", OneTime); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Judge empty = %v, want ErrNotFound", err)
	}
	must(h.SetCheck(ctx, FoundDuplicate, false))(t)
	must(h.Preview(ctx, string(HelperWeek), Totals))(t)
	must(h.Allow(ctx, string(HelperWeek), Totals))(t)
	must(h.SetHelper(ctx, string(HelperWeek), Weekly))(t)
	must(h.SetDigest(ctx, Daily))(t)
	if err := h.RunDue(ctx); err != nil {
		t.Errorf("RunDue empty = %v", err)
	}
	if _, err := h.AskWorkflow(ctx, "missing", "How are we?"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("AskWorkflow empty = %v, want ErrNotFound", err)
	}
}

func TestContractViewer(t *testing.T) {
	ctx := t.Context()
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain())
	kerneltest.Seed(t, h.Fixture, kernel.Workflows, workflow.Workflow{
		ID: "w", Name: "Friday",
		Actions: []workflow.Action{{Kind: workflow.ActionAgentRun, Prompt: "How are we?"}},
	})

	// Owner sets up a conversation with a proposal, an unanswered question, a finding, a shift, a due helper, and an enabled workflow helper.
	prop := h.propose(t, "q1", Detail, call("add_task", `{"title":"Check bill"}`))
	ownerConv := must(h.Conversation(ctx, "c-q1"))(t)
	h.put(t, "c-q1", "q2", unknownQuestion)
	finding := h.found(t)[0]
	shift := must(h.Insights(ctx))(t).Shifts[0]

	must(h.Preview(ctx, string(HelperWeek), Totals))(t)
	must(h.Allow(ctx, string(HelperWeek), Totals))(t)
	must(h.SetHelper(ctx, string(HelperWeek), Daily))(t)
	wfID := workflowHelper + "w"
	must(h.Preview(ctx, wfID, Detail))(t)
	must(h.Allow(ctx, wfID, Detail))(t)
	must(h.SetHelper(ctx, wfID, WithWorkflow))(t)
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 1)) // HelperWeek is now due.

	askedBefore := len(h.service.asked)
	h.Identity.Become(domain.RoleViewer)

	// All 9 queries succeed for a viewer and report CanEdit == false on record-editing surfaces.
	if p := must(h.Page(ctx, View{}))(t); p.CanEdit {
		t.Error("viewer Page.CanEdit = true")
	}
	if c := must(h.Conversation(ctx, "c-q1"))(t); c.CanEdit {
		t.Error("viewer owner Conversation.CanEdit = true")
	}
	if _, err := h.Starter(ctx, AboutBudget, "b-food"); err != nil {
		t.Errorf("viewer Starter = %v", err)
	}
	if _, err := h.Answer(ctx, "what is our net worth"); err != nil {
		t.Errorf("viewer Answer = %v", err)
	}
	if _, err := h.Preview(ctx, "c-q1", Totals); err != nil {
		t.Errorf("viewer Preview = %v", err)
	}
	if _, err := h.Explain(ctx, "q1-a"); err != nil {
		t.Errorf("viewer Explain = %v", err)
	}
	if p := must(h.Proposal(ctx, prop.ID))(t); p.CanEdit {
		t.Error("viewer Proposal.CanEdit = true")
	}
	if ins := must(h.Insights(ctx))(t); ins.CanEdit {
		t.Error("viewer Insights.CanEdit = true")
	}
	if auto := must(h.Automations(ctx))(t); auto.CanEdit {
		t.Error("viewer Automations.CanEdit = true")
	}

	// Commands requiring EditRecords or Automatic refuse a viewer with ErrForbidden.
	_, err := h.Allow(ctx, string(HelperMonth), Totals)
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Approve(ctx, Approval{ProposalID: prop.ID, ChangeIDs: []string{prop.Changes[0].ID}, Stamp: prop.Stamp})
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Decline(ctx, prop.ID)
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Dismiss(ctx, finding.ID)
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Judge(ctx, shift.ID, OneTime)
	isError(t, err, kernel.ErrForbidden)
	_, err = h.SetCheck(ctx, FoundDuplicate, false)
	isError(t, err, kernel.ErrForbidden)
	_, err = h.SetHelper(ctx, string(HelperWeek), Never)
	isError(t, err, kernel.ErrForbidden)
	err = h.RunDue(ctx)
	isError(t, err, kernel.ErrForbidden)
	asked, err := h.AskWorkflow(ctx, "w", "How are we?")
	if asked {
		t.Error("viewer AskWorkflow asked service")
	}
	isError(t, err, kernel.ErrForbidden)
	if len(h.service.asked) != askedBefore {
		t.Fatalf("viewer RunDue/AskWorkflow sent %d AI requests", len(h.service.asked)-askedBefore)
	}

	// Owner's conversation cannot be renamed, removed, replaced, allowed, or sent by a viewer.
	_, err = h.Rename(ctx, Title{ConversationID: "c-q1", Title: "Stolen", Stamp: ownerConv.Stamp})
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Remove(ctx, "c-q1")
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Ask(ctx, Question{ID: "vq-rep", AnswerID: "vq-rep-a", ConversationID: "c-q1", Text: "replace", Replaces: "q1"})
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Allow(ctx, "c-q1", Detail)
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Send(ctx, Sending{MessageID: "q2-a", Share: Totals}, nil)
	isError(t, err, kernel.ErrForbidden)

	// EditOwn commands work for a viewer on their own conversation and own digest; Send offers no mutating tools.
	must(h.Ask(ctx, Question{ID: "vq", AnswerID: "vq-a", ConversationID: "viewer-c", Text: "why is the sky blue"}))(t)
	must(h.Preview(ctx, "viewer-c", Totals))(t)
	must(h.Allow(ctx, "viewer-c", Totals))(t)
	prev := must(h.Preview(ctx, "vq-a", Totals))(t)
	h.service.answer = says("Viewer reply.")
	msg := must(h.Send(ctx, Sending{MessageID: "vq-a", Share: Totals, Stamp: prev.Stamp}, nil))(t)
	if msg.State != Done {
		t.Fatalf("viewer Send = %+v", msg)
	}
	for _, tool := range h.service.asked[len(h.service.asked)-1].Tools {
		if tool.Name != "needs_payments" {
			t.Errorf("viewer Send offered mutating tool: %+v", tool)
		}
	}
	ownConv := must(h.Conversation(ctx, "viewer-c"))(t)
	must(h.Rename(ctx, Title{ConversationID: "viewer-c", Title: "My own", Stamp: ownConv.Stamp}))(t)
	must(h.Remove(ctx, "viewer-c"))(t)
	must(h.SetDigest(ctx, Daily))(t)
}

func TestContractUndo(t *testing.T) {
	ctx := t.Context()

	check := func(t *testing.T, name string, run func(*home) (kernel.Receipt, map[string]map[string]string)) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			h := household(t)
			receipt, before := run(h)
			if !receipt.Changed() {
				t.Fatalf("%s did not change state", name)
			}
			must(h.Undo(ctx, receipt))(t)
			if now := h.Store.Dump(); !reflect.DeepEqual(now, before) {
				t.Errorf("%s Undo left different store", name)
			}
		})
	}

	check(t, "Ask", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		before := h.Store.Dump()
		asked := must(h.Ask(ctx, Question{ID: "q", AnswerID: "q-a", ConversationID: "c", Text: "what is our net worth"}))(t)
		return asked.Receipt, before
	})
	check(t, "AllowConversation", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		h.put(t, "c", "q", "why is the sky blue")
		must(h.Preview(ctx, "c", Totals))(t)
		before := h.Store.Dump()
		return must(h.Allow(ctx, "c", Totals))(t), before
	})
	check(t, "AllowHelper", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		must(h.Preview(ctx, string(HelperWeek), Totals))(t)
		before := h.Store.Dump()
		return must(h.Allow(ctx, string(HelperWeek), Totals))(t), before
	})
	check(t, "Approve", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		prop := h.propose(t, "q", Detail, call("add_task", `{"title":"Review"}`))
		before := h.Store.Dump()
		return must(h.Approve(ctx, Approval{ProposalID: prop.ID, ChangeIDs: []string{prop.Changes[0].ID}, Stamp: prop.Stamp}))(t), before
	})
	check(t, "Decline", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		prop := h.propose(t, "q", Detail, call("add_task", `{"title":"Review"}`))
		before := h.Store.Dump()
		return must(h.Decline(ctx, prop.ID))(t), before
	})
	check(t, "Rename", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		h.put(t, "c", "q", "what is our net worth")
		conv := must(h.Conversation(ctx, "c"))(t)
		before := h.Store.Dump()
		return must(h.Rename(ctx, Title{ConversationID: "c", Title: "Renamed", Stamp: conv.Stamp}))(t), before
	})
	check(t, "Dismiss", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain())
		finding := h.found(t)[0]
		before := h.Store.Dump()
		return must(h.Dismiss(ctx, finding.ID))(t), before
	})
	check(t, "Judge", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		shift := must(h.Insights(ctx))(t).Shifts[0]
		before := h.Store.Dump()
		return must(h.Judge(ctx, shift.ID, OneTime))(t), before
	})
	check(t, "SetCheck", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		before := h.Store.Dump()
		return must(h.SetCheck(ctx, FoundDuplicate, false))(t), before
	})
	check(t, "SetHelper", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		must(h.Preview(ctx, string(HelperWeek), Totals))(t)
		must(h.Allow(ctx, string(HelperWeek), Totals))(t)
		before := h.Store.Dump()
		return must(h.SetHelper(ctx, string(HelperWeek), Weekly))(t), before
	})
	check(t, "SetDigest", func(h *home) (kernel.Receipt, map[string]map[string]string) {
		before := h.Store.Dump()
		return must(h.SetDigest(ctx, Daily))(t), before
	})

	// Remove: either undoable (restores store) or marked FinalRemoved (refuses Undo).
	t.Run("Remove", func(t *testing.T) {
		h := household(t)
		h.put(t, "c", "q", "what is our net worth")
		before := h.Store.Dump()
		receipt := must(h.Remove(ctx, "c"))(t)
		if receipt.Final == "" {
			must(h.Undo(ctx, receipt))(t)
			if now := h.Store.Dump(); !reflect.DeepEqual(now, before) {
				t.Error("Remove Undo left different store")
			}
			return
		}
		if _, err := h.Undo(ctx, receipt); err == nil {
			t.Error("final Remove allowed Undo")
		}
	})
}

func TestContractErrors(t *testing.T) {
	ctx := t.Context()
	h := household(t)

	// Query and command validation / not-found errors.
	_, err := h.Starter(ctx, "bogus", "")
	isError(t, err, kernel.ErrInvalid)
	_, err = h.Starter(ctx, AboutFinding, "missing")
	isError(t, err, kernel.ErrNotFound)
	_, err = h.Allow(ctx, string(HelperWeek), Share("bogus"))
	isError(t, err, kernel.ErrInvalid)
	_, err = h.Allow(ctx, "missing", Totals)
	isError(t, err, kernel.ErrNotFound)
	_, err = h.Remove(ctx, "missing")
	isError(t, err, kernel.ErrNotFound)
	_, err = h.SetHelper(ctx, "missing", Daily)
	isError(t, err, kernel.ErrNotFound)
	_, err = h.SetHelper(ctx, string(HelperWeek), Often("bogus"))
	isError(t, err, kernel.ErrInvalid)
	if asked, err := h.AskWorkflow(ctx, "w", "   "); err != nil || asked {
		t.Errorf("AskWorkflow blank = %v, %v", asked, err)
	}

	// Failed storage commit returns the error and leaves the store unchanged.
	before := h.Store.Dump()
	errDisk := errors.New("disk full")
	h.Store.FailCommits(errDisk)
	defer h.Store.FailCommits(nil)

	if _, err := h.Ask(ctx, Question{ID: "qf", AnswerID: "qf-a", ConversationID: "cf", Text: "what is our net worth"}); !errors.Is(err, errDisk) {
		t.Errorf("Ask failing commit = %v, want %v", err, errDisk)
	}
	if _, err := h.SetCheck(ctx, FoundDuplicate, false); !errors.Is(err, errDisk) {
		t.Errorf("SetCheck failing commit = %v, want %v", err, errDisk)
	}
	if _, err := h.SetDigest(ctx, Daily); !errors.Is(err, errDisk) {
		t.Errorf("SetDigest failing commit = %v, want %v", err, errDisk)
	}
	h.Store.FailCommits(nil)
	if !reflect.DeepEqual(h.Store.Dump(), before) {
		t.Fatal("failed commits mutated store")
	}
}
