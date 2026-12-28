// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// read shows a person, a cost or a payment. now always has the same kind of record.
func (p *page) read(ctx context.Context, now rx.Getter[record]) h.Node {
	// Drawing the record again for anything else would take the focus away.
	return h.Key(func(t *rx.Track) decided { return p.decides(t, now(t)) }, func(ctx context.Context, _ decided) h.Node {
		switch first := now(rx.Untracked()); {
		case first.Person != nil:
			return p.readPerson(ctx, func(t *rx.Track) household.PersonDetails { return *now(t).Person })
		case first.Cost != nil:
			return p.readCost(ctx, func(t *rx.Track) household.CostDetails { return *now(t).Cost })
		}
		return p.readPayment(ctx, func(t *rx.Track) household.Entry { return *now(t).Payment })
	})
}

// decided is what decides about the buttons and the menu of a record.
type decided struct {
	canEdit, canManage             bool
	usual, hasPIN, canPIN, unclear bool
	person, transactionID          string
	today                          time.Time
}

func (p *page) decides(t *rx.Track, now record) decided {
	page, _ := p.data.Get(t)
	out := decided{canEdit: page.CanEdit, canManage: page.CanManage, today: page.Today}
	switch {
	case now.Person != nil:
		out.usual, out.hasPIN, out.canPIN, out.person = now.Person.Default, now.Person.HasPIN, now.Person.CanSetPIN, now.Person.Name
	case now.Cost != nil:
		out.unclear, out.transactionID = now.Cost.Unclear, now.Cost.TransactionID
	}
	return out
}

func (p *page) readCost(ctx context.Context, now rx.Getter[household.CostDetails]) h.Node {
	first := now(rx.Untracked())
	o := design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence { return p.costSays(ctx, now(t)) },
		Sections: []design.Section{{
			Title: kit.Msg("web.household.parts"), When: func(t *rx.Track) bool { return len(now(t).Parts) > 0 },
			Body: again(func(t *rx.Track) []household.Part { return now(t).Parts }, parts),
		}},
	}
	if first.TransactionID != "" {
		o.Actions = append(o.Actions, widgets.Action{
			ID:    "record-payment",
			Label: kit.Msg("web.household.cost.payment"),
			Href:  "/transactions?open=" + url.QueryEscape(first.TransactionID),
		})
	}
	if p.data.Peek().CanEdit {
		if !first.Unclear {
			o.Main = p.editAction(first.ID)
		}
		o.Actions = append(o.Actions, p.removeAction(func() household.Entry { return now(rx.Untracked()).Entry }))
	}
	return design.Record(ctx, o)
}

func (p *page) editAction(id string) *widgets.Action {
	return &widgets.Action{ID: "record-edit", Label: kit.Msg("web.household.edit"), OnClick: func() { p.open(panel{verb: editVerb, id: id}) }}
}

func (p *page) removeAction(entry func() household.Entry) widgets.Action {
	return widgets.Action{ID: "record-remove", Label: kit.Msg("web.household.remove"), OnClick: func() { p.removeEntry(entry(), p.close) }}
}

func (p *page) costSays(ctx context.Context, cost household.CostDetails) []design.Sentence {
	if cost.Unclear {
		return []design.Sentence{design.Say("web.household.unclear")}
	}
	return []design.Sentence{design.Say("web.household.cost.says",
		design.Word("name", name(ctx, cost.From)), design.Figure("amount", design.AmountText(cost.Amount), design.Plain),
		design.Word("day", design.Day(ctx, cost.Day, design.Today(ctx))))}
}

// again draws a part anew whenever what it shows has changed.
func again[T any](now rx.Getter[T], draw func(context.Context, T) h.Node) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Rewritten(ctx, func(t *rx.Track) string { return fmt.Sprintf("%+v", now(t)) }, func(ctx context.Context) h.Node {
			return draw(ctx, now(rx.Untracked()))
		})
	}
}

// parts lists what each person bears of a cost.
func parts(ctx context.Context, all []household.Part) h.Node {
	items := make([]widgets.Description, len(all))
	for i, part := range all {
		items[i] = widgets.Description{Term: kit.Lit(name(ctx, part.Who)), Content: func(ctx context.Context) h.Node {
			return design.Amount(ctx, design.AmountOpts{Value: part.Amount})
		}}
	}
	return pairs(ctx, items)
}

func pairs(ctx context.Context, items []widgets.Description) h.Node {
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
}

