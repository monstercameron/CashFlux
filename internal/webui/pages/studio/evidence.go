// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// evidence is everything below the sentence of a tile.
func (s source) evidence(ctx context.Context, shown studio.Shown) h.Node {
	var parts []func(context.Context) h.Node
	add := func(when bool, part func(context.Context) h.Node) {
		if when {
			parts = append(parts, part)
		}
	}
	quiet := func(text string) func(context.Context) h.Node {
		return func(context.Context) h.Node {
			return h.P(ds.Muted, h.T(text))
		}
	}
	add(shown.About != "", quiet(i18n.T(ctx, "web.studio.tile.about", design.Named("name", shown.About))))
	switch shown.Kind {
	case studio.Figure:
		add(len(shown.Lines) > 1 || shown.Lines[0].Target != nil || shown.Lines[0].Before != nil,
			func(ctx context.Context) h.Node { return lineRows(ctx, shown) })
	case studio.Records:
		add(true, func(ctx context.Context) h.Node { return recordRows(ctx, shown) })
	case studio.Chart:
		add(true, func(ctx context.Context) h.Node { return chart(ctx, shown, s.area != nil, s.short) })
	case studio.Note:
		add(true, func(ctx context.Context) h.Node { return note(ctx, shown.Text) })
	case studio.Table:
		add(true, func(ctx context.Context) h.Node { return cells(ctx, shown.File) })
	case studio.Picture:
		add(s.picture == nil || shown.File.ID == "", quiet(shown.File.Describe))
		add(s.picture != nil && shown.File.ID != "", func(ctx context.Context) h.Node {
			return design.FileView(ctx, design.FileViewOpts{ID: shown.File.ID, Name: kit.Lit(shown.File.Describe), Load: s.picture})
		})
	}
	add(shown.Button != nil && s.saved && s.area != nil, func(ctx context.Context) h.Node { return pressButton(ctx, s.area, shown) })
	add(shown.Button != nil && (!s.saved || s.area == nil) && !s.short, func(ctx context.Context) h.Node { return previewButton(ctx, shown) })
	for _, part := range shown.Parts {
		add(true, func(ctx context.Context) h.Node { return s.joinedPart(ctx, part) })
	}
	add(len(shown.Doubts) > 0, func(ctx context.Context) h.Node { return s.doubtLine(ctx, shown) })
	for _, twin := range shown.Twins {
		add(!s.short, quiet(twinText(ctx, twin, shown.Today)))
	}
	add(shown.More > 0, quiet(i18n.Plural(ctx, "web.studio.tile.more", float64(shown.More))))
	add(len(shown.Missing) > 0, quiet(missingText(ctx, shown)))
	key, href := linkOf(shown.Link)
	add(href != "" && !s.short, func(ctx context.Context) h.Node {
		return h.Div(design.TextLink(ctx, widgets.Action{ID: "leads", Label: kit.Msg("web.studio.link." + key), Href: href}))
	})
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: parts})
}

// missingText says what a tile leaves out and why. Figures that say themselves what they leave out
// only need the reason.
func missingText(ctx context.Context, shown studio.Shown) string {
	named := func(code string) bool {
		return slices.ContainsFunc(shown.Lines, func(line studio.LineShown) bool { return slices.Contains(line.Missing, code) })
	}
	for _, code := range shown.Missing {
		if !named(code) {
			return withoutText(ctx, shown.Missing)
		}
	}
	return i18n.Plural(ctx, "web.studio.tile.rate", float64(len(shown.Missing)), i18n.Str("currencies", design.Listed(ctx, shown.Missing)))
}

func withoutText(ctx context.Context, currencies []string) string {
	return i18n.Plural(ctx, "web.studio.tile.missing", float64(len(currencies)), i18n.Str("currencies", design.Listed(ctx, currencies)))
}

// lineRows are several figures below one another, or one that is measured against something.
func lineRows(ctx context.Context, shown studio.Shown) h.Node {
	single := len(shown.Lines) == 1
	rows := make([]design.Row, len(shown.Lines))
	for i, line := range shown.Lines {
		row := design.Row{ID: strconv.Itoa(i), Title: labelText(ctx, line.Label), Reading: sumText(ctx, line.Value, line.Missing), Detail: wordsText(ctx, line.Below)}
		if single {
			row.Detail = "" // it stands in the sentence above
		}
		if line.Target != nil {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.studio.tile.of", i18n.Int("percent", line.Used), i18n.Str("target", valueText(ctx, *line.Target)))})
			row.Meter = &design.Meter{Percent: line.Used}
		}
		if line.Before != nil {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.studio.tile.before", i18n.Str("value", valueText(ctx, *line.Before)))})
		}
		rows[i] = row
	}
	return design.Rows(ctx, design.RowsOpts{Label: kit.Lit(shown.Title), Plain: true, Rows: rx.Const(rows)})
}

