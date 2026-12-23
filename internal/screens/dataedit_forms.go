// SPDX-License-Identifier: MIT

//go:build js && wasm

// dataedit_forms.go holds the flip-modal editor bodies for the Data & People
// pages: members (edit + PIN), categories, and artifact rename. Each
// form is rendered by its shell-root host (internal/app dataedithost.go)
// inside a NoFooter FlipPanel, owns all its state (the host mounts it fresh on
// each open, so useState initializers seed from the entity), does its own save
// through appstate, and calls OnDone to close the modal. Saves bump the shared
// data revision (so memoized rows refresh) and request an immediate persist.
package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/schedulec"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// dataEditSaved is the shared post-save path for the modal editors: refresh
// every subscribed surface and flush the dataset now (a deliberate save must
// not ride the 4s autosave ticker into a lost-on-reload window).
func dataEditSaved() {
	uistate.BumpDataRevision()
	uistate.RequestPersist()
}

// ── Member editor ─────────────────────────────────────────────────────────────

// MemberEditFormProps drives the member editor rendered inside the shell-root
// flip modal. Mode selects the full editor or the PIN form.
type MemberEditFormProps struct {
	MemberID string
	Mode     string // uistate.MemberEditMode*
	OnDone   func()
}

// MemberEditForm is the member flip-modal body: name, color, personal
// preferences, role, and member-scoped custom fields — or, in PIN mode, the
// set/change PIN form (same testids the inline form carried).
func MemberEditForm(props MemberEditFormProps) ui.Node {
	done := props.OnDone
	if done == nil {
		done = func() {}
	}
	form, formProblem := askHousehold(func(ctx context.Context, api household.API) (household.PersonForm, error) {
		return api.PersonForm(ctx, props.MemberID)
	})
	person := form.Edit

	errS := ui.UseState("")
	nameS := ui.UseState(person.Name)
	dateStyleS := ui.UseState(person.DateStyle)
	defAcctS := ui.UseState(person.AccountID)
	roleS := ui.UseState(string(person.Role))
	customS := ui.UseState(customMapToStrings(person.Custom))
	stampS := ui.UseState(person.Stamp) // the record as it was when the form opened
	onName := ui.UseEvent(func(v string) { nameS.Set(v) })
	setCustom := func(key, value string) {
		cur := customS.Get()
		next := make(map[string]string, len(cur)+1)
		for k, v := range cur {
			next[k] = v
		}
		next[key] = value
		customS.Set(next)
	}

	saveEdit := ui.UseEvent(Prevent(func() {
		custom, customIssues := customValuesToMap(form.Fields, customS.Get())
		if len(customIssues) > 0 {
			errS.Set(strings.Join(customIssues, " "))
			return
		}
		edit := household.PersonEdit{Stamp: stampS.Get(), PersonDraft: household.PersonDraft{
			ID: props.MemberID, Name: nameS.Get(), Role: domain.MemberRole(roleS.Get()),
			AccountID: defAcctS.Get(), DateStyle: dateStyleS.Get(), Custom: custom,
		}}
		problem := changeHousehold(uistate.T("members.saved"), func(ctx context.Context, api household.API) (kernel.Receipt, error) {
			return api.EditPerson(ctx, edit)
		})
		if problem != "" {
			errS.Set(problem)
			return
		}
		done()
	}))
	cancel := ui.UseEvent(Prevent(func() { done() }))

	// Land the cursor in the first field when the modal opens (§6.7).
	ui.UseEffect(func() func() {
		if props.Mode == uistate.MemberEditModePIN {
			focusByID("member-pin-" + props.MemberID)
		} else {
			focusByID("member-edit-" + props.MemberID)
		}
		return nil
	}, true)

	if formProblem != "" {
		return householdProblem("member-form-problem", formProblem)
	}
	if props.Mode == uistate.MemberEditModePIN {
		return ui.CreateElement(memberPINForm, memberPINFormProps{MemberID: props.MemberID, OnDone: done})
	}

	// Custom-field inputs (member-scoped defs), keyed so each owns its hook.
	customInputs := MapKeyed(form.Fields,
		func(d customfields.Def) any { return d.Key },
		func(d customfields.Def) ui.Node {
			return labeledField(d.Label, ui.CreateElement(CustomFieldInput, customFieldInputProps{
				Def: d, Value: customS.Get()[d.Key], OnChange: setCustom,
			}))
		})
	return Form(css.Class("form-grid"), OnSubmit(saveEdit),
		labeledField(uistate.T("members.name"),
			Input(css.Class("field"), Attr("id", "member-edit-"+props.MemberID), Type("text"), Attr("aria-label", uistate.T("members.name")), Placeholder(uistate.T("members.name")), OnInput(onName), uiw.FieldValue(nameS.Get()))),
		// Per-member preferences (§1.19): an optional personal date style and a
		// default account that seeds this member's quick-add. "Inherit" = use the
		// household default.
		labeledField(uistate.T("members.prefDateStyle"),
			uiw.SelectInput(uiw.SelectInputProps{
				Options:   memberDateStyleOptions(),
				Selected:  dateStyleS.Get(),
				OnChange:  func(v string) { dateStyleS.Set(v) },
				AriaLabel: uistate.T("members.prefDateStyle"),
			})),
		labeledField(uistate.T("members.prefDefaultAccount"),
			accountpicker.Picker(accountpicker.Props{
				ID:         "member-default-account-" + props.MemberID,
				Label:      uistate.T("members.prefDefaultAccount"),
				Accounts:   memberEditorAccounts(),
				Selected:   defAcctS.Get(),
				OnChange:   func(id string) { defAcctS.Set(id) },
				ClearLabel: uistate.T("members.prefInherit"),
				LabelFor:   archivedAccountLabel,
			})),
		labeledField(uistate.T("members.roleLabel"),
			uiw.SelectInput(uiw.SelectInputProps{
				Options:   memberRoleOptions(),
				Selected:  roleS.Get(),
				OnChange:  func(v string) { roleS.Set(v) },
				AriaLabel: uistate.T("members.roleLabel"),
				TestID:    "member-edit-role-" + props.MemberID,
			})),
		customInputs,
		If(errS.Get() != "", P(css.Class("notice-danger"), errS.Get())),
		Div(css.Class("modal-sticky-foot"),
			Button(css.Class("btn btn-primary"), Type("submit"), uistate.T("action.save")),
			Button(css.Class("btn"), Type("button"), OnClick(cancel), uistate.T("action.cancel")),
		),
	)
}

