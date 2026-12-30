// SPDX-License-Identifier: MIT

package settings

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// recovery shows the new recovery code until somebody has saved it. done is what comes after that. The code is on the
// screen and nowhere else, unless the person copies it or saves it as a file.
func (p *page) recovery(ctx context.Context, signedIn bool, done func()) h.Node {
	return design.Load(ctx, design.LoadOpts[settings.RecoveryCode]{
		Data: design.Read(ctx, p.area.RecoveryCode), Lines: 6,
		Empty:     func(code settings.RecoveryCode) bool { return code == settings.RecoveryCode{} },
		EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.settings.sync.recovery.none"), Text: kit.Msg("web.settings.sync.recovery.none.text"), HeadingLevel: 3},
		View: func(ctx context.Context, now rx.Getter[settings.RecoveryCode]) h.Node {
			return h.Key(now, func(ctx context.Context, code settings.RecoveryCode) h.Node {
				if code.Code == "" {
					return p.lostCode(ctx, code, done)
				}
				return p.newCode(ctx, code, signedIn, done)
			})
		},
	})
}

// codeFirst shows a new recovery code before anything else of a drawer.
func (p *page) codeFirst(now rx.Getter[settings.SyncStatus], done func(), rest func(context.Context) h.Node) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return now(t).NewCode }, func(ctx context.Context) h.Node {
		return p.recovery(ctx, now(rx.Untracked()).Account != "", done)
	}, rest)
}

type savedDraft struct{ Saved bool }

func (p *page) newCode(ctx context.Context, code settings.RecoveryCode, signedIn bool, done func()) h.Node {
	account, server := design.Named("account", code.Account), i18n.Str("server", code.Server)
	paragraph := func(key string, args ...i18n.Arg) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg(key, args...).Node(ctx)) }
	}
	parts := []func(context.Context) h.Node{
		paragraph("web.settings.sync.recovery.what", account, server),
		func(ctx context.Context) h.Node {
			return widgets.CopyField(ctx, widgets.CopyFieldOpts{
				Common: kit.Common{ID: "recovery-code"}, Value: code.Code, NoSigil: true, Wrap: true, Width: widgets.CopyWidthFull,
				Label: kit.Msg("web.settings.sync.recovery"), CopyLabel: kit.Msg("web.settings.sync.recovery.copy"),
				CopiedLabel: kit.Msg("web.settings.sync.recovery.copied"), Note: kit.Msg("web.settings.sync.recovery.copied.text"),
				FailureNote: kit.Msg("web.settings.sync.recovery.copy.failed"),
			})
		},
		paragraph("web.settings.sync.recovery.once"),
		paragraph("web.settings.sync.recovery.passcode"),
	}
	if !signedIn {
		parts = append(parts, paragraph("web.settings.sync.recovery.signedOut"))
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: append(parts, func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[savedDraft]{
			// Whoever leaves is asked, because the code is gone once the app is closed.
			Brought: true, SaveLabel: kit.Msg("web.settings.sync.recovery.done"), Close: done, GiveUp: p.close,
			GiveUpLabel: kit.Msg("web.settings.sync.recovery.later"),
			Links:       []widgets.Action{{ID: "save-code", Label: kit.Msg("web.settings.sync.recovery.file"), OnClick: p.saveFile(func(context.Context) (settings.File, error) { return codeFile(ctx, code), nil })}},
			Save: onDevice(p, kit.Text{}, func(ctx context.Context, d savedDraft) error {
				return p.area.RecoverySaved(ctx, code, d.Saved)
			}),
			Fields: func(model *validate.TypedForm[savedDraft]) []widgets.FormField[savedDraft] {
				return []widgets.FormField[savedDraft]{design.SwitchInput(model,
					widgets.Field{Name: "saved", Label: kit.Msg("web.settings.sync.recovery.saved"), Help: kit.Msg("web.settings.sync.recovery.saved.help")},
					func(d savedDraft) bool { return d.Saved }, func(d *savedDraft, v bool) { d.Saved = v })}
			},
		})
	})})
}

// codeFile is the code as a text that somebody still understands in a few years.
func codeFile(ctx context.Context, code settings.RecoveryCode) settings.File {
	text := i18n.T(ctx, "web.settings.sync.recovery.file.text", design.Named("account", code.Account), i18n.Str("server", code.Server), i18n.Str("code", code.Code))
	return settings.File{Name: i18n.T(ctx, "web.settings.sync.recovery.file.name") + ".txt", Type: "text/plain;charset=utf-8", Data: []byte(text)}
}

// lostCode says that there is a code that nobody has seen, and how to get another one.
func (p *page) lostCode(ctx context.Context, code settings.RecoveryCode, done func()) h.Node {
	return design.Record(ctx, design.RecordOpts{
		Answer: always([]design.Sentence{
			design.Say("web.settings.sync.recovery.lost", design.Word("account", code.Account)), design.Say("web.settings.sync.recovery.lost.do"),
		}),
		Main: &widgets.Action{ID: "lost-code", Label: kit.Msg("web.settings.sync.recovery.lost.ok"), Busy: p.run.IsBusy, OnClick: func() {
			p.act(kit.Text{}, func(ctx context.Context) error { return p.area.RecoverySaved(ctx, code, false) }, done)
		}},
	})
}
