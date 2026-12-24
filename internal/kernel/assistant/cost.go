// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What asked, as the record of costs calls it.
const (
	bookedQuestions = "assistant"
	bookedHelpers   = "scheduled"
)

var uses = map[string]UseKind{
	bookedQuestions: UseQuestions, "assistant-title": UseQuestions, bookedHelpers: UseHelpers, "import": UseImports, "receipt": UseImports,
}

// tokensCost is what a request costs in billionths of a dollar.
func tokensCost(price aidesk.Price, in, out int64) (int64, error) {
	return aicost.Tokens(price.In, price.Out, in, out)
}

func costOf(billionths int64, known bool) Cost {
	if !known {
		return Cost{}
	}
	return Cost{Amount: aicost.Cents(billionths), UnderCent: billionths > 0 && billionths < aicost.PerCent, Known: true}
}

// refusal says why a request that costs at most so much cannot be made, and is nil when it can.
func refusal(s aibudget.Spending, atMost int64, priced bool) *kernel.Problem {
	switch s.Allows(atMost, priced) {
	case aibudget.Reached:
		return problemOf(ProblemLimit, money.New(*s.Limit/aicost.PerCent, aicost.Currency))
	case aibudget.NoPrice:
		return problemOf(ProblemPrice)
	case aibudget.TooMuch:
		return problemOf(ProblemCost, aicost.Cents(atMost), *s.Left())
	}
	return nil
}

// featureOf is what a conversation costs under.
func featureOf(c domain.Conversation) string {
	if c.Helper != "" {
		return bookedHelpers
	}
	return bookedQuestions
}

// settle books the requests of messages that nobody waits for any more, at the most they can have cost.
func settle(tx *kernel.Tx, c domain.Conversation, messages []domain.ChatMessage, wanted func(domain.AIRequest) bool) error {
	for i := range messages {
		request := messages[i].Request
		if request == nil || !request.Open || !wanted(*request) {
			continue
		}
		done := *request
		done.Open, done.Cost = false, done.AtMost
		messages[i].Request = &done
		if err := aibudget.BookAt(tx, done.At, featureOf(c), 0, done.Cost, done.Priced); err != nil {
			return err
		}
	}
	return nil
}

// spent lists what AI cost this month by the part of the app that asked.
func (s service) spent(r kernel.Reader) (Spent, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return Spent{}, err
	}
	sums, each := map[UseKind]int64{}, map[UseKind]*Use{}
	out := Spent{Total: money.Zero(aicost.Currency)}
	for _, use := range aispend.NewLedger(settings.AISpend).Month(s.k.Now()).ByFeature {
		kind := cmp.Or(uses[use.Feature], UseOther)
		cost, err := aibudget.Billionths(use.CostUSD)
		if err != nil {
			return out, err
		}
		if sums[kind], err = money.Add(sums[kind], cost); err != nil {
			return out, err
		}
		if each[kind] == nil {
			each[kind] = &Use{Kind: kind}
		}
		each[kind].Count += use.Calls
		out.Unknown += use.UnpricedCalls
	}
	for kind, use := range each {
		use.Amount = aicost.Cents(sums[kind])
		if out.Total, err = out.Total.Add(use.Amount); err != nil {
			return out, err
		}
		out.Uses = append(out.Uses, *use)
	}
	slices.SortFunc(out.Uses, func(a, b Use) int {
		return cmp.Or(cmp.Compare(b.Amount.Amount, a.Amount.Amount), cmp.Compare(a.Kind, b.Kind))
	})
	return out, nil
}
