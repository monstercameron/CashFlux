// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

var errOpenRequest = errors.New("assistant: open request")

func hasOpenRequest(messages []domain.ChatMessage) bool {
	return slices.ContainsFunc(messages, func(m domain.ChatMessage) bool {
		return m.Request != nil && m.Request.Open
	})
}

func (s service) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	if kept, err := s.isKeptTarget(ctx, id); err != nil {
		return kernel.Receipt{}, err
	} else if kept {
		return s.removeKept(ctx, id)
	}
	plan := func(allowOpen bool) func(*kernel.Tx, domain.Conversation) error {
		return func(tx *kernel.Tx, c domain.Conversation) error {
			if !allowOpen && hasOpenRequest(c.Messages) {
				return errOpenRequest
			}
			if err := drop(tx, c, c.Messages); err != nil {
				return err
			}
			_, err := kernel.Delete(tx, kernel.Conversations, id)
			return err
		}
	}
	receipt, err := s.k.Do(ctx, kernel.Command{Name: "assistant.remove", Needs: kernel.EditOwn, Plan: s.onOwn(id, plan(false))})
	if errors.Is(err, errOpenRequest) {
		receipt, err = s.k.Do(ctx, kernel.Command{Name: "assistant.remove", Needs: kernel.EditOwn, Final: FinalRemoved, Plan: s.onOwn(id, plan(true))})
	}
	if err == nil {
		s.running.withdraw(id, Nothing)
	}
	return receipt, err
}

func (s service) Allow(ctx context.Context, id string, share Share) (kernel.Receipt, error) {
	if !isShare(share) {
		return kernel.Receipt{}, kernel.ErrInvalid
	}
	if err := s.refuseKept(ctx, id); err != nil {
		return kernel.Receipt{}, err
	}
	service := s.identity(ctx)
	receipt, err := s.do(ctx, "allow", kernel.EditOwn, func(tx *kernel.Tx) error {
		if err := refuseKept(tx, id); err != nil {
			return err
		}
		c, found, err := kernel.Get(tx, kernel.Conversations, id)
		if err != nil {
			return err
		}
		if found {
			if !s.owns(c) {
				return s.k.Actor().Refusal()
			}
			if c.Service, err = consent(s.running.showed(id, service), Share(c.Share), share, c.Service, service); err != nil {
				return err
			}
			c.Share, c.Told = string(share), ""
			if share != Nothing {
				c.Told = storedKinds(s.running.told(id, service))
			}
			return kernel.Put(tx, kernel.Conversations, c)
		}
		if !s.k.Allows(kernel.EditRecords) {
			return s.k.Actor().Refusal()
		}
		return s.allowHelper(tx, id, share, service)
	})
	if err == nil {
		s.running.withdraw(id, share)
	}
	return receipt, err
}
