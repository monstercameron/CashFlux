// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
func Example() assistant.API {
	return &example{talks: exampleTalks(), plans: examplePlans(), insights: exampleInsights(), runs: exampleRuns()}
}

// example keeps everything in memory. It asks no service: what comes "from OpenAI" is written here.
type example struct {
	mu       sync.Mutex
	talks    []*assistant.Conversation
	plans    map[string]*assistant.Proposal
	insights assistant.Insights
	runs     assistant.Automations
}

// did is the outcome of a command. It names no changes, so that nobody is offered an Undo that the
// examples do not have.
func did() (kernel.Receipt, error) { return kernel.Receipt{Command: "assistant.example"}, nil }

func (e *example) talk(id string) (*assistant.Conversation, error) {
	for _, c := range e.talks {
		if c.ID == id {
			return c, nil
		}
	}
	return nil, kernel.ErrNotFound
}

// answer finds a message in any conversation.
func (e *example) answer(id string) (*assistant.Conversation, *assistant.Message) {
	for _, c := range e.talks {
		for i := range c.Messages {
			if c.Messages[i].ID == id {
				return c, &c.Messages[i]
			}
		}
	}
	return nil, nil
}

func (e *example) Page(_ context.Context, view assistant.View) (assistant.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	first := e.insights.Findings
	out := assistant.Page{
		Today: exampleToday, Service: exampleService, Shared: true, CanEdit: true, Total: len(e.talks), Unchecked: []string{"CHF"},
		Starters: []assistant.Fact{
			{Kind: assistant.StartSpendable}, {Kind: assistant.StartBills},
			{Kind: assistant.StartAfford, Amount: usd(90000), Day: exampleDay(2027, 5, 1)},
		},
	}
	for _, f := range first {
		out.Findings += max(1, len(f.Each))
	}
	if len(first) > 0 {
		out.First = &first[0]
	}
	words := strings.ToLower(view.Words)
	for _, c := range e.talks {
		line := assistant.Line{ID: c.ID, Title: c.Title, At: c.Messages[len(c.Messages)-1].At}
		matches := strings.Contains(strings.ToLower(c.Title), words)
		for _, m := range c.Messages {
			if !matches && strings.Contains(strings.ToLower(m.Text), words) {
				matches, line.Found = true, m.Text
			}
		}
		if matches {
			out.Conversations = append(out.Conversations, line)
		}
	}
	return out, nil
}

func (e *example) Conversation(_ context.Context, id string) (assistant.Conversation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.talk(id)
	if err != nil {
		return assistant.Conversation{}, err
	}
	out := *c
	out.Messages = slices.Clone(c.Messages)
	return out, nil
}

func (e *example) Starter(_ context.Context, about, _ string) (assistant.Fact, error) {
	return assistant.Fact{Kind: assistant.FactKind("start." + about), Name: "Netflix"}, nil
}

func (e *example) Ask(_ context.Context, q assistant.Question) (assistant.Asked, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.talk(q.ConversationID)
	if err != nil {
		c = &assistant.Conversation{ID: q.ConversationID, Title: q.Text, Today: exampleToday, Service: exampleService, CanEdit: true}
		e.talks = append([]*assistant.Conversation{c}, e.talks...)
	}
	if i := slices.IndexFunc(c.Messages, func(m assistant.Message) bool { return m.ID == q.Replaces }); i >= 0 {
		c.Messages = c.Messages[:i]
	}
	answer := assistant.Message{ID: q.AnswerID, By: assistant.ByDevice, State: assistant.Done, At: exampleToday, Says: exampleAnswer(q)}
	if answer.Says[0].Kind == assistant.CannotSay {
		answer.Needs = wider(assistant.Totals, c.Share)
	}
	c.Messages = append(c.Messages, assistant.Message{ID: q.ID, By: assistant.ByPerson, Text: q.Text, State: assistant.Done, At: exampleToday}, answer)
	return assistant.Asked{Needs: answer.Needs, Agreed: answer.Needs != "" && c.Share != assistant.Nothing && !c.Moved}, nil
}

func (e *example) Preview(_ context.Context, id string, share assistant.Share) (assistant.Preview, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	left, agreed := usd(458), assistant.Nothing
	out := assistant.Preview{For: assistant.ForHelper, Share: share, Least: assistant.Totals, Service: exampleService, Left: &left, Stamp: "1"}
	if c, err := e.talk(id); err == nil {
		out.For, agreed = assistant.ForConversation, c.Share
	} else if c, m := e.answer(id); m != nil {
		out.For, agreed, out.Least = assistant.ForMessage, c.Share, m.Needs
	} else if i := slices.IndexFunc(e.runs.Senders, func(h assistant.Helper) bool { return h.ID == id }); i < 0 {
		return out, kernel.ErrNotFound
	} else {
		agreed = e.runs.Senders[i].Share
	}
	if share == assistant.Nothing {
		share = agreed // somebody who chose less gets less
	}
	out.Share = wider(share, out.Least)
	out.Sends, out.Stays, out.AtMost = exampleItems(out.For, out.Share)
	return out, nil
}

func (e *example) Allow(_ context.Context, id string, share assistant.Share) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, err := e.talk(id); err == nil {
		c.Share, c.Moved = share, false
		return did()
	}
	return e.helper(id, func(h *assistant.Helper) {
		h.Share, h.Moved = share, false
		if share == assistant.Nothing {
			h.Often = assistant.Never
		}
	})
}

func (e *example) helper(id string, change func(*assistant.Helper)) (kernel.Receipt, error) {
	e.runs.Senders, e.runs.On = slices.Clone(e.runs.Senders), 0
	for i := range e.runs.Senders {
		if e.runs.Senders[i].ID == id {
			change(&e.runs.Senders[i])
		}
		if e.runs.Senders[i].Often != assistant.Never && !e.runs.Senders[i].Moved {
			e.runs.On++
		}
	}
	return did()
}

