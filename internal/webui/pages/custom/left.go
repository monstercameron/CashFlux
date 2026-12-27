// SPDX-License-Identifier: MIT

package custom

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type oldPart struct {
	name, where, href, link string
}

// oldParts maps the ids of dashboard parts from earlier versions that no tile can show to their
// plain names and where their information lives now.
var oldParts = map[string]oldPart{
	"anomaly-hub":   {name: "web.custom.left.part.anomaly-hub", where: "web.custom.left.where.insights", href: "/assistant?view=insights", link: "web.custom.left.open.insights"},
	"attention":     {name: "web.custom.left.part.attention", where: "web.custom.left.where.home", href: "/", link: "web.custom.left.open.home"},
	"forecast":      {name: "web.custom.left.part.forecast", where: "web.custom.left.where.planning", href: "/planning", link: "web.custom.left.open.planning"},
	"freshness":     {name: "web.custom.left.part.freshness", where: "web.custom.left.where.accounts", href: "/accounts", link: "web.custom.left.open.accounts"},
	"highlight":     {name: "web.custom.left.part.highlight", where: "web.custom.left.where.reports", href: "/reports", link: "web.custom.left.open.reports"},
	"monthly-recap": {name: "web.custom.left.part.monthly-recap", where: "web.custom.left.where.reports", href: "/reports", link: "web.custom.left.open.reports"},
	"smart-digest":  {name: "web.custom.left.part.smart-digest", where: "web.custom.left.where.insights", href: "/assistant?view=insights", link: "web.custom.left.open.insights"},
}

// left shows the parts of an earlier version that no tile can show, in their stored order, with a
// way to build replacements or remove them from the page (one command, with undo).
func (p *custom) left(ctx context.Context, page rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(page(t).Left) > 0 }, func(ctx context.Context) h.Node {
		return h.Key(func(t *rx.Track) string {
			now := page(t)
			return fmt.Sprintf("%s:%t", now.ID, now.CanEdit)
		}, func(ctx context.Context, _ string) h.Node {
			now := page(rx.Untracked())
			textKey := "web.custom.left.text.viewer"
			var actions []widgets.Action
			if now.CanEdit {
				textKey = "web.custom.left.text"
				actions = []widgets.Action{
					{ID: "left-build", Label: kit.Msg("web.custom.left.build"), Href: studioNewTile(now.ID), Variant: kit.Outline},
					{ID: "left-remove", Label: kit.Msg("web.custom.left.remove"), Variant: kit.Outline, Disabled: p.do.IsBusy, Busy: p.do.IsBusy, OnClick: func() { p.removeLeft(now.ID) }},
				}
			}
			title := kit.Fn(func(t *rx.Track) string {
				n := len(page(t).Left)
				return i18n.Plural(ctx, "web.custom.left.title", float64(n), design.Count("count", n))
			})
			rows := func(t *rx.Track) []design.Row {
				s := page(t)
				out := make([]design.Row, len(s.Left))
				for i, item := range s.Left {
					out[i] = leftRow(ctx, s.ID, s.CanEdit, i, item)
				}
				return out
			}
			return h.Section(h.Data("left", ""), h.BindAttr("aria-label", title.Getter(ctx)), widgets.Stack(ctx, widgets.StackOpts{
				Gap: widgets.GapSM,
				Items: []func(context.Context) h.Node{
					func(ctx context.Context) h.Node {
						return design.Notice(ctx, widgets.AlertOpts{
							Tone:    widgets.ToneWarning,
							Title:   title,
							Text:    kit.Msg(textKey),
							Actions: actions,
						})
					},
					func(ctx context.Context) h.Node {
						return design.Rows(ctx, design.RowsOpts{Label: title, Rows: rows})
					},
				},
			}))
		})
	})
}

func (p *custom) removeLeft(pageID string) {
	p.do.Run(design.RunOpts{
		Done: kit.Msg("web.custom.left.removed"),
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			defer p.data.Reload()
			return p.area.RemoveLeft(ctx, pageID)
		},
	})
}

func leftRow(ctx context.Context, pageID string, canEdit bool, index int, item pages.Left) design.Row {
	id := fmt.Sprintf("left-%d-%s", index, item.Part)
	if known, ok := oldParts[item.Part]; ok {
		name := i18n.T(ctx, known.name)
		title, detail := name, i18n.T(ctx, known.where)
		if item.Title != "" {
			title = item.Title
			if !strings.EqualFold(item.Title, name) {
				prefix := i18n.T(ctx, "web.custom.left.was", i18n.Str("name", name))
				detail = i18n.T(ctx, "web.custom.left.detail", i18n.Str("prefix", prefix), i18n.Str("detail", detail))
			}
		}
		return design.Row{
			ID: id, Title: title, Detail: detail,
			Actions:      []widgets.Action{{ID: "open", Label: kit.Msg(known.link), Href: known.href, Variant: kit.Outline}},
			ActionLabels: []kit.Text{kit.Msg("web.custom.left.action", i18n.Str("action", i18n.T(ctx, known.link)), i18n.Str("title", title))},
		}
	}
	title, detail := item.Title, i18n.T(ctx, "web.custom.left.unknown.detail")
	switch {
	case title == "" && item.Part != "":
		title = i18n.T(ctx, "web.custom.left.unknown.code", i18n.Str("part", item.Part))
	case title == "":
		title = i18n.T(ctx, "web.custom.left.unknown")
	case item.Part != "":
		prefix := i18n.T(ctx, "web.custom.left.unknown.stored", i18n.Str("part", item.Part))
		detail = i18n.T(ctx, "web.custom.left.detail", i18n.Str("prefix", prefix), i18n.Str("detail", detail))
	}
	row := design.Row{ID: id, Title: title, Detail: detail}
	if canEdit {
		row.Actions = []widgets.Action{{ID: "build", Label: kit.Msg("web.custom.left.build"), Href: studioNewTile(pageID), Variant: kit.Outline}}
		row.ActionLabels = []kit.Text{kit.Msg("web.custom.left.action", i18n.Str("action", i18n.T(ctx, "web.custom.left.build")), i18n.Str("title", title))}
	}
	return row
}

func studioNewTile(pageID string) string {
	return "/studio?edit=new&on=" + url.QueryEscape(pageID)
}
