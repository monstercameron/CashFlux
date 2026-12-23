// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"errors"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
)

// spentOn is what the record of AI costs calls reading files.
const spentOn = "import"

// blocked returns why a request cannot be sent now: what the reader says, or the limit for the month.
func (s service) blocked(ctx context.Context, terms Terms) (Blocked, error) {
	if terms.Blocked != "" {
		return terms.Blocked, nil
	}
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Blocked, error) { return overLimit(r, s.k, terms) })
}

func blockedFor(verdict aibudget.Verdict) Blocked {
	switch verdict {
	case aibudget.Reached:
		return BlockedLimit
	case aibudget.NoPrice:
		return BlockedPrice
	case aibudget.TooMuch:
		return BlockedCost
	}
	return ""
}

func overLimit(r kernel.Reader, k *kernel.Kernel, terms Terms) (Blocked, error) {
	spent, err := aibudget.Read(r, k.Now())
	if err != nil {
		return "", err
	}
	return blockedFor(spent.Allows(terms.AtMost, terms.Priced)), nil
}

// send makes a request and returns the text of the answer. What it can cost at most is kept free before it
// goes, and what it did cost is booked after, also when nobody waits for the answer any more.
func (s service) send(ctx context.Context, a asked, terms Terms) (string, error) {
	id := kernel.NewID()
	_, err := s.do(ctx, "documents.ask-service", func(tx *kernel.Tx) error {
		// Another window can have asked since the last look; Begin settles expired open requests first.
		err := aibudget.Begin(tx, aibudget.Request{ID: id, Feature: spentOn, AtMost: terms.AtMost, Priced: terms.Priced})
		var refused *aibudget.Refusal
		if errors.As(err, &refused) {
			return refuse("file", blockedFor(refused.Verdict).problem(), a.Name)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	answer, failed := s.reader.Send(ctx, a.Request)
	_, err = s.do(context.WithoutCancel(ctx), "documents.book-service", func(tx *kernel.Tx) error {
		return aibudget.End(tx, id, aibudget.Outcome{Tokens: answer.Tokens, Cost: answer.Cost, Reached: answer.Reached})
	})
	if failed != nil {
		return "", notRead(ctx, failed, a.Name)
	}
	// It took so long that it was booked at its most. The answer is still good.
	if err != nil && !errors.Is(err, aibudget.ErrBooked) {
		return "", err
	}
	return answer.Text, nil
}
