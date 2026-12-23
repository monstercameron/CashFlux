// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The drawers of the section. A saved sign-in opens with ?account= and then has this prefix here.
const (
	lockDrawer     = "lock"
	passcodeDrawer = "passcode"
	hintDrawer     = "hint"
	unlockDrawer   = "unlock"
	accountPrefix  = "account:"
)

func (p *page) vault(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.LockStatus)
	top := section{
		opening: func(t *rx.Track) *design.Opening {
			now, ok := data.Get(t)
			switch {
			case !ok:
				return nil
			case now.On:
				return &design.Opening{Answer: []design.Sentence{design.Say("web.settings.lock.is")}}
			}
			return &design.Opening{Answer: []design.Sentence{design.Say("web.settings.lock.none"), design.Say("web.settings.lock.text")}}
		},
		main:     &widgets.Action{ID: "set-lock", Label: kit.Msg("web.settings.lock.set"), OnClick: p.open(lockDrawer)},
		mainWhen: func(t *rx.Track) bool { now, ok := data.Get(t); return ok && !now.On },
	}
	return h.Fragment(
		top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.LockStatus]{Data: data, Lines: 5, View: p.lockParts})),
		design.Drawer(ctx, design.DrawerOpts{
			Key: func(t *rx.Track) string {
				if id := p.rc.Query(t, accountKey); id != "" {
					return accountPrefix + id
				}
				return p.rc.Query(t, design.OpenKey)
			},
			Ready: data.Ready, Close: func() { p.rc.Navigate(at(vault, "")) },
			Title: func(id string) kit.Text {
				if strings.HasPrefix(id, accountPrefix) {
					return kit.Msg("web.settings.signIn")
				}
				return kit.Msg("web.settings.lock." + id + ".title")
			},
			Body: func(ctx context.Context, id string, close func()) h.Node {
				return p.lockDrawers(ctx, data.Peek(), id, close)
			},
		}),
	)
}

func (p *page) lockDrawers(ctx context.Context, now settings.LockStatus, id string, close func()) h.Node {
	account, signIn := strings.CutPrefix(id, accountPrefix)
	switch {
	case signIn:
		return p.signIn(ctx, now, account, close)
	case id == lockDrawer && !now.On, id == passcodeDrawer && now.On:
		return p.passcodeForm(ctx, now.On, now.Hint, close, false)
	case id == hintDrawer && now.On:
		return p.hintForm(ctx, now.Hint, close)
	case id == unlockDrawer && now.On:
		return p.removeLock(ctx, now, close)
	}
	return design.Gone(ctx, close)
}

func (p *page) lockParts(ctx context.Context, now rx.Getter[settings.LockStatus]) h.Node {
	return h.Fragment(
		h.If(func(t *rx.Track) bool { return now(t).On }, func(ctx context.Context) h.Node {
			return h.Fragment(p.lockControls(ctx, now), design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.lock.passcode"), Rows: func(t *rx.Track) []design.Row {
				hint := design.Row{ID: hintDrawer, Title: i18n.T(ctx, "web.settings.lock.hint"), Detail: now(t).Hint, Actions: []widgets.Action{button("change-hint", "web.settings.change", p.open(hintDrawer))}}
				if hint.Detail == "" {
					hint.Detail = i18n.T(ctx, "web.settings.lock.hint.none")
				}
				return []design.Row{
					{ID: passcodeDrawer, Title: i18n.T(ctx, "web.settings.lock.passcode"), Actions: []widgets.Action{button("change-passcode", "web.settings.change", p.open(passcodeDrawer))}},
					hint,
					{ID: unlockDrawer, Title: i18n.T(ctx, "web.settings.lock.off"), Detail: i18n.T(ctx, "web.settings.lock.off.text"), Actions: []widgets.Action{button("turn-off-lock", "web.settings.lock.turnOff", p.open(unlockDrawer))}},
				}
			}}))
		}),
		h.If(func(t *rx.Track) bool { return len(now(t).SignIns) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.signIns"), Title: kit.Msg("web.settings.signIns"), Rows: func(t *rx.Track) []design.Row {
				var rows []design.Row
				for _, saved := range now(t).SignIns {
					rows = append(rows, design.Row{ID: saved.AccountID, Title: saved.Account, Detail: saved.User, Href: "?" + accountKey + "=" + saved.AccountID})
				}
				return rows
			}})
		}),
	)
}