func recordRows(ctx context.Context, shown studio.Shown) h.Node {
	rows := make([]design.Row, len(shown.Rows))
	for i, record := range shown.Rows {
		row := design.Row{ID: record.ID, Title: design.BudgetName(ctx, record.ID, record.Title), Href: recordHref(shown.Link.Of, record.ID)}
		if !record.Day.IsZero() {
			row.Facts = append(row.Facts, design.Fact{Text: design.DayAlone(ctx, record.Day, shown.Today)})
		}
		if record.Whole != nil {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.studio.tile.part", i18n.Str("amount", design.AmountText(*record.Whole)))})
		}
		if record.About != "" {
			row.Facts = append(row.Facts, design.Fact{Text: record.About})
		}
		if record.Amount != nil {
			row.Total = &kernel.Total{Amount: *record.Amount}
		}
		if record.Of != nil {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.studio.tile.of", i18n.Int("percent", record.Used), i18n.Str("target", design.AmountText(*record.Of)))})
			row.Meter = &design.Meter{Percent: record.Used}
		}
		rows[i] = row
	}
	return design.Rows(ctx, design.RowsOpts{Label: kit.Lit(shown.Title), Plain: true, Rows: rx.Const(rows)})
}

// The pages behind the records a tile can list.
var recordPages = map[studio.Listed]string{
	studio.Transactions: "/transactions", studio.Accounts: "/accounts", studio.Budgets: "/budgets", studio.Goals: "/goals",
	studio.Bills: "/recurring", studio.Tasks: "/todo", studio.Categories: "/categories",
}

func recordHref(of studio.Listed, id string) string {
	path := recordPages[of]
	if path == "" || id == "" {
		return ""
	}
	return path + "?" + url.Values{design.OpenKey: {id}}.Encode()
}

// linkOf returns the word for the page behind a tile and its address, empty when there is none.
func linkOf(link studio.Link) (key, href string) {
	path := recordPages[link.Of]
	key = string(link.Of)
	switch {
	case link.FileID != "":
		return "file", "/artifacts?" + url.Values{design.OpenKey: {link.FileID}}.Encode()
	case link.Worth:
		return "worth", "/networth"
	case link.Reports:
		key, path = "reports", "/reports"
	case path == "":
		return "", ""
	}
	query := url.Values{}
	for word, value := range map[string]string{
		"account": link.AccountID, "category": link.CategoryID, "member": link.MemberID, "tag": design.JoinWord([]string{link.Tag}),
		"from": dayWord(link.From), "to": dayWord(link.To),
	} {
		if value != "" {
			query.Set(word, value)
		}
	}
	return key, strings.TrimSuffix(path+"?"+query.Encode(), "?")
}

func dayWord(day time.Time) string {
	if day.IsZero() {
		return ""
	}
	return day.Format(time.DateOnly)
}

// note draws a text. Entries that follow one another are one list.
func note(ctx context.Context, blocks []studio.Block) h.Node {
	var parts []func(context.Context) h.Node
	var entries []h.Item
	list := func() {
		if len(entries) > 0 {
			items := append([]h.Item{ds.Prose}, entries...)
			parts = append(parts, func(context.Context) h.Node { return h.Ul(items...) })
			entries = nil
		}
	}
	for _, block := range blocks {
		words := noteWords(ctx, block.Words)
		if block.Kind == studio.Entry {
			entries = append(entries, h.Li(words...))
			continue
		}
		list()
		parts = append(parts, func(context.Context) h.Node {
			switch block.Kind {
			case studio.Heading:
				return h.H3(append([]h.Item{ds.Prose}, words...)...)
			case studio.Quote:
				return h.Blockquote(append([]h.Item{ds.Prose}, words...)...)
			}
			return h.P(append([]h.Item{ds.Prose}, words...)...)
		})
	}
	list()
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: parts})
}

