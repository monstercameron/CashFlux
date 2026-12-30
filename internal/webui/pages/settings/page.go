// SPDX-License-Identifier: MIT

// Package settings is the page that holds the settings: page.go has the index and its sections,
// controls.go what the sections share, and each other file one section with its forms. The wording is
// in the files named copy, and made-up records for the preview are in those named example.
package settings

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	viewKey    = "view"
	accountKey = "account"
)

// The sections, as the address names them.
const (
	currencies = "currencies"
	calendar   = "calendar"
	fields     = "fields"
	appearance = "appearance"
	alerts     = "alerts"
	service    = "ai"
	files      = "data"
	cloud      = "cloud"
	vault      = "vault"
	workspaces = "workspaces"
	erase      = "erase"
	later      = "later" // those that are not there yet
)

// Device is what the browser knows outside the household area: whether this version can start
// without a network, and when a copy from before the switch to this version was kept.
type Device struct {
	// Offline reports whether this version can start without a network right now.
	Offline rx.Getter[string]
	// CheckOffline re-reads Offline from the browser when Settings opens or comes back into view.
	CheckOffline func(context.Context)
	// Before is when the untouched copy from before the switch to this version was kept, or zero.
	Before rx.Getter[time.Time]
}

// page is the page while it is open.
type page struct {
	area   settings.API
	device Device
	rc     *router.Context
	run    *design.Command
	app    *design.Runtime
	phone  rx.Getter[bool]
	// undeleted says why the copy on the server is still there, until the next command. It belongs to the
	// page, because sync is off while the server is asked, and its section is drawn anew after that.
	undeleted *rx.Signal[string]
}

// Page returns the page on the settings area.
func Page(area settings.API) router.PageFunc { return PageWith(area, Device{}) }

// PageWith returns the page on the settings area with live browser status.
func PageWith(area settings.API, dev Device) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, device: dev, rc: rc, run: design.NewCommand(ctx), app: design.Use(ctx), phone: observers.MatchMedia(ctx, ds.BelowMD), undeleted: rx.New("")}
		// The sections do not wait for this: people come here when something is broken.
		data := design.Read(ctx, area.Page)
		missing := design.Read(ctx, p.missing)
		return design.Page(ctx, design.PageOpts{
			Title: kit.Msg("web.settings.title"),
			Opening: func(t *rx.Track) *design.Opening {
				now, ok := data.Get(t)
				if !ok {
					// When it cannot be read, no answer will come, and the reason would stand below a hole.
					return &design.Opening{Pending: data.Err(t) == nil}
				}
				out := &design.Opening{Answer: p.answer(ctx, now)}
				if gone, asked := missing.Get(t); asked {
					out.Attention = attention(now, gone, rc.Query(t, viewKey))
				}
				return out
			},
			Topics: &design.TopicsOpts{
				Label: kit.Msg("web.settings.title"), Groups: p.topics(ctx, data, missing),
				// A saved sign-in finds its section by itself.
				At: func(t *rx.Track) string {
					if rc.Query(t, accountKey) != "" {
						return vault
					}
					return ""
				},
			},
		})
	}
}

// topics are the sections in the order of the index. Those that are not there yet stand together in one
// entry at its end.
func (p *page) topics(ctx context.Context, data *design.Data[settings.Page], missing *design.Data[absent]) []design.TopicGroup {
	topic := func(id, whom string, body func(context.Context) h.Node) design.Topic {
		return design.Topic{
			ID: id, Title: title(id), For: kit.Msg("web.settings.for." + whom), Body: body,
			Summary: func(t *rx.Track) string {
				if now, ok := data.Get(t); ok {
					return summary(ctx, id, now)
				}
				return ""
			},
			Tone: func(t *rx.Track) design.Tone { now, _ := data.Get(t); return toneOf(id, now) },
		}
	}
	perhaps := func(id, whom string, body func(context.Context) h.Node) design.Topic {
		out := topic(id, whom, orNotYet(id, missing, body))
		out.Unlisted = func(t *rx.Track) bool { gone, asked := missing.Get(t); return !asked || gone[id] }
		return out
	}
	return []design.TopicGroup{
		{Title: kit.Msg("web.settings.group.count"), Topics: []design.Topic{
			topic(currencies, "all", p.currencies), topic(calendar, "all", p.calendar), topic(fields, "all", p.fields),
		}},
		{Title: kit.Msg("web.settings.group.you"), Topics: []design.Topic{
			topic(appearance, "all", func(ctx context.Context) h.Node { return p.lookTopic(ctx, missing) }), topic(alerts, "all", p.alerts), perhaps(service, "device", p.service),
		}},
		{Title: kit.Msg("web.settings.group.data"), Topics: []design.Topic{
			perhaps(files, "device", p.files), perhaps(cloud, "cloud", p.cloud), perhaps(vault, "device", p.vault),
			perhaps(workspaces, "device", p.workspaces), perhaps(erase, "device", p.erase),
		}},
		{Topics: []design.Topic{{
			ID: later, Title: title(later), Body: func(ctx context.Context) h.Node { return allNotYet(ctx, missing) },
			Unlisted: func(t *rx.Track) bool { gone, _ := missing.Get(t); return len(gone.sections()) == 0 },
		}}},
	}
}

// section is what stands over the parts of a topic.
type section struct {
	viewOnly rx.Getter[bool]
	opening  rx.Getter[*design.Opening]
	// main is shown while mainWhen is true, or always without it.
	main     *widgets.Action
	mainWhen rx.Getter[bool]
}

// draw puts body below it.
func (s section) draw(ctx context.Context, body h.Node) h.Node {
	var parts []h.Item
	if s.viewOnly != nil {
		parts = append(parts, h.If(s.viewOnly, func(ctx context.Context) h.Node { return h.P(ds.Prose, design.WhyViewOnly(ctx).Node(ctx)) }))
	}
	parts = append(parts, design.TopicLead(ctx, s.opening, s.main, s.mainWhen))
	return h.Fragment(append(parts, body)...)
}

func title(id string) kit.Text { return kit.Msg("web.settings." + id + ".title") }

// at is the address of a section, with one of its drawers open.
func at(view, open string) string {
	if open == "" {
		return "/settings?" + viewKey + "=" + view
	}
	return "/settings?" + viewKey + "=" + view + "&" + design.OpenKey + "=" + open
}
