// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"strings"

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

// newHousehold stands for one that is not on the server yet, because a choice needs a word.
const newHousehold = "new"

// connect sets sync up, one step at a time. The kernel says which step is next, so that setting it
// up can go on another day.
func (p *page) connect(ctx context.Context, now rx.Getter[settings.SyncStatus], close, retry func()) h.Node {
	return h.Key(func(t *rx.Track) settings.SyncStep { return now(t).Step }, func(ctx context.Context, step settings.SyncStep) h.Node {
		status := now(rx.Untracked())
		var form h.Node
		switch step {
		case settings.StepServer:
			form = p.serverStep(ctx, status, close)
		case settings.StepSignIn:
			form = p.signInStep(ctx, status, close)
		case settings.StepLock:
			form = p.lockStep(ctx, close)
		case settings.StepStart:
			form = p.startStep(ctx, now, close, retry)
		default:
			return design.Record(ctx, design.RecordOpts{Answer: always([]design.Sentence{design.Say("web.settings.sync.connected")})})
		}
		return h.Div(design.StartInForm(ctx), widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return h.P(ds.Prose, h.T(stepOf(ctx, status))) },
			func(context.Context) h.Node { return form },
		}}))
	})
}

// stepOf says how far one is: "Step 2 of 4: Sign in".
func stepOf(ctx context.Context, now settings.SyncStatus) string {
	return i18n.T(ctx, "web.settings.sync.step", i18n.Int("step", slices.Index(now.Steps, now.Step)+1), design.Count("steps", len(now.Steps)),
		design.Named("name", i18n.T(ctx, "web.settings.sync.step."+string(now.Step))))
}

// lockStep sets a passcode that sync can start with, or another one when the present one is short.
func (p *page) lockStep(ctx context.Context, close func()) h.Node {
	return design.Load(ctx, design.LoadOpts[settings.LockStatus]{Data: design.Read(ctx, p.area.LockStatus), Lines: 3, View: func(ctx context.Context, now rx.Getter[settings.LockStatus]) h.Node {
		return p.passcodeForm(ctx, now(rx.Untracked()), close, true)
	}})
}

type serverDraft struct{ Address string }

func (p *page) serverStep(ctx context.Context, now settings.SyncStatus, close func()) h.Node {
	return ask(ctx, p, question[serverDraft]{
		text: []kit.Text{kit.Msg("web.settings.sync.server.text"), kit.Msg("web.settings.sync.cloud")}, initial: serverDraft{now.SameSite},
		save: kit.Msg("web.settings.sync.next"), slow: kit.Msg("web.editor.slow.find"), close: close, stays: true,
		do: func(ctx context.Context, d serverDraft) error { return p.area.FindServer(ctx, d.Address) },
		fields: func(model *validate.TypedForm[serverDraft]) []widgets.FormField[serverDraft] {
			return []widgets.FormField[serverDraft]{design.TextInput(model,
				widgets.Field{Name: "address", Label: kit.Msg("web.settings.sync.server"), Help: kit.Msg("web.settings.sync.server.help"), Required: true},
				func(d serverDraft) string { return d.Address }, func(d *serverDraft, v string) { d.Address = v })}
		},
	})
}

// signInStep signs in with the password, or with the recovery code by whoever has forgotten it. Both forms have the
// same user name, so nobody types it twice.
func (p *page) signInStep(ctx context.Context, now settings.SyncStatus, close func()) h.Node {
	forgot, name := rx.New(false), now.Account
	return h.IfElse(forgot.Get, func(ctx context.Context) h.Node {
		return p.resetForm(ctx, &name, close, func() { forgot.Set(false) })
	}, func(ctx context.Context) h.Node {
		return p.accountForm(ctx, &name, close, func() { forgot.Set(true) })
	})
}

func (p *page) accountForm(ctx context.Context, name *string, close, forgot func()) h.Node {
	return ask(ctx, p, question[settings.SignInDraft]{
		initial: settings.SignInDraft{Name: *name}, links: []widgets.Action{{ID: "forgot-password", Label: kit.Msg("web.settings.sync.forgot"), OnClick: forgot}},
		save: kit.Msg("web.settings.sync.next"), slow: kit.Msg("web.editor.slow.server"), close: close, stays: true, do: p.area.SignIn,
		fields: func(model *validate.TypedForm[settings.SignInDraft]) []widgets.FormField[settings.SignInDraft] {
			return []widgets.FormField[settings.SignInDraft]{
				design.SwitchInput(model, widgets.Field{Name: "new", Label: kit.Msg("web.settings.sync.account.new")},
					func(d settings.SignInDraft) bool { return d.New }, func(d *settings.SignInDraft, v bool) { d.New = v }),
				design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.settings.sync.account.name"), Required: true, Autocomplete: "username"},
					func(d settings.SignInDraft) string { return d.Name }, func(d *settings.SignInDraft, v string) { d.Name, *name = v, v }),
				secretInput(model, "password", "web.settings.sync.account.password", "web.settings.sync.account.password.help", "current-password",
					func(d settings.SignInDraft) string { return d.Password }, func(d *settings.SignInDraft, v string) { d.Password = v }),
			}
		},
	})
}

