// SPDX-License-Identifier: MIT

// Package saving says when a household is not saved or cannot be opened, on every page, and what the
// person can do. While all is well it shows nothing. What happens is up to settings.Saving.
package saving

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/head"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var (
	aloneStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; place-items: center; min-height: 100dvh; padding: var(--fw-space-lg) var(--fw-space-md); background: var(--fw-bg); color: var(--fw-fg); font-family: var(--fw-font-body); line-height: var(--fw-leading-normal)"))
	}}
	aboveStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("container-type: inline-size; margin-block-end: var(--fw-space-lg)"))
	}}
	columnStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("container-type: inline-size; display: flex; flex-direction: column; gap: var(--fw-space-lg); width: min(100%, 40rem)"))
	}}
	titleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-family: var(--fw-font-display); font-size: var(--fw-text-xl); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight)"))
	}}
)

// Options are what Frame needs.
type Options struct {
	Saving settings.Saving
	// Status is how it is going at the moment.
	Status rx.Getter[settings.SavingStatus]
	// Reload loads the page again. Without it the message only says to do so.
	Reload func()
	// Lasting offers once to ask the browser to keep the household. Nil means that this is never offered.
	Lasting *Lasting
	// NewCode says that there is a recovery code of the account that nobody has saved yet. It can come late, when the
	// person is on any page.
	NewCode rx.Getter[bool]
	// Switched shows once on the first start after switching from the earlier CashFlux.
	Switched *Switched
}

// CannotSave reports whether the window cannot save at the moment, for the messages after a change. It is
// nil for an app that saves nothing by itself.
func (o *Options) CannotSave() rx.Getter[bool] {
	if o == nil || o.Status == nil {
		return nil
	}
	return func(t *rx.Track) bool { return o.Status(t).State != settings.SavingQuiet }
}

// Switched is the one-time notice shown on the first start after switching from the earlier CashFlux.
type Switched struct {
	Offer rx.Getter[bool]
	// Kept reports whether the untouched copy from before the switch is already on this device.
	Kept rx.Getter[bool]
	// Done notes that the person dismissed the notice.
	Done func(ctx context.Context) error
}

// Lasting is the offer to ask the browser to keep the household when the device runs low on space.
type Lasting struct {
	// Offer says when. A good moment is when the person's first change is saved: then there is something
	// to keep. It is shown from the next page on, so that nothing moves under the person's hands.
	Offer rx.Getter[bool]
	// Ask asks the browser, and Later notes that the person does not want that. Both end the offer.
	Ask   func(ctx context.Context) (settings.Permission, error)
	Later func(ctx context.Context) error
}

// Frame returns frame with the message above every page. While the household cannot be opened, the
// message is there in place of the whole frame: the pages would show an empty household, and what
// somebody entered in it, also by a shortcut or the Add button, would go when the real one opens.
func Frame(o Options, frame router.LayoutFunc) router.LayoutFunc {
	offered, at := rx.New(false), ""
	return func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
		if o.Lasting != nil {
			// The offer falls due with the first change, in the middle of somebody's work, and pushed the page
			// down by a third of a phone. It waits for the next page, which begins with it.
			rx.WatchSync(ctx, func(t *rx.Track) {
				if path := rc.Location(t).Path; path != at {
					offered.Set(at != "" && o.Lasting.Offer(rx.Untracked()))
					at = path
				}
			})
		}
		s := &saving{Options: o, ctx: ctx, busy: rx.New(""), asking: rx.New(false)}
		unopened := func(t *rx.Track) bool { return o.Status(t).State == settings.SavingUnopened }
		message := h.Key(func(t *rx.Track) shown { return show(o.Status(t)) }, func(ctx context.Context, now shown) h.Node {
			switch now.state {
			case settings.SavingFails:
				return above(s.failing(ctx))
			case settings.SavingStopped:
				if now.trouble == settings.TroubleGone {
					return above(s.gone(ctx))
				}
				if now.trouble != "" {
					return above(s.over(ctx, now.trouble))
				}
				return above(s.stopped(ctx))
			}
			return h.Fragment()
		})
		return h.Fragment(
			h.If(unopened, s.alone),
			h.If(func(t *rx.Track) bool { return !unopened(t) }, func(ctx context.Context) h.Node {
				return frame(ctx, rc, h.Fragment(message, s.newCode(), s.switched(), s.lasting(offered.Get), outlet))
			}),
		)
	}
}

