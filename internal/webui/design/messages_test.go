// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// What is open makes as much room as the messages take, and none while there are none.
func TestRoomForMessages(t *testing.T) {
	if got := messageRoom(0, 0, 0); got != "" {
		t.Errorf("without a message and a dock the document says %q", got)
	}
	got := messageRoom(83.5, 0, 0)
	if !strings.Contains(got, "--message-room") || !strings.Contains(got, "83.5px") || strings.Contains(got, "--dock-room") {
		t.Errorf("a message without a dock: %q", got)
	}
	if got := messageRoom(0, 48, 0); strings.Contains(got, "--message-room") || !strings.Contains(got, "--dock-room") {
		t.Errorf("a dock without a message: %q", got)
	}
	// With large text the header has two lines on a phone, and what scrolls into sight stays below both.
	if got := messageRoom(0, 0, 217); !strings.Contains(got, "--bar-height:calc(217.0px + var(--fw-border-width))") {
		t.Errorf("a header of two lines: %q", got)
	}
	if got := chromeVars(0, 0, 0, 312.5, 0); !strings.Contains(got, "--bar-end:312.5px") {
		t.Errorf("bar end width missing: %q", got)
	}
	if got := chromeVars(0, 0, 0, 0, 112); !strings.Contains(got, "--bottom-bar-height:112.0px") {
		t.Errorf("bottom bar height missing: %q", got)
	}
}

// When a message goes, Save of an open form stays where it is until somebody types or scrolls: on a phone it
// dropped by 116 px. The page below has its room back at once.
func TestTheButtonsOfAFormStayWhenAMessageGoes(t *testing.T) {
	m := &Toaster{height: rx.New(0.0), kept: rx.New(0.0)}
	is := func(height float64, open *h.ElRef) { m.height.Set(height); m.keepRoom(height, open) }
	room := func(when string, want float64) {
		t.Helper()
		if got := m.kept.Peek(); got != want {
			t.Errorf("%s: a form keeps %v px, want %v", when, got, want)
		}
	}
	form := &h.ElRef{}
	is(84, form)
	room("with a message", 84)
	is(0, form)
	room("when it has gone", 84)
	is(60, form)
	room("with a smaller one", 84)
	is(112, form)
	room("with a larger one", 112)
	is(0, form)
	m.giveRoomBack(h.Event{})
	room("when somebody types", 0)
	is(84, nil)
	is(0, nil)
	room("without a form", 0)
	is(84, form)
	is(0, form)
	m.leaveRoom(h.Event{})
	room("when the form has closed", 0)

	if got := surfaceRoom(0); got != "" {
		t.Errorf("without a message a form says %q", got)
	}
	if got := surfaceRoom(83.5); !strings.Contains(got, `[aria-modal="true"]`) || !strings.Contains(got, "83.5px") || strings.Contains(got, ":root") {
		t.Errorf("the room of a form: %q", got)
	}
}

func TestMessageRulesKeepButtonsClear(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(messageRules()), " ", "")
	for _, want := range []string{
		`[data-page]:not(:has([data-dock][data-pinned="true"])){padding-block-end:max(var(--fw-space-lg),var(--message-room,0px))`,
		`[data-dock][data-pinned="true"]{margin-block-start:var(--message-room,0px)`,
		`scroll-padding-bottom:var(--message-room,0px)`,
		`scroll-padding-bottom:calc(max(var(--w-bottom-bar-space,0rem),var(--bottom-bar-height,0px))+max(var(--fw-space-sm),var(--message-room,0px)))`,
		`:not([data-dock]*){scroll-margin-bottom:calc(var(--dock,0px)+3*var(--fw-space-sm)+var(--fw-space-xs)+var(--message-room,0px))`,
		`[data-toast-width][data-flow="true"]{position:relative`,
		`[data-toast-width]:not([data-flow="true"])[data-tone]{max-block-size:min(40vh,16rem);overflow-y:auto`,
		`overflow-y:auto;overscroll-behavior:contain`,
		`padding:min(var(--fw-pad-inset-lg),5vw)`,
		`flex:10auto;overflow-y:visible`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("missing rule %s in:\n%s", want, rendered)
		}
	}
	dockCSS := strings.ReplaceAll(css.RenderGlobalCSS(dockRules()), " ", "")
	if want := `scroll-padding-bottom:calc(max(var(--w-bottom-bar-space,0rem),var(--bottom-bar-height,0px))+var(--fw-space-sm))`; !strings.Contains(dockCSS, want) {
		t.Errorf("missing dock bottom-bar scroll-padding rule %s in:\n%s", want, dockCSS)
	}
}

