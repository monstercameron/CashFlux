// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// factCopy is where the wording of facts begins: "web.assistant.fact.say.cash".
const factCopy = "web.assistant.fact."

// counted are the facts whose words depend on a number.
var counted = []assistant.FactKind{
	assistant.FoundDuplicate, assistant.FoundUnsorted, assistant.SayLate, assistant.SayBills, assistant.SaySubscriptions, assistant.SayFindings,
	assistant.SayTasks, assistant.ChangeMerge, assistant.FigureOverdrawn, assistant.FigureBills, assistant.FigureLate, assistant.FigureSubscriptions,
}

// dated are the facts about a month that can also be about now, which is without a day.
var dated = []assistant.FactKind{assistant.StartAfford, assistant.SayAfford, assistant.SayNotAfford, assistant.SayAffordSooner}

// single are the facts about one payment. It can be without a name.
var single = []assistant.FactKind{assistant.SayLargest, assistant.SayPaid, assistant.SayReceived, assistant.FigurePayment}

// rangeFacts are the facts that name a day range and shorten to a single day when Day equals Until.
var rangeFacts = []assistant.FactKind{
	assistant.SaySpent, assistant.SaySpentNothing, assistant.SayMore, assistant.SayLess, assistant.SaySame, assistant.SayOutOf,
}

// delFacts are the facts whose Spanish wording places "del " right before {day}.
var delFacts = []assistant.FactKind{
	assistant.SayBudgetWas, assistant.SayBudgetWasMet, assistant.SayBudgetWasOver, assistant.SayBudgetWasShort, assistant.SayNoHealth,
}

// onFacts are the facts whose {day} is "today" or "on Friday".
var onFacts = []assistant.FactKind{assistant.FoundLarge, assistant.FoundNew, assistant.FoundShort}

// bands are how Health calls a score.
var bands = []string{"excellent", "good", "fair", "weak", "critical"}

// say returns the sentence for a fact, with its amount in bold.
func say(ctx context.Context, f assistant.Fact, today time.Time) design.Sentence {
	alone := slices.Contains(delFacts, f.Kind)
	day := func(d time.Time) string {
		if d.IsZero() {
			return ""
		}
		if alone {
			return design.DayAlone(ctx, d, today)
		}
		text := design.Day(ctx, d, today)
		if slices.Contains(onFacts, f.Kind) && d.Sub(today).Abs() > 24*time.Hour {
			return i18n.T(ctx, "web.assistant.on", i18n.Str("day", text))
		}
		return text
	}
	f.Name = design.BudgetName(ctx, f.Other, f.Name)
	key, plural := factCopy+string(f.Kind), slices.Contains(counted, f.Kind)
	switch {
	case strings.HasPrefix(string(f.Kind), "found.") && f.Name == "" && f.Kind != assistant.FoundUnsorted:
		key, plural = key+".several", true
	case f.Name == "" && (f.Kind == assistant.SaySpent || f.Kind == assistant.SaySpentNothing || f.Kind == assistant.SayMost || f.Kind == assistant.FigureSpent || f.Kind == assistant.SayDebt):
		key += ".all"
	case f.Kind == assistant.ChangeCategory && f.Was == "":
		key += ".first"
	case f.Kind == assistant.ChangeTransfer && !f.Than.IsZero():
		key += ".fx"
	case f.Day.IsZero() && slices.Contains(dated, f.Kind):
		key += ".now"
	case f.Kind == assistant.StartFinding && f.Name == "":
		if f.Other == string(assistant.FoundUnsorted) {
			key += ".unsorted"
		} else {
			key += ".unnamed"
		}
	case f.Name == "" && slices.Contains(single, f.Kind):
		key += ".unnamed"
	case f.Kind == assistant.SayHealth && slices.Contains(bands, f.Other):
		key += "." + f.Other
	case (f.Kind == assistant.ChangeTask || f.Kind == assistant.SayNoHealth) && f.Day.IsZero():
		key += ".open"
	}
	if !f.Day.IsZero() && f.Day.Equal(f.Until) && slices.Contains(rangeFacts, f.Kind) {
		key += ".one"
	}
	parts := []design.Part{
		design.Word("name", f.Name), design.Word("other", f.Other), design.Word("was", f.Was),
		design.Figure("amount", design.AmountText(f.Amount), design.Plain), design.Word("than", design.AmountText(f.Than)),
		design.Word("day", day(f.Day)), design.Word("until", day(f.Until)), design.Word("month", monthOf(f.Day)),
		design.Word("currencies", strings.Join(f.Currencies, i18n.T(ctx, "web.assistant.sep"))),
	}
	if plural {
		return design.SayCount(key, f.Count, parts...)
	}
	return design.Say(key, append(parts, design.Word("count", design.CountText(f.Count)))...)
}

