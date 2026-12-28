// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// editing opens an editor for savings, with these options.
func editing(t *testing.T, o design.EditorOpts[record]) *webuitest.Screen {
	t.Helper()
	o.Initial, o.Fields, o.SaveLabel = savings(), recordFields, kit.Lit("Save")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.Editor(ctx, o) })
	s.Find("button", "Save")
	return s
}

func TestEditorSaysWhatSavingWouldDo(t *testing.T) {
	store := &saver{}
	s := editing(t, design.EditorOpts[record]{
		Save: store.save, Close: store.close, SaysFirst: true,
		Says: func(_ context.Context, r record) ([]design.Sentence, error) {
			if r.Name == "" {
				return nil, errors.New("nothing to say yet")
			}
			return []design.Sentence{design.Say("t.over", design.Figure("name", r.Name, design.Plain))}, nil
		},
	})
	s.WaitFor("the sentence", func() bool { return strings.Contains(s.Text(), "Savings is over.") })
	s.Fill("Name", "Holiday")
	s.WaitFor("the next sentence", func() bool { return strings.Contains(s.Text(), "Holiday is over.") })
	s.User.Clear(s.Field("Name"))
	s.WaitFor("silence", func() bool { return !strings.Contains(s.Text(), "is over") })
	s.Fill("Name", "Trip")
	s.WaitFor("the last sentence", func() bool { return strings.Contains(s.Text(), "Trip is over.") })
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t).Name; got != "Trip" {
		t.Errorf("saved %q", got)
	}
}

func TestEditorWaitsForWhatItSays(t *testing.T) {
	store, answer := &saver{}, make(chan struct{})
	s := editing(t, design.EditorOpts[record]{
		Save: store.save, Close: store.close, SaysFirst: true,
		Says: func(ctx context.Context, r record) ([]design.Sentence, error) {
			select {
			case <-answer:
			case <-ctx.Done():
			}
			return nil, nil
		},
	})
	s.User.Click(s.Find("button", "Save")) // Press would wait until it can be pressed
	s.Flush()
	if store.count() != 0 {
		t.Fatal("it was saved before anybody could read what that does")
	}
	close(answer)
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
}

func TestEditorStepsBackAndForward(t *testing.T) {
	store := &saver{}
	s := editing(t, design.EditorOpts[record]{Save: store.save, Close: store.close, History: true})
	left := func(label string) { s.Field(label).DispatchEventData("focusout", testkit.EventData{}) }
	s.Fill("Name", "Holiday")
	left("Name")
	s.Fill("Amount", "60")
	s.Press("button", "Undo") // typed, and not left yet
	s.WaitFor("the first amount", func() bool { return s.Field("Amount").Value() == "50.00" })
	if got := s.Field("Name").Value(); got != "Holiday" {
		t.Errorf("one step took two changes back: %q", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the first name", func() bool { return s.Field("Name").Value() == "Savings" })
	s.Press("button", "Redo")
	s.Press("button", "Redo")
	s.WaitFor("the last amount", func() bool { return strings.HasPrefix(s.Field("Amount").Value(), "60") })
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t); got.Name != "Holiday" || got.Amount.Amount != 6000 {
		t.Errorf("saved %+v", got)
	}
}

// The keys do what the buttons do.
func TestEditorStepsWithTheKeys(t *testing.T) {
	store := &saver{}
	s := editing(t, design.EditorOpts[record]{Save: store.save, Close: store.close, History: true})
	s.Fill("Name", "Holiday")
	s.Field("Name").DispatchEventData("focusout", testkit.EventData{})
	for i, c := range []struct {
		key  testkit.EventData
		want string
	}{
		{testkit.EventData{Key: "z"}, "Holiday"},
		{testkit.EventData{Key: "z", CtrlKey: true, AltKey: true}, "Holiday"},
		{testkit.EventData{Key: "z", CtrlKey: true}, "Savings"},
		{testkit.EventData{Key: "z", CtrlKey: true}, "Savings"}, // nothing is left to take back
		{testkit.EventData{Key: "Z", CtrlKey: true, ShiftKey: true}, "Holiday"},
		{testkit.EventData{Key: "z", MetaKey: true}, "Savings"},
		{testkit.EventData{Key: "y", CtrlKey: true}, "Holiday"},
	} {
		s.Field("Name").DispatchEventData("keydown", c.key)
		s.Flush()
		if got := s.Field("Name").Value(); got != c.want {
			t.Errorf("key %d leaves the name %q, not %q", i+1, got, c.want)
		}
	}
}

func TestEditorOnAPage(t *testing.T) {
	skipped, later := make(chan bool, 1), make(chan bool, 1)
	store := &saver{}
	s := editing(t, design.EditorOpts[record]{
		Save: store.save, Saved: kit.Lit("Changed"), Final: true,
		GiveUpLabel: kit.Lit("Skip"), GiveUp: func() { skipped <- true },
		Links:   []widgets.Action{{ID: "file", Label: kit.Lit("From a file"), Href: "/documents"}},
		Actions: []widgets.Action{{ID: "later", Label: kit.Lit("Not now"), OnClick: func() { later <- true }}},
	})
	s.Find("link", "From a file")
	s.Press("button", "Not now")
	s.Press("button", "Skip")
	<-later
	<-skipped
	if len(s.QueryAll("button")) == 0 || strings.Contains(s.Text(), "Cancel") {
		t.Error("it offers to cancel as well")
	}
	s.Press("button", "Save") // with no Close, and a receipt without a changed record
	s.WaitFor("the message", func() bool { return strings.Contains(s.Text(), "Changed") })
	if strings.Contains(s.Text(), "Undo") {
		t.Error("a final change can be undone")
	}
}

// What follows a form may appear at any moment around the end of the form's task. The page must not
// stop then, and must not save twice while it waits.
func TestEditorMakesRoomSlowly(t *testing.T) {
	for i := range 20 {
		saved := rx.New(false)
		s := draw(t, webuitest.New(t), func(context.Context) h.Node {
			return h.Key(saved.Get, func(ctx context.Context, done bool) h.Node {
				if done {
					return h.P(h.Text(rx.Const("The record")))
				}
				return design.Editor(ctx, design.EditorOpts[record]{
					Initial: savings(), Fields: recordFields, SaveLabel: kit.Lit("Save"), Save: (&saver{}).save,
					Close: func() { time.AfterFunc(time.Duration(i)*time.Millisecond/2, func() { saved.Set(true) }) },
				})
			})
		})
		s.Press("button", "Save")
		s.WaitFor("what follows", func() bool { return strings.Contains(s.Text(), "The record") })
	}
}

// A record that exists is changed in the same words on every page, so no page has to say them.
func TestAFormWithoutALabelSavesChanges(t *testing.T) {
	var store saver
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{Initial: savings(), Fields: recordFields, Save: store.save, Close: func() {}})
	})
	s.Fill("Name", "Rainy days")
	s.Press("button", "Save changes")
	s.WaitFor("the message", func() bool { return strings.Contains(s.Text(), "Changes saved") })
}