// memberEditorAccounts lists the household's accounts for the member's default
// account picker, which hides archived ones unless one is the current default.
func memberEditorAccounts() []domain.Account {
	if app := appstate.Default; app != nil {
		return app.Accounts()
	}
	return nil
}

// archivedAccountLabel marks an archived account, which a picker lists only while
// it is still the chosen one.
func archivedAccountLabel(a domain.Account, base string) string {
	if a.Archived {
		return base + " — " + uistate.T("accounts.archived")
	}
	return base
}

// ── Category editor ───────────────────────────────────────────────────────────

// CategoryEditFormProps drives the category editor flip-modal body.
type CategoryEditFormProps struct {
	CategoryID string
	OnDone     func()
}

// CategoryEditForm edits a category's name, kind, parent, color, and
// deductible flag. Changing the kind resets the parent (a category can only
// nest under its own kind).
func CategoryEditForm(props CategoryEditFormProps) ui.Node {
	app := appstate.Default
	done := props.OnDone
	if done == nil {
		done = func() {}
	}
	var c domain.Category
	found := false
	var cats []domain.Category
	if app != nil {
		cats = app.Categories()
		for _, cc := range cats {
			if cc.ID == props.CategoryID {
				c, found = cc, true
				break
			}
		}
	}

	errS := ui.UseState("")
	nameS := ui.UseState(c.Name)
	kindS := ui.UseState(string(c.Kind))
	parentS := ui.UseState(c.ParentID)
	colorS := ui.UseState(catColor(c.Color))
	deductibleS := ui.UseState(c.Deductible)
	taxLineS := ui.UseState(string(c.TaxLine))
	onName := ui.UseEvent(func(v string) { nameS.Set(v) })
	onColor := ui.UseEvent(func(v string) { colorS.Set(v) })
	onDeductible := ui.UseEvent(func(e ui.Event) { deductibleS.Set(e.IsChecked()) })
	saveEdit := ui.UseEvent(Prevent(func() {
		if app == nil || !found {
			done()
			return
		}
		if n := strings.TrimSpace(nameS.Get()); n != "" {
			c.Name = n
		}
		if k := domain.CategoryKind(kindS.Get()); k.Valid() {
			c.Kind = k
		}
		c.ParentID = parentS.Get()
		c.Color = colorS.Get()
		c.Deductible = deductibleS.Get()
		// The tax line is cleared with the deductible flag rather than kept: a line
		// on a category the household decided is not deductible is a stale answer
		// waiting to be re-counted the next time the flag flips back.
		c.TaxLine = domain.TaxLine(taxLineS.Get())
		if !c.Deductible {
			c.TaxLine = ""
		}
		if err := app.PutCategory(c); err != nil {
			errS.Set(err.Error())
			return
		}
		dataEditSaved()
		done()
	}))
	ui.UseEffect(func() func() {
		focusByID("cat-edit-" + c.ID)
		return nil
	}, true)

	if !found {
		return P(css.Class("empty"), uistate.T("common.notReady"))
	}

	// Parent options: same-kind categories except this one (prevents self-parenting).
	var sameKind []domain.Category
	for _, cc := range cats {
		if string(cc.Kind) == kindS.Get() && cc.ID != c.ID {
			sameKind = append(sameKind, cc)
		}
	}
	parentOpts := []uiw.SelectOption{{Value: "", Label: uistate.T("categories.noParent")}}
	for _, f := range categorytree.Flatten(sameKind) {
		parentOpts = append(parentOpts, uiw.SelectOption{Value: f.Category.ID, Label: uiw.IndentLabel(f.Depth) + f.Category.Name})
	}
	kindOpts := []uiw.SelectOption{
		{Value: string(domain.KindExpense), Label: uistate.T("category.expense")},
		{Value: string(domain.KindIncome), Label: uistate.T("category.income")},
	}
	return Form(css.Class("form-grid"), Attr("id", "category-edit-form"), OnSubmit(saveEdit),
		// Visible label for the name field (C63 labelling gap: placeholder-only
		// is insufficient for screen readers and sighted users who clear the field).
		labeledField(uistate.T("common.name"),
			Input(css.Class("field"), Attr("id", "cat-edit-"+c.ID), Type("text"), Placeholder(uistate.T("common.name")), OnInput(onName), uiw.FieldValue(nameS.Get()))),
		labeledField(uistate.T("categories.kindAria"),
			uiw.SelectInput(uiw.SelectInputProps{
				Options:   kindOpts,
				Selected:  kindS.Get(),
				OnChange:  func(v string) { kindS.Set(v); parentS.Set("") },
				AriaLabel: uistate.T("categories.kindAria"),
			})),
		labeledField(uistate.T("categories.parent"),
			uiw.SelectInput(uiw.SelectInputProps{
				Options:   parentOpts,
				Selected:  parentS.Get(),
				OnChange:  func(v string) { parentS.Set(v) },
				AriaLabel: uistate.T("categories.parent"),
			})),
		labeledField(uistate.T("categories.color"),
			Input(css.Class("color-input"), Type("color"), Attr("title", uistate.T("categories.color")), Attr("aria-label", uistate.T("categories.color")), OnInput(onColor), uiw.FieldValue(colorS.Get()))),
		Label(css.Class("checkbox-label"), Attr("title", uistate.T("categories.deductibleTitle")),
			Input(Type("checkbox"), Attr("id", "cat-edit-deductible-"+c.ID), Attr("aria-label", uistate.T("categories.deductible")), Attr("data-testid", "cat-deductible-"+c.ID), CheckedIf(deductibleS.Get()), OnChange(onDeductible)),
			Text(" "+uistate.T("categories.deductible")),
		),
		// FP-T1e: which Schedule C line this category's spending belongs on.
		//
		// Rendered unconditionally rather than behind the deductible checkbox. The
		// first attempt hid it until the box was ticked, and inside this modal the
		// tick does not trigger a re-render — the checkbox went checked and the
		// picker never appeared, so the whole taxonomy was unreachable. A control
		// that depends on a re-render this surface does not perform is a control
		// that does not exist. Its label says when it applies, and saving clears it
		// on a category that is not deductible, so nothing stale survives.
		labeledField(uistate.T("categories.taxLine"),
			uiw.SelectInput(uiw.SelectInputProps{
				Options:   taxLineOptions(),
				Selected:  taxLineS.Get(),
				OnChange:  func(v string) { taxLineS.Set(v) },
				AriaLabel: uistate.T("categories.taxLine"),
				TestID:    "cat-taxline-" + c.ID,
			})),
		If(errS.Get() != "", P(css.Class("notice-danger"), errS.Get())),
	)
}