func monthOf(d time.Time) string {
	if d.IsZero() {
		return ""
	}
	return design.Month(d)
}

// titled is the title of a conversation. Kept answers and conversations that a helper began have
// their own title until somebody gives a helper conversation another; an untitled conversation
// falls back to "Conversation" so no row link or heading is ever empty.
func titled(ctx context.Context, title string, helper assistant.HelperKind, kept bool) string {
	if kept {
		return i18n.T(ctx, "web.assistant.kept")
	}
	if title != "" {
		return title
	}
	if helper != "" && helper != assistant.HelperWorkflow {
		return i18n.T(ctx, "web.assistant.helper."+string(helper))
	}
	return i18n.T(ctx, "web.assistant.talk")
}

func said(ctx context.Context, f assistant.Fact, today time.Time) string {
	return say(ctx, f, today).String(ctx)
}

// costText says the most a request can cost, or what it cost: "$0.02", "less than a cent".
func costText(ctx context.Context, c assistant.Cost) string {
	switch {
	case !c.Known:
		return i18n.T(ctx, "web.assistant.cost.open")
	case c.UnderCent:
		return i18n.T(ctx, "web.assistant.cost.cent")
	}
	return design.AmountText(c.Amount)
}

// plainItems are the kinds of data without a number.
var plainItems = []assistant.ItemKind{assistant.ItemQuestion, assistant.ItemOwn, assistant.ItemMemory, assistant.ItemPrivate}

// itemTexts names what is sent, one line each.
func itemTexts(ctx context.Context, items []assistant.Item) []string {
	out := make([]string, len(items))
	for i, item := range items {
		key := "web.assistant.item." + string(item.Kind)
		if slices.Contains(plainItems, item.Kind) {
			out[i] = i18n.T(ctx, key)
		} else {
			out[i] = count(ctx, key, item.Count)
		}
	}
	return out
}

func count(ctx context.Context, key string, n int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(n), append(args, design.Count("count", n))...)
}

// quiet is a line of text that explains what is around it. There is no line without a text.
func quiet(text rx.Getter[string]) h.Node {
	return h.If(func(t *rx.Track) bool { return text(t) != "" }, func(context.Context) h.Node { return h.P(ds.Muted, h.Text(text)) })
}

func button(ctx context.Context, id string, label kit.Text, variant kit.Variant, press func()) h.Node {
	return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: label, Variant: variant, OnClick: press})
}

// lines are short texts under each other.
func lines(texts rx.Getter[[]string]) h.Node {
	return h.Div(ds.ColTight, h.Role("list"), h.ForSlice(texts, func(s string) string { return s }, nil,
		func(_ context.Context, text rx.Read[string], _ rx.Read[int]) h.Node {
			return h.Div(h.Role("listitem"), h.Text(text.Get))
		}))
}

// amountOf words an amount the kernel gave with a problem.
func amountOf(value any) string {
	if m, ok := value.(money.Money); ok {
		return design.AmountText(m)
	}
	return ""
}
