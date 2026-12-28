// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// prepared is a request that could be made, and whether it may be.
type prepared struct {
	draft
	kind         Subject
	conversation domain.Conversation
	// at is the place of the message that waits for the answer, -1 without one.
	at int
	// helper is the id of the helper that asks, and empty when a person does.
	helper string
	agreed Share
	// moved says that agreed was for another service.
	moved        bool
	share, least Share
	service      Service
	spending     aibudget.Spending
	atMost       int64
	priced       bool
	stamp        kernel.Stamp
	problem      *kernel.Problem
	// began is when the request was noted. It tells it from a later one for the same message.
	began time.Time
}

// waits says whether a message can still get an answer of the service.
func waits(m domain.ChatMessage) bool { return m.Needs != string(Nothing) && authorOf(m) != ByPerson }

// stuck says whether a request is over whose answer never came.
func stuck(tx *kernel.Tx) func(domain.AIRequest) bool {
	return func(r domain.AIRequest) bool { return tx.Now().Sub(r.At) > aibudget.OpenFor }
}

// prepare makes the request for a message, a conversation or a helper.
func (s service) prepare(b *books, c aidesk.Connection, id string, share Share) (prepared, error) {
	out := prepared{at: -1}
	of, err := s.subject(b, id, &out)
	if err != nil {
		return out, err
	}
	if out.share = share; share == Nothing {
		out.share = more(out.agreed, Totals)
	}
	out.moved = out.kind != ForHelper && allowed(out.conversation, string(c.To())) != out.agreed
	of.kind, of.share = out.kind, out.share
	return out, s.finish(b, c, of, &out)
}

// subject finds what an id belongs to.
func (s service) subject(b *books, id string, out *prepared) (subject, error) {
	proposes := s.outside.Make != nil && s.k.Allows(kernel.EditRecords)
	conversation, found, err := kernel.Get(b.r, kernel.Conversations, id)
	if err != nil {
		return subject{}, err
	}
	if found {
		out.kind, out.conversation, out.agreed, out.least = ForConversation, conversation, Share(conversation.Share), Totals
		return subject{talk: conversation.Messages, proposes: proposes}, nil
	}
	helpers, err := b.helpers()
	if err != nil {
		return subject{}, err
	}
	for _, h := range helpers {
		if h.id == id {
			out.kind, out.agreed, out.least = ForHelper, h.share, h.least
			return subject{task: h.task}, nil
		}
	}
	conversation, at, err := find(b.r, id)
	if err != nil {
		return subject{}, err
	}
	m := conversation.Messages[at]
	if at == 0 || !waits(m) || authorOf(conversation.Messages[at-1]) != ByPerson {
		return subject{}, kernel.ErrConflict
	}
	out.kind, out.conversation, out.at, out.agreed, out.least = ForMessage, conversation, at, Share(conversation.Share), Share(m.Needs)
	// An unattended question of a helper stays one, also when somebody sends it again.
	proposes = proposes && conversation.Helper == ""
	return subject{talk: conversation.Messages[:at-1], question: &conversation.Messages[at-1], proposes: proposes}, nil
}

// finish composes the request and works out what it can cost and whether it may be made.
func (s service) finish(b *books, c aidesk.Connection, of subject, out *prepared) error {
	var err error
	if of.dates, err = kernelread.DateStyle(b.r, s.k.Actor().MemberID); err != nil {
		return err
	}
	if out.draft, err = b.compose(of, c.Model); err != nil {
		return err
	}
	size, err := out.size()
	if err != nil {
		return err
	}
	if of.question == nil && of.task == "" {
		if size, err = money.Add(size, aQuestion); err != nil {
			return err
		}
	}
	if out.priced = c.Price != nil; out.priced {
		if out.atMost, err = tokensCost(*c.Price, size, longestAnswer); err != nil {
			return err
		}
	}
	if out.stamp, err = out.draft.stamp(c, out.share); err != nil {
		return err
	}
	if out.spending, err = aibudget.Read(b.r, b.now); err != nil {
		return err
	}
	out.service = serviceOf(c, out.spending)
	out.problem = out.obstacle()
	return nil
}

// agreedTo reports whether a person agreed to all of this before: to as much, for this service, and to every kind of data
// that goes along. A question about credit adds the limits, which no question before it had.
func (p prepared) agreedTo() bool {
	told := readKinds(p.conversation.Told)
	return p.share == p.agreed && !p.moved && !slices.ContainsFunc(kindsOf(p.sends), func(kind string) bool { return !slices.Contains(told, kind) })
}

func (p prepared) obstacle() *kernel.Problem {
	switch {
	case p.service.State == NoService || p.service.State == Off:
		return problemOf(ProblemSetup)
	case p.service.State == Offline:
		return problemOf(ProblemOffline)
	case !covers(p.share, p.least):
		return problemOf(ProblemShare)
	}
	return refusal(p.spending, p.atMost, p.priced)
}

