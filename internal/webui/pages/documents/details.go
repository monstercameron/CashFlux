// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// finished loads an import that was added and draws it, or says that it is gone.
func (l *list) finished(ctx context.Context, id string, close func(), draw func(context.Context, documents.Details) h.Node) h.Node {
	data := design.ReadBy(ctx, rx.Const(id), look(l.area.Details))
	return design.Load(ctx, design.LoadOpts[found[documents.Details]]{Data: data, Lines: 8, View: func(ctx context.Context, now rx.Getter[found[documents.Details]]) h.Node {
		return design.Anew(ctx, now, nil, func(ctx context.Context, d found[documents.Details]) h.Node {
			if d.gone {
				return design.Gone(ctx, close)
			}
			return draw(ctx, d.value)
		})
	}})
}

// details is what became of an import.
func (l *list) details(ctx context.Context, id string, close func()) h.Node {
	return l.finished(ctx, id, close, func(ctx context.Context, d documents.Details) h.Node {
		return design.Record(ctx, design.RecordOpts{
			Answer: rx.Const(l.became(ctx, d)), Main: see(d), Actions: actions(d), More: l.rarer(ctx, d), Sections: l.sections(ctx, d),
		})
	})
}

func (l *list) became(ctx context.Context, d documents.Details) []design.Sentence {
	today := design.Today(ctx)
	out := []design.Sentence{design.SayCount("web.documents.was.added", d.Counts.New, design.Word("day", design.Day(ctx, d.At, today)))}
	if d.Counts.Here > 0 {
		out = append(out, design.SayCount("web.documents.was.here", d.Counts.Here))
	}
	if d.Counts.Left > 0 {
		out = append(out, design.SayCount("web.documents.was.left", d.Counts.Left))
	}
	if d.TakenBack {
		return append(out, design.Say("web.documents.was.back", design.Word("day", design.Day(ctx, d.TakenBackAt, today))))
	}
	if d.Changed > 0 {
		out = append(out, design.SayCount("web.documents.was.changed", d.Changed))
	}
	return out
}

func see(d documents.Details) *widgets.Action {
	if d.TakenBack || d.Counts.New == 0 {
		return nil
	}
	return &widgets.Action{ID: "see", Label: kit.Msg("web.documents.see"), Href: transactionsOf(d.ID)}
}

func actions(d documents.Details) []widgets.Action {
	if !d.CanEdit || d.TakenBack || d.Kind != documents.Statement || d.AccountID == "" {
		return nil
	}
	return []widgets.Action{{ID: "match", Label: kit.Msg("web.documents.match"), Href: "/accounts?match=" + url.QueryEscape(d.AccountID)}}
}

func (l *list) rarer(ctx context.Context, d documents.Details) []widgets.MenuEntry {
	if d.TakenBack {
		return nil
	}
	lead := func(id, address string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.documents." + id), OnSelect: func() { l.rc.Navigate(address) }}
	}
	out := []widgets.MenuEntry{lead("look", "/duplicates?document="+url.QueryEscape(d.ID))}
	if d.CanEdit && d.AccountID != "" {
		out = append(out, lead("remind", "/todo?open=new&account="+url.QueryEscape(d.AccountID)))
	}
	if d.FileID != "" {
		out = append(out, lead("copy", "/artifacts?open="+url.QueryEscape(d.FileID)))
	}
	if d.CanTakeBack {
		out = append(out, widgets.MenuEntry{ID: "takeBack", Label: kit.Msg("web.documents.do.takeBack"), OnSelect: func() { l.takeBack(ctx, d.ID, documents.ChangedAsk) }})
	}
	return out
}

func (l *list) sections(ctx context.Context, d documents.Details) []design.Section {
	var out []design.Section
	if d.Check != nil {
		out = append(out, l.statement(d.Check))
	}
	if len(d.LeftOut) > 0 {
		out = append(out, design.Section{Title: kit.Msg("web.documents.leftOut"), Body: func(ctx context.Context) h.Node { return h.P(h.T(leftOut(ctx, d.LeftOut))) }})
	}
	if d.NoLines {
		return append(out, design.Section{Title: kit.Msg("web.documents.lines"), Body: func(ctx context.Context) h.Node { return h.P(kit.Msg("web.documents.was.old").Node(ctx)) }})
	}
	return append(out, design.Section{
		Title: kit.Lit(i18n.Plural(ctx, "web.documents.all", float64(d.Counts.Lines), design.Count("count", d.Counts.Lines))),
		Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.documents.lines"), Plain: true, Groups: rx.Const(l.outcomes(ctx, d))})
		},
	})
}

