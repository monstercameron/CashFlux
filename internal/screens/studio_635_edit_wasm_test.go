// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/workflow"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestCustomFieldsEditInPlace(t *testing.T) {
	app := widgetBuilderHostApp(t)
	if err := app.Store().PutSettings(store.Settings{BaseCurrency: "USD"}); err != nil {
		t.Fatalf("PutSettings: %v", err)
	}
	orig := customfields.Def{ID: "cf-1", EntityType: "account", Key: "bank_code", Label: "Bank code", Type: customfields.TypeText}
	if err := app.PutCustomFieldDef(orig); err != nil {
		t.Fatalf("PutCustomFieldDef: %v", err)
	}

	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(func(struct{}) ui.Node { return CustomFieldsManager() }, struct{}{}))

	byTestID(f, "button", "fld-menu-btn-cf-1").Click()
	byTestID(f, "button", "fld-edit-btn-cf-1").Click()

	// Find label input inside the composer form (placeholder cf.labelPlaceholder).
	var labelInput *render.QueryNode
	for _, el := range f.AllByTag("input") {
		if el.Attr("placeholder") == uistate.T("cf.labelPlaceholder") {
			labelInput = el
			break
		}
	}
	if labelInput == nil {
		t.Fatal("label input not found in custom fields composer")
	}
	labelInput.Dispatch("oninput", render.Event{Value: "Routing code"})

	forms := f.AllByTag("form")
	if len(forms) == 0 {
		t.Fatal("composer form not found")
	}
	forms[0].Dispatch("onsubmit", render.Event{})

	defs := app.CustomFieldDefs()
	if len(defs) != 1 || defs[0].ID != "cf-1" || defs[0].Label != "Routing code" {
		t.Fatalf("expected single updated field cf-1/Routing code, got %+v", defs)
	}
}

func TestStudioDesignerUpdatesPublishedTileInPlace(t *testing.T) {
	app := widgetBuilderHostApp(t)
	if err := app.Store().PutSettings(store.Settings{BaseCurrency: "USD"}); err != nil {
		t.Fatalf("PutSettings: %v", err)
	}

	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(studioDesignerPanel, studioDesignerPanelProps{}))

	publishBtn := workflowHostButton(f, uistate.T("studio.publish"))
	if publishBtn == nil {
		t.Fatal("publish button not found")
	}
	publishBtn.Click()

	var tiles []domain.Placement
	for _, p := range app.Placements("dashboard") {
		if strings.HasPrefix(p.ID, userSpecPrefix) {
			tiles = append(tiles, p)
		}
	}
	if len(tiles) != 1 {
		t.Fatalf("expected 1 published tile, got %d", len(tiles))
	}
	firstID := tiles[0].ID

	// Update title and save again — must update the same tile in place.
	var titleInput *render.QueryNode
	for _, el := range f.AllByTag("input") {
		if el.Attr("value") == "My widget" || el.Attr("data-cf-value") == "My widget" {
			titleInput = el
			break
		}
	}
	if titleInput == nil {
		t.Fatal("designer title input not found")
	}
	titleInput.Dispatch("oninput", render.Event{Value: "Cash summary"})

	saveBtn := workflowHostButton(f, uistate.T("action.save"))
	if saveBtn == nil {
		t.Fatal("save button not shown after publishing tile")
	}
	saveBtn.Click()

	tiles = nil
	for _, p := range app.Placements("dashboard") {
		if strings.HasPrefix(p.ID, userSpecPrefix) {
			tiles = append(tiles, p)
		}
	}
	if len(tiles) != 1 || tiles[0].ID != firstID || tiles[0].Spec.Title != "Cash summary" {
		t.Fatalf("expected single updated tile %s/Cash summary, got %+v", firstID, tiles)
	}
}

func TestWorkflowRowEditLoadsFullComposer(t *testing.T) {
	workflowHostApp(t)
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatalf("uistate.Kernel: %v", err)
	}
	startDay := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	if _, err := host.OldWorkflows.Add(context.Background(), workflows.OldDraft{
		ID:       "wf-edit-1",
		Name:     "Monthly check",
		Enabled:  true,
		Trigger:  workflow.TriggerScheduled,
		Cadence:  domain.CadenceMonthly,
		FirstDay: startDay,
		Actions:  []workflows.OldAction{{Kind: workflow.ActionNotify, Message: "Review budget"}},
	}); err != nil {
		t.Fatalf("OldWorkflows.Add: %v", err)
	}

	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(func(struct{}) ui.Node { return Workflows() }, struct{}{}))

	byTestID(f, "button", "wf-menu-btn-wf-edit-1").Click()
	editBtn := workflowHostButton(f, uistate.T("action.edit"))
	if editBtn == nil {
		t.Fatal("Edit menu item not found")
	}
	editBtn.Click()

	cadenceSel := byTestID(f, "select", "wf-draft-cadence")
	if cadenceSel == nil {
		t.Fatal("composer did not load scheduled workflow cadence")
	}
	cadenceSel.Dispatch("onchange", render.Event{Value: string(domain.CadenceQuarterly)})
	dayInput := byTestID(f, "input", "wf-draft-firstday")
	if dayInput == nil {
		t.Fatal("composer missing next run day input")
	}
	dayInput.Dispatch("oninput", render.Event{Value: "2027-02-20"})

	saveBtn := workflowHostButton(f, uistate.T("action.save"))
	if saveBtn == nil {
		t.Fatal("composer Save button not shown while editing workflow")
	}
	saveBtn.Click()

	page, err := host.OldWorkflows.Page(context.Background())
	if err != nil {
		t.Fatalf("OldWorkflows.Page: %v", err)
	}
	var got *workflows.OldDraft
	for i := range page.Workflows {
		if page.Workflows[i].Draft.ID == "wf-edit-1" {
			got = &page.Workflows[i].Draft
		}
	}
	if got == nil {
		t.Fatal("edited workflow not found")
	}
	if got.Cadence != domain.CadenceQuarterly {
		t.Fatalf("Cadence = %q, want quarterly", got.Cadence)
	}
	if got.FirstDay.Format(time.DateOnly) != "2027-02-20" {
		t.Fatalf("FirstDay = %s, want 2027-02-20", got.FirstDay.Format(time.DateOnly))
	}
}