func (p *page) readPayment(ctx context.Context, now rx.Getter[household.Entry]) h.Node {
	o := design.RecordOpts{Answer: func(t *rx.Track) []design.Sentence {
		paid := now(t)
		return []design.Sentence{design.Say("web.household.payment.says",
			design.Word("from", name(ctx, paid.From)), design.Word("to", name(ctx, paid.To)),
			design.Figure("amount", design.AmountText(paid.Amount), design.Plain), design.Word("day", design.Day(ctx, paid.Day, design.Today(ctx))))}
	}}
	if p.data.Peek().CanEdit {
		o.Actions = []widgets.Action{p.removeAction(func() household.Entry { return now(rx.Untracked()) })}
	}
	return design.Record(ctx, o)
}

func (p *page) readPerson(ctx context.Context, now rx.Getter[household.PersonDetails]) h.Node {
	first, page := now(rx.Untracked()), p.data.Peek()
	money := func(t *rx.Track) []widgets.Description { return moneyRows(ctx, now(t), page.Today) }
	fields := func(t *rx.Track) []widgets.Description { return ownFields(ctx, now(t)) }
	o := design.RecordOpts{
		Answer:  func(t *rx.Track) []design.Sentence { return personSays(ctx, now(t)) },
		Actions: []widgets.Action{{ID: "record-transactions", Label: kit.Msg("web.household.transactions"), Href: "/transactions?member=" + url.QueryEscape(first.ID)}},
		More:    p.personMenu(first, page),
		Sections: []design.Section{
			{Title: kit.Msg("web.household.tab.split"), When: func(t *rx.Track) bool { return len(now(t).Debts) > 0 }, Body: func(ctx context.Context) h.Node {
				return p.debtRows(ctx, func(t *rx.Track) []household.Debt { return now(t).Debts }, page.CanEdit)
			}},
			{Title: kit.Msg("web.household.money"), When: func(t *rx.Track) bool { return len(money(t)) > 0 }, Body: func(ctx context.Context) h.Node {
				return design.Rewritten(ctx, func(t *rx.Track) string {
					return month(ctx, now(t).Month) + month(ctx, now(t).LastMonth) + now(t).LastFrom.String()
				}, func(ctx context.Context) h.Node {
					return pairs(ctx, money(rx.Untracked()))
				})
			}},
			{Title: kit.Msg("web.household.theirs"), When: func(t *rx.Track) bool { return len(theirs(ctx, now(t))) > 0 }, Body: func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.household.theirs"), Rows: func(t *rx.Track) []design.Row { return theirs(ctx, now(t)) }})
			}},
			{Title: kit.Msg("web.household.fields"), When: func(t *rx.Track) bool { return len(fields(t)) > 0 }, Body: again(fields, pairs)},
			{Title: kit.Msg("web.household.person.role"), When: func(t *rx.Track) bool { return p.rolesMatter(t) || now(t).HasPIN }, Body: func(ctx context.Context) h.Node {
				return h.Text(func(t *rx.Track) string { return may(ctx, now(t), page.CanManage) })
			}},
		},
	}
	if page.CanManage {
		o.Main = p.editAction(first.ID)
	}
	return design.Record(ctx, o)
}

// personSays is what a person has and what is still to settle with them.
func personSays(ctx context.Context, d household.PersonDetails) []design.Sentence {
	key := map[household.Standing]string{
		household.IsEven: "web.household.person.has", household.Owes: "web.household.person.owes",
		household.Owed: "web.household.person.owed", household.Mixed: "web.household.person.several",
	}[d.Standing]
	words := []design.Part{design.Word("name", d.Name), design.Figure("worth", design.AmountText(d.Worth.Amount), design.Plain)}
	if d.Standing == household.Owes || d.Standing == household.Owed {
		words = append(words, design.Figure("amount", design.AmountText(d.Open), design.Plain))
	}
	out := []design.Sentence{design.Say(key, words...)}
	if len(d.Worth.Missing) > 0 {
		out = append(out, design.Say("web.household.person.partial", design.Word("currencies", strings.Join(d.Worth.Missing, i18n.T(ctx, "web.household.sep")))))
	}
	return out
}

// rolesMatter reports whether somebody may do less than everything.
func (p *page) rolesMatter(t *rx.Track) bool {
	now, _ := p.data.Get(t)
	return slices.ContainsFunc(now.People, func(person household.Person) bool { return string(person.Role) != owner })
}

// may says what a person can do, and what that does not mean.
func may(ctx context.Context, d household.PersonDetails, canManage bool) string {
	text := i18n.T(ctx, "web.household.can."+string(d.Role)) + " " + i18n.T(ctx, "web.household.can.limits")
	if d.HasPIN {
		text += " " + i18n.T(ctx, "web.household.can.pin")
	}
	if !canManage {
		text += " " + i18n.T(ctx, "web.household.can.onlyOwner")
	}
	return text
}

