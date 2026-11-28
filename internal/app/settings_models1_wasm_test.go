// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestAISettingsDescribeServerRouteWithoutRequiringDeviceKey(t *testing.T) {
	pr := prefs.Default()
	pr.ServerURL, pr.ServerToken, pr.BackendDisabled = "https://ai-settings.test", "test-session", false
	var chosenModes []string
	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(uic.CreateElement(func() uic.Node {
		return settingsAIPane(settingsRightProps{
			Pr: pr, AiKey: "device-only-key", CurModel: "gpt-5.4-mini", Models: []string{"gpt-5.4-mini"}, ModelsLoaded: true,
			OnAIMode: func(mode string) { chosenModes = append(chosenModes, mode) },
		})
	})))
	fixture.Stabilize()
	text := fixture.Text()
	for _, want := range []string{uistate.T("settings.aiServerTitle"), uistate.T("settings.aiServerDestination", "ai-settings.test"), uistate.T("settings.aiServerModelLive", 1)} {
		if !strings.Contains(text, want) {
			t.Fatalf("server AI settings omitted %q: %q", want, text)
		}
	}
	if strings.Contains(text, uistate.T("settings.aiNoKey")) || strings.Contains(text, uistate.T("settings.aiModelLive", 1)) {
		t.Fatalf("server AI settings described direct-only requirements: %q", text)
	}
	if findAppTestID(fixture, "input", "settings-ai-server-key") == nil || findAppTestID(fixture, "button", "settings-ai-server-save") == nil {
		t.Fatal("server AI key controls are missing from AI settings")
	}
	if findAppTestID(fixture, "input", "settings-ai-device-key") != nil || findAppTestID(fixture, "input", "settings-ai-base-url") != nil {
		t.Fatal("server mode exposed direct-only key or endpoint controls")
	}
	onBtn := findAppTestID(fixture, "button", "settings-ai-mode-on")
	offBtn := findAppTestID(fixture, "button", "settings-ai-mode-off")
	srvBtn := findAppTestID(fixture, "button", "settings-ai-mode-server")
	if onBtn == nil || offBtn == nil || srvBtn == nil {
		t.Fatal("3-state AI mode controls (off/on/server) are missing")
	}
	if srvBtn.Attr("aria-checked") != "true" {
		t.Fatalf("server button aria-checked = %q, want true", srvBtn.Attr("aria-checked"))
	}
	onBtn.Click()
	offBtn.Click()
	if len(chosenModes) != 2 || chosenModes[0] != aiModeOn || chosenModes[1] != aiModeOff {
		t.Fatalf("chosen modes = %v, want [%q %q]", chosenModes, aiModeOn, aiModeOff)
	}
}

func TestAISettingsDirectRouteHidesServerKeyAndDisablesServerOption(t *testing.T) {
	pr := prefs.Default()
	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(uic.CreateElement(func() uic.Node {
		return settingsAIPane(settingsRightProps{Pr: pr})
	})))
	fixture.Stabilize()
	if findAppTestID(fixture, "input", "settings-ai-device-key") == nil || findAppTestID(fixture, "input", "settings-ai-base-url") == nil {
		t.Fatal("direct AI controls are missing")
	}
	if findAppTestID(fixture, "input", "settings-ai-server-key") != nil || findAppTestID(fixture, "button", "settings-ai-server-save") != nil {
		t.Fatal("direct mode exposed server key controls")
	}
	onBtn := findAppTestID(fixture, "button", "settings-ai-mode-on")
	srvBtn := findAppTestID(fixture, "button", "settings-ai-mode-server")
	if onBtn == nil || onBtn.Attr("aria-checked") != "true" {
		t.Fatal("standalone mode should select On")
	}
	if srvBtn == nil || srvBtn.Attr("aria-disabled") != "true" {
		t.Fatal("Server option must be disabled when no cloud server is connected")
	}
}

