// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// entryID names a message in the transcript. An answer of the service takes the place of the one
// from the device under a name of its own, so that it is announced.
func entryID(m assistant.Message) string { return m.ID + "@" + string(m.By) }

func messageID(entry string) string {
	id, _, _ := strings.Cut(entry, "@")
	return id
}

// messages are the messages for the transcript; none before a conversation is open.
func (p *page) messages(ctx context.Context) rx.Getter[[]widgets.ConversationMessage] {
	return func(t *rx.Track) []widgets.ConversationMessage {
		now, _ := p.talk.Get(t)
		if !p.isOpen(t) {
			return nil
		}
		streaming := p.comingID.Get(t)
		out := make([]widgets.ConversationMessage, len(now.Messages))
		for i := range now.Messages {
			m := now.Messages[i]
			if m.ID == streaming {
				m.By, m.State = assistant.ByService, arriving
			}
			entry := widgets.ConversationMessage{ID: entryID(m), Role: widgets.ConversationAssistant, Content: p.plain(ctx, m), Status: widgets.ConversationComplete}
			switch {
			case m.By == assistant.ByPerson:
				entry.Role = widgets.ConversationUser
			case m.State == arriving:
				entry.Status = widgets.ConversationStreaming
			case m.State == assistant.Stopped:
				entry.Status = widgets.ConversationCancelled
			case m.State == assistant.Failed && m.Problem != nil:
				entry.Status, entry.Error = widgets.ConversationFailed, kit.Lit(reason(ctx, *m.Problem, cmp.Or(m.Service, now.Service.Name)))
			}
			entry.Render = func(ctx context.Context) h.Node { return p.draw(ctx, m.ID) }
			if m.By == assistant.ByPerson {
				entry.Menu, entry.Actions = p.questionMenu(ctx, m.ID), p.questionActions(t, m.ID, streaming)
			} else if m.State != arriving {
				entry.Note = kit.Lit(author(ctx, m, now.Conversation))
				entry.Actions = p.answerActions(ctx, m)
				if i == len(now.Messages)-1 && now.Share != assistant.Nothing && p.canShare(t) {
					entry.Actions = append(entry.Actions, widgets.Action{ID: "share", Label: kit.Msg("web.assistant.share.change"), OnClick: p.changeShare})
				}
			}
			out[i] = entry
		}
		return out
	}
}

// questionMenu is what can be done with a question somebody asked.
func (p *page) questionMenu(ctx context.Context, id string) []widgets.MenuEntry {
	return []widgets.MenuEntry{
		{ID: "again", Label: kit.Msg("web.assistant.again"), OnSelect: func() { p.again(ctx, id) }},
		{ID: "edit", Label: kit.Msg("web.assistant.edit"), OnSelect: func() { p.edit(id) }},
	}
}

// questionActions is the way out while a question is being changed.
func (p *page) questionActions(t *rx.Track, id, streaming string) []widgets.Action {
	if p.replaces.Get(t) != id || streaming != "" {
		return nil
	}
	return []widgets.Action{{ID: "edit-stop", Label: kit.Msg("web.assistant.edit.stop"), OnClick: func() { p.replaces.Set(""); p.draft.Set("") }}}
}

// answerActions lead to what is behind an answer.
func (p *page) answerActions(ctx context.Context, m assistant.Message) []widgets.Action {
	copyAction := widgets.Action{ID: "copy", Label: kit.Msg("web.assistant.copy"), OnClick: func() {
		toasts := design.Use(ctx).Toasts
		ds.Copy(p.plain(ctx, m), func(ok bool) {
			if ok {
				toasts.Show(widgets.Toast{ID: "copied", Text: kit.Msg("web.assistant.copied")})
			}
		})
	}}
	if m.By == assistant.ByKept {
		return []widgets.Action{copyAction}
	}
	return []widgets.Action{
		{ID: "why", Label: kit.Msg("web.assistant.why"), OnClick: func() { p.goTo(whyKey, m.ID) }},
		copyAction,
	}
}

// draw shows a message. It is drawn again when it gets other parts; words that come in change only
// the text.
func (p *page) draw(ctx context.Context, id string) h.Node {
	now := func(t *rx.Track) assistant.Message { return p.message(t, id) }
	return design.Rewritten(ctx, func(t *rx.Track) string {
		m := now(t)
		proposal := assistant.ProposalLine{}
		if m.Proposal != nil {
			proposal = *m.Proposal
		}
		return fmt.Sprint(m.By, m.State, m.Says, m.Needs, proposal, p.serviceNow(t))
	}, func(ctx context.Context) h.Node {
		m := now(rx.Untracked())
		if m.By == assistant.ByPerson {
			return h.P(ds.Prose, h.T(m.Text))
		}
		return h.Div(ds.ColTight, p.drawAnswer(ctx, m, now), drawNone(ctx, m), p.drawNeeds(ctx, m), p.drawProposal(ctx, m))
	})
}

func (p *page) serviceNow(t *rx.Track) assistant.ServiceState {
	now, _ := p.talk.Get(t)
	return now.Service.State
}

