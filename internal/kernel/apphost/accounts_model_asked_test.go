// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
)

// asked holds what the assistant says about net worth, cash and one of the accounts against the books.
func (h *amHome) asked(b *amBooks) {
	h.Helper()
	sums, account := b.amounts(""), amOne(h, b.inUse("")...)
	noCash := !slices.ContainsFunc(b.inUse(""), func(a domain.Account) bool { return b.kind(a) == "cash" && !a.ExcludeFromNetWorth })
	for _, q := range []struct {
		question string
		want     amSum
	}{
		{"what is our net worth", sums.net},
		{"how much cash do we have", sums.cash},
		{"what is the balance of " + account.Name, amSum{minor: b.now(account)}},
	} {
		facts, err := h.host.Assistant.Answer(h.ctx, q.question)
		h.must(err)
		if noCash && len(facts) > 0 && facts[0].Kind == assistant.CannotSay && q.want.String() == sums.cash.String() {
			h.seen["asked without cash"]++
			continue
		}
		if len(facts) == 0 || facts[0].Kind == assistant.CannotSay {
			h.Errorf("seed %d, %q gets no answer: %+v", h.seed, q.question, facts)
			continue
		}
		first := facts[0]
		if first.Kind == assistant.SayUnknown { // nothing at all has a rate, or there is no account of the kind
			h.seen["asked, unknown"]++
			h.is(q.question+", unknown", q.want.minor, int64(0))
			continue
		}
		h.seen["asked"]++
		got, missing := first.Amount.Amount, []string(nil)
		switch first.Kind {
		case assistant.SayOwed, assistant.SayDebt, assistant.SayOverdrawn:
			got = -got
		}
		for _, fact := range facts {
			if fact.Kind == assistant.SayMissing {
				missing = fact.Currencies
			}
		}
		h.is(q.question, fmt.Sprint(got, " without ", missing), q.want.String())
	}
}