func TestFlowsBelow(t *testing.T) {
	cases := []struct {
		name                         string
		was                          bool
		message, window, bar, bottom float64
		want                         bool
	}{
		{"no message", false, 0, 740, 218, 112, false},
		{"no viewport", false, 288, 0, 0, 0, false},
		{"desktop", false, 54, 900, 60, 0, false},
		{"small window 100%", false, 54, 450, 61, 56, false},
		{"phone 100%", false, 54, 740, 61, 56, false},
		{"phone 200% setup", false, 288, 740, 218, 112, true},
		{"phone 200% specimen", false, 372, 740, 218, 112, true},
		{"stays below while wide enough to flicker", true, 160, 740, 218, 112, true},
		{"stays below until closed even when smaller", true, 120, 740, 218, 112, true},
		{"returns when toast closes", true, 0, 740, 218, 112, false},
		{"no room left at all", false, 10, 100, 60, 50, true},
	}
	for _, tc := range cases {
		if got := flowsBelow(tc.was, tc.message, tc.window, tc.bar, tc.bottom); got != tc.want {
			t.Errorf("%s: flowsBelow(%v, %v, %v, %v, %v) = %v, want %v", tc.name, tc.was, tc.message, tc.window, tc.bar, tc.bottom, got, tc.want)
		}
	}
}

func TestRestingPointerDoesNotHoldMessage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &Toaster{app: ctx, clocks: map[string]*messageClock{}, up: map[string]string{}}
	m.clocks["m1"] = &messageClock{stays: time.Hour}
	m.waitingMove = true

	// First pointer position is recorded without unlocking waitingMove.
	m.notePoint("mouse", 400, 350)
	m.pointerHold("mouse")
	if m.pointed {
		t.Fatal("a pointer resting where the message appeared held it")
	}
	// A synthetic move at the same coordinates still does not hold it.
	m.notePoint("mouse", 400, 350)
	m.pointerHold("mouse")
	if m.pointed {
		t.Fatal("a move to the same position held the message")
	}
	// Touch never holds it.
	m.notePoint("touch", 420, 360)
	m.pointerHold("touch")
	if m.pointed {
		t.Fatal("touch held the message")
	}
	// Moving the mouse to a new position pauses the message.
	m.notePoint("mouse", 412, 352)
	m.pointerHold("mouse")
	if !m.pointed {
		t.Fatal("moving the mouse onto the message did not hold it")
	}
	m.hold(&m.pointed, false)
	if m.pointed {
		t.Fatal("leaving did not release the hold")
	}
	m.clocks["m1"].halt()
}