func (s service) Preview(ctx context.Context, id string, share Share) (Preview, error) {
	if !isShare(share) {
		return Preview{}, kernel.ErrInvalid
	}
	if err := s.refuseKept(ctx, id); err != nil {
		return Preview{}, err
	}
	c, err := s.connection(ctx)
	if err != nil {
		return Preview{}, err
	}
	return ask(ctx, s, func(b *books) (Preview, error) {
		if err := refuseKept(b.r, id); err != nil {
			return Preview{}, err
		}
		p, err := s.prepare(b, c, id, share)
		if err != nil {
			return Preview{}, err
		}
		if p.kind != ForMessage {
			s.running.show(id, string(c.To()), p.sends)
		}
		return Preview{For: p.kind, Share: p.share, Least: p.least, Service: p.service, Sends: p.sends, Stays: p.stays,
			AtMost: costOf(p.atMost, p.priced), Left: p.spending.Left(), Problem: p.problem, Stamp: p.stamp}, nil
	})
}

func (s service) Send(ctx context.Context, sending Sending, words func(soFar string)) (Message, error) {
	if err := s.refuseKept(ctx, sending.MessageID); err != nil {
		return Message{}, err
	}
	if !isShare(sending.Share) || sending.Share == Nothing {
		return Message{}, problem("share", ProblemShare)
	}
	c, err := s.connection(ctx)
	if err != nil {
		return Message{}, err
	}
	var there *Message
	var p prepared
	ctx, one, end := s.running.begin(ctx)
	defer end()
	_, err = s.do(ctx, "send", kernel.EditOwn, func(tx *kernel.Tx) error {
		there = nil
		if err := refuseKept(tx, sending.MessageID); err != nil {
			return err
		}
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		conversation, at, err := find(tx, sending.MessageID)
		if err != nil {
			return err
		}
		if !s.owns(conversation) {
			return s.k.Actor().Refusal()
		}
		if m := conversation.Messages[at]; authorOf(m) == ByService && !waits(m) {
			message, err := b.readMessage(m)
			there = &message
			return err
		}
		if p, err = s.prepare(b, c, sending.MessageID, sending.Share); err != nil {
			return err
		}
		if request := conversation.Messages[at].Request; request != nil && request.Open && !stuck(tx)(*request) {
			return kernel.ErrConflict // it is on its way already
		}
		if p.problem != nil {
			return &kernel.InvalidError{Problems: []kernel.Problem{*p.problem}}
		}
		if (sending.Stamp != "" || !p.agreedTo()) && sending.Stamp != p.stamp {
			return kernel.ErrConflict
		}
		s.running.allowed(one, p.conversation.ID, "", p.share)
		return s.reserve(tx, c, &p)
	})
	if err != nil {
		return Message{}, err
	}
	if there != nil {
		return *there, nil
	}
	return s.request(ctx, c, p, sending.MessageID, words)
}

// reserve notes that a request is on its way, and keeps what it can cost free of the limit. Two requests
// cannot both have the last of it, because the second one reads what the first one wrote.
func (s service) reserve(tx *kernel.Tx, c aidesk.Connection, p *prepared) error {
	all, err := kernel.List(tx, kernel.Conversations)
	if err != nil {
		return err
	}
	for _, old := range all {
		if old.ID == p.conversation.ID {
			continue
		}
		before := openRequests(old)
		old.Messages = slices.Clone(old.Messages)
		if err := settle(tx, old, old.Messages, stuck(tx)); err != nil {
			return err
		}
		if openRequests(old) != before {
			if err := kernel.Put(tx, kernel.Conversations, old); err != nil {
				return err
			}
		}
	}
	conversation := p.conversation
	conversation.Messages = slices.Clone(conversation.Messages)
	if err := settle(tx, conversation, conversation.Messages, stuck(tx)); err != nil {
		return err
	}
	told := kindsOf(p.sends)
	if p.share == p.agreed && !p.moved {
		told = append(told, readKinds(conversation.Told)...)
	}
	conversation.Share, conversation.Service, conversation.Told = string(p.share), string(c.To()), storedKinds(told)
	p.began = tx.Now()
	conversation.Messages[p.at].Request = &domain.AIRequest{Service: c.Name, Model: c.Model, At: p.began, Items: storedItems(p.sends),
		Open: true, AtMost: p.atMost, Priced: p.priced, WithoutDetail: p.share == Totals}
	return kernel.Put(tx, kernel.Conversations, conversation)
}

func openRequests(c domain.Conversation) int {
	n := 0
	for _, m := range c.Messages {
		if m.Request != nil && m.Request.Open {
			n++
		}
	}
	return n
}