func TestAISettingsOffModeShowsDisabledStateAndHidesConfigCards(t *testing.T) {
	pr := prefs.Default()
	pr.AIDisabled = true
	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(uic.CreateElement(func() uic.Node {
		return settingsAIPane(settingsRightProps{Pr: pr, AiKey: "sk-saved"})
	})))
	fixture.Stabilize()
	if findAppTestID(fixture, "button", "settings-ai-mode-off").Attr("aria-checked") != "true" {
		t.Fatal("Off option should be checked when AIDisabled is true")
	}
	if !strings.Contains(fixture.Text(), uistate.T("ai1.heroDisabledTitle")) {
		t.Fatalf("off mode omitted disabled hero title: %q", fixture.Text())
	}
	if findAppTestID(fixture, "input", "settings-ai-device-key") != nil || findAppTestID(fixture, "button", "settings-ai-model") != nil {
		t.Fatal("off mode should hide credential and model controls")
	}
}

func TestAIModelPickerShowsAllSearchesAcceptsCustomAndKeepsReloadSelection(t *testing.T) {
	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(ID("models1-body"), uic.CreateElement(settingsModelPickerTestHost)))
	trigger := findAppTestID(fixture, "button", "settings-ai-model")
	if trigger == nil {
		t.Fatal("model picker trigger button is missing")
	}
	if !containsText(fixture.Text(), "may not work for chat") {
		t.Fatal("picker does not label model types that may not support chat")
	}
	trigger.Click()
	fixture.Stabilize()
	for _, id := range []string{"text-embedding-3-small", "gpt-4o", "whisper-1", "o4-mini"} {
		if !containsText(fixture.Text(), id) {
			t.Errorf("model id %q is missing from the open picker", id)
		}
	}

	search := findAppByID(fixture, "input", "settings-ai-model-picker-search")
	if search == nil {
		t.Fatal("picker search input is missing")
	}
	search.Input("EMBED")
	fixture.Stabilize()
	if !containsText(fixture.Text(), "text-embedding-3-small") || containsText(fixture.Text(), "whisper-1") {
		t.Fatalf("search did not filter models by substring: %q", fixture.Text())
	}

	search.Input("custom-provider/model-x")
	fixture.Stabilize()
	createBtn := findAppByID(fixture, "button", "settings-ai-model-picker-create")
	if createBtn == nil {
		t.Fatal("picker did not offer custom model selection")
	}
	createBtn.Click()
	fixture.Stabilize()
	if !containsText(fixture.Text(), "custom-provider/model-x") {
		t.Fatal("custom selection is not visible in the picker")
	}

	findAppTestID(fixture, "button", "settings-ai-model-reload").Click()
	fixture.Stabilize()
	if !containsText(fixture.Text(), "custom-provider/model-x") || !containsText(fixture.Text(), "not in the latest list") {
		t.Fatalf("selected model was not retained and marked after reload: %q", fixture.Text())
	}
}

func findAppByID(fixture *render.Fixture, tag, id string) *render.QueryNode {
	for _, node := range fixture.AllByTag(tag) {
		if node.Attr("id") == id {
			return node
		}
	}
	return nil
}

func settingsModelPickerTestHost() uic.Node {
	models := uic.UseState([]string{"text-embedding-3-small", "gpt-4o", "whisper-1", "o4-mini"})
	selected := uic.UseState("gpt-4o")
	loaded := uic.UseState(true)
	onRefresh := func() { models.Set([]string{"gpt-4o"}); loaded.Set(true) }
	return settingsAIPane(settingsRightProps{
		AiKey: "test-key", CurModel: selected.Get(), Models: models.Get(), ModelsLoaded: loaded.Get(),
		OnModelSelect:   func(v string) { selected.Set(v) },
		OnRefreshModels: onRefresh,
	})
}

func containsText(text, fragment string) bool {
	return strings.Contains(text, fragment)
}
