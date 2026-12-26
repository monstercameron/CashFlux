// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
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
	if got := chromeVars(0, 0, 0, 312.5); !strings.Contains(got, "--bar-end:312.5px") {
		t.Errorf("bar end width missing: %q", got)
	}
}

func TestMessageRulesKeepButtonsClear(t *testing.T) {
	rendered := strings.ReplaceAll(css.RenderGlobalCSS(messageRules()), " ", "")
	for _, want := range []string{
		`[data-page]:not(:has([data-dock][data-pinned="true"])){padding-block-end:max(var(--fw-space-lg),var(--message-room,0px))`,
		`[data-dock][data-pinned="true"]{margin-block-start:var(--message-room,0px)`,
		`scroll-padding-bottom:var(--message-room,0px)`,
		`scroll-padding-bottom:calc(var(--w-bottom-bar-space,0rem)+max(var(--fw-space-sm),var(--message-room,0px)))`,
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
	// Keyboard focus (pointerDown=false -> focusin) allows immediate activation.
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
