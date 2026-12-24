// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"syscall/js"

	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

type cloudActionKind uint8

const (
	cloudActionQuiet cloudActionKind = iota
	cloudActionPrimary
	cloudActionDanger
)

type cloudActionProps struct {
	Label, TestID string
	OnClick       func()
	Disabled      bool
	Kind          cloudActionKind
}

// cloudAction delegates to the shared uiw.ActionButton so every Cloud action
// owns its click hook safely inside conditional slots and loops.
func cloudAction(p cloudActionProps) uic.Node {
	kind := uiw.ActionQuiet
	switch p.Kind {
	case cloudActionPrimary:
		kind = uiw.ActionPrimary
	case cloudActionDanger:
		kind = uiw.ActionDanger
	}
	return uiw.ActionButton(uiw.ActionButtonProps{
		Label:    p.Label,
		TestID:   p.TestID,
		Kind:     kind,
		Disabled: p.Disabled,
		OnClick:  p.OnClick,
	})
}

type cloudStatusProps struct {
	Facts                           cloudFacts
	Step                            cloudStep
	Arrived                         int
	Replaced                        int
	LastSync, Device, Peers, Server string
	Detail                          string
	Action                          uic.Node
	OnActivity                      func()
	OnCopies                        func()
}

func cloudStatusView(p cloudStatusProps) uic.Node {
	title, hint := cloudFace(p.Facts, p.Step)
	tone := cloudHeroTone(p.Facts, p.Step)

	var pills []uic.Node
	if p.Facts.Protected {
		pills = append(pills, uiw.Pill(uiw.PillProps{Label: uistate.T("cloud1.encrypted"), Tone: uiw.PillPositive}))
	}
	if p.Facts.Pending > 0 {
		pills = append(pills, uiw.Pill(uiw.PillProps{Label: uistate.T("sync.pendingCount", p.Facts.Pending), Tone: uiw.PillAttention}))
	}

	var notice uic.Node
	if cloudShowDetailCallout(p.Facts, p.Step, p.Detail) {
		calloutTone := uiw.CalloutWarn
		if tone == uiw.StatusHeroDanger {
			calloutTone = uiw.CalloutDanger
		}
		notice = uiw.Callout(uiw.CalloutProps{
			Tone:   calloutTone,
			Body:   Span(p.Detail),
			TestID: "sync-status-detail",
		})
	}

	var footer uic.Node
	if p.Step == cloudOff {
		footer = P(css.Class(tw.FontXS, tw.TextDim), uistate.T("cloud1.thisDevice", p.Device))
	} else {
		var arrivedLine uic.Node
		if p.Step == cloudDone && p.Arrived > 0 {
			text := uistate.T("cloud1.arrivedMany", p.Arrived)
			if p.Arrived == 1 {
				text = uistate.T("cloud1.arrivedOne")
			}
			var activityLink uic.Node
			if p.OnActivity != nil {
				activityLink = uic.CreateElement(cloudAction, cloudActionProps{
					Label:   uistate.T("cloud1.viewActivity"),
					TestID:  "sync-arrived-activity",
					Kind:    cloudActionQuiet,
					OnClick: p.OnActivity,
				})
			}
			arrivedLine = Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.Gap2), Attr("data-testid", "sync-arrived-status"),
				Span(css.Class(tw.FontXS, tw.TextDim), text),
				activityLink,
			)
		}
		var replacedLine uic.Node
		if p.Step == cloudDone && p.Replaced > 0 {
			text := uistate.T("cloud1.replacedMany", p.Replaced)
			if p.Replaced == 1 {
				text = uistate.T("cloud1.replacedOne")
			}
			var copiesLink uic.Node
			if p.OnCopies != nil {
				copiesLink = uic.CreateElement(cloudAction, cloudActionProps{
					Label:   uistate.T("cloud1.viewCopies"),
					TestID:  "sync-replaced-copies",
					Kind:    cloudActionQuiet,
					OnClick: p.OnCopies,
				})
			}
			replacedLine = Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.Gap2), Attr("data-testid", "sync-replaced-status"),
				Span(css.Class(tw.FontXS, tw.TextDim), text),
				copiesLink,
			)
		}
		footer = Fragment(
			cloudStatusPipeline(p, tone),
			arrivedLine,
			replacedLine,
			If(p.Peers != "", P(css.Class(tw.FontXS, tw.TextDim), p.Peers)),
		)
	}

	return uiw.StatusHero(uiw.StatusHeroProps{
		Tone:     tone,
		Title:    uistate.T(title),
		Subtitle: uistate.T(hint),
		Pills:    pills,
		Action:   p.Action,
		Notice:   notice,
		Footer:   footer,
		TestID:   "sync-status-card",
		Class:    "cloud-status",
	})
}