// newCode leads to the recovery code, which is gone once the app is closed.
func (s *saving) newCode() h.Node {
	if s.NewCode == nil {
		return h.Fragment()
	}
	return h.If(s.NewCode, func(ctx context.Context) h.Node {
		return above(design.Notice(ctx, widgets.AlertOpts{
			Common: kit.Common{ID: "new-code"}, Tone: widgets.ToneWarning, Title: kit.Msg("web.saving.code"), Text: kit.Msg("web.saving.code.text"),
			Actions: []widgets.Action{{ID: "show-code", Label: kit.Msg("web.saving.code.show"), Href: "/settings?view=cloud&open=recovery", Variant: kit.Primary}},
		}))
	})
}

// switched is shown once after switching from the earlier CashFlux, while nothing more urgent is shown.
func (s *saving) switched() h.Node {
	if s.Switched == nil {
		return h.Fragment()
	}
	due := func(t *rx.Track) bool { return s.Switched.Offer(t) && s.Status(t).State == settings.SavingQuiet }
	return h.If(due, func(ctx context.Context) h.Node {
		tongue := design.Tongue(ctx)
		text := kit.Fn(func(t *rx.Track) string {
			tongue(t)
			if s.Switched.Kept != nil && s.Switched.Kept(t) {
				return i18n.T(ctx, "web.saving.switched.text")
			}
			return i18n.T(ctx, "web.saving.switched.pending")
		})
		return above(design.Notice(ctx, widgets.AlertOpts{
			Common: kit.Common{ID: "switched"}, Tone: widgets.ToneInfo, Title: kit.Msg("web.saving.switched"), Text: text,
			Actions: []widgets.Action{
				s.action("switched-ok", "web.saving.switched.ok", kit.Primary, func(ctx context.Context) {
					if err := s.Switched.Done(ctx); err != nil {
						say(ctx, widgets.ToneDanger, kit.Msg("web.saving.switched.failed"))
					}
				}),
			},
		}))
	})
}

// lasting is shown while there is nothing more urgent to say. offered says that it was due when this page was opened.
func (s *saving) lasting(offered rx.Getter[bool]) h.Node {
	if s.Lasting == nil {
		return h.Fragment()
	}
	due := func(t *rx.Track) bool {
		if s.Switched != nil && s.Switched.Offer(t) {
			return false
		}
		return offered(t) && s.Lasting.Offer(t) && s.Status(t).State == settings.SavingQuiet
	}
	return h.If(due, func(ctx context.Context) h.Node {
		return above(design.Notice(ctx, widgets.AlertOpts{
			Common: kit.Common{ID: "lasting"}, Tone: widgets.ToneInfo, Title: kit.Msg("web.saving.lasting"), Text: kit.Msg("web.saving.lasting.text"),
			Actions: []widgets.Action{
				s.action("ask", "web.saving.lasting.ask", kit.Outline, s.askLasting),
				s.action("later", "web.saving.lasting.later", kit.Ghost, func(ctx context.Context) {
					if err := s.Lasting.Later(ctx); err != nil {
						say(ctx, widgets.ToneDanger, kit.Msg("web.saving.lasting.failed"))
					}
				}),
			},
		}))
	})
}

// above keeps a message away from the page under it.
func above(message h.Node) h.Node { return h.Div(aboveStyle.Sheet(), message) }

func (s *saving) askLasting(ctx context.Context) {
	got, err := s.Lasting.Ask(ctx)
	switch {
	case err != nil:
		say(ctx, widgets.ToneDanger, kit.Msg("web.saving.lasting.failed"))
	case got == settings.PermissionOn:
		say(ctx, widgets.ToneSuccess, kit.Msg("web.saving.lasting.yes"))
	default:
		say(ctx, widgets.ToneWarning, kit.Msg("web.saving.lasting.no"))
	}
}

// alone is the whole window while the household cannot be opened.
func (s *saving) alone(ctx context.Context) h.Node {
	i18n.SyncDocumentLang(ctx)
	mode := widgets.NewModeToggle(ctx, widgets.ModeToggleOpts{Common: kit.Common{ID: "colour-mode", Size: kit.SizeSm}, StorageKey: "cashflux.mode"})
	title := kit.Msg("web.saving.alone")
	return h.Div(aloneStyle.Sheet(), h.BindHTMLAttr("data-theme", mode.Mode()), head.BindTitle(title.Getter(ctx)),
		h.Main(columnStyle.Sheet(),
			h.H1(titleStyle.Sheet(), title.Node(ctx)),
			h.Key(func(t *rx.Track) shown { return show(s.Status(t)) }, func(ctx context.Context, now shown) h.Node {
				if now.state != settings.SavingUnopened {
					return h.Fragment() // the frame is about to come
				}
				return h.Fragment(s.unopened(ctx, now.trouble), s.held(ctx, now.holds))
			}),
		),
		design.Messages(ctx),
	)
}

