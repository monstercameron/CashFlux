// SPDX-License-Identifier: MIT

package duplicates

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// answer says what the page found: one sentence with its figure, then what else there is to know.
func answer(ctx context.Context, page duplicates.Page, oneFile bool) []design.Sentence {
	a := page.Answer
	count := design.Figure("count", design.CountText(a.Count), design.Plain)
	var out []design.Sentence
	switch {
	case a.Case == duplicates.Likely && a.Count == 1:
		out = append(out, times("web.duplicates.answer.likely.one", a.First, nameOf(ctx, a.First)))
	case a.Case == duplicates.Likely:
		out = append(out, several(a))
	case a.Case == duplicates.Unclear && a.Count == 1:
		out = append(out, times("web.duplicates.answer.unclear.one", a.First, nameOf(ctx, a.First)))
	case a.Case == duplicates.Unclear && slices.ContainsFunc(page.Unclear, func(g duplicates.Group) bool { return len(g.Entries) > 2 }):
		out = append(out, design.Say("web.duplicates.answer.unclear", count))
	case a.Case == duplicates.Unclear:
		out = append(out, design.Say("web.duplicates.answer.unclear.two", count))
	default:
		out = append(out, design.Say("web.duplicates.answer.settled"))
	}
	if missing := design.Word("currencies", design.Listed(ctx, a.Extra.Total.Missing)); a.Case == duplicates.Likely && !a.Extra.Total.Complete() {
		if a.Extra.Off == duplicates.Unknown {
			out = append(out, design.Say("web.duplicates.answer.noRate", missing))
		} else {
			out = append(out, design.Say("web.duplicates.answer.partial", missing))
		}
	}
	if oneFile {
		out = append(out, design.Say("web.duplicates.answer.file", design.Word("file", fileName(ctx, page.File))))
	}
	return out
}

// several says how far off the balances are, where that is known.
func several(a duplicates.Answer) design.Sentence {
	count, amount := strconv.Itoa(a.Count), design.Figure("amount", design.AmountText(a.Extra.Total.Amount), design.Plain)
	switch a.Extra.Off {
	case duplicates.TooLow:
		return design.Say("web.duplicates.answer.low", design.Word("count", count), amount)
	case duplicates.TooHigh:
		return design.Say("web.duplicates.answer.high", design.Word("count", count), amount)
	}
	return design.Say("web.duplicates.answer.likely", design.Figure("count", count, design.Plain))
}

// times picks the wording for "twice" where there are two entries, and for two that are called
// differently.
func times(key string, g duplicates.Group, name string) design.Sentence {
	bold := func(slot, text string) design.Part { return design.Figure(slot, text, design.Plain) }
	switch {
	case g.OtherName != "":
		return design.Say(key+".names", bold("name", g.Name), bold("other", g.OtherName))
	case len(g.Entries) == 2:
		return design.Say(key+".two", bold("name", name))
	}
	return design.Say(key, bold("name", name), design.Word("count", design.CountText(len(g.Entries))))
}

// nameOf is what a group is called: its payee, both payees where they differ, or the two accounts of
// a transfer.
func nameOf(ctx context.Context, g duplicates.Group) string {
	if g.OtherName != "" {
		return design.Joined(i18n.T(ctx, "web.duplicates.both", design.Named("name", g.Name), design.Named("other", g.OtherName)), g.OtherName)
	}
	if g.To == "" {
		return g.Name
	}
	return i18n.T(ctx, "web.duplicates.transfer", design.Named("from", g.Account), i18n.Str("to", g.To))
}

func days(ctx context.Context, g duplicates.Group, today time.Time) string {
	first := design.DayAlone(ctx, g.Day, today)
	if g.LastDay.Equal(g.Day) {
		return first
	}
	return i18n.T(ctx, "web.duplicates.days", i18n.Str("first", first), i18n.Str("last", design.DayAlone(ctx, g.LastDay, today)))
}

func fileName(ctx context.Context, name string) string {
	if name == "" {
		return i18n.T(ctx, "web.duplicates.file.unnamed")
	}
	return name
}

