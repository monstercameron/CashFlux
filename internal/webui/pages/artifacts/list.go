// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func openHref(fileID string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(fileID) }

// choices are the options of a filter. Their wording is under its key and their value.
func choices[T ~string](prefix, first string, values ...T) rx.Getter[[]kit.Option] {
	options := []kit.Option{{Label: kit.Msg(prefix + first)}}
	for _, value := range values {
		options = append(options, kit.Option{Value: string(value), Label: kit.Msg(prefix + string(value))})
	}
	return rx.Const(options)
}

func filters() []design.Filter {
	return []design.Filter{
		{ID: showKey, Label: kit.Msg("web.artifacts.show"), Options: choices("web.artifacts.show.", "all", artifacts.ShowTransactions, artifacts.ShowAccounts,
			artifacts.ShowGoals, artifacts.ShowPages, artifacts.ShowImports, artifacts.ShowUnused, artifacts.ShowBroken, artifacts.ShowElsewhere)},
		{ID: kindKey, Label: kit.Msg("web.artifacts.kind"), Options: choices("web.artifacts.kinds.", "all", artifacts.Picture, artifacts.PDF, artifacts.Sheet, artifacts.Other)},
		{ID: sortKey, Label: kit.Msg("web.artifacts.sort"), Options: choices("web.artifacts.sort.", "newest", artifacts.SortName, artifacts.SortSize)},
	}
}

// body is everything below the answer, once there are files.
func (f *files) body(ctx context.Context, page rx.Getter[artifacts.Page]) h.Node {
	selection := design.NewSelection(ctx, func(t *rx.Track) []string { return page(t).IDs })
	canEdit := func(t *rx.Track) bool { return page(t).CanEdit }
	none := func(t *rx.Track) bool { return page(t).Found == 0 }
	return h.Fragment(
		f.picture(page),
		h.Div(ds.RowBetween,
			design.Filters(ctx, f.rc, design.FiltersOpts{
				Search: kit.Msg("web.artifacts.search"), Filters: filters(),
				Matches: func(t *rx.Track) string {
					found := page(t).Found
					return i18n.Plural(ctx, "web.artifacts.matches", float64(found), design.Count("count", found))
				},
			}),
			h.If(canEdit, selection.Button)),
		h.IfElse(none, f.noMatch, func(ctx context.Context) h.Node {
			return h.Fragment(
				design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.artifacts.title"), Selection: selection, Pointed: f.pointed, Groups: func(t *rx.Track) []design.Group { return f.groups(ctx, t, page(t)) }}),
				design.SelectionBar(ctx, selection, []design.BulkAction{
					{ID: "download", Label: kit.Msg("web.artifacts.download"), Run: func(ids []string) error { return f.download(ctx, ids...) }},
					{ID: "delete", Label: kit.Msg("web.artifacts.delete"), Run: func(ids []string) error {
						return f.change.Submit(ctx, f.removal(ctx, ids))
					}},
				}))
		}),
		f.space(ctx, page),
	)
}

func (f *files) noMatch(ctx context.Context) h.Node {
	return design.NothingFound(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 2, Title: kit.Msg("web.artifacts.none.title"),
		Actions: []widgets.Action{{ID: "clear", Label: kit.Msg("web.artifacts.none.clear"), Variant: kit.Secondary, OnClick: func() { design.ClearFilters(f.rc, filters()) }}},
	})
}

func (f *files) groups(ctx context.Context, t *rx.Track, page artifacts.Page) []design.Group {
	narrow := f.narrow(t)
	groups := make([]design.Group, len(page.Groups))
	for i, group := range page.Groups {
		out := design.Group{ID: group.Month.Format(time.DateOnly), Title: groupTitle(ctx, group.Month, f.view(t).Sort), Count: group.Count}
		for _, file := range group.Rows {
			out.Rows = append(out.Rows, f.row(ctx, file, page, narrow))
		}
		if i == len(page.Groups)-1 && page.Left > 0 {
			next := min(page.Left, more)
			out.More = &widgets.Action{ID: "more", Variant: kit.Ghost, Label: kit.Lit(i18n.T(ctx, "web.artifacts.more", design.Count("count", next))),
				OnClick: func() { f.limit.Update(func(n int) int { return n + more }) }}
		}
		groups[i] = out
	}
	return groups
}

func groupTitle(ctx context.Context, month time.Time, sort artifacts.Sort) string {
	switch {
	case !month.IsZero():
		return design.Month(month)
	case sort == artifacts.SortNewest:
		return i18n.T(ctx, "web.artifacts.undated")
	}
	return i18n.T(ctx, "web.artifacts.sort."+string(sort))
}

