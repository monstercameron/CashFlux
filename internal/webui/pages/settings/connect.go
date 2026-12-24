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
func (p *page) connect(ctx context.Context, now rx.Getter[settings.SyncStatus], close func()) h.Node {
	return h.Key(func(t *rx.Track) settings.SyncStep { return now(t).Step }, func(ctx context.Context, step settings.SyncStep) h.Node {
		status := now(rx.Untracked())
		var form h.Node
		switch step {
		case settings.StepServer:
			form = p.serverStep(ctx, status, close)
		case settings.StepSignIn:
			form = p.signInStep(ctx, close)
		case settings.StepLock:
			form = p.passcodeForm(ctx, settings.LockStatus{}, close, true)
		case settings.StepStart:
			form = p.startStep(ctx, status, close)
		default:
			return design.Record(ctx, design.RecordOpts{Answer: always([]design.Sentence{design.Say("web.settings.sync.connected")})})
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return h.P(ds.Prose, h.T(stepOf(ctx, status))) },
			func(context.Context) h.Node { return form },
		}})
	})
}

// stepOf says how far one is: "Step 2 of 4: Sign in".
func stepOf(ctx context.Context, now settings.SyncStatus) string {
	return i18n.T(ctx, "web.settings.sync.step", i18n.Int("step", slices.Index(now.Steps, now.Step)+1), i18n.Int("steps", len(now.Steps)),
		i18n.Str("name", i18n.T(ctx, "web.settings.sync.step."+string(now.Step))))
}

type serverDraft struct{ Address string }

func (p *page) serverStep(ctx context.Context, now settings.SyncStatus, close func()) h.Node {
	return ask(ctx, p, question[serverDraft]{
		text: []kit.Text{kit.Msg("web.settings.sync.server.text"), kit.Msg("web.settings.sync.cloud")}, initial: serverDraft{now.SameSite},
		save: kit.Msg("web.settings.sync.next"), close: close, stays: true,
		do: func(ctx context.Context, d serverDraft) error { return p.area.FindServer(ctx, d.Address) },
		fields: func(model *validate.TypedForm[serverDraft]) []widgets.FormField[serverDraft] {
			return []widgets.FormField[serverDraft]{design.TextInput(model,
				widgets.Field{Name: "address", Label: kit.Msg("web.settings.sync.server"), Help: kit.Msg("web.settings.sync.server.help"), Required: true},
				func(d serverDraft) string { return d.Address }, func(d *serverDraft, v string) { d.Address = v })}
		},
	})
}

func (p *page) signInStep(ctx context.Context, close func()) h.Node {
	return ask(ctx, p, question[settings.SignInDraft]{
		save: kit.Msg("web.settings.sync.next"), close: close, stays: true, do: p.area.SignIn,
		fields: func(model *validate.TypedForm[settings.SignInDraft]) []widgets.FormField[settings.SignInDraft] {
			return []widgets.FormField[settings.SignInDraft]{
				design.SwitchInput(model, widgets.Field{Name: "new", Label: kit.Msg("web.settings.sync.account.new")},
					func(d settings.SignInDraft) bool { return d.New }, func(d *settings.SignInDraft, v bool) { d.New = v }),
				design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.settings.sync.account.name"), Required: true, Autocomplete: "username"},
					func(d settings.SignInDraft) string { return d.Name }, func(d *settings.SignInDraft, v string) { d.Name = v }),
				secretInput(model, "password", "web.settings.sync.account.password", "", "current-password",
					func(d settings.SignInDraft) string { return d.Password }, func(d *settings.SignInDraft, v string) { d.Password = v }),
			}
		},
	})
}

type startDraft struct{ Household string }

// startStep names what will be sent and where to. Nothing leaves the device before its button.
func (p *page) startStep(ctx context.Context, now settings.SyncStatus, close func()) h.Node {
	inside, server := amounts(ctx, now.Here), now.Server
	if len(now.Households) == 0 {
		return design.Record(ctx, design.RecordOpts{
			Answer: always([]design.Sentence{design.Say("web.settings.sync.start.text", design.Figure("name", now.Household, design.Plain),
				design.Word("inside", inside), design.Figure("server", server, design.Plain))}),
			Main: &widgets.Action{ID: "start-sync", Label: kit.Msg("web.settings.sync.start"), Busy: p.run.IsBusy, OnClick: func() {
				p.act(kit.Msg("web.settings.sync.started"), func(ctx context.Context) error { return p.area.StartSync(ctx, "") }, close)
			}},
		})
	}
	return ask(ctx, p, question[startDraft]{
		text: []kit.Text{kit.Msg("web.settings.sync.start.text", i18n.Str("name", now.Household), i18n.Str("inside", inside), i18n.Str("server", server))},
		save: kit.Msg("web.settings.sync.start"), done: kit.Msg("web.settings.sync.started"), initial: startDraft{newHousehold}, close: close,
		do: func(ctx context.Context, d startDraft) error {
			if d.Household == newHousehold {
				d.Household = ""
			}
			return p.area.StartSync(ctx, d.Household)
		},
		fields: func(model *validate.TypedForm[startDraft]) []widgets.FormField[startDraft] {
			choices := []kit.Option{{Value: newHousehold, Label: kit.Msg("web.settings.sync.household.new")}}
			for _, there := range now.Households {
				label := kit.Lit(there.Name)
				if strings.TrimSpace(there.Name) == "" {
					label = kit.Msg("web.settings.page.household")
				}
				choices = append(choices, kit.Option{Value: there.ID, Label: label})
			}
			return []widgets.FormField[startDraft]{design.ChoiceInput(model, widgets.Field{Name: "household", Label: kit.Msg("web.settings.sync.household")},
				func(d startDraft) string { return d.Household }, func(d *startDraft, v string) { d.Household = v }, choices)}
		},
	})
}
