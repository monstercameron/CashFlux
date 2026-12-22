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

// answer says what the page found.
func answer(ctx context.Context, page duplicates.Page, oneFile bool) []design.Sentence {
	a := page.Answer
	count := design.Figure("count", strconv.Itoa(a.Count), design.Plain)
	var out []design.Sentence
	switch {
	case a.Case == duplicates.Likely && a.Count == 1:
		out = append(out, times("web.duplicates.answer.likely.one", a.First, design.Figure("name", a.First.Name, design.Plain),
			design.Word("amount", design.AmountText(a.First.Amount.Abs())), design.Word("day", design.Day(ctx, a.First.Day, page.Today))))
	case a.Case == duplicates.Likely:
		out = append(append(out, design.Say("web.duplicates.answer.likely", count)), extra(a.Extra)...)
	case a.Case == duplicates.Unclear && a.Count == 1:
		out = append(out, unclear(ctx, a.First, page.Today))
	case a.Case == duplicates.Unclear:
		out = append(out, design.Say("web.duplicates.answer.unclear", count))
	default:
		out = append(out, design.Say("web.duplicates.answer.settled"))
	}
	if oneFile {
		out = append(out, design.Say("web.duplicates.answer.file", design.Word("file", fileName(ctx, page.File))))
	}
	return out
}

func unclear(ctx context.Context, g duplicates.Group, today time.Time) design.Sentence {
	name := design.Figure("name", nameOf(ctx, g), design.Plain)
	if !g.LastDay.Equal(g.Day) {
		return design.Say("web.duplicates.answer.unclear.days", name,
			design.Word("first", design.Day(ctx, g.Day, today)), design.Word("last", design.Day(ctx, g.LastDay, today)))
	}
	return times("web.duplicates.answer.unclear.one", g, name, design.Word("day", design.Day(ctx, g.Day, today)))
}

// times picks the wording for "twice" where there are two entries.
func times(key string, g duplicates.Group, parts ...design.Part) design.Sentence {
	if len(g.Entries) == 2 {
		return design.Say(key+".two", parts...)
	}
	return design.Say(key, append(parts, design.Word("count", strconv.Itoa(len(g.Entries))))...)
}

// extra says how far off the balances are, and what that leaves out.
func extra(e duplicates.Extra) []design.Sentence {
	missing := design.Word("currencies", strings.Join(e.Total.Missing, ", "))
	amount := design.Figure("amount", design.AmountText(e.Total.Amount), design.Plain)
	var out []design.Sentence
	switch e.Off {
	case duplicates.Unknown:
		return []design.Sentence{design.Say("web.duplicates.answer.noRate", missing)}
	case duplicates.TooLow:
		out = append(out, design.Say("web.duplicates.answer.low", amount))
	case duplicates.TooHigh:
		out = append(out, design.Say("web.duplicates.answer.high", amount))
	}
	if !e.Total.Complete() {
		out = append(out, design.Say("web.duplicates.answer.partial", missing))
	}
	return out
}

func nameOf(ctx context.Context, g duplicates.Group) string {
	if g.To == "" {
		return g.Name
	}
	return i18n.T(ctx, "web.duplicates.transfer", i18n.Str("from", g.Account), i18n.Str("to", g.To))
}

func days(ctx context.Context, g duplicates.Group, today time.Time) string {
	first := design.Day(ctx, g.Day, today)
	if g.LastDay.Equal(g.Day) {
		return first
	}
	return i18n.T(ctx, "web.duplicates.days", i18n.Str("first", first), i18n.Str("last", design.Day(ctx, g.LastDay, today)))
}

func fileName(ctx context.Context, name string) string {
	if name == "" {
		return i18n.T(ctx, "web.duplicates.file.unnamed")
	}
	return name
}

// reason says why the entries are together.
func reason(ctx context.Context, g duplicates.Group, today time.Time) design.Sentence {
	return design.Say("web.duplicates.why."+string(g.Why), design.Word("file", fileName(ctx, g.File)),
		design.Word("other", fileName(ctx, g.OtherFile)), design.Word("day", design.Day(ctx, g.Statement, today)))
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
	return i18n.T(ctx, "web.duplicates.from."+string(c.Source), i18n.Str("file", fileName(ctx, c.File)))
}

// numbers names entries by their place in the drawer: "1, 3".
func numbers(copies []duplicates.Copy, ids []string) string {
	var out []string
	for i, c := range copies {
		if slices.Contains(ids, c.TransactionID) {
			out = append(out, strconv.Itoa(i+1))
		}
	}
	return strings.Join(out, ", ")
}

// entriesText puts the numbers of entries into a message with a plural form.
func entriesText(ctx context.Context, key string, copies []duplicates.Copy, ids []string, more ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(len(ids)), append(more, i18n.Str("numbers", numbers(copies, ids)))...)
}

func fieldName(ctx context.Context, field duplicates.Field, label string) string {
	if label != "" {
		return label
	}
	return i18n.T(ctx, "web.duplicates.field."+string(field))
}

func valueText(ctx context.Context, v duplicates.Value, today time.Time) string {
	names := strings.Join(v.Names, ", ")
	switch {
	case v.On != nil && *v.On:
		return i18n.T(ctx, "web.duplicates.value.yes")
	case v.On != nil:
		return i18n.T(ctx, "web.duplicates.value.no")
	case !v.Day.IsZero():
		return design.Day(ctx, v.Day, today)
	case v.Split:
		return i18n.T(ctx, "web.duplicates.value.split", i18n.Str("names", names))
	case names != "":
		return names
	}
	return v.Text
}

// keptText names one thing that is kept.
func keptText(ctx context.Context, c duplicates.Carried, today time.Time) string {
	value := i18n.Str("value", valueText(ctx, c.Value, today))
	switch c.Kind {
	case duplicates.CarriedReceipts:
		return i18n.Plural(ctx, "web.duplicates.kept.receipts", float64(c.Count), i18n.Int("count", c.Count))
	case duplicates.CarriedValue:
		return i18n.T(ctx, "web.duplicates.kept.value", i18n.Str("field", fieldName(ctx, c.Field, c.Label)), value)
	case duplicates.CarriedRefund:
		return i18n.T(ctx, "web.duplicates.kept.refund", i18n.Str("amount", design.AmountText(c.Amount)))
	}
	return i18n.T(ctx, "web.duplicates.kept."+string(c.Kind), value)
}