// held says that this window has changes that are nowhere else, so that the household is not opened over
// them. The app can make some by itself.
func (s *saving) held(ctx context.Context, holds bool) h.Node {
	if !holds {
		return h.Fragment()
	}
	return design.Notice(ctx, widgets.AlertOpts{
		Common: kit.Common{ID: "held"}, Tone: widgets.ToneWarning, Title: kit.Msg("web.saving.held"),
		Text:    kit.Fn(func(t *rx.Track) string { return s.changes(ctx, t, "web.saving.held.text") }),
		Actions: []widgets.Action{s.action("copy", "web.saving.stopped.copy", kit.Secondary, s.copy)},
	})
}

// shown is what a message is about. While it stays the same, only its text changes.
type shown struct {
	state   settings.SavingState
	trouble settings.Trouble // unless it fails for now, because it decides what can be done
	holds   bool             // whether an unopened window has changes that no copy has
}

func show(status settings.SavingStatus) shown {
	if status.State == settings.SavingFails {
		return shown{state: status.State}
	}
	return shown{status.State, status.Trouble, status.State == settings.SavingUnopened && status.Unsaved > 0 && !status.Copied}
}

type saving struct {
	Options
	ctx    context.Context    // of the frame
	busy   *rx.Signal[string] // the action that runs
	asking *rx.Signal[bool]   // whether the dialog is open
}

func (s *saving) failing(ctx context.Context) h.Node {
	text := kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, failure(s.Status(t).Trouble)) })
	return design.Notice(ctx, widgets.AlertOpts{
		Common: kit.Common{ID: "saving"}, Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.saving.failing"), Text: text,
		Actions: []widgets.Action{
			s.action("try", "web.saving.try", kit.Primary, s.try),
			s.action("copy", "web.saving.copy", kit.Secondary, s.copy),
		},
	})
}

func failure(trouble settings.Trouble) string {
	switch trouble {
	case settings.TroubleNoRoom:
		return "web.saving.failing.room"
	case settings.TroubleRefused:
		return "web.saving.failing.refused"
	case settings.TroubleLocked:
		return "web.saving.failing.locked"
	case settings.TroubleUnread:
		return "web.saving.failing.unread"
	case settings.TroublePending:
		return "web.saving.failing.pending"
	}
	return "web.saving.failing.unsaved"
}

func (s *saving) stopped(ctx context.Context) h.Node {
	copied := func(t *rx.Track) bool { return s.Status(t).Copied }
	open := s.action("open", "web.saving.stopped.open", kit.Secondary, s.openSaved(false))
	ready := open.OnClick
	open.OnClick = func() {
		if copied(rx.Untracked()) {
			ready()
			return
		}
		s.asking.Set(true)
	}
	return h.Fragment(
		design.Notice(ctx, widgets.AlertOpts{
			Common: kit.Common{ID: "saving"}, Tone: widgets.ToneWarning, Live: true, Title: kit.Msg("web.saving.stopped"),
			Text: kit.Fn(func(t *rx.Track) string {
				if copied(t) {
					return i18n.T(ctx, "web.saving.stopped.copied")
				}
				return s.changes(ctx, t, "web.saving.stopped.text")
			}),
			Actions: []widgets.Action{s.action("copy", "web.saving.stopped.copy", kit.Primary, s.copy), open},
		}),
		widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
			Open: s.asking, Title: kit.Msg("web.saving.give"), InitialFocusActionID: "keep",
			Text: kit.Fn(func(t *rx.Track) string { return s.changes(ctx, t, "web.saving.give.text") }),
			Actions: design.WithSigns(ctx, []widgets.Action{
				{ID: "keep", Label: kit.Msg("web.saving.give.keep"), Variant: kit.Ghost},
				{ID: "give-up", Label: kit.Msg("web.saving.give.up"), Variant: kit.Danger, OnClick: func() { s.do("open", s.openSaved(true)) }},
			}),
		}}),
	)
}

// gone says that what was saved on this device vanished while this window was open, without this
// window knowing that somebody erased it. Nothing is written by itself.
func (s *saving) gone(ctx context.Context) h.Node {
	return design.Notice(ctx, widgets.AlertOpts{
		Common: kit.Common{ID: "saving"}, Tone: widgets.ToneWarning, Live: true, Title: kit.Msg("web.saving.gone"),
		Text: kit.Fn(func(t *rx.Track) string {
			if s.Status(t).Copied {
				return i18n.T(ctx, "web.saving.gone.copied")
			}
			return i18n.T(ctx, "web.saving.gone.text")
		}),
		Actions: []widgets.Action{
			s.action("save-again", "web.saving.gone.save", kit.Primary, s.saveAgain),
			s.action("copy", "web.saving.stopped.copy", kit.Secondary, s.copy),
		},
	})
}

