// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/agentmemory"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/plainname"
	household "github.com/monstercameron/CashFlux/internal/settings"
)

const (
	instructionsKey = "cashflux:chat-system-prompt"
	factsKey        = "cashflux:agent-memory"

	// aiCurrency is the one that AI services ask for.
	aiCurrency = "USD"
)

var highestAILimit = money.New(aibudget.MostLimit, aiCurrency)

func (s service) Service(ctx context.Context) (Service, error) {
	out, err := s.Host.Service(ctx)
	if err != nil {
		return Service{}, err
	}
	now := s.k.Now()
	mine, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Service, error) {
		stored, err := kernel.Settings(r)
		if err != nil {
			return Service{}, err
		}
		var mine Service
		if mine.Limit, err = limitIn(stored); err != nil {
			return Service{}, err
		}
		if mine.Spent, mine.SpentUnknown, err = spentIn(stored, now); err != nil {
			return Service{}, err
		}
		mine.Text, err = aiText(r)
		return mine, err
	})
	if err != nil {
		return Service{}, err
	}
	out.CanEdit, out.Limit, out.Spent, out.SpentUnknown, out.Text = s.canEdit(), mine.Limit, mine.Spent, mine.SpentUnknown, mine.Text
	return out, nil
}

// dollars reads a stored number of dollars, to the cent.
func dollars(number float64) (money.Money, error) { // float: how Settings keeps the limit and the costs
	rate, err := money.RateOf(number)
	if err != nil {
		return money.Money{}, err
	}
	cents, err := rate.Of(100, money.RoundHalfAwayFromZero)
	return money.New(cents, aiCurrency), err
}

func limitIn(stored household.Settings) (*money.Money, error) {
	if stored.AISpendCapUSD <= 0 {
		return nil, nil
	}
	limit, err := dollars(stored.AISpendCapUSD)
	if errors.Is(err, money.ErrOverflow) || err == nil && limit.Amount > aibudget.MostLimit {
		limit, err = highestAILimit, nil // what counts of one that was set before there was a highest
	}
	return &limit, err
}

func spentIn(stored household.Settings, now time.Time) (money.Money, int, error) {
	summary := aispend.NewLedger(stored.AISpend).Month(now)
	amount, err := dollars(summary.CostUSD)
	return amount, summary.UnpricedCalls, err
}

func aiText(r kernel.Reader) (AIText, error) {
	instructions, _, err := kernel.Value(r, kernel.SettingValues, instructionsKey)
	if err != nil {
		return AIText{}, err
	}
	facts, _, err := kernel.Value(r, kernel.SettingValues, factsKey)
	return AIText{Instructions: instructions, Facts: agentmemory.Load(facts).Facts}, err
}

func (s service) SetAILimit(ctx context.Context, limit *money.Money) (kernel.Receipt, error) {
	return s.change(ctx, "setAILimit", func(tx *kernel.Tx) error {
		if limit != nil && (limit.Amount <= 0 || limit.Currency != aiCurrency) {
			return invalid("limit", ProblemLimit)
		}
		if limit != nil && limit.Amount > aibudget.MostLimit {
			return invalid("limit", ProblemLimitTooHigh, highestAILimit)
		}
		stored, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		now, err := limitIn(stored)
		if err != nil {
			return err
		}
		if (now == nil) == (limit == nil) && (now == nil || *now == *limit) {
			return nil
		}
		stored.AISpendCapUSD = 0
		if limit != nil {
			rate, err := money.NewRate(limit.Amount, 100)
			if err != nil {
				return err
			}
			// float: how Settings keeps it; it is read back as the decimal number.
			if stored.AISpendCapUSD, err = strconv.ParseFloat(rate.Decimal(2), 64); err != nil {
				return err
			}
		}
		return kernel.PutSettings(tx, stored)
	})
}

func (s service) SetAIText(ctx context.Context, text AIText) (kernel.Receipt, error) {
	return s.change(ctx, "setAIText", func(tx *kernel.Tx) error {
		instructions := cleanPrompt(text.Instructions)
		if utf8.RuneCountInString(instructions) > domain.LongestText {
			return invalid("instructions", ProblemTooLong, domain.LongestText)
		}
		facts, err := cleanFacts(text.Facts)
		if err != nil {
			return err
		}
		now, err := aiText(tx)
		if err != nil {
			return err
		}
		if instructions != strings.TrimSpace(now.Instructions) {
			if err := setText(tx, instructionsKey, instructions, instructions == ""); err != nil {
				return err
			}
		}
		if slices.Equal(facts, now.Facts) {
			return nil
		}
		return setText(tx, factsKey, agentmemory.Store{Facts: facts}.Marshal(), len(facts) == 0)
	})
}

// cleanPrompt keeps multi-line instructions intact while removing invisible format and non-space
// control characters. Text with nothing visible becomes empty.
func cleanPrompt(text string) string {
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		if (unicode.IsControl(r) && !unicode.IsSpace(r)) || (unicode.Is(unicode.Cf, r) && r != '\u200d') {
			return -1
		}
		return r
	}, text))
	if !kernel.Seen(text) {
		return ""
	}
	return text
}

func setText(tx *kernel.Tx, name, text string, empty bool) error {
	if empty {
		return kernel.ClearValue(tx, kernel.SettingValues, name)
	}
	return kernel.SetValue(tx, kernel.SettingValues, name, text)
}

// cleanFacts leaves out empty, invisible and repeated facts. What the store would cut off is refused instead.
func cleanFacts(facts []string) ([]string, error) {
	var out []string
	for _, fact := range facts {
		fact = strings.TrimSpace(plainname.Clean(fact))
		if !kernel.Seen(fact) || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, fact) }) {
			continue
		}
		if len([]rune(fact)) > agentmemory.MaxFactLength {
			return nil, invalid("facts", ProblemTooLong, agentmemory.MaxFactLength)
		}
		out = append(out, fact)
	}
	if len(out) > agentmemory.MaxFacts {
		return nil, invalid("facts", ProblemTooMany, agentmemory.MaxFacts)
	}
	return out, nil
}
