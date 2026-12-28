// SPDX-License-Identifier: MIT

// Package assistantwords turns what the assistant area of the kernel has to say into sentences, for the
// screens of the old app.
package assistantwords

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Translate looks up a copy key.
type Translate func(key string, args ...any) string

// counted are the facts whose words depend on a number. Findings without a name are counted too.
var counted = []assistant.FactKind{
	assistant.FoundDuplicate, assistant.FoundUnsorted, assistant.SayBills, assistant.SayLate, assistant.SaySubscriptions, assistant.SayFindings,
	assistant.SayTasks, assistant.ChangeMerge, assistant.FigureBills, assistant.FigureLate, assistant.FigureOverdrawn, assistant.FigureSubscriptions,
}

// bands are the names of a health score that have a sentence of their own.
var bands = []string{"excellent", "good", "fair", "weak", "critical"}

// Key returns the copy key of a fact.
func Key(f assistant.Fact) string {
	key, plural := "assistant.fact."+string(f.Kind), slices.Contains(counted, f.Kind)
	switch f.Kind {
	case assistant.SaySpent, assistant.SaySpentNothing, assistant.FigureSpent:
		if f.Name == "" {
			key += ".all"
		}
	case assistant.StartAfford, assistant.SayAfford, assistant.SayNotAfford, assistant.SayAffordSooner:
		if f.Day.IsZero() {
			key += ".now"
		}
	case assistant.ChangeCategory:
		if f.Was == "" {
			key += ".first"
		}
	case assistant.SayLargest, assistant.SayMost, assistant.SayPaid, assistant.SayReceived:
		if f.Name == "" {
			key += ".unnamed"
		}
	case assistant.SayHealth:
		if slices.Contains(bands, f.Other) {
			key += "." + f.Other
		}
	case assistant.SayNoHealth:
		if f.Day.IsZero() {
			key += ".open"
		}
	case assistant.ChangeTask:
		if f.Day.IsZero() {
			key += ".open"
		}
	default:
		if strings.HasPrefix(string(f.Kind), "found.") && f.Name == "" && f.Kind != assistant.FoundUnsorted {
			key, plural = key+".several", true
		}
	}
	switch {
	case !plural:
		return key
	case f.Count == 1:
		return key + ".one"
	}
	return key + ".other"
}

// Say returns the sentence for a fact. Names stay as they are, whatever is in them.
func Say(f assistant.Fact, today time.Time, translate Translate) string {
	return strings.NewReplacer(
		"{name}", f.Name, "{other}", f.Other, "{was}", f.Was, "{amount}", Amount(f.Amount), "{than}", Amount(f.Than),
		"{count}", strconv.Itoa(f.Count), "{day}", Day(f.Day, today), "{until}", Day(f.Until, today), "{month}", month(f.Day, today),
		"{currencies}", strings.Join(f.Currencies, ", "),
	).Replace(translate(Key(f)))
}

// All returns the sentences of an answer as one text.
func All(facts []assistant.Fact, today time.Time, translate Translate) string {
	texts := make([]string, len(facts))
	for i, f := range facts {
		texts[i] = Say(f, today, translate)
	}
	return strings.Join(texts, " ")
}

// Amount writes an amount in its currency, and nothing for none.
func Amount(m money.Money) string {
	if m.Currency == "" {
		return ""
	}
	return money.FormatAccounting(m.Amount, currency.Decimals(m.Currency), currency.Symbol(m.Currency))
}

// Day writes a day, with its year when that is another one.
func Day(day, today time.Time) string { return written(day, today, "Jan 2") }

func month(day, today time.Time) string { return written(day, today, "January") }

func written(day, today time.Time, layout string) string {
	switch {
	case day.IsZero():
		return ""
	case day.Year() == today.Year():
		return day.Format(layout)
	case layout == "January":
		return day.Format("January 2006")
	}
	return day.Format("Jan 2, 2006")
}

// Item names a kind of data that is sent or stays, with how much of it.
func Item(item assistant.Item, translate Translate) string {
	key := "assistant.item." + string(item.Kind)
	switch item.Kind {
	case assistant.ItemQuestion, assistant.ItemOwn, assistant.ItemMemory, assistant.ItemPrivate:
		return translate(key)
	}
	if item.Count == 1 {
		return translate(key + ".one")
	}
	return translate(key+".other", item.Count)
}

// Cost writes the most a request can cost, or what it did cost.
func Cost(c assistant.Cost, translate Translate) string {
	switch {
	case !c.Known:
		return translate("assistant.cost.unknown")
	case c.UnderCent:
		return translate("assistant.cost.cent")
	}
	return Amount(c.Amount)
}