// over says that this version cannot save the household any more, since something has changed while the
// window was open.
func (s *saving) over(ctx context.Context, trouble settings.Trouble) h.Node {
	about, actions := never(trouble), s.reload(trouble)
	return design.Notice(ctx, widgets.AlertOpts{
		Common: kit.Common{ID: "saving"}, Tone: widgets.ToneWarning, Live: true, Title: kit.Msg(about),
		Text: kit.Fn(func(t *rx.Track) string {
			if now := s.Status(t); now.Unsaved == 0 || now.Copied {
				return i18n.T(ctx, about+".text")
			}
			return s.changes(ctx, t, about+".unsaved")
		}),
		Actions: append(actions, s.action("copy", "web.saving.stopped.copy", kit.Secondary, s.copy)),
	})
}

// never returns the wording for a household that this version cannot save.
func never(trouble settings.Trouble) string {
	switch trouble {
	case settings.TroubleServer:
		return "web.saving.server"
	case settings.TroubleEarlier:
		return "web.saving.earlier"
	}
	return "web.saving.newer"
}

// reload is the button that brings the newest CashFlux, where that helps and the page can be loaded again.
func (s *saving) reload(trouble settings.Trouble) []widgets.Action {
	if s.Reload == nil || trouble != settings.TroubleNewer {
		return nil
	}
	return []widgets.Action{{ID: "reload", Label: kit.Msg("web.saving.reload"), Variant: kit.Primary, OnClick: s.Reload}}
}

func (s *saving) changes(ctx context.Context, t *rx.Track, key string) string {
	return design.Plural(ctx, key, s.Status(t).Unsaved)
}

func (s *saving) unopened(ctx context.Context, trouble settings.Trouble) h.Node {
	if trouble == settings.TroubleNewer || trouble == settings.TroubleServer {
		about := never(trouble)
		return design.Notice(ctx, widgets.AlertOpts{
			Common: kit.Common{ID: "saving"}, Tone: widgets.ToneWarning, Live: true, Title: kit.Msg(about),
			Text:    kit.Lit(i18n.T(ctx, about+".text") + " " + i18n.T(ctx, "web.saving.rescue.note")),
			Actions: append(s.reload(trouble), s.action("file", "web.saving.newer.file", kit.Secondary, s.rescue)),
		})
	}
	if trouble == settings.TroubleMissing {
		return s.missing(ctx)
	}
	why, actions := "web.saving.unopened.unread", []widgets.Action{s.action("try", "web.saving.try", kit.Primary, s.try)}
	hasRescue := false
	switch trouble {
	case settings.TroubleDamaged:
		why, hasRescue = "web.saving.unopened.damaged", true
		again := s.action("new", "web.saving.unopened.new", kit.Secondary, s.startOver)
		again.OnClick = func() { s.asking.Set(true) }
		actions = append(actions, s.action("file", "web.saving.unopened.file", kit.Secondary, s.rescue), again)
	case settings.TroubleUnusable, settings.TroubleOwner:
		hasRescue = true
		if why = "web.saving.unopened.unusable"; trouble == settings.TroubleOwner {
			why = "web.saving.unopened.owner"
		}
		actions = append(actions, s.action("file", "web.saving.newer.file", kit.Secondary, s.rescue))
	case settings.TroubleLocked, settings.TroublePasscode:
		why = "web.saving.unopened.locked"
	case settings.TroublePending:
		why = "web.saving.unopened.pending"
	}
	text := i18n.T(ctx, why) + " " + i18n.T(ctx, "web.saving.unopened.kept")
	if hasRescue {
		text += " " + i18n.T(ctx, "web.saving.rescue.note")
	}
	return h.Fragment(
		design.Notice(ctx, widgets.AlertOpts{
			Common: kit.Common{ID: "saving"}, Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.saving.unopened"),
			Text:    kit.Lit(text),
			Actions: actions,
		}),
		widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
			Open: s.asking, Title: kit.Msg("web.saving.new"), Text: kit.Msg("web.saving.new.text"), InitialFocusActionID: "cancel",
			Actions: design.WithSigns(ctx, []widgets.Action{
				{ID: "cancel", Label: kit.Msg("web.cancel"), Variant: kit.Ghost},
				{ID: "start", Label: kit.Msg("web.saving.new.do"), Variant: kit.Danger, OnClick: func() { s.do("new", s.startOver) }},
			}),
		}}),
	)
}