func TestRestingPointerIgnoresAccidentalAction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &Toaster{app: ctx, clocks: map[string]*messageClock{}, up: map[string]string{}}
	m.waitingMove = true

	if !m.ignoreAccidentalAction(true) {
		t.Fatal("expected click under resting pointer right after Show to be ignored")
	}
	// Pointer-click focus (pointerdown -> focusin -> click) must still be ignored.
	m.pointerDown = true
	m.focusEntered(h.Event{})
	if !m.focused {
		t.Fatal("expected pointer focus to pause the toast timer")
	}
	if !m.ignoreAccidentalAction(true) {
		t.Fatal("expected pointer-click focusin not to bypass accidental-action guard")
	}
	m.focusLeft(h.Event{})
	m.pointerDown = false
	// Keyboard focus (keydown Tab -> focusin) allows immediate activation.
	m.keyNav = true
	m.focusEntered(h.Event{})
	if m.ignoreAccidentalAction(true) {
		t.Fatal("expected keyboard-focused toast action to be accepted immediately")
	}
	m.focusLeft(h.Event{})
	// Moving the pointer allows immediate activation.
	m.waitingMove = false
	if m.ignoreAccidentalAction(true) {
		t.Fatal("expected click after pointer move to be accepted immediately")
	}
	m.waitingMove = true
	// After the guard window expires, even an unmoved pointer click is accepted.
	if m.ignoreAccidentalAction(false) {
		t.Fatal("expected click after guard window to be accepted")
	}
}

func TestReplacementToastResetsFlow(t *testing.T) {
	ctx, owner := rx.NewRootContext(context.Background())
	defer owner.Dispose()
	toaster := &Toaster{
		app: ctx, region: &h.ElRef{}, height: rx.New(0.0), flow: rx.New(true),
		clocks: map[string]*messageClock{}, up: map[string]string{},
	}
	toaster.Toaster = widgets.NewToaster(ctx, widgets.ToasterOpts{})
	toaster.Show(widgets.Toast{ID: "outcome", Text: kit.Lit("Undone"), Duration: -1})
	if toaster.flow.Peek() {
		t.Fatal("expected replacement toast to reset flow to false")
	}
}

func TestUndoDurationAndClickGuardLifecycle(t *testing.T) {
	if undoFor != 12*time.Second {
		t.Fatalf("undoFor = %v, want 12s", undoFor)
	}
	ctx, owner := rx.NewRootContext(context.Background())
	defer owner.Dispose()
	m := &Toaster{
		app: ctx, region: &h.ElRef{}, height: rx.New(0.0), flow: rx.New(false),
		clocks: map[string]*messageClock{}, guards: map[string]func(){}, up: map[string]string{},
	}
	var guarding atomic.Bool
	guarding.Store(true)
	end := m.startClickGuard(&guarding)
	if !guarding.Load() {
		t.Fatal("guard should start active before paint/delay")
	}
	// Calling end (e.g. on dismiss) disposes cleanly and keeps guard safe.
	end()
	end()
	// Verify gone() invokes and removes the guard cleanup for a toast id.
	called := 0
	m.guards["t1"] = func() { called++ }
	m.gone("t1")
	if called != 1 || m.guards["t1"] != nil {
		t.Fatalf("gone() guard cleanup called=%d remaining=%t", called, m.guards["t1"] != nil)
	}
}