// request asks the service once and keeps what it answers. What was asked is booked also when ctx has
// ended. An answer that arrives after somebody stopped it, took the consent back or switched AI off is
// kept as text, and nothing it proposes is.
func (s service) request(ctx context.Context, c aidesk.Connection, p prepared, messageID string, words func(string)) (Message, error) {
	if words == nil {
		words = func(string) {}
	}
	var reply aidesk.Answer
	failed := aidesk.ErrNotSent
	p.request.To = c.To()
	if ctx.Err() == nil {
		reply, failed = s.outside.Talker.Ask(ctx, p.request, words)
	}
	over := ctx.Err() != nil || errors.Is(failed, aidesk.ErrStopped) || failed == nil && s.switchedOff(context.WithoutCancel(ctx), c)
	var out Message
	_, err := s.do(context.WithoutCancel(ctx), "receive", kernel.EditOwn, func(tx *kernel.Tx) error {
		conversation, at, err := find(tx, messageID)
		if err != nil {
			return err // it was removed, and what it can have cost was booked then
		}
		conversation.Messages = slices.Clone(conversation.Messages)
		m := &conversation.Messages[at]
		if m.Request == nil || !m.Request.Open || !m.Request.At.Equal(p.began) {
			return kernel.ErrConflict // it was given up on, and booked then
		}
		request := *m.Request
		request.Open = false
		cost, err := s.costs(c, p, reply, failed)
		if err != nil {
			return err
		}
		request.Cost = cost.Cost
		m.Request = &request
		m.By, m.Role, m.Saw, m.CreatedAt = string(ByService), roleAssistant, string(p.share), tx.Now()
		m.Text, m.Says, m.Figures, m.State, m.Problem, m.Args = reply.Text, nil, nil, "", "", nil
		m.Tokens, m.PromptTokens, m.CompletionTokens = int(cost.Tokens), int(reply.In), int(reply.Out)
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		back, err := withdrawn(b, p, conversation, string(c.To()))
		if err != nil {
			return err
		}
		if err := s.receive(tx, b, p, conversation.ID, m, reply, failed, over || back); err != nil {
			return err
		}
		conversation.UpdatedAt = tx.Now()
		if err := kernel.Put(tx, kernel.Conversations, conversation); err != nil {
			return err
		}
		if cost.Reached {
			if err := aibudget.BookAt(tx, request.At, featureOf(conversation), cost.Tokens, cost.Cost, request.Priced); err != nil {
				return err
			}
		}
		out, err = b.readMessage(*m)
		return err
	})
	return out, err
}

// costs says what a request cost. When the service did not count, it is the most it can have been, and
// nothing when it did no work on it.
func (s service) costs(c aidesk.Connection, p prepared, reply aidesk.Answer, failed error) (aibudget.Outcome, error) {
	out := aibudget.Outcome{Reached: true, Cost: p.atMost}
	if !reply.Counted {
		if aidesk.Free(failed) {
			out = aibudget.Outcome{}
		}
		return out, nil
	}
	var err error
	if out.Tokens, err = money.Add(reply.In, reply.Out); err != nil || c.Price == nil {
		out.Cost = 0
		return out, err
	}
	out.Cost, err = tokensCost(*c.Price, reply.In, reply.Out)
	return out, err
}

// receive fills a message with what came back.
func (s service) receive(tx *kernel.Tx, b *books, p prepared, conversationID string, m *domain.ChatMessage, reply aidesk.Answer, failed error, stopped bool) error {
	fail := func(code string) { m.State, m.Problem = string(Failed), code }
	switch {
	case stopped:
		m.State = string(Stopped)
		return nil
	case errors.Is(failed, aidesk.ErrOffline):
		fail(ProblemOffline)
		return nil
	case errors.Is(failed, aidesk.ErrKey):
		fail(ProblemKey)
		return nil
	case errors.Is(failed, aidesk.ErrCredit):
		fail(ProblemCredit)
		return nil
	case errors.Is(failed, aidesk.ErrNotSent):
		fail(ProblemSetup)
		return nil
	case failed != nil:
		fail(ProblemAnswer)
		return nil
	}
	proposal, needsMore, err := b.propose(p.draft, conversationID, reply.Calls)
	if err != nil {
		return err
	}
	switch {
	case len(proposal.Changes) > 0:
		m.ProposalID = proposal.ID
		if err := keep(tx, kernel.Values, keyProposal+proposal.ID, proposal); err != nil {
			return err
		}
	case needsMore && !filled(reply.Text):
		m.Says = []domain.AssistantFact{{Kind: string(CannotSay)}}
	case !filled(reply.Text):
		fail(ProblemAnswer)
		return nil
	}
	if m.Needs = string(Nothing); needsMore {
		m.Needs = string(Detail)
	}
	return nil
}
