// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func (h *home) helper(t *testing.T, id string) Helper {
	t.Helper()
	all := must(h.Automations(t.Context()))(t).Senders
	at := slices.IndexFunc(all, func(x Helper) bool { return x.ID == id })
	if at < 0 {
		t.Fatalf("no helper %q in %+v", id, all)
	}
	return all[at]
}

// TestSwitchingAHelperOnIsOneChange fails when the consent stays after an Undo, or when a helper that cannot be
// switched on may send something all the same.
func TestSwitchingAHelperOnIsOneChange(t *testing.T) {
	h := household(t)
	week := string(HelperWeek)
	was := h.helper(t, week)
	_, err := h.SwitchOn(t.Context(), week, Totals, WithWorkflow)
	isError(t, err, kernel.ErrInvalid)
	_, err = h.SwitchOn(t.Context(), week, Totals, Never)
	isError(t, err, kernel.ErrInvalid)
	_, err = h.SwitchOn(t.Context(), string(HelperBills), Totals, Monthly) // it needs more than that
	refused(t, err, ProblemShare)
	if got := h.helper(t, week); got.Share != was.Share || h.helper(t, string(HelperBills)).Share != Nothing {
		t.Errorf("what was refused is allowed: %+v", got)
	}
	receipt := must(h.SwitchOn(t.Context(), week, Totals, Weekly))(t)
	if got := h.helper(t, week); got.Share != Totals || got.Often != Weekly {
		t.Errorf("it is %+v", got)
	}
	back := must(h.Undo(t.Context(), receipt))(t)
	if got := h.helper(t, week); got.Share != was.Share || got.Often != was.Often {
		t.Errorf("after the Undo it is %+v, and was %+v", got, was)
	}
	must(h.Undo(t.Context(), back))(t)
	if got := h.helper(t, week); got.Share != Totals || got.Often != Weekly {
		t.Errorf("after the Redo it is %+v", got)
	}
}

// A helper sends nothing until somebody said what and how often.
func TestHelpersNeedConsent(t *testing.T) {
	h := household(t)
	got := must(h.Automations(t.Context()))(t)
	if len(got.Senders) != 3 || got.On != 0 || !got.CanEdit || got.Service.State != Ready {
		t.Errorf("%+v", got)
	}
	for _, helper := range got.Senders {
		if helper.Often != Never || helper.Share != Nothing || !helper.AtMost.Known {
			t.Errorf("%+v", helper)
		}
	}
	week := string(HelperWeek)
	_, err := h.SetHelper(t.Context(), week, Weekly)
	refused(t, err, ProblemShare)
	p := must(h.Preview(t.Context(), week, Nothing))(t)
	if p.For != ForHelper || p.Share != Totals || p.Problem != nil {
		t.Errorf("%+v", p)
	}
	must(h.Allow(t.Context(), week, Totals))(t)
	if got := h.helper(t, week); got.Often != Never || got.Share != Totals {
		t.Errorf("a helper that may see totals is not on by that: %+v", got)
	}
	must(h.SetHelper(t.Context(), week, Weekly))(t)
	must(h.SetHelper(t.Context(), week, Weekly))(t)
	_, err = h.SetHelper(t.Context(), week, WithWorkflow)
	isError(t, err, kernel.ErrInvalid)
	_, err = h.SetHelper(t.Context(), "gone", Weekly)
	isError(t, err, kernel.ErrNotFound)
	must(h.Allow(t.Context(), string(HelperBills), Totals))(t)
	_, err = h.SetHelper(t.Context(), string(HelperBills), Monthly)
	refused(t, err, ProblemShare)
	if must(h.Automations(t.Context()))(t).On != 1 {
		t.Error("one helper is on")
	}
	run := func(want int) {
		t.Helper()
		for range 2 {
			if err := h.RunDue(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if len(h.service.asked) != want {
			t.Fatalf("asked %d times on %s, not %d", len(h.service.asked), h.Today(), want)
		}
	}
	run(0) // The next week has not begun.
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 5))
	run(1)
	if tools := h.service.asked[0].Tools; len(tools) != 0 {
		t.Errorf("a helper can propose %+v", tools)
	}
	conversations := must(h.Page(t.Context(), View{}))(t).Conversations
	if len(conversations) != 1 || conversations[0].Helper != HelperWeek || conversations[0].Title != "" {
		t.Fatalf("%+v", conversations)
	}
	left := must(h.Conversation(t.Context(), conversations[0].ID))(t)
	if last := h.helper(t, week).Last; last == nil || !last.At.Equal(h.Clock.Now()) || last.ConversationID != left.ID || last.AnswerID != left.Messages[1].ID {
		t.Errorf("the last time was %+v", last)
	} else if sent := must(h.Explain(t.Context(), last.AnswerID))(t).Sent; sent == nil || !sent.At.Equal(last.At) || len(sent.Items) == 0 {
		t.Errorf("it sent %+v", sent)
	}
	if len(left.Messages) != 2 || left.Messages[1].Text != "You spent $400." || left.Messages[1].Share != Totals {
		t.Errorf("%+v", left.Messages)
	}
	if cost := must(h.Automations(t.Context()))(t).Cost; len(cost.Uses) != 1 || cost.Uses[0].Kind != UseHelpers {
		t.Errorf("%+v", cost)
	}
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 7))
	run(2)
	// Its conversation can go; that it ran stays.
	last := h.helper(t, week).Last
	must(h.Remove(t.Context(), last.ConversationID))(t)
	if got := h.helper(t, week).Last; got == nil || *got != (Run{At: last.At}) {
		t.Errorf("%+v after the conversation was removed", got)
	}
	// Taking the consent back stops it.
	must(h.Allow(t.Context(), week, Nothing))(t)
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 14))
	run(2)
	if h.helper(t, week).Often != Never {
		t.Error("it is still on")
	}
	h.Identity.Become(domain.RoleViewer)
	_, err = h.Allow(t.Context(), week, Totals)
	isError(t, err, kernel.ErrForbidden)
}

