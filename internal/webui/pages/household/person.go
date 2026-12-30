// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type (
	personDraft = household.PersonDraft
	personField = widgets.FormField[personDraft]
)

// What a person may do, from everything to only looking.
const owner, admin, viewer = "owner", "admin", "viewer"

var roles = []string{owner, admin, viewer}

// setRole gives a role to a field of the kernel's own kind.
func setRole[T ~string](field *T, role string) { *field = T(role) }

// personForm adds or changes a person.
func (p *page) personForm(ctx context.Context, at panel, form household.PersonForm) h.Node {
	o := design.EditorOpts[personDraft]{Initial: form.Edit.PersonDraft, Fields: personFields(ctx, form), Close: p.close}
	if at.verb == openVerb {
		o.Initial.ID = kernel.NewID()
		o.Save, o.SaveLabel, o.Saved = p.area.AddPerson, kit.Msg("web.household.add"), kit.Msg("web.household.person.added")
		return design.Editor(ctx, o)
	}
	o.Save, o.SaveLabel, o.Saved = p.savePerson(form.Edit.Stamp), kit.Msg("web.household.form.save"), kit.Msg("web.household.form.saved")
	o.Reload = func(ctx context.Context) (personDraft, func(context.Context, personDraft) (kernel.Receipt, error), error) {
		newest, err := p.area.PersonForm(ctx, at.id)
		return newest.Edit.PersonDraft, p.savePerson(newest.Edit.Stamp), err
	}
	return design.Editor(ctx, o)
}

func (p *page) savePerson(stamp kernel.Stamp) func(context.Context, personDraft) (kernel.Receipt, error) {
	return func(ctx context.Context, draft personDraft) (kernel.Receipt, error) {
		return p.area.EditPerson(ctx, household.PersonEdit{PersonDraft: draft, Stamp: stamp})
	}
}

func personFields(ctx context.Context, form household.PersonForm) func(*validate.TypedForm[personDraft]) []personField {
	may := make([]kit.Option, len(roles))
	for i, role := range roles {
		may[i] = kit.Option{Value: string(role), Label: kit.Msg("web.household.role." + string(role))}
	}
	accounts, dates := []kit.Option{{Label: kit.Msg("web.household.person.same")}}, []kit.Option{{Label: kit.Msg("web.household.person.same")}}
	for _, account := range form.Accounts {
		accounts = append(accounts, kit.Option{Value: account.ID, Label: kit.Lit(account.Name)})
	}
	for _, style := range form.DateStyles {
		dates = append(dates, kit.Option{Value: style, Label: kit.Msg("web.household.dates." + style)})
	}
	own := make([]design.CustomField, len(form.Fields))
	for i, field := range form.Fields {
		own[i] = design.CustomField{Key: field.Key, Label: field.Label, Kind: string(field.Type), Options: field.Options, Required: field.Required}
	}
	return func(m *validate.TypedForm[personDraft]) []personField {
		rare := append([]personField{
			design.ChoiceInput(m, widgets.Field{Name: "accountId", Label: kit.Msg("web.household.person.account")},
				func(d personDraft) string { return d.AccountID }, func(d *personDraft, v string) { d.AccountID = v }, accounts),
			design.ChoiceInput(m, widgets.Field{Name: "dateStyle", Label: kit.Msg("web.household.person.dates")},
				func(d personDraft) string { return d.DateStyle }, func(d *personDraft, v string) { d.DateStyle = v }, dates),
		}, design.CustomInputs(m, own, func(d personDraft) map[string]any { return d.Custom }, func(d *personDraft, v map[string]any) { d.Custom = v })...)
		return append([]personField{
			design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.household.person.name"), Required: true},
				func(d personDraft) string { return d.Name }, func(d *personDraft, v string) { d.Name = v }),
			design.ChoiceInput(m, widgets.Field{Name: "role", Label: kit.Msg("web.household.person.role"), Help: canDo(ctx, m)},
				func(d personDraft) string { return string(d.Role) }, func(d *personDraft, v string) { setRole(&d.Role, v) }, may),
		}, design.Fold(kit.Msg("web.household.person.fold"), rare...)...)
	}
}

// canDo says what the chosen role allows.
func canDo(ctx context.Context, m *validate.TypedForm[personDraft]) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		return i18n.T(ctx, "web.household.can."+string(m.Value(t).Role)) + " " + i18n.T(ctx, "web.household.can.limits")
	})
}

// pins is what the form for a PIN holds.
type pins struct{ present, next string }

// pinForm sets, changes or takes away a PIN. A PIN is not a record: there is no Undo, and the kernel
// has no receipt to show a message for, so the form says itself that it is done.
func (p *page) pinForm(ctx context.Context, person household.PersonDetails) h.Node {
	var model *validate.TypedForm[pins]
	toasts := design.Use(ctx).Toasts
	done := func(err error, key string) (kernel.Receipt, error) {
		if err == nil {
			toasts.Dismiss("failed")
			toasts.Show(widgets.Toast{ID: "pin", Tone: widgets.ToneSuccess, Text: kit.Msg(key)})
		}
		return kernel.Receipt{}, err
	}
	o := design.EditorOpts[pins]{
		Close: p.close, SaveLabel: kit.Msg("web.household.pin.save"),
		Fields: func(m *validate.TypedForm[pins]) []widgets.FormField[pins] {
			return pinFields(m, person)
		},
		Shown: func(m *validate.TypedForm[pins], _ []widgets.FormField[pins]) { model = m },
		Save: func(ctx context.Context, f pins) (kernel.Receipt, error) {
			return done(p.area.SetPIN(ctx, person.ID, f.present, f.next), "web.household.pin.saved")
		},
	}
	if person.HasPIN {
		command := design.NewCommand(ctx)
		o.Actions = []widgets.Action{{
			ID: "clear-pin", Label: kit.Msg("web.household.pin.clear"),
			OnClick: func() {
				present := model.Peek().present
				if person.AsksPIN && strings.TrimSpace(present) == "" {
					toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Msg("web.household.pin.presentMissing"), Duration: -1})
					return
				}
				command.Run(design.RunOpts{
					Do: func(ctx context.Context) (kernel.Receipt, error) {
						return done(p.area.ClearPIN(ctx, person.ID, present), "web.household.pin.cleared")
					},
					Then: func(kernel.Receipt) {
						if model != nil {
							model.Reset()
						}
						p.close()
					},
				})
			},
		}}
	}
	return design.Editor(ctx, o)
}

func pinFields(m *validate.TypedForm[pins], person household.PersonDetails) []widgets.FormField[pins] {
	next := design.TextInput(m, widgets.Field{
		Name: "pin", Kind: widgets.FieldPassword, Label: kit.Msg("web.household.pin.new"), Autocomplete: "new-password", Required: true,
		Help: kit.Msg("web.household.pin.about", design.Named("name", person.Name)),
	}, func(f pins) string { return f.next }, func(f *pins, v string) { f.next = v })
	if !person.AsksPIN {
		return []widgets.FormField[pins]{next}
	}
	present := design.TextInput(m, widgets.Field{Name: "present", Kind: widgets.FieldPassword, Label: kit.Msg("web.household.pin.old"), Autocomplete: "off", Required: true},
		func(f pins) string { return f.present }, func(f *pins, v string) { f.present = v })
	return []widgets.FormField[pins]{present, next}
}
