// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// way is how a need is settled: the label of its button and the address that opens the form for
// it. read is where somebody who may not settle it can look. The id of the record follows both.
type way struct{ label, settle, read string }

const readTodo = "/todo?open="

var ways = map[dashboard.NeedKind]way{
	dashboard.NeedOverdrawn: {"web.dashboard.act.move", "/accounts?open=transfer&to=", "/accounts?open="},
	dashboard.NeedShort:     {"web.dashboard.act.move", "/accounts?open=transfer&to=", "/accounts?open="},
	dashboard.NeedOverLimit: {"web.dashboard.act.payDebt", "/accounts?open=transfer&to=", "/accounts?open="},
	dashboard.NeedOver:      {"web.dashboard.act.move", "/budgets?cover=", "/budgets?open="},
	dashboard.NeedBillLate:  {"web.dashboard.act.pay", "/recurring?pay=", "/recurring?open="},
	dashboard.NeedBill:      {"web.dashboard.act.pay", "/recurring?pay=", "/recurring?open="},
	dashboard.NeedIncome:    {"web.dashboard.act.review", "/recurring?open=check", "/recurring?open=check"},
	dashboard.NeedNear:      {"web.dashboard.act.open", "/budgets?open=", "/budgets?open="},
	dashboard.NeedTaskLate:  {read: readTodo},
	dashboard.NeedTaskDue:   {read: readTodo},
	dashboard.NeedTask:      {read: readTodo},
	dashboard.NeedBalances:  {"web.dashboard.act.balances", "/accounts?open=confirm", "/accounts"},
	dashboard.NeedRate:      {"web.dashboard.act.rate", "/settings?view=currencies", "/settings?view=currencies"},
	dashboard.NeedStatement: {"web.dashboard.act.continue", "/accounts?match=", "/accounts?open="},
	dashboard.NeedImport:    {"web.dashboard.act.continue", "/documents", "/documents"},
	dashboard.NeedReview:    {"web.dashboard.act.review", "/transactions?review=waiting", "/transactions?review=waiting"},
	dashboard.NeedCopies:    {"web.dashboard.act.compare", "/duplicates", "/duplicates"},
}

// settle returns the button that settles a need, or that shows it where it cannot be settled here.
func (p *home) settle(s sheet, need dashboard.Need) widgets.Action {
	way := ways[need.Kind]
	if !s.CanEdit || way.settle == "" && p.others.Tasks == nil {
		return widgets.Action{ID: "open", Label: kit.Msg("web.dashboard.act.open"), Href: s.address(way.read, need.RecordID)}
	}
	if way.settle == "" {
		return widgets.Action{ID: "done", Label: kit.Msg("web.dashboard.act.done"), OnClick: func() { p.completeTask(need.RecordID) }}
	}
	if need.Kind == dashboard.NeedBill || need.Kind == dashboard.NeedBillLate {
		label := way.label
		if need.ToDebt {
			label = "web.dashboard.act.payDebt"
		}
		return widgets.Action{ID: "settle", Label: kit.Msg(label), Href: payHref(s, need.ToDebt, need.RecordID, need.Day, need.Amount)}
	}
	if need.Kind == dashboard.NeedOver && need.RecordID == budgets.EverydayID {
		// No other budget has money for the everyday amount: it is looked at, or changed.
		return widgets.Action{ID: "settle", Label: kit.Msg("web.dashboard.act.open"), Href: s.address(way.read, need.RecordID)}
	}
	if need.Kind == dashboard.NeedOverdrawn || need.Kind == dashboard.NeedShort || need.Kind == dashboard.NeedOverLimit {
		return widgets.Action{ID: "settle", Label: kit.Msg(way.label), Href: transferHref(s, need.RecordID, need.Amount)}
	}
	if need.Kind == dashboard.NeedIncome {
		return widgets.Action{ID: "settle", Label: kit.Msg(way.label), Href: s.address(way.settle, "")} // All of it is there.
	}
	return widgets.Action{ID: "settle", Label: kit.Msg(way.label), Href: s.address(way.settle, need.RecordID)}
}

// payHref leads to where a bill is paid: a transfer to a debt, or the form for the payment of a day.
func payHref(s sheet, toDebt bool, id string, due time.Time, amount money.Money) string {
	if toDebt {
		return transferHref(s, id, amount)
	}
	to := "/recurring?pay=" + url.QueryEscape(id)
	if !due.IsZero() {
		to += "&due=" + due.Format(isoDay)
	}
	return s.address(to, "")
}

func transferHref(s sheet, to string, amount money.Money) string {
	href := s.address("/accounts?open=transfer&to=", to)
	if abs := amount.Abs(); abs.IsPositive() {
		href += "&amount=" + url.QueryEscape(money.FormatMinor(abs.Amount, currency.Decimals(abs.Currency)))
	}
	return href
}