func cloudStatusPipeline(p cloudStatusProps, heroTone string) uic.Node {
	deviceDetail := uistate.T("cloud1.pipelineNoPending")
	deviceTone := uiw.PipelinePositive
	if p.Facts.Pending > 0 {
		deviceDetail = uistate.T("sync.pendingCount", p.Facts.Pending)
		deviceTone = uiw.PipelineAccent
	} else if heroTone == uiw.StatusHeroWarn || heroTone == uiw.StatusHeroDanger {
		deviceTone = uiw.PipelineNeutral
	}

	protValue := uistate.T("cloud1.pipelineLocked")
	protDetail := uistate.T("cloud1.pipelineNeedsPasscode")
	protTone := uiw.PipelineWarn
	if p.Facts.Protected {
		protValue = uistate.T("cloud1.pipelineUnlocked")
		protDetail = uistate.T("cloud1.pipelineEncryptedSub")
		protTone = uiw.PipelinePositive
	}

	serverValue := p.Server
	if serverValue == "" {
		serverValue = uistate.T("cloud1.pipelineServerUnset")
	}
	serverDetail := uistate.T("cloud1.pipelineNotSynced")
	if p.LastSync != "" {
		serverDetail = uistate.T("sync.lastSynced", p.LastSync)
	}
	serverTone := uiw.PipelineNeutral
	switch heroTone {
	case uiw.StatusHeroPositive:
		serverTone = uiw.PipelinePositive
	case uiw.StatusHeroAccent:
		serverTone = uiw.PipelineAccent
	case uiw.StatusHeroWarn:
		serverTone = uiw.PipelineWarn
	case uiw.StatusHeroDanger:
		serverTone = uiw.PipelineDanger
	}

	return uiw.Pipeline(uiw.PipelineProps{
		AriaLabel: uistate.T("cloud1.title"),
		TestID:    "cloud-sync-pipeline",
		Nodes: []uiw.PipelineNode{
			{Label: uistate.T("cloud1.pipelineDevice"), Value: p.Device, Detail: deviceDetail, Tone: deviceTone},
			{Label: uistate.T("cloud1.pipelineProtection"), Value: protValue, Detail: protDetail, Tone: protTone},
			{Label: uistate.T("cloud1.pipelineServer"), Value: serverValue, Detail: serverDetail, Tone: serverTone},
		},
	})
}

type cloudSetupProps struct {
	Step                          cloudStep
	Where, SignIn, Protect, First uic.Node
}

// Hosted pages already selected their own server and passed the account gate.
// Settings only asks for the remaining device protection and first sync tasks.
type cloudHostedSetupProps struct {
	Step           cloudStep
	Protect, First uic.Node
}

func cloudHostedSetupView(p cloudHostedSetupProps) uic.Node {
	var body uic.Node
	switch p.Step {
	case cloudProtect:
		body = p.Protect
	case cloudFirst:
		body = p.First
	default:
		return Fragment()
	}
	cur := cloudStepIndex(p.Step)
	steps := []uiw.StepperItem{
		{Key: "where", Label: uistate.T("cloud1.stepHostedServer"), State: uiw.StepDone},
		{Key: "signin", Label: uistate.T("cloud1.stepHostedSignedIn"), State: uiw.StepDone},
		{Key: "protect", Label: uistate.T("cloud1.step.protect"), State: cloudStepperState(2, cur)},
		{Key: "first", Label: uistate.T("cloud1.step.first"), State: cloudStepperState(3, cur)},
	}
	return uiw.Card(uiw.CardProps{
		ClassParts: []any{"cloud-setup"},
		Attrs:      []any{Attr("aria-label", uistate.T("cloud1.step."+string(p.Step)))},
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap4),
			uiw.Stepper(uiw.StepperProps{Steps: steps, AriaLabel: uistate.T("cloud1.progress")}),
			body,
		),
	})
}

