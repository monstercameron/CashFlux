// SPDX-License-Identifier: MIT

// Package gate is the screen that asks for the passcode. While it is there, nothing of the household is
// on the page, not even the names in the menu.
package gate

import (
	"context"
	"errors"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var (
	screenStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; place-items: center; min-height: 100dvh; padding: var(--fw-space-lg) var(--fw-space-md); background: var(--fw-bg); color: var(--fw-fg); font-family: var(--fw-font-body); line-height: var(--fw-leading-normal)"))
	}}
	columnStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; gap: var(--fw-space-lg); width: min(100%, 22rem)"))
	}}
	titleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-family: var(--fw-font-display); font-size: var(--fw-text-xl); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight)"))
	}}
)

// Options are what Frame needs.
type Options struct {
	Gate settings.Gate
	// Locked is whether the passcode is asked for now.
	Locked rx.Getter[bool]
	// Unsaved is whether locking left unsaved changes in this window. Nil means none.
	Unsaved rx.Getter[bool]
	// Left is how long it takes until CashFlux locks when nobody does anything, and false when it does not
	// lock by itself. Nil means that nobody is told before.
	Left func() (time.Duration, bool)
	// Stay notes that somebody is there.
	Stay func(context.Context) error
	// CanDeviceUnlock reports whether the device's own lock (such as a fingerprint or face) can open
	// CashFlux now. Nil means it cannot.
	CanDeviceUnlock func(context.Context) bool
	// DeviceUnlock opens CashFlux with the device's own lock. Nil means it cannot.
	DeviceUnlock func(context.Context) error
}

// Frame returns frame, and the screen in its place while CashFlux is locked.
func Frame(o Options, frame router.LayoutFunc) router.LayoutFunc {
	return func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
		return Page(o, func(ctx context.Context, rc *router.Context) h.Node { return frame(ctx, rc, outlet) })(ctx, rc)
	}
}

// Page is Frame for a page that has no layout around it.
func Page(o Options, page router.PageFunc) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		return h.Fragment(
			h.If(o.Locked, func(ctx context.Context) h.Node { return screen(ctx, o) }),
			h.If(func(t *rx.Track) bool { return !o.Locked(t) }, func(ctx context.Context) h.Node {
				tellBefore(ctx, o)
				return page(ctx, rc)
			}),
		)
	}
}

type entry struct{ Passcode string }

func screen(ctx context.Context, o Options) h.Node {
	i18n.SyncDocumentLang(ctx)
	mode := widgets.NewModeToggle(ctx, widgets.ModeToggleOpts{Common: kit.Common{ID: "colour-mode", Size: kit.SizeSm}, StorageKey: "cashflux.mode"})
	model, command, area := validate.NewTypedForm(ctx, entry{}), design.NewCommand(ctx), &h.ElRef{}
	lead := func() { rx.After(ctx, untilUnlocked, func() { area.Find("input").Focus() }) }
	lead()
	form := widgets.Form(ctx, widgets.FormOpts[entry]{
		Model: model, SubmitLabel: kit.Msg("web.gate.open"),
		Fields: []widgets.FormField[entry]{design.TextInput(model, widgets.Field{Name: "passcode", Kind: widgets.FieldPassword, Label: kit.Msg("web.gate.passcode"), Autocomplete: "current-password"},
			func(e entry) string { return e.Passcode }, func(e *entry, v string) { e.Passcode = v })},
		OnSubmit: func(saving context.Context, e entry) error {
			if e.Passcode == "" {
				lead()
				return errors.New(i18n.T(ctx, "web.gate.passcode.empty"))
			}
			err := command.Submit(saving, design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
				// The household opens to the end, also when this screen goes away before.
				return kernel.Receipt{}, o.Gate.Unlock(context.WithoutCancel(ctx), e.Passcode)
			}})
			if err != nil {
				lead()
				// Said of the field, it would stop the same passcode from being tried again after the wait.
				return errors.New(err.Error())
			}
			return nil
		},
	})
	var notice h.Node
	if o.Unsaved != nil {
		notice = h.If(o.Unsaved, func(ctx context.Context) h.Node {
			return design.Notice(ctx, widgets.AlertOpts{
				Common: kit.Common{ID: "gate-unsaved"}, Tone: widgets.ToneWarning, Live: true,
				Title: kit.Msg("web.gate.unsaved"), Text: kit.Msg("web.gate.unsaved.text"),
			})
		})
	}
	title := kit.Msg("web.gate.title")
	return h.Div(screenStyle.Sheet(), h.BindHTMLAttr("data-theme", mode.Mode()), head.BindTitle(title.Getter(ctx)),
		h.Main(columnStyle.Sheet(), h.Ref(area),
			h.H1(titleStyle.Sheet(), title.Node(ctx)),
			notice,
			form,
			deviceUnlock(ctx, o, lead),
			widgets.Accordion(ctx, widgets.AccordionOpts{Flush: true, Sections: []widgets.Section{{
				ID: "forgotten", Title: kit.Msg("web.gate.forgotten"),
				Body: func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg("web.gate.forgotten.text").Node(ctx)) },
			}}}),
		),
	)
}

// untilUnlocked is longer than a form takes to open again after it was refused.
const untilUnlocked = 50 * time.Millisecond

// Copy is the wording of the screen.
var Copy = i18n.Catalog{Messages: map[string]string{
	"web.gate.title":          "CashFlux is locked",
	"web.gate.passcode":       "Passcode",
	"web.gate.passcode.empty": "Enter your passcode.",
	"web.gate.open":           "Unlock",
	"web.gate.device":         "Unlock with this device",
	"web.gate.unsaved":        "Some changes are not saved yet",
	"web.gate.unsaved.text":   "Unlock to save them. Closing this window would lose them.",
	"web.gate.soon":           "CashFlux is about to lock",
	"web.gate.soon.text":      "What you typed here is not saved yet, and it will be gone then.",
	"web.gate.stay":           "Stay open",
	"web.gate.forgotten":      "I have forgotten the passcode",
	"web.gate.forgotten.text": "Nobody can recover it, and without it nothing on this device can be read. If you have a backup file, you can start again: clear the data of this site in your browser's settings, open CashFlux, and bring the backup back under Settings, Your data. Everything since that backup is lost.",
}}