func TestRound3DesignCSSRules(t *testing.T) {
	chartCSS := strings.ReplaceAll(css.RenderGlobalCSS(chartRoomRules()), " ", "")
	for _, want := range []string{
		`[data-bar-room="md"][data-chart="bar"][id$="-plot"]>svg`,
		`[data-bar-room="sm"][data-chart="bar"][id$="-plot"]>svg`,
		// Until it knows its width it is a picture of 640 by 256, which is too high in a wide tile.
		`max-block-size:var(--fw-chart-height-md)`, `max-block-size:var(--fw-chart-height-sm)`,
	} {
		if !strings.Contains(chartCSS, want) {
			t.Errorf("chartRoomRules missing %s in:\n%s", want, chartCSS)
		}
	}
	if strings.Contains(chartCSS, `:not([aria-hidden="true"])`) {
		t.Errorf("chartRoomRules must target the plot SVG even when aria-hidden=true:\n%s", chartCSS)
	}
	tileCSS := strings.ReplaceAll(css.RenderGlobalCSS(chartTileRules()), " ", "")
	for _, want := range []string{
		`[data-tile]figure>[id$="-plot"][role="group"]`,
		`[data-tile]figure[data-size="sm"]>[id$="-plot"][role="group"]`,
		`[data-tile]figure[data-size="lg"]>[id$="-plot"][role="group"]`,
	} {
		if !strings.Contains(tileCSS, want) {
			t.Errorf("chartTileRules missing %s in:\n%s", want, tileCSS)
		}
	}
	if strings.Contains(tileCSS, `figure>[role="group"]`) {
		t.Errorf("chartTileRules must not match legend role=group:\n%s", tileCSS)
	}

	dockCSS := strings.ReplaceAll(css.RenderGlobalCSS(dockRules()), " ", "")
	if !strings.Contains(dockCSS, `[data-dock]:is(button,a){min-inline-size:0;max-inline-size:100%;box-sizing:border-box;white-space:normal;overflow-wrap:normal;word-break:normal;text-align:center`) {
		t.Errorf("dockRules missing safe wrapping rule in:\n%s", dockCSS)
	}
	if !strings.Contains(dockCSS, `position:static;inset-block-end:auto`) {
		t.Errorf("dockRules missing unpin rule for tight/crowded viewports in:\n%s", dockCSS)
	}

	tableCSS := strings.ReplaceAll(css.RenderGlobalCSS(recordTableRules()), " ", "")
	if strings.Contains(tableCSS, "overflow-wrap:anywhere") {
		t.Errorf("recordTableRules must not wrap headings mid-word:\n%s", tableCSS)
	}

	titleCSS := strings.ReplaceAll(css.RenderGlobalCSS(titleInBar()), " ", "")
	if !strings.Contains(titleCSS, "-var(--fw-space-sm)") {
		t.Errorf("titleInBar missing extra --fw-space-sm clearance:\n%s", titleCSS)
	}

	// The token is the border colour in light and dark, and a dark one of its own in high contrast (theme_test.go).
	if emptyTrack != "var(--cf-track)" {
		t.Errorf("emptyTrack = %q, want var(--cf-track)", emptyTrack)
	}
}

func TestTouchDoubleTapIgnoresUndo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &Toaster{app: ctx, clocks: map[string]*messageClock{}, up: map[string]string{}, waitingMove: true}

	// Touch double-tap: pointerdown/touchstart -> pointerup -> focusin -> click within guard window.
	m.noteTouchStart(h.Event{})
	m.notePointerUp(h.Event{})
	m.focusEntered(h.Event{})
	if !m.ignoreAccidentalAction(true) {
		t.Fatal("touch double-tap (pointerup before focusin) must ignore Undo within guard window")
	}
	// Deliberate delayed touch tap (after guard window expires) works.
	if m.ignoreAccidentalAction(false) {
		t.Fatal("delayed touch tap after guard window must trigger Undo")
	}
	m.focusLeft(h.Event{})

	// Mouse double-click: pointerdown -> pointerup -> focusin -> click within guard window.
	m.notePointerDown(h.Event{})
	m.notePointerUp(h.Event{})
	m.focusEntered(h.Event{})
	if !m.ignoreAccidentalAction(true) {
		t.Fatal("mouse double-click (pointerup before focusin) must ignore Undo within guard window")
	}
	m.focusLeft(h.Event{})

	// Deliberate keyboard navigation after touch allows immediate Undo.
	for _, tc := range []struct {
		key, code string
		alt       bool
	}{
		{"Tab", "Tab", false},
		{"F6", "F6", false},
		{"z", "KeyZ", true},
		{"\u03a9", "KeyZ", true}, // Mac Option+Z produces Ω with Code "KeyZ"
	} {
		if !isToastNavKeyData(tc.key, tc.code, tc.alt, false, false, false) {
			t.Fatalf("expected %+v to count as keyboard navigation", tc)
		}
		m.noteTouchStart(h.Event{})
		m.notePointerUp(h.Event{})
		m.mu.Lock()
		m.pointerDown = false
		m.keyNav = true
		m.mu.Unlock()
		m.focusEntered(h.Event{})
		if m.ignoreAccidentalAction(true) {
			t.Fatalf("keyboard focus via %+v must allow immediate Undo", tc)
		}
		m.focusLeft(h.Event{})
	}
}

