// SPDX-License-Identifier: MIT

// Package aiservice sends to the AI service that is set up on this device what the assistant and the
// settings ask for. What may be sent is decided in the kernel, and whether and where to in package ai.
package aiservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AnswerWithin is how long the service has for an answer.
const AnswerWithin = 3 * time.Minute

// ErrLate says that the service took longer than AnswerWithin.
var ErrLate = errors.New("aiservice: the AI service took too long")

// Sender starts one request. piece gets the answer as it comes in, and exactly one of done and failed
// ends it. After the function it returns none of them is called.
type Sender func(messages []ai.Message, tools []ai.Tool, piece func(string), done func(ai.Message, ai.Usage), failed func(ai.Failure)) (cancel func())

// Talk makes one request of the assistant with send and waits for the answer. Its errors are those of
// assistant.Asker.
func Talk(ctx context.Context, request assistant.Request, send Sender, words func(soFar string)) (assistant.Reply, error) {
	if err := ctx.Err(); err != nil {
		return assistant.Reply{}, err
	}
	var text soFar
	news := make(chan struct{}, 1)
	heard := func(piece string) {
		text.add(piece)
		select {
		case news <- struct{}{}:
		default: // the page has not looked at the last piece yet, and sees both at once
		}
	}
	ends := make(chan ended[assistant.Reply], 1)
	messages, tools := messagesOf(request)
	cancel := send(messages, tools, heard, func(message ai.Message, usage ai.Usage) {
		ends <- ended[assistant.Reply]{value: replyOf(message, usage), answered: true}
	}, func(why ai.Failure) { ends <- ended[assistant.Reply]{failed: why} })
	late := time.NewTimer(AnswerWithin)
	defer late.Stop()
	for {
		select {
		case <-news:
			words(text.String())
		case end := <-ends:
			if end.answered {
				return end.value, nil
			}
			return assistant.Reply{Text: text.String()}, whyNoAnswer(end.failed, text.String() != "")
		case <-ctx.Done():
			cancel()
			return assistant.Reply{Text: text.String()}, ctx.Err()
		case <-late.C:
			cancel()
			return assistant.Reply{Text: text.String()}, ErrLate
		}
	}
}

// ended is how a request ended: answered with a value, or not, with what the service or package ai said
// instead.
type ended[T any] struct {
	answered bool
	value    T
	failed   ai.Failure
}

// whyNoAnswer names the reasons a person can do something about. A service that has begun to answer was
// reached, whatever ended the answer.
func whyNoAnswer(why ai.Failure, begun bool) error {
	switch {
	case why.Cause == ai.CauseStopped:
		return assistant.ErrStopped
	case why.Cause == ai.CauseOff || why.Cause == ai.CauseNotSent:
		return assistant.ErrNotSent
	case begun:
	case why.Cause == ai.CauseKey:
		return assistant.ErrKey
	case why.Cause == ai.CauseNotReached:
		return assistant.ErrOffline
	case why.Free():
		return fmt.Errorf("%w: %q", assistant.ErrDeclined, why.Message)
	}
	return fmt.Errorf("aiservice: the AI service gave no answer: %q", why.Message)
}

func messagesOf(request assistant.Request) ([]ai.Message, []ai.Tool) {
	messages := []ai.Message{{Role: ai.RoleSystem, Content: request.Rules}, {Role: ai.RoleUser, Content: request.Data}}
	for _, turn := range request.Turns {
		role := ai.RoleAssistant
		if turn.By == assistant.ByPerson {
			role = ai.RoleUser
		}
		messages = append(messages, ai.Message{Role: role, Content: turn.Text})
	}
	var tools []ai.Tool
	for _, tool := range request.Tools {
		tools = append(tools, ai.FunctionTool(tool.Name, tool.Says, tool.Input))
	}
	return messages, tools
}

func replyOf(message ai.Message, usage ai.Usage) assistant.Reply {
	reply := assistant.Reply{Text: message.Content, Counted: usage.TotalTokens > 0, In: int64(usage.PromptTokens), Out: int64(usage.CompletionTokens)}
	for _, call := range message.ToolCalls {
		reply.Calls = append(reply.Calls, assistant.Call{Tool: call.Function.Name, Input: json.RawMessage(call.Function.Arguments)})
	}
	return reply
}

// soFar is an answer that is still coming in.
type soFar struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *soFar) add(piece string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text.WriteString(piece)
}

func (s *soFar) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// PriceOf returns what a token of a model costs, or nil when that is not known. The list has dollars for
// a million of them, so a dollar there is a thousand billionths for one.
func PriceOf(model string) (*assistant.Price, error) {
	listed, ok := ai.PriceOf(model)
	if !ok {
		return nil, nil
	}
	in, err := perToken(listed.Input)
	if err != nil {
		return nil, err
	}
	out, err := perToken(listed.Output)
	return &assistant.Price{In: in, Out: out}, err
}

func perToken(dollars float64) (int64, error) {
	rate, err := money.RateOf(dollars)
	if err != nil {
		return 0, err
	}
	return rate.Of(1000, money.RoundCeiling)
}