func TestWorkflowsAsk(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Workflows, workflow.Workflow{ID: "w", Name: "Friday", Actions: []workflow.Action{{Kind: workflow.ActionAgentRun, Prompt: " How are we? "}, {Kind: workflow.ActionNotify}}},
		workflow.Workflow{ID: "quiet", Name: "Quiet"})
	id := workflowHelper + "w"
	if got := h.helper(t, id); got.Name != "Friday" || got.Kind != HelperWorkflow || got.Often != Never {
		t.Errorf("%+v", got)
	} else if got.Last != nil {
		t.Errorf("it never ran, and did %+v", got.Last)
	}
	if asked := must(h.AskWorkflow(t.Context(), "w", "How are we?"))(t); asked || len(h.service.asked) != 0 {
		t.Error("it was not on")
	}
	must(h.Allow(t.Context(), id, Detail))(t)
	must(h.SetHelper(t.Context(), id, WithWorkflow))(t)
	for range 2 {
		if asked := must(h.AskWorkflow(t.Context(), "w", "We spent 400, how are we?"))(t); !asked {
			t.Error("it is on")
		}
	}
	if err := h.RunDue(t.Context()); err != nil || len(h.service.asked) != 2 {
		t.Errorf("%v after %d", err, len(h.service.asked))
	}
	if turns := h.service.asked[0].Turns; len(turns) != 1 || turns[0].Text != "We spent 400, how are we?" {
		t.Errorf("%+v", turns)
	}
	if got := must(h.Page(t.Context(), View{}))(t).Conversations[0]; got.Title != "Friday" || got.Helper != HelperWorkflow {
		t.Errorf("%+v", got)
	}
	_, err := h.AskWorkflow(t.Context(), "quiet", "How?")
	isError(t, err, kernel.ErrNotFound)
}

func TestChecks(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain(), pay("odd", day(3, 15), "Kiosk", "", -300))
	has := func(kind FactKind) bool {
		return slices.ContainsFunc(must(h.Insights(t.Context()))(t).Findings, func(f Finding) bool { return f.Says.Kind == kind })
	}
	for _, kind := range []FactKind{FoundDuplicate, FoundUnsorted} {
		if !has(kind) {
			t.Fatalf("%s was not found", kind)
		}
		must(h.SetCheck(t.Context(), kind, false))(t)
		if has(kind) {
			t.Errorf("%s is off", kind)
		}
	}
	groups := must(h.Automations(t.Context()))(t).Checks
	if len(groups) != 3 || groups[0].Owner != OfTransactions || groups[0].On != 2 || len(groups[0].Checks) != 4 || groups[0].Checks[0] != (Check{Kind: FoundDuplicate}) {
		t.Errorf("%+v", groups)
	}
	for _, kind := range []FactKind{FoundDuplicate, FoundUnsorted} {
		must(h.SetCheck(t.Context(), kind, true))(t)
		if !has(kind) {
			t.Errorf("%s is on again", kind)
		}
	}
	_, err := h.SetCheck(t.Context(), SayWorth, true)
	isError(t, err, kernel.ErrInvalid)
}

