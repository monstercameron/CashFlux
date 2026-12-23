// SPDX-License-Identifier: MIT

// Package webui is the new CashFlux interface, built with GoWebFrameWerks and GoWebFrameWidgets on
// top of internal/kernel. docs/port/DESIGN_LANGUAGE.md says how its pages look and behave.
package webui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/pages/specimen"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/update"
)

// Options are the parts of the interface that depend on how it is started.
type Options struct {
	// Translate looks up the wording of the kernel's problems and notices.
	Translate func(key string, args ...any) string
	// Specimen adds /specimen, a page for looking at the shared parts, and shows pages whose area is
	// not in the kernel yet on made-up records. For development only.
	Specimen bool
	// Saving shows when the household is not saved. Nil means that this window saves nothing.
	Saving *saving.Options
	// Gate asks for the passcode in place of every page. Nil means that there is no lock.
	Gate *gate.Options
	// Update keeps a release on the device and brings new versions. Nil means that nobody looks for one.
	Update *update.Updates
	// Drawn is called once the first page is there.
	Drawn func()
}

// New returns the app on a host. commits must be one of the host's observers.
func New(host *apphost.Host, commits *design.Commits, o Options) *app.App {
	pages := pages(host, o.Specimen)
	if o.Specimen {
		pages = append(pages, page{id: "specimen", path: "/specimen", page: specimen.Page, copy: specimen.Copy})
	}
	mux := router.New(router.WithA11yFocus())
	copy := []i18n.Catalog{shell.Copy, saving.Copy, gate.Copy, update.Copy}
	areas := shell.Areas{Household: host.Household, Pages: host.Pages, Settings: host.Settings}
	if o.Gate != nil {
		areas.Gate = o.Gate.Gate
	}
	frame := shell.Frame(areas)
	missing := shell.Missing(areas)
	if o.Update != nil {
		inside := update.Frame(o.Update, frame)
		frame = inside
		missing = func(ctx context.Context, rc *router.Context) h.Node { return inside(ctx, rc, shell.Lost(ctx, rc)) }
	}
	if o.Saving != nil {
		inside := saving.Frame(*o.Saving, frame)
		frame = inside
		missing = func(ctx context.Context, rc *router.Context) h.Node { return inside(ctx, rc, shell.Lost(ctx, rc)) }
	}
	if o.Gate != nil {
		frame, missing = gate.Frame(*o.Gate, frame), gate.Page(*o.Gate, missing)
	}
	mux.Layout(frame, func(mux *router.Mux) {
		for _, p := range pages {
			page := p.page
			if page == nil {
				page = shell.Soon(kit.Msg("web.nav." + p.id))
			}
			if p.path == "/" {
				mux.HandleIndex(page)
			} else {
				mux.Handle(p.path, page)
			}
			copy = append(copy, p.copy)
		}
		for _, others := range []map[string]string{moved, spoken} {
			for other, target := range others {
				mux.Handle(other, shell.Lost, forward(target))
			}
		}
	})
	// It is not one of the pages, so the layout does not reach it.
	mux.NotFound(missing)
	drawn := o.Drawn
	if drawn == nil {
		drawn = func() {}
	}
	return app.New(mux,
		app.WithOnMount(func(context.Context) { drawn() }),
		app.WithGlobalCSS(design.GlobalCSS(design.Theme())...),
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(copy...)}),
		app.WithSetup(func(ctx context.Context) context.Context {
			return design.Provide(shell.WithMotion(ctx), &design.Runtime{
				Kernel:  host.Kernel,
				Commits: commits.Version(),
				Problem: func(err error) string { return kernelcopy.Problem(err, o.Translate) },
				Notices: func(notices []kernel.Notice) string { return kernelcopy.Notices(notices, o.Translate) },
			})
		}),
	)
}