func noteWords(ctx context.Context, words []studio.Words) []h.Item {
	out := make([]h.Item, len(words))
	for i, word := range words {
		switch {
		case word.Value != nil:
			out[i] = h.Strong(h.T(valueText(ctx, *word.Value)))
		case word.Link != "":
			out[i] = kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(word.Text), Href: word.Link, External: !strings.HasPrefix(word.Link, "/"), Inherit: true})
		default:
			out[i] = h.T(word.Text)
			if word.Stressed {
				out[i] = h.Em(out[i])
			}
			if word.Strong {
				out[i] = h.Strong(out[i])
			}
		}
	}
	return out
}

// cells are the first rows of a file. The first column names a row and the last one stands at its
// end, with up to three others between them, so that it reads the same on a phone.
func cells(ctx context.Context, file studio.FileShown) h.Node {
	last := len(file.Columns) - 1
	rows := make([]design.Row, len(file.Cells))
	for i, cell := range file.Cells {
		row := design.Row{ID: strconv.Itoa(i), Title: cell[0]}
		for column := 1; column < min(last, 4); column++ {
			row.Facts = append(row.Facts, design.Fact{Text: file.Columns[column] + " " + cell[column]})
		}
		if last > 0 {
			row.Reading = file.Columns[last] + " " + cell[last]
		}
		rows[i] = row
	}
	return design.Rows(ctx, design.RowsOpts{Label: kit.Lit(file.Name), Plain: true, Rows: rx.Const(rows)})
}

// joinedPart draws one child of a Join step with its title and summary sentence so single-figure
// and chart children keep their answers visible when combined.
func (s source) joinedPart(ctx context.Context, part studio.Shown) h.Node {
	var items []func(context.Context) h.Node
	if strings.TrimSpace(part.Title) != "" {
		items = append(items, func(context.Context) h.Node { return h.H3(ds.Prose, h.T(part.Title)) })
	}
	if nothing := emptyText(ctx, part, s.saved); nothing != nil {
		items = append(items, func(context.Context) h.Node { return h.P(ds.Muted, nothing.Title.Node(ctx)) })
		if !nothing.Text.Zero() {
			items = append(items, func(context.Context) h.Node { return h.P(ds.Muted, nothing.Text.Node(ctx)) })
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: items})
	}
	if now := says(ctx, part); now != nil {
		items = append(items, func(context.Context) h.Node { return h.P(ds.Prose, now.Nodes(ctx)) })
	}
	items = append(items, func(context.Context) h.Node { return s.evidence(ctx, part) })
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: items})
}

func buttonLabel(shown studio.Shown) kit.Text {
	if shown.Button.Title != "" {
		return kit.Lit(shown.Button.Title)
	}
	return kit.Msg("web.studio.press." + string(shown.Button.Press))
}

// previewButton renders a button step inside an unsaved preview or starter gallery so it cannot
// execute real household actions.
func previewButton(ctx context.Context, shown studio.Shown) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{Disabled: rx.Const(true)}, Label: buttonLabel(shown), Variant: kit.Outline,
			}))
		},
		func(ctx context.Context) h.Node {
			return h.P(ds.Muted, kit.Msg("web.studio.previewOnly").Node(ctx))
		},
	}})
}

// pressButton does what the household has put on a tile, once for each press.
func pressButton(ctx context.Context, area studio.API, shown studio.Shown) h.Node {
	do := design.NewCommand(ctx)
	canEdit := design.Read(ctx, func(ctx context.Context) (bool, error) {
		pg, err := area.Page(ctx)
		if err != nil {
			return false, nil
		}
		return pg.CanEdit, nil
	})
	disabled := func(t *rx.Track) bool {
		if do.IsBusy(t) {
			return true
		}
		ok, ready := canEdit.Get(t)
		return !ready || !ok
	}
	return h.Div(design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{Disabled: disabled}, Label: buttonLabel(shown), Variant: kit.Outline,
		OnClick: func() {
			if ok, ready := canEdit.Get(rx.Untracked()); !ready || !ok {
				return
			}
			press := kernel.NewID()
			do.Run(design.RunOpts{
				Do: func(ctx context.Context) (kernel.Receipt, error) {
					return area.Press(ctx, shown.ID, shown.Button.StepID, press)
				}, Done: kit.Msg("web.studio.press.done"),
			})
		},
	}))
}