// statement says whether the lines fit the balances the file gives.
func (l *list) statement(check *documents.Check) design.Section {
	return design.Section{Title: kit.Msg("web.documents.check"), Body: func(ctx context.Context) h.Node {
		says := h.P(h.T(checkText(ctx, check)))
		if check.Start == nil || check.End == nil {
			return says
		}
		today := design.Today(ctx)
		return h.Fragment(says, widgets.Descriptions(ctx, widgets.DescriptionsOpts{Columns: 2, Items: []widgets.Description{
			{Term: kit.Msg("web.documents.check.start.on", i18n.Str("day", design.Day(ctx, check.From, today))), Value: kit.Lit(design.AmountText(*check.Start))},
			{Term: kit.Msg("web.documents.check.end.on", i18n.Str("day", design.Day(ctx, check.To, today))), Value: kit.Lit(design.AmountText(*check.End))},
		}}))
	}}
}

// outcomes are all lines by what became of them.
func (l *list) outcomes(ctx context.Context, d documents.Details) []design.Group {
	var out []design.Group
	for _, part := range []struct {
		id    string
		lines []documents.Line
	}{{"added", d.Lines.New}, {"here", d.Lines.Here}, {"left", d.Lines.Left}} {
		if len(part.lines) == 0 {
			continue
		}
		group := design.Group{ID: part.id, Title: i18n.T(ctx, "web.documents.lines."+part.id), Count: len(part.lines)}
		for _, line := range part.lines {
			row := lineRow(ctx, line, design.Today(ctx))
			if line.TransactionID != "" && !d.TakenBack {
				row.Href = "/transactions?open=" + url.QueryEscape(line.TransactionID)
			}
			group.Rows = append(group.Rows, row)
		}
		out = append(out, group)
	}
	return out
}

// takeBack removes what an import added. When some of that was changed since, it asks first.
func (l *list) takeBack(ctx context.Context, id string, changed documents.Changed) {
	l.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) { return l.area.TakeBack(ctx, id, changed) }, Done: kit.Msg("web.documents.did.takeBack"),
		Then: func(kernel.Receipt) {
			l.refresh()
			l.close()
		},
		Invalid: func(problems []kernel.Problem) {
			if problems[0].Code == documents.ProblemChanged {
				l.open(design.OpenKey, "", takeBackKey, id)
				return
			}
			l.say(ctx, kit.Lit(why(ctx, problems[0])))
		},
	})
}

// asking names what was changed since, before it is taken back. Transactions leads here as well, also when
// nothing was changed, or when the import cannot be taken back any more.
func (l *list) asking(ctx context.Context, id string, close func()) h.Node {
	return l.finished(ctx, id, close, func(ctx context.Context, d documents.Details) h.Node {
		says := l.became(ctx, d)
		if d.Changed > 0 {
			says = []design.Sentence{design.SayCount("web.documents.back.changed", d.Changed, design.Word("file", fileName(ctx, d.File)))}
		}
		if d.CanEdit && !d.CanTakeBack && !d.TakenBack {
			says = append(says, design.Say("web.documents.bad.old"))
		}
		if d.Ticked > 0 {
			says = append(says, design.SayCount("web.documents.back.ticked", d.Ticked))
		}
		o := design.RecordOpts{Answer: rx.Const(says)}
		counted := func(key string, count int) kit.Text {
			return kit.Lit(i18n.Plural(ctx, "web.documents.back."+key, float64(count), design.Count("count", count)))
		}
		if d.CanTakeBack {
			o.Main = &widgets.Action{ID: "all", Label: counted("all", d.Counts.New), OnClick: func() { l.takeBack(ctx, id, documents.ChangedRemove) }}
		}
		if d.CanTakeBack && d.Changed > 0 {
			o.Actions = []widgets.Action{{ID: "keep", Label: counted("keep", d.Changed), OnClick: func() { l.takeBack(ctx, id, documents.ChangedKeep) }}}
		}
		return design.Record(ctx, o)
	})
}