// missing asks what to do with a household in which saved changes cannot be read any more.
func (s *saving) missing(ctx context.Context) h.Node {
	return design.Notice(ctx, widgets.AlertOpts{
		Common: kit.Common{ID: "saving"}, Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.saving.missing"),
		Text: kit.Fn(func(t *rx.Track) string {
			now, says := s.Status(t), []string{i18n.T(ctx, "web.saving.missing.unknown")}
			if now.Missing > 0 {
				says[0] = design.Plural(ctx, "web.saving.missing.text", now.Missing)
			}
			if !now.Until.IsZero() {
				says = append(says, i18n.T(ctx, "web.saving.missing.until", i18n.Str("day", design.DayStored(now.Until.Local()))))
			}
			return strings.Join(append(says, i18n.T(ctx, "web.saving.missing.choose"), i18n.T(ctx, "web.saving.unopened.kept"), i18n.T(ctx, "web.saving.rescue.note")), " ")
		}),
		Actions: []widgets.Action{
			s.action("file", "web.saving.newer.file", kit.Primary, s.rescue),
			s.action("rest", "web.saving.missing.open", kit.Secondary, s.openRest),
			s.action("try", "web.saving.try", kit.Ghost, s.try),
		},
	})
}

// action is a button that shows that it works, and keeps the others from being pressed meanwhile.
func (s *saving) action(id, label string, variant kit.Variant, do func(context.Context)) widgets.Action {
	return widgets.Action{
		ID: id, Label: kit.Msg(label), Variant: variant, OnClick: func() { s.do(id, do) },
		Busy:     func(t *rx.Track) bool { return s.busy.Get(t) == id },
		Disabled: func(t *rx.Track) bool { now := s.busy.Get(t); return now != "" && now != id },
	}
}

// do runs something for as long as it takes, also when the message it belongs to goes away.
func (s *saving) do(id string, run func(context.Context)) {
	if s.busy.Peek() != "" {
		return
	}
	s.busy.Set(id)
	app.Go(s.ctx, func(ctx context.Context) {
		defer s.busy.Set("")
		run(ctx)
	})
}

func (s *saving) try(ctx context.Context) {
	if err := s.Saving.Try(ctx); err != nil {
		say(ctx, widgets.ToneDanger, kit.Msg("web.saving.try.failed"))
	}
}

func (s *saving) copy(ctx context.Context) {
	file, through, err := s.Saving.Copy(ctx)
	if err == nil {
		err = download(ctx, file)
	}
	if err != nil {
		say(ctx, widgets.ToneDanger, kit.Msg("web.saving.copy.failed"))
		return
	}
	s.Saving.Copied(through)
	if len(file.Left) > 0 {
		say(ctx, widgets.ToneWarning, kit.Msg("web.saving.copied.left", i18n.Str("files", strings.Join(file.Left, ", "))))
		return
	}
	say(ctx, widgets.ToneSuccess, kit.Msg("web.saving.copied"))
}

func (s *saving) rescue(ctx context.Context) {
	file, err := s.Saving.Rescue(ctx)
	if err == nil {
		err = download(ctx, file)
	}
	if err != nil {
		say(ctx, widgets.ToneDanger, kit.Msg("web.saving.copy.failed"))
	}
}

func (s *saving) openSaved(sure bool) func(context.Context) {
	return func(ctx context.Context) {
		if err := s.Saving.OpenSaved(ctx, sure); err != nil {
			say(ctx, widgets.ToneDanger, kit.Msg("web.saving.open.failed"))
		}
	}
}

func (s *saving) startOver(ctx context.Context) {
	if err := s.Saving.StartOver(ctx); err != nil {
		say(ctx, widgets.ToneDanger, kit.Msg("web.saving.open.failed"))
	}
}

func (s *saving) openRest(ctx context.Context) {
	if err := s.Saving.OpenRest(ctx); err != nil {
		say(ctx, widgets.ToneDanger, kit.Msg("web.saving.open.failed"))
	}
}

func (s *saving) saveAgain(ctx context.Context) {
	if err := s.Saving.SaveAgain(ctx); err != nil {
		say(ctx, widgets.ToneDanger, kit.Msg("web.saving.open.failed"))
	}
}

func download(ctx context.Context, file settings.File) error {
	return design.DownloadFile(ctx, design.PickedFile{Name: file.Name, MIME: file.Type, Data: file.Data})
}

func say(ctx context.Context, tone widgets.Tone, text kit.Text) {
	toast := widgets.Toast{ID: "saving", Tone: tone, Text: text}
	if tone != widgets.ToneSuccess {
		toast.Duration = -1
	}
	design.Use(ctx).Toasts.Show(toast)
}
