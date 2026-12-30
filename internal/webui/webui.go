// SPDX-License-Identifier: MIT

// Package webui is the new CashFlux interface, built with GoWebFrameWerks and GoWebFrameWidgets on
// top of internal/kernel. docs/port/DESIGN_LANGUAGE.md says how its pages look and behave.
package webui

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/update"
	"github.com/monstercameron/CashFlux/internal/webui/wrong"
)

// Options are the parts of the interface that depend on how it is started.
type Options struct {
	// Translate looks up the wording of the kernel's problems and notices.
	Translate func(key string, args ...any) string
	// Specimen adds /specimen, a page for looking at the shared parts, and shows pages whose area is
	// not in the kernel yet on made-up records. For development only.
	Specimen bool
	// HashMode uses hash-based routing (#/accounts) instead of History API paths. Enable when hosted
	// under a subpath such as GitHub Pages (/CashFlux/) so routes do not collide with the prefix.
	HashMode bool
	// Saving shows when the household is not saved. Nil means that this window saves nothing.
	Saving *saving.Options
	// Gate asks for the passcode in place of every page. Nil means that there is no lock.
	Gate *gate.Options
	// Update keeps a release on the device and brings new versions. Nil means that nobody looks for one.
	Update *update.Updates
	// Before reports when the untouched copy from before the switch to this version was kept, or zero.
	Before rx.Getter[time.Time]
	// Drawn is called once the first page is there.
	Drawn func()
	// Copies keeps the household before an old debt is settled. Without it none can be.
	Copies accounts.Copies
	// Unsynced says whether other devices can have sent something that is not here yet. Nil means no sync.
	Unsynced func() bool
	// Visit runs a command that records a visit, one window at a time. When nil, pages do not record
	// visits on mount.
	Visit func(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error)
	// Helper runs a background suggestion job that may ask an external service, one window at a time.
	// When nil, pages do not start it on mount.
	Helper func(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error)
	// Shared reads and removes files kept on the device by the web share target handler. Nil disables share intake.
	Shared documents.SharedStore
	// made is for tests, which wait until what a window loads is there and drawn.
	made func(ctx context.Context)
	// texts is for tests, which open the app many hundred times: it gives them the texts that were built
	// first. Nil builds them, as it has to be in a browser, where languages are added to them later.
	texts func(build func() *i18n.Bundle) *i18n.Bundle
}

// words are the texts of the app: those of the given pages and parts, in every language that is there from the start.
func (o Options) words(copy []i18n.Catalog) *i18n.Bundle {
	build := func() *i18n.Bundle {
		texts := design.Bundle(copy...)
		initLanguages(texts)
		return texts
	}
	if o.texts != nil {
		return o.texts(build)
	}
	return build()
}

// frames returns what stands around every page, and the page for an address that does not exist.
func frames(host *apphost.Host, o Options, areas shell.Areas) (router.LayoutFunc, router.PageFunc) {
	frame := shell.Frame(areas)
	missing := shell.Missing(areas)
	around := func(inside router.LayoutFunc) {
		frame = inside
		missing = func(ctx context.Context, rc *router.Context) h.Node { return inside(ctx, rc, shell.Lost(ctx, rc)) }
	}
	if host.Settings != nil {
		around(wrong.Frame(host.Settings.Unusable, frame))
	}
	if o.Update != nil {
		around(update.Frame(o.Update, frame))
	}
	if o.Saving != nil {
		around(saving.Frame(*o.Saving, frame))
	}
	if o.Gate != nil {
		frame, missing = gate.Frame(*o.Gate, frame), gate.Page(*o.Gate, missing)
	}
	return frame, missing
}

// New returns the app on a host. commits must be one of the host's observers.
func New(host *apphost.Host, commits *design.Commits, o Options) *app.App {
	var dev settings.Device
	dev.Before = o.Before
	if o.Update != nil {
		dev.Offline = func(t *rx.Track) string { return string(o.Update.StoredNow(t)) }
		dev.CheckOffline = o.Update.RefreshStored
	}
	pages := pages(host, accounts.Device{Copies: o.Copies, Unsynced: o.Unsynced}, dev, o.Specimen, o.Saving != nil)
	if o.Shared != nil {
		for i := range pages {
			if pages[i].id == "documents" {
				pages[i].page = on(host.Documents, documentsExample, documents.WithShared(o.Shared), o.Specimen)
			}
		}
	}
	if o.Specimen {
		pages = addSpecimen(pages)
	}
	muxOpts := []router.MuxOption{router.WithA11yFocus()}
	if o.HashMode {
		muxOpts = append(muxOpts, router.WithHashMode())
	}
	mux := router.New(muxOpts...)
	copy := []i18n.Catalog{shell.Copy, saving.Copy, gate.Copy, update.Copy, wrong.Copy}
	var bundle *i18n.Bundle
	areas := shell.Areas{Household: host.Household, Pages: host.Pages, Settings: host.Settings, Menu: host.Menu, Notifications: host.Notifications, Search: host.Search, LoadLanguage: languageLoader(&bundle)}
	if o.Gate != nil {
		areas.Gate = o.Gate.Gate
	}
	frame, missing := frames(host, o, areas)
	for i := range pages {
		if pages[i].page == nil {
			pages[i].page = shell.Soon(kit.Msg("web.nav." + pages[i].id))
		}
		copy = append(copy, pages[i].copy)
	}
	mountPages(mux, frame, pages)
	// Fallback when no route matches; /{rest...} handles unknown paths inside the kept frame.
	mux.NotFound(missing)
	var translate func(string, ...any) string
	bundle, translate = o.words(copy), Translated(o.Translate)
	drawn := o.Drawn
	if drawn == nil {
		drawn = func() {}
	}
	return app.New(mux,
		app.WithOnMount(func(context.Context) { drawn() }),
		app.WithGlobalCSS(design.GlobalCSS(design.Theme())...),
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: append([]string{language.English}, language.Tags()...), Bundle: bundle}),
		app.WithSetup(func(ctx context.Context) context.Context {
			ctx = design.Provide(shell.WithMotion(ctx), &design.Runtime{
				Kernel:     host.Kernel,
				Commits:    commits.Version(),
				Alerts:     commits.Alerts(),
				Days:       commits.Days(),
				Problem:    func(err error) string { return kernelcopy.Problem(err, translate, saidDays) },
				Notices:    func(notices []kernel.Notice) string { return kernelcopy.Notices(notices, translate, saidDays) },
				CannotSave: o.Saving.CannotSave(),
				Visit:      o.Visit,
				Helper:     o.Helper,
			})
			if o.made != nil {
				o.made(ctx)
			}
			return ctx
		}),
	)
}