// Everybody had the same schedule before. It counts until a member chooses.
func TestDigestOfEarlierVersions(t *testing.T) {
	for cadence, want := range map[smart.Cadence]Often{smart.CadenceDaily: Daily, smart.CadenceWeekly: Weekly, smart.CadenceMonthly: Monthly,
		smart.CadenceManual: Never, smart.CadenceOnOpen: AtOnce} {
		h := household(t)
		old := smart.Settings{Version: smart.CurrentSettingsVersion}.SetEnabled(codeDigest, true).SetCadence(codeDigest, cadence).MarkRun(codeDigest, h.Now())
		h.value(t, kernel.SettingValues, keySmart, string(must(json.Marshal(old))(t)))
		if got := must(h.Automations(t.Context()))(t).Digest; got != want {
			t.Errorf("%s is %s, not %s", cadence, got, want)
		}
		must(h.SetDigest(t.Context(), Never))(t)
		if got := must(h.Automations(t.Context()))(t).Digest; got != Never {
			t.Errorf("%s", got)
		}
	}
	h := household(t)
	h.value(t, kernel.SettingValues, keySmart, string(must(json.Marshal(smart.Settings{Version: smart.CurrentSettingsVersion}.SetEnabled(codeDigest, false)))(t)))
	if got := must(h.Automations(t.Context()))(t).Digest; got != Never {
		t.Errorf("%s", got)
	}
	_, err := h.SetDigest(t.Context(), "sometimes")
	isError(t, err, kernel.ErrInvalid)
}

func TestTelling(t *testing.T) {
	h := household(t)
	run := func(want int) {
		t.Helper()
		if err := h.RunDue(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(h.told) != want {
			t.Fatalf("told %q", h.told)
		}
	}
	must(h.SetDigest(t.Context(), Daily))(t)
	run(0) // There is nothing to say.
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain())
	run(1)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: "water", Label: "Water", Amount: usd(-4000), Cadence: domain.CadenceMonthly, NextDue: day(3, 12), AccountID: "chk"})
	run(1) // Not twice in a day,
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 1))
	run(2)
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 1))
	run(2) // and nothing twice.
	h.Identity.Become(domain.RoleViewer)
	must(h.SetDigest(t.Context(), Never))(t)
}

// A new day begins where the household is, whatever the zone of the machine: one of these evenings and
// mornings is another day there.
func TestDueWhereTheHouseholdIs(t *testing.T) {
	for _, hours := range []int{-11, 0, 14} {
		zone := time.FixedZone("here", hours*60*60)
		for _, hour := range []int{0, 23} {
			at := time.Date(2026, time.March, 18, hour, 30, 0, 0, zone)
			for often, days := range map[Often]int{Daily: 1, Weekly: 7, Monthly: 31} {
				b := &books{now: at, weekStart: time.Monday}
				last := b.moment(at.Unix())
				if b.Today = day(3, 18); b.due(often, last) {
					t.Errorf("%s is due again at once at %s", often, at)
				}
				if b.Today = day(3, 18).AddDate(0, 0, days); !b.due(often, last) {
					t.Errorf("%s is not due %d days after %s", often, days, at)
				}
			}
		}
	}
}

func TestSettingsAreClearedWithTheData(t *testing.T) {
	kept := smart.Settings{Helpers: map[string]smart.Helper{"week": {Share: "totals", Often: "weekly"}}, Digests: map[string]smart.Digest{"ann": {Often: "daily", LastRun: 5, Told: []string{"x"}}}}.ClearGenerated()
	if kept.Helpers != nil || len(kept.Digests) != 1 || kept.Digests["ann"].Often != "daily" || kept.Digests["ann"].Told != nil || kept.Digests["ann"].LastRun != 0 {
		t.Errorf("%+v", kept)
	}
}

func TestOneHelperThatFailsDoesNotStopTheOthers(t *testing.T) {
	h := household(t)
	for _, id := range []HelperKind{HelperWeek, HelperMonth} {
		must(h.Allow(t.Context(), string(id), Totals))(t)
		must(h.SetHelper(t.Context(), string(id), Daily))(t)
	}
	h.Clock.Set(h.Clock.Now().AddDate(0, 0, 1))
	n := 0
	h.service.answer = func(ctx context.Context, r aidesk.Talk, words func(string)) (aidesk.Answer, error) {
		if n++; n == 1 {
			return aidesk.Answer{}, errors.New("broken")
		}
		return says("Fine.")(ctx, r, words)
	}
	if err := h.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	states := map[MessageState]int{}
	for _, line := range must(h.Page(t.Context(), View{}))(t).Conversations {
		messages := must(h.Conversation(t.Context(), line.ID))(t).Messages
		states[messages[1].State]++
		if strings.TrimSpace(messages[0].Text) == "" {
			t.Error("nobody can see what was asked")
		}
	}
	if states[Failed] != 1 || states[Done] != 1 {
		t.Errorf("%+v", states)
	}
}