// taxLineOptions is the Schedule C taxonomy as a picker (FP-T1e).
//
// The first option is an explicit "not assigned yet" rather than a blank: a blank
// select reads as a value nobody chose, and this one is a real state the report
// counts and surfaces separately. The numbers are those of the newest form; what is
// stored is the key, which stays the same when the form changes.
func taxLineOptions() []uiw.SelectOption {
	opts := []uiw.SelectOption{{Value: "", Label: uistate.T("categories.taxLineNone")}}
	for _, l := range schedulec.Lines {
		opts = append(opts, uiw.SelectOption{Value: l.Key, Label: l.Code + " · " + l.Label})
	}
	return opts
}

// ── Artifact rename ───────────────────────────────────────────────────────────

// ArtifactRenameFormProps drives the artifact rename flip-modal body.
type ArtifactRenameFormProps struct {
	ArtifactID string
	OnDone     func()
}

// ArtifactRenameForm renames one vault file.
func ArtifactRenameForm(props ArtifactRenameFormProps) ui.Node {
	app := appstate.Default
	done := props.OnDone
	if done == nil {
		done = func() {}
	}
	var a domain.Artifact
	found := false
	if app != nil {
		for _, aa := range app.Artifacts() {
			if aa.ID == props.ArtifactID {
				a, found = aa, true
				break
			}
		}
	}

	errS := ui.UseState("")
	nameS := ui.UseState(a.Name)
	onName := ui.UseEvent(func(v string) { nameS.Set(v) })
	saveRename := ui.UseEvent(Prevent(func() {
		if app == nil || !found {
			done()
			return
		}
		n := strings.TrimSpace(nameS.Get())
		if n == "" {
			done()
			return
		}
		a.Name = n
		if err := app.PutArtifact(a); err != nil {
			errS.Set(err.Error())
			return
		}
		dataEditSaved()
		done()
	}))
	ui.UseEffect(func() func() {
		focusByID("artifact-rename-" + a.ID)
		return nil
	}, true)

	if !found {
		return P(css.Class("empty"), uistate.T("common.notReady"))
	}

	return Form(css.Class("form-grid"), Attr("id", "artifact-rename-form"), OnSubmit(saveRename),
		labeledField(uistate.T("artifacts.renameLabel"),
			Input(css.Class("field"), Attr("id", "artifact-rename-"+a.ID), Attr("aria-label", uistate.T("artifacts.renameLabel")), OnInput(onName), Attr("data-testid", "artifact-rename-input"), uiw.FieldValue(nameS.Get()))),
		If(errS.Get() != "", P(css.Class("notice-danger"), errS.Get())),
	)
}
