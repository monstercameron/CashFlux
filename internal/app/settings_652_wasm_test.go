// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestFreshnessRowIgnoresEmptyInputAndRevertsOnRefusal(t *testing.T) {
	var calls []int
	errMsg := ""

	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(uic.CreateElement(func() uic.Node {
		return uic.CreateElement(freshnessRow, freshnessRowProps{
			Label:   "Checking",
			TypeKey: string(domain.TypeChecking),
			Days:    30,
			OnSet: func(_ string, days int) string {
				calls = append(calls, days)
				return errMsg
			},
		})
	})))
	f.Stabilize()

	input := f.AllByTag("input")[0]
	if got := input.Attr("data-cf-value"); got != "30" {
		t.Fatalf("initial value = %q, want 30", got)
	}

	// Clearing the field while typing must not save 0.
	input.Input("")
	f.Stabilize()
	if len(calls) != 0 {
		t.Fatalf("clearing input triggered save: %v", calls)
	}

	// Leaving the field empty must be refused inline with the kernel message and revert.
	input.Change("")
	f.Stabilize()
	if len(calls) != 0 {
		t.Fatalf("committing empty input triggered save: %v", calls)
	}
	if got := input.Attr("data-cf-value"); got != "30" {
		t.Fatalf("after empty commit value = %q, want 30", got)
	}
	errNode := findAppTestID(f, "p", "freshness-error-checking")
	if errNode == nil || errNode.Attr("role") != "alert" || errNode.Text() != uistate.T("settings.problem.days") {
		t.Fatalf("inline error = %v, want role=alert with %q", errNode, uistate.T("settings.problem.days"))
	}

	// Refused save shows the error inline and reverts the field back to the stored value.
	errMsg = uistate.T("kernel.forbidden")
	input.Input("45")
	f.Stabilize()
	input.Change("45")
	f.Stabilize()
	if len(calls) != 1 || calls[0] != 45 {
		t.Fatalf("calls = %v, want [45]", calls)
	}
	if got := input.Attr("data-cf-value"); got != "30" {
		t.Fatalf("after refused save value = %q, want 30", got)
	}
	errNode = findAppTestID(f, "p", "freshness-error-checking")
	if errNode == nil || errNode.Text() != errMsg {
		t.Fatalf("inline error after refusal = %v, want %q", errNode, errMsg)
	}

	// Explicit 0 maps to settings.AgeNever for the kernel command and clears the error.
	errMsg = ""
	input.Input("0")
	f.Stabilize()
	input.Change("0")
	f.Stabilize()
	if len(calls) != 2 || calls[1] != settings.AgeNever {
		t.Fatalf("calls = %v, want [45 %d]", calls, settings.AgeNever)
	}
	if findAppTestID(f, "p", "freshness-error-checking") != nil {
		t.Fatal("inline error remained after valid save")
	}
}

func TestFreshnessUsesKernelSetAgeChecksForViewer(t *testing.T) {
	a, _ := commandUndoFixture(t)
	role := domain.RoleOwner
	a.SetActiveRoleFunc(func() domain.MemberRole { return role })

	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Settings.SetAge(context.Background(), string(domain.TypeChecking), 21); err != nil {
		t.Fatalf("owner SetAge(21): %v", err)
	}

	role = domain.RoleViewer
	if _, err := host.Settings.SetAge(context.Background(), string(domain.TypeChecking), 45); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("viewer SetAge(45) = %v, want ErrForbidden", err)
	}
	if got := a.Settings().FreshnessOverrides[string(domain.TypeChecking)]; got != 21 {
		t.Fatalf("viewer changed freshness override to %d, want 21", got)
	}

	role = domain.RoleOwner
	if _, err := host.Settings.SetAge(context.Background(), string(domain.TypeChecking), 0); err == nil {
		t.Fatal("SetAge(0) succeeded, want ProblemDays refusal")
	}
	if _, err := host.Settings.SetAge(context.Background(), string(domain.TypeChecking), settings.AgeNever); err != nil {
		t.Fatalf("owner SetAge(AgeNever): %v", err)
	}
	if got := a.Settings().FreshnessOverrides[string(domain.TypeChecking)]; got != settings.AgeNever {
		t.Fatalf("freshness override = %d, want %d", got, settings.AgeNever)
	}
}

func TestAppLockSetupPanelPreloadsSavedMinutesAndHint(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(uic.CreateElement(appLockSetupPanel, appLockSetupPanelProps{
		Initial: applock.Config{Enabled: true, AutoLockMinutes: 15, Hint: "birth year"},
	})))
	f.Stabilize()

	if got := f.ByID("cf-al-mins").Attr("data-cf-value"); got != "15" {
		t.Fatalf("auto-lock minutes = %q, want 15", got)
	}
	if got := f.ByID("cf-al-hint").Attr("data-cf-value"); got != "birth year" {
		t.Fatalf("hint = %q, want %q", got, "birth year")
	}
}

func TestSettingsDataPaneMarksExportButtonForSpotlight(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(uic.CreateElement(func() uic.Node {
		return settingsDataPane(settingsRightProps{})
	})))
	f.Stabilize()

	if findAppTestID(f, "button", "settings-export") == nil {
		t.Fatal("Export JSON button is missing data-testid=settings-export")
	}
}