func TestScreenReaderFocusWithoutPointerAllowsUndo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &Toaster{app: ctx, clocks: map[string]*messageClock{}, up: map[string]string{}, waitingMove: true}
	m.focusEntered(h.Event{})
	if m.ignoreAccidentalAction(true) {
		t.Fatal("assistive-tech focus with no recent pointer event must allow Undo immediately")
	}
}

func TestMeterOverPercentDifferentiatesSeverity(t *testing.T) {
	for _, tc := range []struct {
		percent int
		want    float64
	}{
		{90, 0},
		{100, 0},
		{102, 1},
		{125, 4},
		{200, 10},
	} {
		if got := meterOverWidth(tc.percent); got != tc.want {
			t.Errorf("meterOverWidth(%d) = %v, want %v", tc.percent, got, tc.want)
		}
	}
	w224, w256 := meterOverWidth(224), meterOverWidth(256)
	if !(w224 > 10 && w224 < w256 && w256 < 20) {
		t.Errorf("expected asymptotic growth 10 < w224(%v) < w256(%v) < 20", w224, w256)
	}
}

// A dock that rests in the page keeps no room for itself. At 320 px with text at 200% that room was more than
// the screen had, and the browser put what took the focus behind the header.
func TestARestingDockKeepsNoRoom(t *testing.T) {
	rules := strings.ReplaceAll(css.RenderGlobalCSS(messageRules()), " ", "")
	const room = `:is(a,button,input,select,textarea,summary,[tabindex]):not([data-dock]*){scroll-margin-bottom:var(--message-room,0px)}`
	kept := strings.Index(rules, `[data-page]:has([data-dock][data-pinned="true"]):is(a,button,input,select,textarea,summary,[tabindex]):not([data-dock]*){scroll-margin-bottom:calc(var(--dock`)
	for _, want := range []string{
		`[data-page]:has([data-dock][data-pinned="true"][data-crowded="true"])` + room,
		`@media(max-height:34rem){[data-page]:has([data-dock][data-pinned="true"])` + room,
		`@media(max-width:20rem){[data-page]:has([data-dock][data-pinned="true"])` + room,
	} {
		if at := strings.Index(rules, want); kept < 0 || at < kept {
			t.Errorf("missing after the room of a pinned dock: %s in:\n%s", want, rules)
		}
	}
}

// A message has a strip as wide as the page, from which no part of a button can stick out: at the sides it ends with
// the page, below it is the edge of the window, the bottom bar or a dock. Over an open drawer it stays a card.
func TestAMessageHasAStripOfItsOwn(t *testing.T) {
	rules := strings.ReplaceAll(css.RenderGlobalCSS(messageRules()), " ", "")
	const strip = `[data-toast-width]:not([data-flow="true"]):has([data-tone])`
	for _, want := range []string{
		strip + `{inset-inline:var(--page-start,0px)0;bottom:calc(var(--fw-inset-toast,0px)+var(--w-bottom-bar-space,`,
		`width:auto;max-width:none;`, `pointer-events:auto`, `{margin-block-end:var(--fw-space-sm)}`,
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("missing rule %s in:\n%s", want, rules)
		}
	}
	if at := strings.Index(rules, strip); at < 0 || !strings.HasSuffix(rules[:at], `))`) || !strings.Contains(rules[max(0, at-600):at], `:root:not(:has(`) {
		t.Error("the strip is there over an open drawer too")
	}
	if got := pageStart(224); !strings.Contains(got, "--page-start:224.0px") && !strings.Contains(got, "--page-start: 224.0px") {
		t.Errorf("beside the list of pages it begins at %q", got)
	}
	if got := pageStart(0); got != "" {
		t.Errorf("without a list of pages it says %q", got)
	}
}
