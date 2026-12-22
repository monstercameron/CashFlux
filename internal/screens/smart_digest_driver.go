// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package screens — SmartDigestDriver and SmartDigestSection implement the
// SMART proactive digest: a cadence-driven summary posted to the notification
// feed. The driver is a headless component mounted ONCE in the app Shell so
// its UseEffect hook is always at a constant depth (On*-hooks-in-loops rule).
package screens

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/smartdigest"
	"github.com/monstercameron/CashFlux/internal/smartengine"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// digestCode is the stable catalog code for the proactive digest feature.
const digestCode = "SMART-DIGEST"

// SmartDigestDriver is a headless component (renders nothing) that fires the
// proactive digest when it is due. Mounting it once in the Shell ensures the
// hook tree depth is constant.
//
// Guard conditions (ALL must hold to post a digest):
//  1. The feature is enabled in SMART settings.
//  2. The density dial is not Off (Off silences all proactive surfaces).
//  3. The feature's cadence is Due(lastRun, now, dataChanged=false, appOpen=true).
//  4. There are active insights to summarise (empty → nothing to say).
//  5. The period key has not already been delivered (DeliveredLog dedup).
//
// The driver stamps LastRun BEFORE building the digest so the effect-key
// (which embeds LastRun) changes immediately, preventing re-entry within the
// same cadence window — at most one digest per due window.
func SmartDigestDriver(_ struct{}) ui.Node {
	_ = uistate.UseDataRevision().Get() // re-render on data/settings change

	settings := uistate.LoadSmartSettings()
	cad := settings.CadenceFor(digestCode)
	last := settings.LastRunAt(digestCode)

	// Effect key: changes when LastRun changes (after the stamp), so the effect
	// cannot re-enter within the same cadence window.
	effectKey := "smart-digest|" + string(cad) + "|" + strconv.FormatInt(last.Unix(), 10)

	ui.UseEffect(func() func() {
		// Re-read inside the effect — render-time reads can be stale.
		s := uistate.LoadSmartSettings()
		if !s.IsEnabled(digestCode) {
			return nil
		}
		if s.DensityOrDefault() == smart.DensityOff {
			return nil
		}

		cadInner := s.CadenceFor(digestCode)
		lastInner := s.LastRunAt(digestCode)
		now := time.Now()

		// Due check — appOpen=true so on_open cadence fires on each mount.
		if !cadInner.Due(lastInner, now, false, true) {
			return nil
		}

		app := appstate.Default
		if app == nil {
			return nil
		}

		// Stamp BEFORE building — changes the effect key so we cannot re-enter.
		uistate.MarkSmartRun(digestCode, now)

		// Gather active insights from all enabled engines (all pages).
		weekStart := uistate.CurrentPrefs().WeekStartWeekday()
		in := buildSmartInput(app, weekStart)
		allInsights := smartengine.Run(in, s)

		// Load the delivered log from persisted storage.
		deliveredLog := uistate.LoadDigestDeliveredLog()

		// Build the digest. Returns ok=false when empty or already delivered.
		item, ok := smartdigest.Build(allInsights, now, cadInner, deliveredLog)
		if !ok {
			return nil
		}

		// Persist the updated delivered log (marks this period as delivered).
		uistate.SaveDigestDeliveredLog(deliveredLog)

		// The kernel ignores a digest that was posted before.
		notifyRun(func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Notifications.Post(ctx, notifications.Note{
				ID: item.ID, Severity: notifications.Info, Title: notifications.Text{Fallback: item.Title}, Body: notifications.Text{Fallback: item.Body},
			})
			return err
		})

		return nil
	}, effectKey)

	return Fragment()
}

// --- /smart hub UI -----------------------------------------------------------

// digestRowProps carries the opt-in and cadence state for the digest control row.
type digestRowProps struct {
	On  bool
	Cad smart.Cadence
}

// smartDigestRow is the interactive row for the digest: toggle on the right,
// cadence picker in between when enabled. Its own component so the On* hooks
// (UseEvent for cadence) sit at stable positions.
func smartDigestRow(props digestRowProps) ui.Node {
	rev := uistate.UseDataRevision()

	onChange := func(on bool) {
		uistate.SetSmartFeatureEnabled(digestCode, on)
		rev.Set(rev.Get() + 1)
	}
	onCadence := ui.UseEvent(func(v string) {
		uistate.SetSmartCadence(digestCode, smart.Cadence(v))
		rev.Set(rev.Get() + 1)
	})

	// Digest-appropriate cadences: On app open, Daily, Weekly, Monthly.
	// Live/Manual are excluded — Live would post on every render (too noisy);
	// Manual never auto-fires (defeating the purpose of a proactive digest).
	digestCadences := []smart.Cadence{
		smart.CadenceOnOpen,
		smart.CadenceDaily,
		smart.CadenceWeekly,
		smart.CadenceMonthly,
	}

	var cadencePicker ui.Node = Fragment()
	if props.On {
		cadencePicker = Select(ClassStr("field "+tw.Fold(tw.FontXS)),
			Attr("data-testid", "smart-digest-cadence"),
			Attr("aria-label", uistate.T("smart.digestCadenceAria")),
			OnChange(onCadence),
			MapKeyed(digestCadences,
				func(c smart.Cadence) any { return string(c) },
				func(c smart.Cadence) ui.Node {
					return Option(Value(string(c)), SelectedIf(c == props.Cad), c.Label())
				},
			),
		)
	}

	return Div(Attr("data-testid", "smart-feature-"+digestCode),
		uiw.SettingList(
			uiw.SettingRow(uiw.SettingRowProps{
				Title:       uistate.T("smart.digestRowTitle"),
				Description: uistate.T("smart.digestRowDesc"),
				Action: Div(ClassStr(tw.Fold(tw.Flex, tw.ItemsCenter, tw.Gap2)),
					cadencePicker,
					uiw.Toggle(uiw.ToggleProps{
						On:       props.On,
						OnChange: onChange,
						Label:    uistate.T("smart.digestRowTitle"),
					}),
				),
			}),
		),
	)
}

// SmartDigestSection renders the opt-in card for the proactive digest on the
// /assistant Automations tab.
func SmartDigestSection(settings smart.Settings) ui.Node {
	on := settings.IsEnabled(digestCode)
	cad := settings.CadenceFor(digestCode)
	// The tier default for a Free feature is Live — not appropriate for a
	// notification digest. Display Weekly as the sensible default so the picker
	// is pre-set on first enable.
	if cad == smart.CadenceLive || cad == smart.CadenceManual {
		cad = smart.CadenceWeekly
	}

	return uiw.Card(uiw.CardProps{
		Header: uiw.SectionHeader(uiw.SectionHeaderProps{
			Title:        uistate.T("smart.digestHeading"),
			Subtitle:     uistate.T("auto.digestSub"),
			HeadingLevel: 3,
			Badge: uiw.Pill(uiw.PillProps{
				Label: uistate.T("smart.tierFree"),
				Tone:  uiw.PillPositive,
			}),
		}),
		TestID: "smart-digest-section",
		Body:   ui.CreateElement(smartDigestRow, digestRowProps{On: on, Cad: cad}),
	})
}