// cardTitle names a group with its amount, which is the same for all its entries.
// Non-transfers keep their sign to match the queue list.
func cardTitle(ctx context.Context, g duplicates.Group) string {
	text := design.AmountText(g.Amount)
	if g.To == "" && g.Amount.IsPositive() {
		text = "+" + text
	}
	return i18n.T(ctx, "web.duplicates.card", design.Named("name", nameOf(ctx, g)), i18n.Str("amount", text))
}

func accountOf(ctx context.Context, g duplicates.Group) string {
	if g.To == "" {
		return g.Account
	}
	return nameOf(ctx, g)
}

// reasons say why the entries may be one payment: what they share, then where they came from. The
// name is left out for the kinds that are found whatever it is.
func reasons(ctx context.Context, g duplicates.Comparison) []design.Sentence {
	shared := "name"
	switch g.Why {
	case duplicates.WhyTransfers:
		shared = "transfer"
	case duplicates.WhyTransferAndFile, duplicates.WhyBillDays, duplicates.WhyOtherName, duplicates.WhyBillTyped:
		shared = "amount"
	}
	if !g.LastDay.Equal(g.Day) {
		shared += ".days"
	}
	out := []design.Sentence{design.Say("web.duplicates.shared."+shared, design.Word("first", design.Day(ctx, g.Day, g.Today)), design.Word("last", design.Day(ctx, g.LastDay, g.Today)))}
	if slices.ContainsFunc(g.Lines, func(l duplicates.Line) bool {
		return l.Field == duplicates.FieldDescription && l.Match == duplicates.MatchDiffers
	}) && strings.HasPrefix(shared, "amount") {
		out = append(out, design.Say("web.duplicates.names"))
	}
	return append(out, whySentence(ctx, g))
}

func allScanned(copies []duplicates.Copy) bool {
	return len(copies) > 0 && !slices.ContainsFunc(copies, func(c duplicates.Copy) bool {
		return string(c.Source) != "scanned"
	})
}

func whySentence(ctx context.Context, g duplicates.Comparison) design.Sentence {
	key := "web.duplicates.why." + string(g.Why)
	switch {
	case g.Why == duplicates.WhyUnknown && allScanned(g.Copies):
		key = "web.duplicates.why.scanned"
	case g.Why == duplicates.WhySameFile && g.File == "":
		key = "web.duplicates.why.sameFile.unnamed"
	case g.Why == duplicates.WhyTwoFiles && g.File == "" && g.OtherFile == "":
		key = "web.duplicates.why.twoFiles.unnamed"
	}
	return design.Say(key, design.Word("file", fileName(ctx, g.File)),
		design.Word("other", fileName(ctx, g.OtherFile)), design.Word("day", design.Day(ctx, g.Statement, g.Today)))
}

// outcomes say what merging does to the balances and the goals, and what the entry that stays has.
func outcomes(ctx context.Context, g duplicates.Comparison) []design.Sentence {
	var out []design.Sentence
	for _, e := range g.Effects {
		out = append(out, effect(ctx, e, g.Today))
	}
	for _, fund := range g.Funds {
		out = append(out, design.Say("web.duplicates.effect.fund", design.Word("fund", fund.Name), design.Figure("amount", design.AmountText(fund.Back), design.Plain)))
	}
	return append(out, kept(ctx, g)...)
}

// kept says what the entry that stays has: what only some of them know, what all of them have, and
// the matches with a statement.
func kept(ctx context.Context, g duplicates.Comparison) []design.Sentence {
	key := func(id string) string {
		if len(g.Ticked) == 2 {
			return "web.duplicates." + id + ".two"
		}
		return "web.duplicates." + id
	}
	var out, matches []design.Sentence
	things := func(id string, list []duplicates.Carried) {
		var texts []string
		for _, k := range list {
			if k.Kind == duplicates.CarriedStatement {
				matches = append(matches, design.Say("web.duplicates.kept.statement", design.Word("day", design.Day(ctx, k.Value.Day, g.Today))))
				continue
			}
			texts = append(texts, keptText(ctx, k, g.Today))
		}
		if len(texts) > 0 {
			out = append(out, design.Say(key(id), design.Word("things", strings.Join(texts, i18n.T(ctx, "web.duplicates.sep")))))
		}
	}
	things("kept", g.Carried)
	things("stays", g.Shared)
	loses := slices.ContainsFunc(g.Effects, func(e duplicates.Effect) bool { return !e.Reopens.IsZero() })
	if len(g.Questions) == 0 && len(g.Carried) == 0 && !loses {
		out = append(out, design.Say(key("kept.same")))
	}
	return append(out, matches...)
}