func cloudSetupView(p cloudSetupProps) uic.Node {
	id := uic.UseId()
	uic.UseEffect(func() func() {
		doc := js.Global().Get("document")
		if doc.Truthy() && doc.Get("getElementById").Type() == js.TypeFunction {
			if section := doc.Call("getElementById", id); section.Truthy() && section.Get("focus").Type() == js.TypeFunction {
				section.Call("focus", map[string]any{"preventScroll": true})
			}
		}
		return nil
	}, string(p.Step))
	cur := cloudStepIndex(p.Step)
	ordered := []cloudStep{cloudWhere, cloudSignIn, cloudProtect, cloudFirst}
	items := make([]uiw.StepperItem, 0, len(ordered))
	for i, s := range ordered {
		items = append(items, uiw.StepperItem{
			Key:   string(s),
			Label: uistate.T("cloud1.step." + string(s)),
			State: cloudStepperState(i, cur),
		})
	}
	return uiw.Card(uiw.CardProps{
		ClassParts: []any{"cloud-setup"},
		Attrs:      []any{ID(id), Attr("tabindex", "-1"), Attr("aria-label", uistate.T("cloud1.step."+string(p.Step)))},
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap4),
			uiw.Stepper(uiw.StepperProps{Steps: items, AriaLabel: uistate.T("cloud1.progress")}),
			If(p.Step == cloudWhere, p.Where), If(p.Step == cloudSignIn, p.SignIn),
			If(p.Step == cloudProtect, p.Protect), If(p.Step == cloudFirst, p.First),
		),
	})
}

func cloudStepperState(index, current int) uiw.StepState {
	switch {
	case current > index:
		return uiw.StepDone
	case current == index:
		return uiw.StepCurrent
	default:
		return uiw.StepUpcoming
	}
}

type cloudProtectionProps struct {
	Protected                      bool
	OnProtect, OnPasskey, OnBackup func()
}

func cloudProtectionView(p cloudProtectionProps) uic.Node {
	var badge uic.Node
	if p.Protected {
		badge = uiw.Pill(uiw.PillProps{Label: uistate.T("cloud1.encrypted"), Tone: uiw.PillPositive})
	}
	var rows []uic.Node
	if p.Protected {
		rows = append(rows, uiw.SettingRow(uiw.SettingRowProps{
			Title:       uistate.T("cloud1.passkeysTitle"),
			Description: uistate.T("cloud1.passkeysDesc"),
			Action:      uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("webauthn.manageBtn"), TestID: "cloud-passkeys", OnClick: p.OnPasskey}),
		}))
	}
	rows = append(rows, uiw.SettingRow(uiw.SettingRowProps{
		Title:       uistate.T("cloud1.backupTitle"),
		Description: uistate.T("cloud1.backupDesc"),
		Action:      uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("cloud1.backup"), TestID: "cloud-backup", OnClick: p.OnBackup}),
	}))
	return uiw.Card(uiw.CardProps{
		TestID:     "cloud-protection",
		ClassParts: []any{"cloud-protection"},
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("cloud1.step.protect")),
			badge,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			If(!p.Protected, uiw.Callout(uiw.CalloutProps{
				Tone:   uiw.CalloutWarn,
				Title:  uistate.T("cloud1.protectHint"),
				Body:   Span(uistate.T("cloud1.encryptExplanation")),
				Action: uic.CreateElement(cloudAction, cloudActionProps{Label: uistate.T("cloud1.protectAction"), TestID: "sync-enable-passcode", Kind: cloudActionPrimary, OnClick: p.OnProtect}),
			})),
			If(p.Protected, P(css.Class(tw.FontMD, tw.TextDim), uistate.T("cloud1.encryptExplanation"))),
			uiw.SettingList(rows...),
			uiw.Callout(uiw.CalloutProps{
				Tone:  uiw.CalloutInfo,
				Title: uistate.T("cloud1.recoveryTitle"),
				Body: Fragment(
					P(css.Class(tw.FontXS, tw.TextDim), uistate.T("cloud1.recoveryHint")),
					P(css.Class(tw.FontXS, tw.TextDim), uistate.T("cloud1.recoveryLimit")),
				),
			}),
		),
	})
}

type cloudDisclosureProps struct {
	Title, TestID string
	Body          uic.Node
}

func cloudDisclosure(p cloudDisclosureProps) uic.Node {
	return uiw.Card(uiw.CardProps{
		ClassParts: []any{"cloud-disclosure"},
		Body: uiw.Disclosure(uiw.DisclosureProps{
			TestID:  p.TestID,
			Summary: Span(css.Class(tw.FontMD, tw.FontSemibold), p.Title),
			Body:    Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3, tw.Mt3), p.Body),
		}),
	})
}