// resetForm says before anything happens what a new password changes and what it does not.
func (p *page) resetForm(ctx context.Context, name *string, close, back func()) h.Node {
	return ask(ctx, p, question[settings.ResetDraft]{
		text:    []kit.Text{kit.Msg("web.settings.sync.forgot.text"), kit.Msg("web.settings.sync.forgot.devices"), kit.Msg("web.settings.sync.forgot.data")},
		initial: settings.ResetDraft{Name: *name}, links: []widgets.Action{{ID: "know-password", Label: kit.Msg("web.settings.sync.forgot.back"), OnClick: back}},
		save: kit.Msg("web.settings.sync.forgot.do"), slow: kit.Msg("web.editor.slow.server"), close: close, stays: true, do: p.area.ResetPassword,
		fields: func(model *validate.TypedForm[settings.ResetDraft]) []widgets.FormField[settings.ResetDraft] {
			return []widgets.FormField[settings.ResetDraft]{
				design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.settings.sync.account.name"), Required: true, Autocomplete: "username"},
					func(d settings.ResetDraft) string { return d.Name }, func(d *settings.ResetDraft, v string) { d.Name, *name = v, v }),
				design.TextInput(model, widgets.Field{Name: "code", Label: kit.Msg("web.settings.sync.recovery"), Help: kit.Msg("web.settings.sync.forgot.code"), Required: true, Autocomplete: "off"},
					func(d settings.ResetDraft) string { return d.Code }, func(d *settings.ResetDraft, v string) { d.Code = v }),
				secretInput(model, "new", "web.settings.sync.password.new", "web.settings.sync.password.help", "new-password",
					func(d settings.ResetDraft) string { return d.New }, func(d *settings.ResetDraft, v string) { d.New = v }),
			}
		},
	})
}

// Passcode is that of the household on the server, when it has another one than this device.
type startDraft struct{ Household, Passcode string }

type startKey struct {
	state  settings.HouseholdsState
	sample bool
	empty  bool
	ids    string
}

func startKeyOf(s settings.SyncStatus) startKey {
	var b strings.Builder
	for _, h := range s.Households {
		b.WriteString(h.ID)
		b.WriteByte('\x00')
		b.WriteString(h.Name)
		b.WriteByte('\n')
	}
	return startKey{state: s.HouseholdsState, sample: s.Sample, empty: s.Empty, ids: b.String()}
}

// startStep names what will happen for the chosen household and server. Nothing leaves the device
// before its button, and nothing is offered while the server's list is still unknown.
func (p *page) startStep(ctx context.Context, now rx.Getter[settings.SyncStatus], close, retry func()) h.Node {
	return h.Key(func(t *rx.Track) startKey { return startKeyOf(now(t)) }, func(ctx context.Context, _ startKey) h.Node {
		status := now(rx.Untracked())
		switch status.HouseholdsState {
		case settings.HouseholdsUnknown:
			return design.Record(ctx, design.RecordOpts{
				Answer: always([]design.Sentence{design.Say("web.settings.sync.households.loading", design.Figure("server", status.Server, design.Plain))}),
			})
		case settings.HouseholdsFailed:
			return design.Record(ctx, design.RecordOpts{
				Answer: always([]design.Sentence{design.Say("web.settings.sync.households.failed", design.Figure("server", status.Server, design.Plain))}),
				Main:   &widgets.Action{ID: "retry-households", Label: kit.Msg("web.settings.sync.failed.do"), OnClick: retry},
			})
		}
		if len(status.Households) == 0 {
			if status.Sample {
				return design.Record(ctx, design.RecordOpts{
					Answer: always([]design.Sentence{design.Say("web.settings.sync.start.sample.none", design.Figure("server", status.Server, design.Plain))}),
					Main:   &widgets.Action{ID: "start-own", Label: kit.Msg("web.settings.sync.start.sample.own"), Href: "/setup"},
				})
			}
			return ask(ctx, p, question[struct{}]{
				text: []kit.Text{kit.Lit(startText(ctx, status, newHousehold))},
				save: kit.Msg("web.settings.sync.start"), slow: kit.Msg("web.editor.slow.sync"), done: kit.Msg("web.settings.sync.started"), close: close,
				do:     func(ctx context.Context, _ struct{}) error { return p.area.StartSync(ctx, "") },
				fields: func(*validate.TypedForm[struct{}]) []widgets.FormField[struct{}] { return nil },
			})
		}
		return p.startForm(ctx, status, close)
	})
}