// effect says what merging does to one account.
func effect(ctx context.Context, e duplicates.Effect, today time.Time) design.Sentence {
	key := "web.duplicates.effect." + string(e.Case)
	if (e.Case == duplicates.Planned || e.Case == duplicates.Unworkable) && !e.Higher {
		key += "Low"
	}
	return design.Say(key, design.Word("account", e.Account), design.Word("day", design.Day(ctx, e.From, today)),
		design.Figure("before", design.AmountText(e.Before), design.Plain),
		design.Figure("after", design.AmountText(e.After), design.Plain),
		design.Figure("change", design.AmountText(e.Change), design.Plain))
}

// source says how an entry came to be there.
func source(ctx context.Context, c duplicates.Copy) string {
	if c.Source == "" {
		return i18n.T(ctx, "web.duplicates.from.unknown")
	}
	return i18n.T(ctx, "web.duplicates.from."+string(c.Source), design.Named("file", fileName(ctx, c.File)))
}

func fieldName(ctx context.Context, field duplicates.Field, label string) string {
	if label != "" {
		return label
	}
	return i18n.T(ctx, "web.duplicates.field."+string(field))
}

func valueText(ctx context.Context, field duplicates.Field, v duplicates.Value, today time.Time) string {
	names := strings.Join(v.Names, i18n.T(ctx, "web.duplicates.sep"))
	switch {
	case v.On != nil && field == duplicates.FieldMoneyBack:
		if *v.On {
			return i18n.T(ctx, "web.duplicates.value.moneyBack")
		}
		return i18n.T(ctx, "web.duplicates.value.income")
	case v.On != nil:
		return yesNo(ctx, *v.On)
	case !v.Day.IsZero():
		return design.DayAlone(ctx, v.Day, today)
	case v.Split:
		return i18n.T(ctx, "web.duplicates.value.split", design.Named("names", names))
	case names != "":
		return names
	case v.Count > 0:
		return receipts(ctx, v.Count)
	}
	return v.Text
}

func receipts(ctx context.Context, count int) string {
	return design.Plural(ctx, "web.duplicates.kept.receipts", count)
}

func yesNo(ctx context.Context, on bool) string {
	if on {
		return i18n.T(ctx, "web.duplicates.value.yes")
	}
	return i18n.T(ctx, "web.duplicates.value.no")
}

// carriedText is one thing that is kept, as a cell of the comparison.
func carriedText(ctx context.Context, c duplicates.Carried, today time.Time) string {
	switch c.Kind {
	case duplicates.CarriedReceipts:
		return receipts(ctx, c.Count)
	case duplicates.CarriedRefund:
		return design.AmountText(c.Amount)
	case duplicates.CarriedCleared, duplicates.CarriedOrder:
		return i18n.T(ctx, "web.duplicates.value.yes")
	}
	return valueText(ctx, c.Field, c.Value, today)
}

// keptText is the same thing within the sentence that says what is kept.
func keptText(ctx context.Context, c duplicates.Carried, today time.Time) string {
	value := i18n.Str("value", valueText(ctx, c.Field, c.Value, today))
	switch c.Kind {
	case duplicates.CarriedReceipts:
		return carriedText(ctx, c, today)
	case duplicates.CarriedValue:
		return i18n.T(ctx, "web.duplicates.kept.value", i18n.Str("field", fieldName(ctx, c.Field, c.Label)), value)
	case duplicates.CarriedRefund:
		return i18n.T(ctx, "web.duplicates.kept.refund", i18n.Str("amount", design.AmountText(c.Amount)))
	}
	return i18n.T(ctx, "web.duplicates.kept."+string(c.Kind), value)
}