func (p *page) personMenu(person household.PersonDetails, page household.Page) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	if page.CanEdit && !person.Default {
		out = append(out, widgets.MenuEntry{ID: "default", Label: kit.Msg("web.household.makeDefault"), OnSelect: func() {
			p.do.Run(design.RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.UseForNew(ctx, person.ID) },
				Done: kit.Msg("web.household.makeDefault.done", i18n.Str("name", person.Name)),
			})
		}})
	}
	if person.CanSetPIN {
		label := kit.Msg("web.household.pin.set")
		if person.HasPIN {
			label = kit.Msg("web.household.pin.change")
		}
		out = append(out, widgets.MenuEntry{ID: "pin", Label: label, OnSelect: func() { p.open(panel{verb: pinVerb, id: person.ID}) }})
	}
	if page.CanManage {
		out = append(out, widgets.MenuEntry{ID: "leave", Label: kit.Msg("web.household.leave"), OnSelect: func() { p.open(panel{verb: removeVerb, id: person.ID}) }})
	}
	return out
}

// moneyRows are the figures of this month and the last. One without a transaction is left out.
func moneyRows(ctx context.Context, d household.PersonDetails, today time.Time) []widgets.Description {
	spentLast, incomeLast := "spentLast", "incomeLast"
	var from i18n.Arg
	if !d.LastFrom.IsZero() {
		spentLast, incomeLast, from = "spentPart", "incomePart", i18n.Str("day", design.Day(ctx, d.LastFrom, today))
	}
	thisStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	thisMonth := thisStart.Format("2006-01")
	lastMonth := thisStart.AddDate(0, -1, 0).Format("2006-01")
	var out []widgets.Description
	for _, line := range []struct {
		key, flow, month string
		total            *kernel.Total
	}{
		{"spent", "out", thisMonth, d.Month.Spent},
		{spentLast, "out", lastMonth, d.LastMonth.Spent},
		{"income", "in", thisMonth, d.Month.Income},
		{incomeLast, "in", lastMonth, d.LastMonth.Income},
	} {
		if line.total != nil {
			href := "/transactions?member=" + url.QueryEscape(d.ID) + "&flow=" + line.flow + "&month=" + line.month
			total := *line.total
			out = append(out, widgets.Description{Term: kit.Lit(i18n.T(ctx, "web.household.money."+line.key, from)), Content: func(ctx context.Context) h.Node {
				node := design.TextLink(ctx, widgets.Action{Label: kit.Lit(design.FullAmount(total.Amount)), Href: href})
				if len(total.Missing) == 0 {
					return node
				}
				return h.Span(node, h.T(" "), h.Small(kit.Msg("web.total.missing", i18n.Str("currencies", strings.Join(total.Missing, ", "))).Node(ctx)))
			}})
		}
	}
	return out
}

// theirs links to the pages that show what belongs to a person, including shared accounts and
// budgets so the numbers in each link add up to the rows it opens.
func theirs(ctx context.Context, d household.PersonDetails) []design.Row {
	var out []design.Row
	for _, kind := range []struct {
		key, path     string
		count, shared int
	}{
		{"accounts", "/accounts", d.Accounts, d.SharedAccounts},
		{"budgets", "/budgets", d.Budgets, d.SharedBudgets},
		{"goals", "/goals", d.Goals, 0},
		{"todos", "/todo", d.Tasks, 0},
	} {
		if kind.count == 0 && kind.shared == 0 {
			continue
		}
		var title string
		switch {
		case kind.count > 0 && kind.shared > 0:
			own := i18n.Plural(ctx, "web.household.theirs."+kind.key, float64(kind.count), design.Count("count", kind.count))
			title = i18n.Plural(ctx, "web.household.theirs."+kind.key+".withShared", float64(kind.shared), i18n.Str("own", own), design.Count("shared", kind.shared))
		case kind.count > 0:
			title = i18n.Plural(ctx, "web.household.theirs."+kind.key, float64(kind.count), design.Count("count", kind.count))
		default:
			title = i18n.Plural(ctx, "web.household.theirs."+kind.key+".sharedOnly", float64(kind.shared), design.Count("count", kind.shared))
		}
		out = append(out, design.Row{
			ID: kind.key, Href: kind.path + "?member=" + url.QueryEscape(d.ID),
			Title: title,
		})
	}
	return out
}

// ownFields are the household's own fields that this person has a value for.
func ownFields(ctx context.Context, d household.PersonDetails) []widgets.Description {
	var out []widgets.Description
	for _, field := range d.Fields {
		text := ""
		switch value := d.Custom[field.Key].(type) {
		case string:
			text = value
		case bool:
			text = i18n.T(ctx, map[bool]string{true: "web.form.yes", false: "web.form.no"}[value])
		case float64:
			text = strconv.FormatFloat(value, 'f', -1, 64)
		}
		if text != "" {
			out = append(out, widgets.Description{Term: kit.Lit(field.Label), Value: kit.Lit(text)})
		}
	}
	return out
}