func (p *page) drawAnswer(ctx context.Context, m assistant.Message, now rx.Getter[assistant.Message]) h.Node {
	if m.By == assistant.ByService || m.By == assistant.ByKept || (len(m.Says) == 0 && m.Text != "") {
		return stopgap.Markdown(ctx, stopgap.MarkdownOpts{Heading: 3, Text: func(t *rx.Track) string { return now(t).Text }})
	}
	parts := []h.Item{ds.Prose}
	for i, fact := range m.Says {
		if i > 0 {
			parts = append(parts, h.T(" "))
		}
		parts = append(parts, say(ctx, fact, p.talk.Peek().Today).Nodes(ctx))
	}
	return h.P(parts...)
}

// starts are the pages where somebody begins with what an answer says there is none of.
var starts = map[assistant.FactKind]struct {
	label string
	owner assistant.Owner
}{
	assistant.SayNoBudgets: {"web.assistant.none.budgets", assistant.OfBudgets},
	assistant.SayNoGoals:   {"web.assistant.none.goals", assistant.OfGoals},
}

// drawNone leads to the page that has nothing yet, when the answer is that there is nothing.
func drawNone(ctx context.Context, m assistant.Message) h.Node {
	for _, fact := range m.Says {
		if start, known := starts[fact.Kind]; known {
			return h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg(start.label), Href: places[start.owner].path}))
		}
	}
	return h.Fragment()
}

// drawNeeds offers the service where the device has no answer, or where an answer needs to see more. An
// answer that failed or was stopped did not say so: it still needs what the question needed.
func (p *page) drawNeeds(ctx context.Context, m assistant.Message) h.Node {
	if m.Needs == assistant.Nothing || m.State == arriving || m.By == assistant.ByService && m.State != assistant.Done {
		return h.Fragment()
	}
	service := p.talk.Peek().Service
	// An answer from the device has said itself that it does not know.
	says, action := "web.assistant.needs", button(ctx, "needs-"+m.ID, kit.Msg("web.assistant.needs.decide"), kit.Secondary, func() { p.goTo(sendKey, m.ID) })
	if m.By == assistant.ByDevice {
		says = ""
		action = button(ctx, "needs-"+m.ID, kit.Msg("web.assistant.unknown.ask", design.Named("service", service.Name)), kit.Secondary, func() { p.goTo(sendKey, m.ID) })
	}
	switch service.State {
	case assistant.NoService, assistant.Off:
		action = kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.assistant.setup"), Href: aiSettings})
	case assistant.Offline:
		says, action = "web.assistant.offline", button(ctx, "again-"+m.ID, kit.Msg("web.assistant.again"), kit.Secondary, func() { p.again(ctx, p.questionBefore(m.ID)) })
	case assistant.LimitReached:
		says, action = "web.assistant.limit.here", kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.assistant.limit.change"), Href: aiSettings})
	}
	if says == "" {
		return h.Div(action)
	}
	return h.Fragment(h.P(ds.Prose, kit.Msg(says).Node(ctx)), h.Div(action))
}

// drawProposal says that there are changes to decide, or what became of them.
func (p *page) drawProposal(ctx context.Context, m assistant.Message) h.Node {
	line := m.Proposal
	if line == nil {
		return h.Fragment()
	}
	title, label := design.Plural(ctx, "web.assistant.plan", line.Count), kit.Lit(design.Plural(ctx, "web.assistant.plan.check", line.Count))
	switch {
	case line.State == assistant.Declined:
		title, label = i18n.T(ctx, "web.assistant.plan.declined"), kit.Msg("web.assistant.plan.see")
	case line.State == assistant.Undone:
		title, label = i18n.T(ctx, "web.assistant.plan.undone"), kit.Msg("web.assistant.plan.see")
	case line.State == assistant.Approved && line.Made == line.Count:
		title, label = design.Plural(ctx, "web.assistant.plan.made", line.Made), kit.Msg("web.assistant.plan.see")
	case line.State == assistant.Approved:
		title, label = design.Plural(ctx, "web.assistant.plan.madeOf", line.Count, design.Count("made", line.Made)), kit.Msg("web.assistant.plan.see")
	}
	return h.Div(ds.RowWrap, h.Span(ds.Strong, h.T(title)), button(ctx, "plan-"+line.ID, label, kit.Secondary, func() { p.goTo(reviewKey, line.ID) }))
}

// reasons are the problems this page has words for. The others are worded for the whole app.
var reasons = map[string]string{
	assistant.ProblemSetup: "web.assistant.reason.setup", assistant.ProblemOffline: "web.assistant.reason.offline",
	assistant.ProblemKey: "web.assistant.key.refused", assistant.ProblemAnswer: "web.assistant.reason.answer",
	assistant.ProblemCredit: "web.assistant.reason.credit",
	assistant.ProblemShare:  "web.assistant.needs", assistant.ProblemLimit: "web.assistant.limit.here", assistant.ProblemCost: "web.assistant.reason.cost",
	assistant.ProblemPrice: "web.assistant.reason.price",
	assistant.ProblemGone:  "web.assistant.reason.gone", assistant.ProblemChanged: "web.assistant.reason.changed", assistant.ProblemDone: "web.assistant.reason.done",
}

func reason(ctx context.Context, problem kernel.Problem, service string) string {
	key, known := reasons[problem.Code]
	if !known {
		return design.Use(ctx).Problem(&kernel.InvalidError{Problems: []kernel.Problem{problem}})
	}
	args := []i18n.Arg{i18n.Str("service", service)}
	for i, name := range []string{"amount", "left"} {
		if i < len(problem.Args) {
			args = append(args, i18n.Str(name, amountOf(problem.Args[i])))
		}
	}
	return i18n.T(ctx, key, args...)
}