func (p *page) lockControls(ctx context.Context, now rx.Getter[settings.LockStatus]) h.Node {
	minutes := p.pick("lock.after", func(t *rx.Track) string { return strconv.Itoa(now(t).Minutes) }, func(ctx context.Context, _ *rx.Track) []kit.Option {
		var out []kit.Option
		for _, minutes := range settings.LockMinutes() {
			label := kit.Lit(message(ctx, "lock.minutes", minutes))
			if minutes == 0 {
				label = kit.Msg("web.settings.lock.closing")
			}
			out = append(out, kit.Option{Value: strconv.Itoa(minutes), Label: label})
		}
		return out
	}, ofDevice(func(ctx context.Context, want string) error {
		minutes, err := strconv.Atoi(want)
		if err != nil {
			return err
		}
		return p.area.SetLockMinutes(ctx, minutes)
	}))
	unlock := p.flag("lock.device", func(t *rx.Track) bool { return now(t).DeviceUnlock }, ofDevice(p.area.SetDeviceUnlock)).
		helped().while(func(t *rx.Track) bool { return now(t).CanDeviceUnlock })
	return controls(ctx, kit.Text{}, minutes, unlock)
}

// passcode is one as typed, twice.
type passcodeDraft struct{ Old, New, Again, Hint string }

// passcodeForm sets the first passcode or another one. In the steps of sync it stays open.
func (p *page) passcodeForm(ctx context.Context, change bool, hint string, close func(), stays bool) h.Node {
	return ask(ctx, p, question[passcodeDraft]{
		text: []kit.Text{kit.Msg("web.settings.lock.text")}, initial: passcodeDraft{Hint: hint},
		save: kit.Msg("web.settings.lock.save"), done: kit.Msg("web.settings.lock.saved"), close: close, stays: stays,
		do: func(ctx context.Context, d passcodeDraft) error {
			return p.area.SetPasscode(ctx, settings.PasscodeDraft{Old: d.Old, New: d.New, Hint: d.Hint})
		},
		fields: func(model *validate.TypedForm[passcodeDraft]) []widgets.FormField[passcodeDraft] {
			again := widgets.Field{Name: "again", Kind: widgets.FieldPassword, Label: kit.Msg("web.settings.again"), Autocomplete: "new-password", Validate: sameAs("new")}
			out := []widgets.FormField[passcodeDraft]{
				secretInput(model, "new", "web.settings.lock.new", "web.settings.lock.new.help", "new-password", func(d passcodeDraft) string { return d.New }, func(d *passcodeDraft, v string) { d.New = v }),
				design.TextInput(model, again, func(d passcodeDraft) string { return d.Again }, func(d *passcodeDraft, v string) { d.Again = v }),
				design.TextInput(model, widgets.Field{Name: "hint", Label: kit.Msg("web.settings.lock.hint"), Help: kit.Msg("web.settings.lock.hint.help")},
					func(d passcodeDraft) string { return d.Hint }, func(d *passcodeDraft, v string) { d.Hint = v }),
			}
			if change {
				old := secretInput(model, "old", "web.settings.lock.old", "", "current-password", func(d passcodeDraft) string { return d.Old }, func(d *passcodeDraft, v string) { d.Old = v })
				out = append([]widgets.FormField[passcodeDraft]{old}, out...)
			}
			return out
		},
	})
}

type hintDraft struct{ Hint string }

func (p *page) hintForm(ctx context.Context, hint string, close func()) h.Node {
	return ask(ctx, p, question[hintDraft]{
		initial: hintDraft{hint}, save: kit.Msg("web.settings.lock.hint.save"), done: kit.Msg("web.settings.lock.hint.saved"), close: close,
		do: func(ctx context.Context, d hintDraft) error { return p.area.SetHint(ctx, d.Hint) },
		fields: func(model *validate.TypedForm[hintDraft]) []widgets.FormField[hintDraft] {
			return []widgets.FormField[hintDraft]{design.TextInput(model, widgets.Field{Name: "hint", Label: kit.Msg("web.settings.lock.hint"), Help: kit.Msg("web.settings.lock.hint.help")},
				func(d hintDraft) string { return d.Hint }, func(d *hintDraft, v string) { d.Hint = v })}
		},
	})
}

type codeDraft struct{ Passcode string }

func codeField(model *validate.TypedForm[codeDraft]) []widgets.FormField[codeDraft] {
	return []widgets.FormField[codeDraft]{secretInput(model, "passcode", "web.settings.lock.old", "", "current-password",
		func(d codeDraft) string { return d.Passcode }, func(d *codeDraft, v string) { d.Passcode = v })}
}

