// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// MemberAddFormProps configures the MemberAddForm component.
type MemberAddFormProps struct {
	// OnDone is called after a successful add so the caller (e.g. AddHost) can
	// close the modal. On a validation error the form stays open and OnDone is
	// not called.
	OnDone func()
}

// MemberAddForm is the standalone add-a-member form. It owns all its state and
// handlers. On success it calls props.OnDone; on error it shows an inline
// message and stays open. Extracted from Members() for use in the AddHost modal.
func MemberAddForm(props MemberAddFormProps) ui.Node {
	return ui.CreateElement(memberAddForm, props)
}

func memberAddForm(props MemberAddFormProps) ui.Node {
	app := appstate.Default
	if app == nil {
		return P(css.Class("empty"), uistate.T("common.notReady"))
	}

	name := ui.UseState("")
	form, formProblem := askHousehold(func(ctx context.Context, api household.API) (household.PersonForm, error) {
		return api.PersonForm(ctx, "")
	})
	personID := ui.UseState(kernel.NewID())
	roleS := ui.UseState(string(form.Edit.Role))
	customVals := ui.UseState(map[string]string{})
	errMsg := ui.UseState("")

	onName := ui.UseEvent(func(v string) { name.Set(v) })

	memberDefs := form.Fields
	onCustom := func(key, value string) {
		m := customVals.Get()
		nm := make(map[string]string, len(m)+1)
		for k, v := range m {
			nm[k] = v
		}
		nm[key] = value
		customVals.Set(nm)
	}

	add := ui.UseEvent(Prevent(func() {
		custom, customIssues := customValuesToMap(memberDefs, customVals.Get())
		if len(customIssues) > 0 {
			errMsg.Set(strings.Join(customIssues, " "))
			return
		}
		draft := form.Edit.PersonDraft
		draft.ID, draft.Name, draft.Role, draft.Custom = personID.Get(), name.Get(), domain.MemberRole(roleS.Get()), custom
		problem := changeHousehold(uistate.T("members.added", strings.TrimSpace(name.Get())), func(ctx context.Context, api household.API) (kernel.Receipt, error) {
			return api.AddPerson(ctx, draft)
		})
		errMsg.Set(problem)
		if problem != "" {
			return
		}
		personID.Set(kernel.NewID())
		name.Set("")
		roleS.Set(string(domain.RoleAdmin))
		customVals.Set(map[string]string{})
		if props.OnDone != nil {
			props.OnDone()
		}
	}))

	return Fragment(
		Form(css.Class("form-grid"), Attr("id", "member-add-form"), Attr("data-testid", "member-add-form"), OnSubmit(add),
			labeledField(uistate.T("members.name"),
				Input(append(append([]any{css.Class("field"), Attr("id", "member-add"), Type("text"), Attr("aria-label", uistate.T("members.name")), Attr("aria-required", "true"), Placeholder(uistate.T("members.name")), OnInput(onName)}, errAttrs("member-err", errMsg.Get())...), uiw.FieldValue(name.Get()))...)),
			labeledField(uistate.T("members.roleLabel"),
				uiw.SelectInput(uiw.SelectInputProps{
					Options:   memberRoleOptions(),
					Selected:  roleS.Get(),
					OnChange:  func(v string) { roleS.Set(v) },
					AriaLabel: "Role",
					TestID:    "member-add-role",
				})),
			// #66: say what the selected role can see and change, right where it's
			// chosen — and how ownership works before the first entity is assigned.
			P(css.Class("muted"), Attr("data-testid", "member-role-explain"),
				uistate.T(memberRoleExplainKey(roleS.Get()))),
			P(css.Class("muted"), Attr("data-testid", "member-ownership-explain"),
				uistate.T("members.ownershipExplain")),
			MapKeyed(memberDefs, func(d customfields.Def) any { return d.ID }, func(d customfields.Def) ui.Node {
				return ui.CreateElement(CustomFieldInput, customFieldInputProps{Def: d, Value: customVals.Get()[d.Key], OnChange: onCustom})
			}),
		),
		errText("member-err", errMsg.Get()),
		householdProblem("member-form-problem", formProblem),
	)
}
