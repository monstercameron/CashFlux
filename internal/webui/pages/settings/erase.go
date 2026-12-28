// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sampleDrawer says what starting the sample household does.
const sampleDrawer = "sample"

func (p *page) erase(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Safety)
	return h.Fragment(
		design.Load(ctx, design.LoadOpts[settings.Safety]{Data: data, Lines: 4, View: p.fresh}),
		drawerOf(ctx, p, data, func(string) kit.Text { return kit.Msg("web.settings.sample.do") }, nil, func(ctx context.Context, now settings.Safety, id string, close func()) h.Node {
			if id == sampleDrawer {
				if !now.CanEdit {
					return viewOnlyDrawer(ctx, close)
				}
				return p.sample(ctx, now, close)
			}
			return design.Gone(ctx, close)
		}),
	)
}

// fresh sets starting over, which keeps a copy, apart from erasing, which does not.
func (p *page) fresh(ctx context.Context, now rx.Getter[settings.Safety]) h.Node {
	asked := rx.New(false)
	return h.Fragment(
		p.eraseThis(ctx, now, asked),
		h.If(func(t *rx.Track) bool { return now(t).CanEdit }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.erase.over"), Title: kit.Msg("web.settings.erase.over"), Rows: func(t *rx.Track) []design.Row {
				sample := design.Row{
					ID: sampleDrawer, Title: i18n.T(ctx, "web.settings.sample.do"), Detail: i18n.T(ctx, "web.settings.sample.text"),
					Actions: []widgets.Action{button("start-sample", "web.settings.sample.start", p.open(sampleDrawer))},
				}
				if !now(t).Sample {
					return []design.Row{sample}
				}
				return []design.Row{{ID: "own", Title: i18n.T(ctx, "web.settings.erase.own"), Detail: i18n.T(ctx, "web.settings.erase.own.text"), Href: "/setup"}, sample}
			}})
		}),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.erase.device"), Title: kit.Msg("web.settings.erase.device"), Rows: func(t *rx.Track) []design.Row {
			return []design.Row{{
				ID: "device", Title: i18n.T(ctx, "web.settings.erase.do"), Detail: message(ctx, "erase.here", now(t).Here.Workspaces, i18n.Str("inside", amounts(ctx, now(t).Here))),
				Actions: []widgets.Action{{ID: "erase-device", Label: kit.Msg("web.settings.erase.start"), Variant: kit.Danger, OnClick: func() { asked.Set(true) }}},
			}}
		}}),
	)
}

func (p *page) sample(ctx context.Context, now settings.Safety, close func()) h.Node {
	return design.Record(ctx, design.RecordOpts{
		Answer: always([]design.Sentence{design.Say("web.settings.sample.replaces", design.Figure("name", now.Household, design.Plain))}),
		Main: &widgets.Action{ID: "sample", Label: kit.Msg("web.settings.sample.do"), Busy: p.run.IsBusy, OnClick: func() {
			var kept *settings.Copy
			p.act(kit.Text{}, func(ctx context.Context) (err error) {
				kept, err = p.area.StartSample(ctx)
				return err
			}, func() {
				close()
				p.offerBack(kit.Msg("web.settings.sample.done"), kept)
			})
		}},
	})
}

// eraseThis says what goes and what stays, offers a backup, and asks for the household's name.
func (p *page) eraseThis(ctx context.Context, now rx.Getter[settings.Safety], asked *rx.Signal[bool]) h.Node {
	return design.ConfirmName(ctx, design.ConfirmNameOpts{
		Open: asked, Title: kit.Msg("web.settings.erase.do"), Button: kit.Msg("web.settings.erase.do"),
		Name: func(t *rx.Track) string { return now(t).Household },
		Text: kit.Fn(func(t *rx.Track) string {
			here := now(t).Here
			text := message(ctx, "erase.removes", here.Workspaces, i18n.Str("inside", amounts(ctx, here)))
			if now(t).Synced {
				text += " " + i18n.T(ctx, "web.settings.erase.server")
			}
			return text
		}),
		Other: &widgets.Action{ID: "backup-first", Label: kit.Msg("web.settings.erase.backup"), Variant: kit.Secondary, Href: at(files, backupDrawer)},
		Do: func() {
			p.act(kit.Text{}, func(ctx context.Context) error {
				erased, err := p.area.Erase(ctx, now(rx.Untracked()).Household)
				if err == nil && shouldSPANavigate(erased.Leave) {
					p.rc.Navigate(erased.Leave)
				}
				return err
			}, nil)
		},
	})
}

// shouldSPANavigate reports whether target is an in-app route. An absolute URL or the standalone
// erase-device.html page is already navigated to by device.Options.Leave (location.replace);
// passing it to the SPA router mangles the URL or keeps the Wasm app open.
func shouldSPANavigate(target string) bool {
	if target == "" || strings.Contains(target, "://") {
		return false
	}
	u, err := url.Parse(target)
	return err == nil && !strings.HasSuffix(u.Path, "/erase-device.html")
}
