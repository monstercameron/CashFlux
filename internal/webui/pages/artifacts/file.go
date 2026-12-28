// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"
	"net/url"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// look is what decides which buttons and sections a file has. They are drawn again when it changes.
type look struct {
	kind                           artifacts.Kind
	state                          artifacts.State
	table                          bool
	canEdit, canRemove, canImport  bool
	fileName, name, size, rowCount string
}

func (f *files) look(ctx context.Context, t *rx.Track) look {
	at, _ := f.open.Get(t)
	page, _ := f.page.Get(t)
	out := look{kind: at.file.Kind, state: at.file.State, canEdit: page.CanEdit, canRemove: at.file.CanRemove, canImport: at.file.CanImport,
		fileName: at.file.FileName, name: at.file.Name, size: design.Bytes(ctx, at.file.Bytes)}
	if at.file.Table != nil {
		out.table, out.rowCount = true, design.CountText(at.file.Table.Count)
	}
	return out
}

// record is one file to read: what it is for, then what can be done with it, then what is in it.
func (f *files) record(ctx context.Context, close func()) h.Node {
	var drawn bool
	return h.Key(func(t *rx.Track) look { return f.look(ctx, t) }, func(ctx context.Context, l look) h.Node {
		redrawn := drawn
		drawn = true
		file := f.open.Peek().file
		now := func(t *rx.Track) artifacts.File { at, _ := f.open.Get(t); return at.file }
		o := design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence { page, _ := f.page.Get(t); return isFor(ctx, now(t), page) },
		}
		f.actions(ctx, file, l, &o)
		if file.State == artifacts.Here {
			o.Sections = append(o.Sections, design.Section{Title: kit.Msg("web.artifacts.contents"), Body: func(ctx context.Context) h.Node { return f.inside(ctx, file) }})
		}
		o.Sections = append(o.Sections,
			design.Section{Title: kit.Msg("web.artifacts.uses"), When: func(t *rx.Track) bool { return len(now(t).Uses)+now(t).HiddenUses > 0 },
				Body: func(ctx context.Context) h.Node { return f.uses(ctx, now) }},
			design.Section{Title: kit.Msg("web.artifacts.details"), Body: func(ctx context.Context) h.Node { return f.details(ctx, file) }})
		node := design.Record(ctx, o)
		if !redrawn {
			return node
		}
		return h.Div(focusRecord(ctx), node)
	})
}

// focusRecord returns focus to the drawer when look redraws the record after Rename, Attach,
// Detach or Choose again, replacing the previously focused button.
func focusRecord(ctx context.Context) h.Item {
	return h.OnMount(func(_ context.Context, el *h.ElRef) {
		rx.After(ctx, 0, func() {
			for _, sel := range []string{"[data-record] button", "[data-record] a[href]"} {
				if target := el.Find(sel); target != nil && target.IsConnected() {
					target.Focus()
					return
				}
			}
			if drawer := el.Closest(`[role="dialog"]`); drawer != nil && drawer.IsConnected() {
				if target := drawer.Find("button, a[href]"); target != nil && target.IsConnected() {
					target.Focus()
				}
			}
		})
	})
}

// actions fills in what can be done with a file. One that cannot be opened says so and offers to
// choose it again.
func (f *files) actions(ctx context.Context, file artifacts.File, l look, o *design.RecordOpts) {
	action := func(id string, do func()) widgets.Action {
		return widgets.Action{ID: id, Label: kit.Msg("web.artifacts." + id), OnClick: do}
	}
	if l.state == artifacts.Here {
		main := action("download", f.startDownload(ctx, file.ID))
		o.Main = &main
	}
	if !l.canEdit {
		return
	}
	if isBroken(l.state) {
		o.Attention = rx.Const([]design.Attention{{
			ID: "broken", Tone: design.Bad, Text: design.Say("web.artifacts.is." + string(l.state)), Action: action("again", f.goTo(restoreKey, file.ID)),
		}})
	}
	if isAway(l.state) {
		o.More = append(o.More, widgets.MenuEntry{ID: "again", Label: kit.Msg("web.artifacts.again"), OnSelect: f.goTo(restoreKey, file.ID)})
	}
	o.Actions = []widgets.Action{action("attach", f.goTo(attachKey, file.ID)), action("rename", f.goTo(editKey, file.ID))}
	if l.canImport {
		o.More = append(o.More, widgets.MenuEntry{ID: "import", Label: kit.Msg("web.artifacts.import"),
			OnSelect: func() { f.rc.Navigate("/documents?file=" + url.QueryEscape(file.ID)) }})
	}
	o.More = append(o.More, widgets.MenuEntry{ID: "delete", Label: kit.Msg("web.artifacts.delete"), OnSelect: f.remove(ctx, file.ID, l.canRemove)})
}

// isFor says what a file is for, by its first use.
func isFor(ctx context.Context, file artifacts.File, page artifacts.Page) []design.Sentence {
	use := file.Use
	var out []design.Sentence
	if isAway(file.State) || isBroken(file.State) && !page.CanEdit { // whoever may edit gets a button with it
		out = append(out, design.Say("web.artifacts.is."+string(file.State)))
	}
	if use == nil {
		return append(out, design.Say("web.artifacts.is.nothing"))
	}
	parts := []design.Part{design.Figure("name", use.Name, design.Plain), design.Word("day", design.Day(ctx, use.Day, page.Today))}
	if use.Amount != nil {
		parts = append(parts, design.Figure("amount", design.AmountText(*use.Amount), design.Plain))
	}
	out = append(out, design.Say("web.artifacts.is."+string(use.Kind), parts...))
	until := design.Figure("day", design.Day(ctx, file.Until, page.Today), design.Plain)
	switch {
	case file.Until.IsZero():
	case file.Over:
		until.Tone = design.Bad
		out = append(out, design.Say("web.artifacts.is.over", until))
	default:
		out = append(out, design.Say("web.artifacts.is.until", until))
	}
	return out
}

