// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The drawers of the section. A saved sign-in opens with ?account= and then has this prefix here.
const (
	lockDrawer     = "lock"
	passcodeDrawer = "passcode"
	unlockDrawer   = "unlock"
	accountPrefix  = "account:"
)

func (p *page) vault(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.LockStatus)
	place := &h.ElRef{}
	p.leadToLock(ctx, data, place)
	top := section{
		opening: func(t *rx.Track) *design.Opening {
			now, ok := data.Get(t)
			switch {
			case !ok:
				return nil
			case now.On:
				return &design.Opening{Answer: []design.Sentence{design.Say("web.settings.lock.is")}}
			case now.Paused:
				return &design.Opening{Answer: []design.Sentence{design.Say("web.settings.lock.paused")}}
			}
			return &design.Opening{Answer: []design.Sentence{design.Say("web.settings.lock.none")}}
		},
		main: &widgets.Action{
			ID: "set-lock",
			Label: kit.Fn(func(t *rx.Track) string {
				if now, ok := data.Get(t); ok && now.Paused {
					return i18n.T(ctx, "web.settings.lock.paused.set")
				}
				return i18n.T(ctx, "web.settings.lock.set")
			}),
			OnClick: p.open(lockDrawer),
		},
		mainWhen: func(t *rx.Track) bool { now, ok := data.Get(t); return ok && !now.On },
	}
	open := func(t *rx.Track) string {
		if id := p.rc.Query(t, accountKey); id != "" {
			return accountPrefix + id
		}
		return p.rc.Query(t, design.OpenKey)
	}
	return h.Fragment(
		h.Span(h.Attr("hidden", ""), h.Ref(place)),
		top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.LockStatus]{Data: data, Lines: 5, View: p.lockParts})),
		design.Drawer(ctx, design.DrawerOpts{
			Key:   open,
			Ready: data.Ready, Close: func() { design.CloseDrawer(p.rc, design.OpenKey, accountKey) },
			Title: func(id string) kit.Text {
				if strings.HasPrefix(id, accountPrefix) {
					return kit.Msg("web.settings.signIn")
				}
				if strings.HasPrefix(id, afterPrefix) {
					return kit.Msg("web.settings.lock.after.title")
				}
				return kit.Fn(func(t *rx.Track) string {
					switch id {
					case lockDrawer:
						if now, _ := data.Get(t); now.Paused {
							return i18n.T(ctx, "web.settings.lock.paused.set")
						}
						return i18n.T(ctx, "web.settings.lock."+id+".title")
					case passcodeDrawer, unlockDrawer:
						return i18n.T(ctx, "web.settings.lock."+id+".title")
					}
					return title(vault).Getter(ctx)(t)
				})
			},
			Body: func(ctx context.Context, id string, close func()) h.Node {
				now := data.Follow(ctx, func(settings.LockStatus) bool { return open(rx.Untracked()) == id })
				return design.Anew(ctx, now, nil, func(ctx context.Context, now settings.LockStatus) h.Node { return p.lockDrawers(ctx, now, id, close) })
			},
		}),
	)
}

// leadToLock moves the focus to the title of the section once the lock was set or turned off. The drawer
// gives it back to the button that opened it, and that one leaves when the page has read again.
func (p *page) leadToLock(ctx context.Context, data *design.Data[settings.LockStatus], place *h.ElRef) {
	type state struct{ on, paused bool }
	var before *state
	rx.WatchSync(ctx, func(t *rx.Track) {
		status, ok := data.Get(t)
		open := p.rc.Query(t, design.OpenKey) != ""
		now := state{status.On, status.Paused}
		switch {
		case !ok || before != nil && (open || *before == now):
			return
		case before == nil:
			before = &now
			return
		}
		before = &now
		rx.After(ctx, 0, func() { // the drawer leaves first
			if place.Closest("body").Find(":focus").IsConnected() {
				return
			}
			for _, title := range []string{"[data-topic-title]", "h1"} { // a phone has only the latter
				if el := place.Closest("[data-page]").Find(title); el.IsConnected() {
					el.Focus()
					return
				}
			}
		})
	})
}

func (p *page) lockDrawers(ctx context.Context, now settings.LockStatus, id string, close func()) h.Node {
	account, signIn := strings.CutPrefix(id, accountPrefix)
	minutes, later := strings.CutPrefix(id, afterPrefix)
	switch {
	case signIn:
		return p.signIn(ctx, now, account, close)
	case id == lockDrawer && !now.On, id == passcodeDrawer && now.On:
		return p.passcodeForm(ctx, now, close, false)
	case id == lockDrawer && now.On:
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Compact: true, HeadingLevel: 3, Title: kit.Msg("web.settings.lock.alreadySet"),
			Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: close}},
		})
	case later && now.On:
		return p.lockLater(ctx, minutes, close)
	case id == unlockDrawer && (now.On || now.Paused):
		return p.removeLock(ctx, now, close)
	}
	return design.Gone(ctx, close)
}