func (e *example) Send(ctx context.Context, s assistant.Sending, words func(string)) (assistant.Message, error) {
	state, text := assistant.Done, ""
	for _, word := range strings.SplitAfter(exampleReply, " ") {
		select {
		case <-ctx.Done():
			state = assistant.Stopped
		case <-time.After(30 * time.Millisecond):
			text += word
			words(text)
			continue
		}
		break
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	c, m := e.answer(s.MessageID)
	if m == nil {
		return assistant.Message{}, kernel.ErrNotFound
	}
	c.Share, c.Moved = s.Share, false
	*m = assistant.Message{ID: m.ID, By: assistant.ByService, Text: text, State: state, Share: s.Share, At: exampleToday}
	return *m, nil
}

func (e *example) Explain(_ context.Context, messageID string) (assistant.Explanation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, m := e.answer(messageID)
	if m == nil {
		return assistant.Explanation{}, kernel.ErrNotFound
	}
	out := assistant.Explanation{Today: exampleToday, Figures: exampleFigures()}
	if m.By == assistant.ByService {
		items, _, cost := exampleItems(assistant.ForMessage, m.Share)
		out.Sent = &assistant.Sent{Service: exampleService.Name, At: m.At.Add(14*time.Hour + 24*time.Minute), Items: items, Cost: cost}
	}
	return out, nil
}

func (e *example) Proposal(_ context.Context, id string) (assistant.Proposal, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if plan := e.plans[id]; plan != nil {
		out := *plan
		out.Changes = slices.Clone(plan.Changes)
		return out, nil
	}
	return assistant.Proposal{}, kernel.ErrNotFound
}

// decide ends a proposal, also in the conversation it stands in.
func (e *example) decide(id string, state assistant.ProposalState, made []string) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	plan := e.plans[id]
	if plan == nil {
		return kernel.Receipt{}, kernel.ErrNotFound
	}
	plan.State, plan.Made = state, len(made)
	for i := range plan.Changes {
		plan.Changes[i].Made = slices.Contains(made, plan.Changes[i].ID)
	}
	for _, c := range e.talks {
		for i, m := range c.Messages {
			if m.Proposal != nil && m.Proposal.ID == id {
				line := plan.ProposalLine
				c.Messages[i].Proposal = &line
			}
		}
	}
	return did()
}

func (e *example) Approve(_ context.Context, a assistant.Approval) (kernel.Receipt, error) {
	return e.decide(a.ProposalID, assistant.Approved, a.ChangeIDs)
}

func (e *example) Decline(_ context.Context, id string) (kernel.Receipt, error) {
	return e.decide(id, assistant.Declined, nil)
}

func (e *example) Rename(_ context.Context, title assistant.Title) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.talk(title.ConversationID)
	switch {
	case err != nil:
		return kernel.Receipt{}, err
	case strings.TrimSpace(title.Title) == "":
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "title", Code: assistant.ProblemTitle}}}
	}
	c.Title = title.Title
	return did()
}

func (e *example) Remove(_ context.Context, id string) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.talks = slices.DeleteFunc(slices.Clone(e.talks), func(c *assistant.Conversation) bool { return c.ID == id })
	return did()
}

func (e *example) Insights(context.Context) (assistant.Insights, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.insights, nil
}

func (e *example) Dismiss(_ context.Context, id string) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.insights.Findings = slices.DeleteFunc(slices.Clone(e.insights.Findings), func(f assistant.Finding) bool { return f.ID == id })
	return did()
}

func (e *example) Judge(_ context.Context, id string, _ assistant.Verdict) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.insights.Shifts = slices.DeleteFunc(slices.Clone(e.insights.Shifts), func(s assistant.Shift) bool { return s.ID == id })
	return did()
}

func (e *example) Automations(context.Context) (assistant.Automations, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runs, nil
}

func (e *example) SetCheck(_ context.Context, kind assistant.FactKind, on bool) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.runs.Checks = slices.Clone(e.runs.Checks)
	for i, group := range e.runs.Checks {
		group.Checks, group.On = slices.Clone(group.Checks), 0
		for j := range group.Checks {
			if group.Checks[j].Kind == kind {
				group.Checks[j].On = on
			}
			if group.Checks[j].On {
				group.On++
			}
		}
		e.runs.Checks[i] = group
	}
	return did()
}

func (e *example) SetHelper(_ context.Context, id string, often assistant.Often) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if often != assistant.Never && slices.ContainsFunc(e.runs.Senders, func(h assistant.Helper) bool { return h.ID == id && h.Moved }) {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "often", Code: assistant.ProblemShare}}}
	}
	return e.helper(id, func(h *assistant.Helper) { h.Often = often })
}

func (e *example) SwitchOn(ctx context.Context, id string, share assistant.Share, often assistant.Often) (kernel.Receipt, error) {
	if receipt, err := e.Allow(ctx, id, share); err != nil {
		return receipt, err
	}
	return e.SetHelper(ctx, id, often)
}

func (e *example) SetDigest(_ context.Context, often assistant.Often) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.runs.Digest = often
	return did()
}

// RunDue and AskWorkflow do nothing: no example runs by itself.
func (e *example) RunDue(context.Context) error { return nil }

func (e *example) AskWorkflow(context.Context, string, string) (bool, error) { return false, nil }

// wider is the one of two that shows more.
func wider(a, b assistant.Share) assistant.Share {
	if a == assistant.Detail || b == assistant.Nothing {
		return a
	}
	return b
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func exampleDay(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
