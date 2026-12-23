// SPDX-License-Identifier: MIT

// Package about is the page that says what CashFlux is and how it treats data.
package about

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/version"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	source    = "https://github.com/monstercameron/CashFlux"
	changelog = source + "/blob/main/CHANGELOG.md"
)

// Page returns the page. It reads nothing, so it has nothing to wait for and works offline.
func Page() router.PageFunc {
	return func(ctx context.Context, _ *router.Context) h.Node {
		return design.Page(ctx, design.PageOpts{
			Title: kit.Msg("web.about.title"),
			Opening: func(t *rx.Track) *design.Opening {
				place := kit.Msg("web.about.answer.place").Getter(ctx)(t)
				return &design.Opening{Answer: []design.Sentence{
					design.Say("web.about.answer", design.Figure("place", place, design.Plain)), design.Say("web.about.answer.sync"),
				}}
			},
			Body: body,
		})
	}
}

// body puts privacy first, because /privacy leads here.
func body(ctx context.Context) h.Node {
	return h.Fragment(
		section(ctx, "web.about.privacy", func(ctx context.Context) h.Node {
			return h.Fragment(
				text(ctx, "web.about.privacy.local", "web.about.privacy.export", "web.about.privacy.tracking"),
				settings(ctx, "web.about.privacy.link", "data"))
		}),
		section(ctx, "web.about.sync", func(ctx context.Context) h.Node {
			return h.Fragment(
				text(ctx, "web.about.sync.off", "web.about.sync.on", "web.about.sync.control"),
				settings(ctx, "web.about.sync.link", "cloud"))
		}),
		section(ctx, "web.about.ai", func(ctx context.Context) h.Node {
			return h.Fragment(
				text(ctx, "web.about.ai.key", "web.about.ai.storage", "web.about.ai.usage", "web.about.ai.limits"),
				settings(ctx, "web.about.ai.link", "ai"))
		}),
		section(ctx, "web.about.app", app),
	)
}

func section(ctx context.Context, title string, body func(context.Context) h.Node) h.Node {
	return widgets.SpecSection(ctx, widgets.SpecSectionOpts{
		Title: kit.Msg(title), RuleStyle: widgets.RuleSubtle, Body: body,
	})
}

// text returns a paragraph for each message.
func text(ctx context.Context, keys ...string) h.Node {
	var paragraphs []h.Item
	for _, key := range keys {
		paragraphs = append(paragraphs, h.P(ds.Prose, kit.Msg(key).Node(ctx)))
	}
	return h.Fragment(paragraphs...)
}

// settings is the way to the section of Settings that a text is about.
func settings(ctx context.Context, label, view string) h.Node {
	return h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg(label), Href: "/settings?view=" + view, Standalone: true}))
}

// app says what CashFlux is, which version this is, and under which license it is published.
func app(ctx context.Context) h.Node {
	outside := func(label, address string) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{Label: kit.Msg(label), Href: address, External: true, Standalone: true})
		}
	}
	return h.Fragment(
		text(ctx, "web.about.app.tagline"),
		widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: []widgets.Description{
			{Term: kit.Msg("web.about.app.version"), Value: kit.Lit(version.Label())},
			{Term: kit.Msg("web.about.app.changes"), Content: outside("web.about.app.changelog", changelog)},
			{Term: kit.Msg("web.about.app.source"), Content: outside("web.about.app.github", source)},
		}}),
		text(ctx, "web.about.license"),
		kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Msg("web.about.license.read"), Quiet: true, Body: licenseText}),
	)
}