// row is a file in the list. In a narrow window its buttons are only in its menu.
func (f *files) row(ctx context.Context, file artifacts.Row, page artifacts.Page, narrow bool) design.Row {
	out := design.Row{ID: file.ID, Part: string(file.Kind), Title: nameOf(ctx, file.Name), Href: openHref(file.ID), Picture: f.small(file), Facts: facts(ctx, file, page.Today)}
	if !file.Added.IsZero() {
		out.Reading = design.DayAlone(ctx, file.Added, page.Today)
	}
	broken := isBroken(file.State)
	entry := func(id string, do func()) {
		out.Menu = append(out.Menu, widgets.MenuEntry{ID: id, Label: kit.Msg("web.artifacts." + id), OnSelect: do})
	}
	if file.State == artifacts.Here {
		entry("download", f.startDownload(ctx, file.ID))
	}
	if !page.CanEdit {
		return out
	}
	if (broken || isAway(file.State)) && !page.Opening.Closed {
		entry("again", f.goTo(restoreKey, file.ID))
	}
	switch {
	case narrow:
	case broken && !page.Opening.Closed:
		out.Actions = []widgets.Action{{ID: "again", Label: kit.Msg("web.artifacts.again"), Variant: kit.Ghost, OnClick: f.goTo(restoreKey, file.ID)}}
		out.ActionLabels = []kit.Text{kit.Msg("web.artifacts.again.of", i18n.Str("name", out.Title))}
	case file.CanRemove:
		out.Actions = []widgets.Action{{ID: "attach", Label: kit.Msg("web.artifacts.attach"), Variant: kit.Ghost, OnClick: f.goTo(attachKey, file.ID)}}
		out.ActionLabels = []kit.Text{kit.Msg("web.artifacts.attach.of", i18n.Str("name", out.Title))}
	}
	entry("rename", f.goTo(editKey, file.ID))
	entry("attach", f.goTo(attachKey, file.ID))
	entry("delete", f.remove(ctx, file.ID, file.CanRemove))
	return out
}

// small stands before the name: a picture shows itself, any other file the mark of its kind.
func (f *files) small(file artifacts.Row) *design.RowPicture {
	out := &design.RowPicture{ID: file.ID, Icon: design.IconFile}
	switch file.Kind {
	case artifacts.Picture:
		out.Icon = design.IconPicture
		if file.State == artifacts.Here {
			out.Load = f.contents
		}
	case artifacts.Sheet:
		out.Icon = design.IconTable
	}
	return out
}

// isAway reports whether contents are not on this device without anything being wrong, as far as the app
// knows.
func isAway(state artifacts.State) bool {
	return state == artifacts.Elsewhere || state == artifacts.NotHere
}

func isBroken(state artifacts.State) bool {
	return state == artifacts.Missing || state == artifacts.Damaged
}

// facts say what a file is for and what is special about it.
func facts(ctx context.Context, file artifacts.Row, today time.Time) []design.Fact {
	out := []design.Fact{{Text: usedFor(ctx, file.Use)}}
	add := func(tone design.Tone, key string, args ...i18n.Arg) {
		out = append(out, design.Fact{Tone: tone, Text: i18n.T(ctx, "web.artifacts."+key, args...)})
	}
	if file.MoreUses > 0 {
		add(design.Plain, "for.more", design.Count("count", file.MoreUses))
	}
	until := i18n.Str("day", design.Day(ctx, file.Until, today))
	switch {
	case file.Until.IsZero():
	case file.Over:
		add(design.Bad, "until.over", until)
	case file.Soon:
		add(design.Watch, "until", until)
	}
	switch {
	case isBroken(file.State):
		add(design.Bad, string(file.State))
		return out
	case isAway(file.State):
		add(design.Plain, string(file.State))
		return out
	}
	return append(out, design.Fact{Text: design.Bytes(ctx, file.Bytes)})
}

// usedFor is the short form of what a file is for.
func usedFor(ctx context.Context, use *artifacts.Use) string {
	if use == nil {
		return i18n.T(ctx, "web.artifacts.for.nothing")
	}
	args := []i18n.Arg{i18n.Str("name", use.Name)}
	if use.Amount != nil {
		args = append(args, i18n.Str("amount", design.AmountText(*use.Amount)))
	}
	return i18n.T(ctx, "web.artifacts.for."+string(use.Kind), args...)
}
