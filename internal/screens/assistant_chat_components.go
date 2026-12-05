// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/chatpolish"
	"github.com/monstercameron/CashFlux/internal/icon"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// assistantAskHeaderProps are the already-resolved presentation and actions for
// the Ask header. The component owns only its event hooks; state stays with the
// Insights controller.
type assistantAskHeaderProps struct {
	IsLive           bool
	AuthRejected     bool
	AuthVerified     bool
	ModelLabel       string
	PrivacyLabel     string
	ShowKeyCallout   bool
	NotesCount       int
	ControlsOpen     bool
	AsideOpen        bool
	OnNewChat        func()
	OnToggleControls func()
	OnToggleAside    func()
	OnTogglePrivacy  func()
	OnOpenAISettings func()
}

// assistantAskHeader renders the Ask workspace StatusHero: tone-accented live
// or on-device status, mode & privacy pills, ActionButton toolbar, and an
// inline Callout notice when AI is not yet configured.
func assistantAskHeader(p assistantAskHeaderProps) ui.Node {
	heroTone := uiw.StatusHeroWarn
	modePillTone := uiw.PillAttention
	modePillLabel := uistate.T("ask1.modePillLocal")
	subtitle := uistate.T("ask1.heroSubLocal")
	if p.IsLive && p.AuthRejected {
		heroTone = uiw.StatusHeroWarn
		modePillTone = uiw.PillAttention
		modePillLabel = uistate.T("ask1.modePillRejected")
		subtitle = uistate.T("ask1.heroSubRejected", p.ModelLabel)
	} else if p.IsLive {
		heroTone = uiw.StatusHeroPositive
		modePillTone = uiw.PillPositive
		modePillLabel = uistate.T("ask1.modePillLive")
		if p.AuthVerified {
			modePillLabel = uistate.T("ask1.modePillVerified")
		}
		subtitle = uistate.T("ask1.heroSubLive", p.ModelLabel)
	}
	notesLabel := uistate.T("assistant.notesDrawer")
	if p.NotesCount > 0 {
		notesLabel = uistate.T("ask1.notesCount", p.NotesCount)
	}

	pills := []ui.Node{
		uiw.Pill(uiw.PillProps{
			Label:  modePillLabel,
			Tone:   modePillTone,
			TestID: "assistant-mode-pill",
		}),
	}
	if p.PrivacyLabel != "" {
		pills = append(pills, uiw.Pill(uiw.PillProps{
			Label:   p.PrivacyLabel,
			Tone:    uiw.PillNeutral,
			Icon:    icon.Lock,
			Title:   uistate.T("insights.privacyLabel"),
			OnClick: p.OnTogglePrivacy,
		}))
	}

	settingsCls := "btn-sm"
	if p.ControlsOpen {
		settingsCls += " is-active"
	}
	asideCls := "btn-sm ask-aside-toggle"
	if p.AsideOpen {
		asideCls += " is-active"
	}

	actions := Div(css.Class("ask-hero-actions"),
		If(p.IsLive && p.AuthRejected && p.OnOpenAISettings != nil, uiw.ActionButton(uiw.ActionButtonProps{
			Label:   uistate.T("ask1.openAISettings"),
			Kind:    uiw.ActionPrimary,
			TestID:  "assistant-open-ai-settings",
			Class:   "btn-sm",
			OnClick: p.OnOpenAISettings,
		})),
		uiw.ActionButton(uiw.ActionButtonProps{
			Label:   uistate.T("insights.newChat"),
			TestID:  "assistant-new-chat",
			Kind:    uiw.ActionPrimary,
			Class:   "btn-sm",
			OnClick: p.OnNewChat,
		}),
		uiw.ActionButton(uiw.ActionButtonProps{
			Label:    uistate.T("assistant.chatSettings"),
			TestID:   "assistant-settings-toggle",
			Kind:     uiw.ActionQuiet,
			Class:    settingsCls,
			Expanded: &p.ControlsOpen,
			Controls: "ask-settings-drawer",
			OnClick:  p.OnToggleControls,
		}),
		uiw.ActionButton(uiw.ActionButtonProps{
			Label:    notesLabel,
			TestID:   "assistant-aside-toggle",
			Kind:     uiw.ActionQuiet,
			Class:    asideCls,
			Expanded: &p.AsideOpen,
			OnClick:  p.OnToggleAside,
		}),
	)

	var notice ui.Node
	if p.ShowKeyCallout {
		notice = uiw.Callout(uiw.CalloutProps{
			Tone:   uiw.CalloutWarn,
			TestID: "assistant-keynote",
			Body:   Span(uistate.T("insights.keyHint")),
			Action: uiw.ActionButton(uiw.ActionButtonProps{
				Label:   uistate.T("nav.settings"),
				Kind:    uiw.ActionQuiet,
				Class:   "btn-sm",
				OnClick: func() { uistate.OpenGlobalSettingsAt("ai") },
			}),
		})
	}

	return uiw.StatusHero(uiw.StatusHeroProps{
		Tone:     heroTone,
		Title:    uistate.T("assistant.agentTitle"),
		Subtitle: subtitle,
		Pills:    pills,
		Action:   actions,
		Notice:   notice,
		TestID:   "assistant-ask-hero",
	})
}