func (p *page) lockParts(ctx context.Context, now rx.Getter[settings.LockStatus]) h.Node {
	return h.Fragment(
		h.If(func(t *rx.Track) bool { return now(t).On }, func(ctx context.Context) h.Node {
			return h.Fragment(p.lockControls(ctx, now), design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.lock.passcode"), Rows: func(t *rx.Track) []design.Row {
				return []design.Row{
					{ID: passcodeDrawer, Title: i18n.T(ctx, "web.settings.lock.passcode"), Actions: []widgets.Action{button("change-passcode", "web.settings.change", p.open(passcodeDrawer))}},
					{ID: unlockDrawer, Title: i18n.T(ctx, "web.settings.lock.off"), Detail: i18n.T(ctx, "web.settings.lock.off.text"), Actions: []widgets.Action{button("turn-off-lock", "web.settings.lock.turnOff", p.open(unlockDrawer))}},
				}
			}}))
		}),
		h.If(func(t *rx.Track) bool { return now(t).Paused }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.lock.passcode"), Rows: func(t *rx.Track) []design.Row {
				return []design.Row{
					{ID: unlockDrawer, Title: i18n.T(ctx, "web.settings.lock.off"), Detail: i18n.T(ctx, "web.settings.lock.off.text"), Actions: []widgets.Action{button("turn-off-lock", "web.settings.lock.turnOff", p.open(unlockDrawer))}},
				}
			}})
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

// passcode is one as typed, twice.
type passcodeDraft struct{ Old, New, Again string }

// passcodeForm sets the first passcode or another one. In the steps of sync it stays open.
func (p *page) passcodeForm(ctx context.Context, now settings.LockStatus, close func(), stays bool) h.Node {
	if !now.Paused || (!now.ClosedSignIns && !now.ClosedAIKey) {
		return p.passcodeEntry(ctx, now, close, stays)
	}
	forgot := design.Remembered(ctx, "forgot", func() *rx.Signal[bool] { return rx.New(false) })
	return h.Key(forgot.Get, func(ctx context.Context, gaveUp bool) h.Node {
		if gaveUp {
			return p.forgotPasscode(ctx, now, func() { forgot.Set(false) }, close)
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return p.passcodeEntry(ctx, now, close, stays) },
			func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "forgot-passcode"}, Label: kit.Msg("web.settings.lock.forgot"),
					Variant: kit.Ghost, OnClick: func() { forgot.Set(true) },
				})
			},
		}})
	})
}

func (p *page) passcodeEntry(ctx context.Context, now settings.LockStatus, close func(), stays bool) h.Node {
	text, help := []kit.Text{kit.Msg("web.settings.lock.text")}, "web.settings.lock.new.help"
	if stays || now.Syncing {
		help += ".sync"
	}
	switch {
	case stays:
		text = append(text, kit.Msg("web.settings.lock.for.sync"))
	case now.Syncing:
		text = append(text, kit.Msg("web.settings.lock.for.syncing"))
	}
	if now.Paused && now.NeedsOld {
		text = append(text, kit.Msg(pausedOldKey(now)))
	}
	return ask(ctx, p, question[passcodeDraft]{
		text: text,
		save: kit.Msg("web.settings.lock.save"), done: kit.Msg("web.settings.lock.saved"), close: close, stays: stays,
		do: func(ctx context.Context, d passcodeDraft) error {
			return p.area.SetPasscode(ctx, settings.PasscodeDraft{Old: d.Old, New: d.New, ForSync: stays})
		},
		fields: func(model *validate.TypedForm[passcodeDraft]) []widgets.FormField[passcodeDraft] {
			again := widgets.Field{Name: "again", Kind: widgets.FieldPassword, Label: kit.Msg("web.settings.again"), Autocomplete: "new-password", Validate: sameAs("new")}
			out := []widgets.FormField[passcodeDraft]{
				secretInput(model, "new", "web.settings.lock.new", help, "new-password", func(d passcodeDraft) string { return d.New }, func(d *passcodeDraft, v string) { d.New = v }),
				design.TextInput(model, again, func(d passcodeDraft) string { return d.Again }, func(d *passcodeDraft, v string) { d.Again = v }),
			}
			if now.NeedsOld {
				old := secretInput(model, "old", "web.settings.lock.old", "", "current-password", func(d passcodeDraft) string { return d.Old }, func(d *passcodeDraft, v string) { d.Old = v })
				out = append([]widgets.FormField[passcodeDraft]{old}, out...)
			}
			return out
		},
	})
}