// removeLock names everything that goes with the lock.
func (p *page) removeLock(ctx context.Context, now settings.LockStatus, close func()) h.Node {
	text := []kit.Text{kit.Msg("web.settings.lock.off.text")}
	if n := len(now.SignIns); n > 0 {
		text = append(text, kit.Lit(message(ctx, "lock.goes", n)))
	}
	if now.Syncing {
		text = append(text, kit.Msg("web.settings.lock.sync"))
	}
	return ask(ctx, p, question[codeDraft]{
		text: text, fields: codeField, save: kit.Msg("web.settings.lock.off"), done: kit.Msg("web.settings.lock.gone"), close: close,
		do: func(ctx context.Context, d codeDraft) error { return p.area.RemoveLock(ctx, d.Passcode) },
	})
}

// signIn is what is saved for one account. The password itself is never shown.
func (p *page) signIn(ctx context.Context, now settings.LockStatus, account string, close func()) h.Node {
	if !now.On {
		return design.Record(ctx, design.RecordOpts{
			Answer: always([]design.Sentence{design.Say("web.settings.signIn.noLock")}), Close: close,
			Main: &widgets.Action{ID: "lock-first", Label: kit.Msg("web.settings.lock.set"), OnClick: func() { p.rc.Navigate(at(vault, lockDrawer)) }},
		})
	}
	data := design.Read(ctx, func(ctx context.Context) (settings.SavedSignIn, error) { return p.area.SignInOf(ctx, account) })
	return design.Load(ctx, design.LoadOpts[settings.SavedSignIn]{Data: data, Lines: 4, View: func(ctx context.Context, now rx.Getter[settings.SavedSignIn]) h.Node {
		return p.signInForm(ctx, now(rx.Untracked()), close)
	}})
}

func (p *page) signInForm(ctx context.Context, saved settings.SavedSignIn, close func()) h.Node {
	forms := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		return ask(ctx, p, question[settings.SignInOfDraft]{
			text:    []kit.Text{kit.Msg("web.settings.signIn.for", i18n.Str("account", saved.Account)), kit.Msg("web.settings.signIn.note")},
			initial: settings.SignInOfDraft{AccountID: saved.AccountID, User: saved.User, Address: saved.Address, Note: saved.Note},
			save:    kit.Msg("web.settings.signIn.save"), done: kit.Msg("web.settings.signIn.saved"), do: p.area.SaveSignIn, close: close,
			fields: func(model *validate.TypedForm[settings.SignInOfDraft]) []widgets.FormField[settings.SignInOfDraft] {
				return signInFields(model, saved.HasPassword)
			},
		})
	}}
	if saved.HasPassword {
		forms = append(forms, func(ctx context.Context) h.Node {
			return ask(ctx, p, question[codeDraft]{
				text: []kit.Text{kit.Msg("web.settings.signIn.copy.text")}, fields: codeField, save: kit.Msg("web.settings.signIn.copy"), done: kit.Msg("web.settings.signIn.copied"), close: close,
				do: func(ctx context.Context, d codeDraft) error {
					return p.area.CopyPassword(ctx, saved.AccountID, d.Passcode)
				},
			})
		}, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.settings.signIn.remove"), Variant: kit.Ghost, OnClick: func() {
				p.act(kit.Msg("web.settings.signIn.removed"), func(ctx context.Context) error { return p.area.RemoveSignIn(ctx, saved.AccountID) }, close)
			}})
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: forms})
}

func signInFields(model *validate.TypedForm[settings.SignInOfDraft], has bool) []widgets.FormField[settings.SignInOfDraft] {
	help := ""
	if has {
		help = "web.settings.signIn.password.help"
	}
	return []widgets.FormField[settings.SignInOfDraft]{
		design.TextInput(model, widgets.Field{Name: "user", Label: kit.Msg("web.settings.signIn.user"), Autocomplete: "off"},
			func(d settings.SignInOfDraft) string { return d.User }, func(d *settings.SignInOfDraft, v string) { d.User = v }),
		secretInput(model, "password", "web.settings.signIn.password", help, "off",
			func(d settings.SignInOfDraft) string { return d.Password }, func(d *settings.SignInOfDraft, v string) { d.Password = v }),
		design.TextInput(model, widgets.Field{Name: "address", Label: kit.Msg("web.settings.signIn.address")},
			func(d settings.SignInOfDraft) string { return d.Address }, func(d *settings.SignInOfDraft, v string) { d.Address = v }),
		design.TextInput(model, widgets.Field{Name: "note", Kind: widgets.FieldTextarea, Label: kit.Msg("web.settings.signIn.words")},
			func(d settings.SignInOfDraft) string { return d.Note }, func(d *settings.SignInOfDraft, v string) { d.Note = v }),
	}
}
