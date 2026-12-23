// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// spendMonths is how long the record of costs goes back.
	spendMonths = 12
	// openFor is after what time a request whose answer never came is booked at its most.
	openFor = 15 * time.Minute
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
func tokensCost(price Price, in, out int64) (int64, error) {
	return aicost.Tokens(price.In, price.Out, in, out)
}

func costOf(billionths int64, known bool) Cost {
	if !known {
		return Cost{}
	}
	return Cost{Amount: aicost.Cents(billionths), UnderCent: billionths > 0 && billionths < aicost.PerCent, Known: true}
}

// spending is what AI cost this month, and what may still be spent.
type spending struct {
	// booked and open are in billionths of a dollar. open is kept free for requests that are on their
	// way.
	booked, open int64
	// limit is nil without one.
	limit *int64
}

// billionths reads an amount of the record. Prices have fewer than nine places, so the nearest
// billionth is what was booked.
func billionths(dollars float64) (int64, error) { // float: the record keeps dollars as a number
	rate, err := money.RateOf(dollars)
	if err != nil {
		return 0, err
	}
	return rate.Of(aicost.PerDollar, money.RoundHalfEven)
}

func readSpending(r kernel.Reader, now time.Time) (spending, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return spending{}, err
	}
	var out spending
	for _, use := range aispend.NewLedger(settings.AISpend).Month(now).ByFeature {
		cost, err := billionths(use.CostUSD)
		if err != nil {
			return out, err
		}
		if out.booked, err = money.Add(out.booked, cost); err != nil {
			return out, err
		}
	}
	if settings.AISpendCapUSD > 0 { // float: read exactly below
		limit, err := billionths(settings.AISpendCapUSD)
		if err != nil {
			return out, err
		}
		out.limit = &limit
	}
	conversations, err := kernel.List(r, kernel.Conversations)
	if err != nil {
		return out, err
	}
	for _, c := range conversations {
		for _, m := range c.Messages {
			if m.Request == nil || !m.Request.Open {
				continue
			}
			if out.open, err = money.Add(out.open, m.Request.AtMost); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// reached says that nothing is left of the limit.
func (s spending) reached() bool { return s.limit != nil && s.booked >= *s.limit }

// left is what remains of the limit in cents, rounded down, and nil without one.
func (s spending) left() *money.Money {
	if s.limit == nil {
		return nil
	}
	left := aicost.LeftCents(*s.limit, s.booked, s.open)
	return &left
}

// allows says why a request that costs at most so much cannot be made, and nil when it can.
func (s spending) allows(atMost int64, priced bool) *kernel.Problem {
	switch {
	case s.limit == nil:
		return nil
	case s.reached():
		return problemOf(ProblemLimit, money.New(*s.limit/aicost.PerCent, aicost.Currency))
	case !priced:
		return problemOf(ProblemPrice)
	case !aicost.Fits(*s.limit, s.booked, s.open, atMost):
		return problemOf(ProblemCost, aicost.Cents(atMost), *s.left())
	}
	return nil
}

// book writes the cost of a request into the record that all of the app shares.
func book(tx *kernel.Tx, feature string, tokens int64, request domain.AIRequest) error {
	settings, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	ledger := aispend.NewLedger(settings.AISpend)
	ledger.Record(aispend.Entry{Feature: feature, At: tx.Now(), Tokens: int(tokens), HasCost: request.Priced,
		CostUSD: float64(request.Cost) / aicost.PerDollar}) // float: the record keeps dollars, see billionths
	ledger.Trim(tx.Now(), spendMonths)
	settings.AISpend = ledger.Buckets()
	return kernel.PutSettings(tx, settings)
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
		if err := book(tx, featureOf(c), 0, done); err != nil {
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
		cost, err := billionths(use.CostUSD)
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
