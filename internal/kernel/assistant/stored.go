// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	roleUser      = "user"
	roleAssistant = "assistant"
)

func amountOf(m money.Money) *money.Money {
	if m.Currency == "" {
		return nil
	}
	return &m
}

func valueOf(m *money.Money) money.Money {
	if m == nil {
		return money.Money{}
	}
	return *m
}

func storedFact(f Fact) domain.AssistantFact {
	return domain.AssistantFact{Kind: string(f.Kind), Name: f.Name, Other: f.Other, Was: f.Was, Amount: amountOf(f.Amount), Than: amountOf(f.Than),
		Count: f.Count, Day: f.Day, Until: f.Until, Currencies: f.Currencies}
}

func readFact(f domain.AssistantFact) Fact {
	return Fact{Kind: FactKind(f.Kind), Name: f.Name, Other: f.Other, Was: f.Was, Amount: valueOf(f.Amount), Than: valueOf(f.Than),
		Count: f.Count, Day: f.Day, Until: f.Until, Currencies: f.Currencies}
}

func storedFigure(f Figure) domain.AssistantFigure {
	return domain.AssistantFigure{Says: storedFact(f.Says), Total: f.Total.Amount, Missing: f.Total.Missing, Owner: string(f.Owner), ID: f.ID, From: f.From, To: f.To}
}

func readFigure(f domain.AssistantFigure) Figure {
	return Figure{Says: readFact(f.Says), Total: kernel.Total{Amount: f.Total, Missing: f.Missing}, Owner: Owner(f.Owner), ID: f.ID, From: f.From, To: f.To}
}

func storedItems(items []Item) []domain.AIItem {
	var out []domain.AIItem
	for _, item := range items {
		out = append(out, domain.AIItem{Kind: string(item.Kind), Count: item.Count})
	}
	return out
}

func readItems(items []domain.AIItem) []Item {
	var out []Item
	for _, item := range items {
		out = append(out, Item{Kind: ItemKind(item.Kind), Count: item.Count})
	}
	return out
}

func mapped[A, B any](list []A, to func(A) B) []B {
	var out []B
	for _, a := range list {
		out = append(out, to(a))
	}
	return out
}

// authorOf says who wrote a message. Older ones do not say it: what cost tokens came from the service,
// and it saw everything there was.
func authorOf(m domain.ChatMessage) Author {
	switch {
	case m.By != "":
		return Author(m.By)
	case m.Role == roleUser:
		return ByPerson
	case m.Tokens > 0 || len(m.Sources) > 0:
		return ByService
	}
	return ByDevice
}

func sawOf(m domain.ChatMessage) Share {
	if m.By == "" && authorOf(m) == ByService {
		return Detail
	}
	return Share(m.Saw)
}

// readMessage is a message as the page gets it.
func (b *books) readMessage(m domain.ChatMessage) (Message, error) {
	out := Message{ID: m.ID, By: authorOf(m), Text: m.Text, Says: mapped(m.Says, readFact), State: Done, Share: sawOf(m), Needs: Share(m.Needs),
		At: m.CreatedAt.In(b.now.Location())} // moment: when it was written
	if m.State != "" {
		out.State = MessageState(m.State)
	}
	if m.Request != nil && out.By == ByService {
		out.Service = m.Request.Service
	}
	if m.Problem != "" {
		out.Problem = &kernel.Problem{Code: m.Problem}
		for _, arg := range m.Args {
			out.Problem.Args = append(out.Problem.Args, arg)
		}
	}
	if m.ProposalID == "" {
		return out, nil
	}
	proposal, found, err := readProposal(b.r, m.ProposalID)
	if err != nil || !found {
		return out, err
	}
	line, err := b.lineOf(proposal)
	if err != nil {
		return out, err
	}
	out.Proposal = &line
	return out, nil
}

// find returns the conversation with a message, and the place of the message in it.
func find(r kernel.Reader, messageID string) (domain.Conversation, int, error) {
	all, err := kernel.List(r, kernel.Conversations)
	if err != nil {
		return domain.Conversation{}, 0, err
	}
	for _, c := range all {
		if i := place(c, messageID); i >= 0 {
			return c, i, nil
		}
	}
	return domain.Conversation{}, 0, notFound(kernel.Conversations, messageID)
}

func (s service) conversationFast(ctx context.Context, id string, c aidesk.Connection, now time.Time) (Conversation, bool, error) {
	type fastTalk struct {
		conv      Conversation
		needBooks bool
	}
	fast, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (fastTalk, error) {
		stored, found, err := kernel.Get(r, kernel.Conversations, id)
		if err != nil {
			return fastTalk{}, err
		}
		if !found {
			return fastTalk{needBooks: true}, nil
		}
		for _, m := range stored.Messages {
			if m.ProposalID != "" {
				return fastTalk{needBooks: true}, nil
			}
		}
		out := Conversation{
			ID: stored.ID, Title: stored.Title, Helper: HelperKind(stored.Helper),
			Today: dateutil.DayStart(now), Share: Share(stored.Share),
			Moved: moved(stored, string(c.To())), CanEdit: s.owns(stored), Stamp: titleStamp(stored),
		}
		sp, err := aibudget.Read(r, now)
		if err != nil {
			return fastTalk{}, err
		}
		out.Service = serviceOf(c, sp)
		lite := &books{r: r, now: now}
		for _, m := range stored.Messages {
			message, err := lite.readMessage(m)
			if err != nil {
				return fastTalk{}, err
			}
			out.Messages = append(out.Messages, message)
		}
		return fastTalk{conv: out}, nil
	})
	return fast.conv, fast.needBooks, err
}

func place(c domain.Conversation, messageID string) int {
	if messageID == "" {
		return -1
	}
	return slices.IndexFunc(c.Messages, func(m domain.ChatMessage) bool { return m.ID == messageID })
}
