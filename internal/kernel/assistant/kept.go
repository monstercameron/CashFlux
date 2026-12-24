// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/smart"
)

// errNotKept means that the app cannot go on by itself now.
var errNotKept = errors.New("assistant: what the helpers did is not on the device")

// neverSent are the problems of a request that did not leave the device.
var neverSent = []string{ProblemOffline, ProblemSetup}

// kept waits until everything is on the device.
func (s service) kept(ctx context.Context) error {
	if s.outside.Keep == nil {
		return nil
	}
	if err := s.outside.Keep(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("%w: %w", errNotKept, err)
	}
	return nil
}

// stands waits until the note that a helper asks is on the device, and reports whether it still asks. By
// then another window may have saved something: the note is given up for that, or the consent was taken back
// there.
func (s service) stands(ctx context.Context, c aidesk.Connection, p prepared, messageID string) (bool, error) {
	if err := s.kept(ctx); err != nil {
		return false, err
	}
	if ctx.Err() != nil || s.switchedOff(ctx, c) {
		return false, nil
	}
	return ask(ctx, s, func(b *books) (bool, error) {
		conversation, at, err := find(b.r, messageID)
		if errors.Is(err, kernel.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if request := conversation.Messages[at].Request; request == nil || !request.Open {
			return false, nil
		}
		back, err := withdrawn(b, p, conversation, string(c.To()))
		return !back && err == nil, err
	})
}

// takeBack removes the note of a helper that asked nobody, so that it stays due. before is what was agreed
// when it was noted. A conversation in which somebody has written meanwhile stays, and says that nothing was
// sent.
func (s service) takeBack(ctx context.Context, p prepared, messageID string, before smart.Helper) error {
	_, err := s.k.Do(context.WithoutCancel(ctx), kernel.Command{Name: "assistant.unsent", Needs: kernel.Automatic, Final: FinalRemoved, Plan: func(tx *kernel.Tx) error {
		conversation, at, err := find(tx, messageID)
		if errors.Is(err, kernel.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(conversation.Messages) == len(p.conversation.Messages) {
			_, err = kernel.Delete(tx, kernel.Conversations, conversation.ID)
		} else {
			conversation.Messages = append([]domain.ChatMessage(nil), conversation.Messages...)
			m := &conversation.Messages[at]
			if m.Request != nil && m.Request.Open {
				closed := *m.Request
				closed.Open = false
				m.Request, m.By, m.Says, m.State, m.Problem = &closed, string(ByService), nil, string(Failed), ProblemSetup
			}
			err = kernel.Put(tx, kernel.Conversations, conversation)
		}
		if err != nil {
			return err
		}
		return setHelper(tx, p.helper, func(agreed *smart.Helper) {
			if agreed.LastAnswer == messageID {
				agreed.LastRun, agreed.LastAnswer = before.LastRun, before.LastAnswer
			}
		})
	}})
	return err
}