// forgotPasscode lets a person turn a paused lock back on when they forgot the old passcode, after
// naming what is deleted and asking a second time.
func (p *page) forgotPasscode(ctx context.Context, now settings.LockStatus, back, close func()) h.Node {
	confirm := design.Remembered(ctx, "confirm", func() *rx.Signal[bool] { return rx.New(false) })
	pending := design.Remembered(ctx, "pending", func() *rx.Signal[string] { return rx.New("") })
	warning := kit.Msg(forgotTextKey(now))
	return h.Fragment(
		widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return h.P(ds.Prose, warning.Node(ctx)) },
			func(ctx context.Context) h.Node {
				return design.Editor(ctx, design.EditorOpts[passcodeDraft]{
					SaveLabel: kit.Msg("web.settings.lock.forgot.continue"),
					GiveUp:    back, GiveUpLabel: kit.Msg("web.settings.lock.forgot.back"),
					Save: func(_ context.Context, d passcodeDraft) (kernel.Receipt, error) {
						if problem, args := settings.PasscodeProblem(d.New, now.Syncing); problem != "" {
							var problems kernel.Problems
							problems.Add("new", problem, args...)
							return kernel.Receipt{}, problems.Err()
						}
						pending.Set(d.New)
						confirm.Set(true)
						return kernel.Receipt{}, nil
					},
					Fields: func(model *validate.TypedForm[passcodeDraft]) []widgets.FormField[passcodeDraft] {
						again := widgets.Field{Name: "again", Kind: widgets.FieldPassword, Label: kit.Msg("web.settings.again"), Autocomplete: "new-password", Validate: sameAs("new")}
						return []widgets.FormField[passcodeDraft]{
							secretInput(model, "new", "web.settings.lock.new", "web.settings.lock.new.help", "new-password", func(d passcodeDraft) string { return d.New }, func(d *passcodeDraft, v string) { d.New = v }),
							design.TextInput(model, again, func(d passcodeDraft) string { return d.Again }, func(d *passcodeDraft, v string) { d.Again = v }),
						}
					},
				})
			},
		}}),
		// Mounted only while open so it sits above the drawer.
		h.If(confirm.Get, func(ctx context.Context) h.Node {
			return widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
				Common: kit.Common{ID: "confirm-forgot-passcode"}, Open: confirm,
				Title: kit.Msg("web.settings.lock.forgot.title"), Text: warning,
				InitialFocusActionID: "cancel",
				Actions: []widgets.Action{
					{ID: "cancel", Label: kit.Msg("web.settings.lock.forgot.cancel"), Variant: kit.Ghost},
					{ID: "delete-and-set", Label: kit.Msg(forgotConfirmKey(now)), Variant: kit.Danger, OnClick: func() {
						p.act(kit.Msg("web.settings.lock.saved"), func(ctx context.Context) error {
							return p.area.SetPasscode(ctx, settings.PasscodeDraft{New: pending.Peek(), Forgot: true})
						}, close)
					}},
				},
			}})
		}),
	)
}

func pausedOldKey(now settings.LockStatus) string {
	switch {
	case now.ClosedSignIns && now.ClosedAIKey:
		return "web.settings.lock.paused.old.both"
	case now.ClosedSignIns:
		return "web.settings.lock.paused.old.signIns"
	case now.ClosedAIKey:
		return "web.settings.lock.paused.old.ai"
	}
	return "web.settings.lock.paused.old.any"
}

func forgotTextKey(now settings.LockStatus) string {
	switch {
	case now.ClosedSignIns && now.ClosedAIKey:
		return "web.settings.lock.forgot.both"
	case now.ClosedSignIns:
		return "web.settings.lock.forgot.signIns"
	}
	return "web.settings.lock.forgot.ai"
}

func forgotConfirmKey(now settings.LockStatus) string {
	if now.ClosedAIKey && !now.ClosedSignIns {
		return "web.settings.lock.forgot.confirm.ai"
	}
	return "web.settings.lock.forgot.confirm"
}

type codeDraft struct{ Passcode string }

func codeField(model *validate.TypedForm[codeDraft]) []widgets.FormField[codeDraft] {
	field := widgets.Field{
		Name: "passcode", Kind: widgets.FieldPassword, Label: kit.Msg("web.settings.lock.old"), Autocomplete: "current-password",
		Validate: func(value string, _ func(string) string) kit.Text {
			if value == "" {
				return kit.Msg("web.settings.lock.passcode.empty")
			}
			return kit.Text{}
		},
	}
	return []widgets.FormField[codeDraft]{design.TextInput(model, field,
		func(d codeDraft) string { return d.Passcode }, func(d *codeDraft, v string) { d.Passcode = v })}
}

// removeLock names everything that goes with the lock.
func (p *page) removeLock(ctx context.Context, now settings.LockStatus, close func()) h.Node {
	text := []kit.Text{kit.Msg("web.settings.lock.off.text")}
	total := len(now.SignIns) + now.OtherSignIns
	switch {
	case total > 0:
		text = append(text, kit.Lit(message(ctx, "lock.goes", total)))
	case now.ClosedSignIns || now.SignInsUnread:
		text = append(text, kit.Msg("web.settings.lock.paused.goes"))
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
			Answer: always([]design.Sentence{design.Say("web.settings.signIn.noLock")}),
			Main:   &widgets.Action{ID: "lock-first", Label: kit.Msg("web.settings.lock.set"), OnClick: func() { p.rc.Navigate(at(vault, lockDrawer)) }},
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
			text:    []kit.Text{kit.Msg("web.settings.signIn.for", design.Named("account", saved.Account)), kit.Msg("web.settings.signIn.note")},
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
		})
	}
	if saved.HasPassword || saved.User != "" || saved.Address != "" || saved.Note != "" {
		forms = append(forms, func(ctx context.Context) h.Node {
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