func (p *home) attention(ctx context.Context, s sheet, need dashboard.Need) design.Attention {
	tone := design.Watch
	if need.Level == dashboard.Wrong {
		tone = design.Bad
	}
	action := p.settle(s, need)
	action.ID += "-" + needID(need) // It is the id of the button in the page.
	text := wordNeed(ctx, s, need)
	item := text.String(ctx)
	return design.Attention{
		ID: needID(need), Tone: tone, Text: text, Action: action,
		ActionLabel: kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.dashboard.act.for", i18n.Str("action", action.Label.Getter(ctx)(t)), i18n.Str("item", item))
		}),
	}
}

// needRow is a need in the drawer that lists them all. With so many of them the buttons are quiet.
func (p *home) needRow(ctx context.Context, s sheet, need dashboard.Need) design.Row {
	action := p.settle(s, need)
	action.Variant = kit.Ghost
	title := wordNeed(ctx, s, need).String(ctx)
	row := design.Row{
		ID:      needID(need),
		Title:   title,
		Actions: []widgets.Action{action},
		ActionLabels: []kit.Text{kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.dashboard.act.for", i18n.Str("action", action.Label.Getter(ctx)(t)), i18n.Str("item", title))
		})},
	}
	if need.Kind == dashboard.NeedBalances {
		row.Actions = append(row.Actions, widgets.Action{ID: "later", Label: kit.Msg("web.dashboard.act.later"), Variant: kit.Ghost,
			OnClick: func() { p.change("web.dashboard.done.later", p.area.DismissUnconfirmed) }})
		row.ActionLabels = append(row.ActionLabels, kit.Msg("web.dashboard.act.laterForBalances"))
	}
	return row
}

// needID tells needs apart. A currency has no id besides its name.
func needID(need dashboard.Need) string {
	id := need.RecordID
	if id == "" {
		id = need.Name
	}
	return "need-" + string(need.Kind) + "-" + id
}

func paymentOf(need dashboard.Need) design.LatePayment {
	return design.LatePayment{BillID: need.RecordID, Name: need.Name, ToDebt: need.ToDebt, Day: need.Day, Amount: need.Amount}
}

func wordNeed(ctx context.Context, s sheet, need dashboard.Need) design.Sentence {
	name, amount := design.Word("name", design.BudgetName(ctx, need.RecordID, need.Name)), design.Word("amount", design.AmountText(need.Amount))
	day := design.Word("day", "")
	if !need.Day.IsZero() {
		day.Text = design.Day(ctx, need.Day, s.Today)
	}
	switch need.Kind {
	case dashboard.NeedOverdrawn:
		return design.Say("web.dashboard.need.overdrawn", name, amount)
	case dashboard.NeedShort:
		return design.Say("web.dashboard.need.short", name, amount, day)
	case dashboard.NeedOverLimit:
		return design.Say("web.dashboard.need.overLimit", name, amount)
	case dashboard.NeedOver:
		if need.DaysLeft == 0 {
			return design.Say("web.dashboard.need.over.last", name, amount)
		}
		return design.SayCount("web.dashboard.need.over", need.DaysLeft, name, amount)
	case dashboard.NeedNear:
		return design.SayCount("web.dashboard.need.near", need.DaysLeft, name, amount)
	case dashboard.NeedBillLate:
		return design.LateSentence(ctx, paymentOf(need), s.Today)
	case dashboard.NeedBill:
		return design.DueSentence(ctx, paymentOf(need), s.Today)
	case dashboard.NeedIncome:
		switch {
		case need.Count == 1:
			return design.Say("web.dashboard.need.income", name, amount, day)
		case need.Amount.IsZero():
			return design.SayCount("web.dashboard.need.incomeCount", need.Count)
		}
		return design.SayCount("web.dashboard.need.incomeMany", need.Count, amount)
	case dashboard.NeedTaskLate:
		return design.Say("web.dashboard.need.taskLate", name, day)
	case dashboard.NeedTaskDue:
		return design.Say("web.dashboard.need.taskDue", name, day)
	case dashboard.NeedTask:
		return design.Say("web.dashboard.need.task", name)
	case dashboard.NeedBalances:
		return design.SayCount("web.dashboard.need.balances", need.Count)
	case dashboard.NeedRate:
		return design.Say("web.dashboard.need.rate", name)
	case dashboard.NeedStatement:
		return design.Say("web.dashboard.need.statement", name)
	case dashboard.NeedImport:
		return design.SayCount("web.dashboard.need.import", need.Count)
	case dashboard.NeedCopies:
		return design.SayCount("web.dashboard.need.copies", need.Count)
	}
	return design.SayCount("web.dashboard.need.review", need.Count)
}