// inside shows a picture or the beginning of a table. Anything else is for another program.
func (f *files) inside(ctx context.Context, file artifacts.File) h.Node {
	if file.Kind == artifacts.Picture {
		return design.FileView(ctx, design.FileViewOpts{ID: file.ID, Name: kit.Lit(nameOf(ctx, file.Name)), Load: f.contents})
	}
	if file.Table == nil {
		return h.P(ds.Prose, kit.Msg("web.artifacts.toRead").Node(ctx))
	}
	table := file.Table
	columns := make([]widgets.Column[int], len(table.Columns))
	for i, title := range table.Columns {
		columns[i] = widgets.Column[int]{ID: strconv.Itoa(i), Title: kit.Lit(title), Value: func(row int) string { return table.Rows[row][i] }}
	}
	rows := make([]int, len(table.Rows))
	for i := range rows {
		rows[i] = i
	}
	shown := i18n.Plural(ctx, "web.artifacts.rows", float64(table.Count), design.Count("shown", len(rows)), design.Count("count", table.Count))
	if len(rows) == table.Count {
		shown = i18n.Plural(ctx, "web.artifacts.rows.all", float64(table.Count), design.Count("count", table.Count))
	}
	return widgets.Table(ctx, widgets.TableOpts[int]{
		Title: kit.Lit(shown), Columns: columns, Rows: rx.NewEqual(rows, nil), Key: strconv.Itoa, Dense: true, Stack: true,
	})
}

// uses are the records that name the file. It is taken off here, or where only that record can
// change it.
func (f *files) uses(ctx context.Context, now rx.Getter[artifacts.File]) h.Node {
	return h.Fragment(
		design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.artifacts.uses"), Rows: func(t *rx.Track) []design.Row {
			return f.useRows(ctx, now(t), true)
		}}),
		h.If(func(t *rx.Track) bool { return now(t).HiddenUses > 0 }, func(ctx context.Context) h.Node {
			return h.P(ds.Muted, kit.Msg("web.artifacts.uses.hidden").Node(ctx))
		}))
}

// useRows are the places that use a file, each a link to it. With canChange a file is taken off there.
func (f *files) useRows(ctx context.Context, file artifacts.File, canChange bool) []design.Row {
	page := f.page.Peek()
	rows := make([]design.Row, len(file.Uses))
	for i, use := range file.Uses {
		use.CanDetach = use.CanDetach && canChange
		rows[i] = f.use(ctx, file.ID, use, page)
	}
	return rows
}

func (f *files) use(ctx context.Context, fileID string, use artifacts.Use, page artifacts.Page) design.Row {
	day := i18n.Str("day", design.Day(ctx, use.Day, page.Today))
	out := design.Row{ID: string(use.Kind) + " " + use.RecordID, Title: use.Name, Href: recordHref(use)}
	switch use.Kind {
	case artifacts.ForTransaction:
		out.Detail = i18n.T(ctx, "web.artifacts.uses.transaction", i18n.Str("account", use.Account), day)
	case artifacts.ForAccount:
		out.Detail = i18n.T(ctx, "web.artifacts.uses.account", day)
	case artifacts.ForImport:
		out.Title, out.Detail = i18n.T(ctx, "web.artifacts.for.import"), i18n.T(ctx, "web.artifacts.uses.import", day)
	default:
		out.Detail = i18n.T(ctx, "web.artifacts.uses."+string(use.Kind))
	}
	if use.Amount != nil {
		out.Total, out.Signed = &kernel.Total{Amount: *use.Amount}, true
	}
	if use.CanDetach {
		out.Actions = []widgets.Action{{ID: "off", Label: kit.Msg("web.artifacts.off"), Variant: kit.Ghost, OnClick: func() {
			f.change.Run(design.RunOpts{Done: kit.Msg("web.artifacts.did.off"), Do: func(ctx context.Context) (kernel.Receipt, error) {
				return f.area.Detach(ctx, fileID, use.Target)
			}})
		}}}
		out.ActionLabels = []kit.Text{kit.Msg("web.artifacts.off.of", i18n.Str("name", out.Title))}
	}
	return out
}

// recordHref leads to the record that uses a file, on its own page.
func recordHref(use artifacts.Use) string {
	switch use.Kind {
	case artifacts.ForPage:
		return "/p/" + url.PathEscape(use.Slug)
	case artifacts.ForTile:
		return "/studio?edit=" + url.QueryEscape(use.RecordID)
	}
	page := map[artifacts.UseKind]string{
		artifacts.ForTransaction: "/transactions", artifacts.ForAccount: "/accounts", artifacts.ForGoal: "/goals", artifacts.ForImport: "/documents",
	}[use.Kind]
	return page + openHref(use.RecordID)
}

func (f *files) details(ctx context.Context, file artifacts.File) h.Node {
	var items []widgets.Description
	if file.Kind != "" {
		items = append(items, widgets.Description{Term: kit.Msg("web.artifacts.details.kind"), Value: kit.Msg("web.artifacts.kind." + string(file.Kind))})
	}
	add := func(key string, value kit.Text) {
		items = append(items, widgets.Description{Term: kit.Msg("web.artifacts.details." + key), Value: value})
	}
	if !isBroken(file.State) && !isAway(file.State) {
		add("size", design.LiveText(ctx, func() string { return design.Bytes(ctx, file.Bytes) }))
	}
	if !file.Added.IsZero() {
		add("added", design.LiveText(ctx, func() string { return design.DayAlone(ctx, file.Added, design.Today(ctx)) }))
	}
	add("file", kit.Lit(file.FileName))
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
}