// assistantChatThreadProps contains prepared turns and the controller's actions.
// The thread does not read app state or perform conversation mutations.
type assistantChatThreadProps struct {
	Turns      []chatTurn
	Model      string
	Loading    bool
	Streaming  string
	OnDelete   func(string)
	OnRetry    func()
	OnEdit     func(id, text string)
	OnPin      func(string) bool
	OnFeedback func(id string, feedback chatpolish.Feedback)
}

// assistantChatThread renders keyed turns and the in-flight response. Existing
// bubble components own their row hooks; retries remain available only on the
// latest turn while the request is idle.
func assistantChatThread(p assistantChatThreadProps) ui.Node {
	lastID := ""
	if n := len(p.Turns); n > 0 {
		lastID = p.Turns[n-1].ID
	}
	retryFor := func(tid string) func() {
		if tid == lastID && !p.Loading {
			return p.OnRetry
		}
		return nil
	}

	return Div(Attr("id", "cf-chat-thread"), css.Class("chat-thread", tw.Flex, tw.FlexCol, tw.Gap4),
		Attr("role", "log"), Attr("aria-live", "polite"), Attr("aria-busy", ariaBool(p.Loading)),
		MapKeyed(p.Turns,
			func(t chatTurn) any { return t.ID },
			func(t chatTurn) ui.Node {
				if t.Role == "user" {
					return ui.CreateElement(UserBubble, userBubbleProps{
						ID: t.ID, Text: t.Text, OnDelete: p.OnDelete, OnRetry: retryFor(t.ID), OnEdit: p.OnEdit,
					})
				}
				if t.Role == "afford" {
					return ui.CreateElement(AffordResultBubble, affordResultBubbleProps{ID: t.ID, HTML: t.Text, OnDelete: p.OnDelete})
				}
				return ui.CreateElement(AssistantBubble, asstBubbleProps{
					ID: t.ID, Text: t.Text, Usage: t.Usage, Model: p.Model, Sources: t.Sources, Feedback: t.Feedback,
					OnPin: p.OnPin, OnDelete: p.OnDelete, OnRetry: retryFor(t.ID), OnFeedback: p.OnFeedback,
				})
			},
		),
		If(p.Loading && strings.TrimSpace(p.Streaming) == "", Div(css.Class(tw.Flex, tw.JustifyStart),
			Div(css.Class("chat-row-agent"),
				Div(css.Class("chat-avatar"), Attr("aria-hidden", "true"), "✦"),
				Div(css.Class("insights-thinking chat-thinking", tw.FontSM, tw.TextFaint), uistate.T("insights.thinking")),
			),
		)),
		If(p.Loading && strings.TrimSpace(p.Streaming) != "",
			ui.CreateElement(StreamingBubble, streamingBubbleProps{Text: p.Streaming})),
	)
}