func (p *page) startForm(ctx context.Context, status settings.SyncStatus, close func()) h.Node {
	initial := newHousehold
	if status.Sample || status.Empty {
		initial = status.Households[0].ID
	}
	chosen, protected := rx.New(initial), rx.New(false) // protected once the household turned out to have another passcode
	var choices []kit.Option
	if !status.Sample {
		choices = append(choices, kit.Option{Value: newHousehold, Label: kit.Msg("web.settings.sync.household.new")})
	}
	for _, there := range status.Households {
		choices = append(choices, kit.Option{Value: there.ID, Label: householdLabel(there)})
	}
	form := design.Editor(ctx, design.EditorOpts[startDraft]{
		Initial: startDraft{Household: initial}, SaveLabel: kit.Msg("web.settings.sync.start"), Slow: kit.Msg("web.editor.slow.sync"), Close: close,
		Save: onDevice(p, kit.Msg("web.settings.sync.started"), func(ctx context.Context, d startDraft) error {
			if d.Household == newHousehold {
				return p.area.StartSync(ctx, "")
			}
			if protected.Peek() && d.Passcode != "" {
				return p.area.JoinSync(ctx, d.Household, d.Passcode)
			}
			err := p.area.StartSync(ctx, d.Household)
			if refusedFor(err, settings.ProblemOtherPasscode) {
				protected.Set(true)
			}
			return err
		}),
		Fields: func(model *validate.TypedForm[startDraft]) []widgets.FormField[startDraft] {
			code := widgets.Field{
				Name: "passcode", Kind: widgets.FieldPassword, Label: kit.Msg("web.settings.sync.household.passcode"), Autocomplete: "off",
				Hidden: func(t *rx.Track, values func(string) string) bool {
					return !protected.Get(t) || values("household") == newHousehold
				},
			}
			return []widgets.FormField[startDraft]{
				design.ChosenInput(model, widgets.Field{Name: "household", Label: kit.Msg("web.settings.sync.household")},
					func(d startDraft) string { return d.Household },
					func(d *startDraft, v string) { d.Household = v; chosen.Set(v); protected.Set(false) }, choices),
				design.TextInput(model, code, func(d startDraft) string { return d.Passcode }, func(d *startDraft, v string) { d.Passcode = v }),
			}
		},
	})
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.P(ds.Prose, h.Text(func(t *rx.Track) string { return startText(ctx, status, chosen.Get(t)) }))
		},
		func(context.Context) h.Node { return form },
	}})
}

func startText(ctx context.Context, status settings.SyncStatus, chosen string) string {
	inside := amounts(ctx, status.Here)
	if chosen == newHousehold {
		return i18n.T(ctx, "web.settings.sync.start.text", design.Named("name", status.Household), i18n.Str("inside", inside), i18n.Str("server", status.Server))
	}
	there := i18n.T(ctx, "web.settings.page.household")
	for _, item := range status.Households {
		if item.ID == chosen && strings.TrimSpace(item.Name) != "" {
			there = item.Name
			break
		}
	}
	switch {
	case status.Sample:
		return i18n.T(ctx, "web.settings.sync.start.sample.join", i18n.Str("there", there), i18n.Str("server", status.Server))
	case status.Empty:
		return i18n.T(ctx, "web.settings.sync.start.empty.join", i18n.Str("there", there), i18n.Str("server", status.Server))
	default:
		return i18n.T(ctx, "web.settings.sync.start.join", design.Named("name", status.Household), i18n.Str("inside", inside),
			i18n.Str("there", there), i18n.Str("server", status.Server))
	}
}

func householdLabel(there settings.ServerHousehold) kit.Text {
	if strings.TrimSpace(there.Name) == "" {
		return kit.Msg("web.settings.page.household")
	}
	return kit.Lit(there.Name)
}
