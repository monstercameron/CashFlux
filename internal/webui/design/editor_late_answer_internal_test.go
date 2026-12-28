// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// lateDrawer is a drawer with a form whose saves wait for the test to answer them.
type lateDrawer struct {
	t       *testing.T
	dom     *testkit.TestDOM
	flush   func()
	key     *rx.Signal[string]
	started chan string
	answer  chan error
}

func openLateDrawer(t *testing.T) *lateDrawer { return openWaitingDrawer(t, kit.Text{}) }

// openWaitingDrawer has a form that waits for something other than saving.
func openWaitingDrawer(t *testing.T, slow kit.Text) *lateDrawer {
	t.Helper()
	prev := slowSaveAfter
	slowSaveAfter = 40 * time.Millisecond
	t.Cleanup(func() { slowSaveAfter = prev })
	d := &lateDrawer{t: t, key: rx.New(""), started: make(chan string, 8), answer: make(chan error, 8)}
	mounted := rx.New(false)
	save := func(_ context.Context, name string) (kernel.Receipt, error) {
		d.started <- name
		if err := <-d.answer; err != nil {
			return kernel.Receipt{}, err
		}
		return kernel.Receipt{Command: "test.save", Changes: []kernel.Change{{Table: "test", ID: name, After: []byte("{}")}}}, nil
	}
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(h.Div(h.ID("modal-root")), h.If(mounted.Get, func(ctx context.Context) h.Node {
			return h.Fragment(Use(ctx).Toasts.Node(ctx), Drawer(ctx, DrawerOpts{Key: d.key.Get, Close: func() { d.key.Set("") }, Title: func(key string) kit.Text { return kit.Lit(key) },
				IsForm: func(string) bool { return true },
				Body: func(ctx context.Context, key string, close func()) h.Node {
					return Editor(ctx, EditorOpts[string]{Initial: key, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("It is saved"), Slow: slow, Close: close, Save: save,
						Fields: func(m *validate.TypedForm[string]) []widgets.FormField[string] {
							return []widgets.FormField[string]{TextInput(m, widgets.Field{Name: "name", Label: kit.Lit("Name")},
								func(s string) string { return s }, func(s *string, v string) { *s = v })}
						},
						// Somebody else gave the record another name.
						Reload: func(context.Context) (string, func(context.Context, string) (kernel.Receipt, error), error) {
							return "theirs", save, nil
						},
					})
				},
			}))
		}))
	})
	bundle := Bundle()
	env := testkit.New(t, testkit.WithApp(app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(i18n.WithLocale(i18n.WithBundle(ctx, bundle), "en"), &Runtime{Commits: rx.New(uint64(0)),
			Problem: func(err error) string { return "because " + err.Error() }, Notices: func([]kernel.Notice) string { return "" }})
	}))))
	d.dom, d.flush = env.HydrateSSR("/t"), env.Flush
	mounted.Set(true)
	d.open("first")
	return d
}

func (d *lateDrawer) open(key string) {
	d.key.Set(key)
	d.flush()
}

func (d *lateDrawer) waitFor(what string, is func() bool) {
	d.t.Helper()
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		d.flush()
		if is() {
			return
		}
		if time.Now().After(end) {
			d.t.Fatalf("no %s in %q", what, d.dom.Text())
		}
	}
}

func (d *lateDrawer) says(text string) bool { return strings.Contains(d.dom.Text(), text) }

func (d *lateDrawer) asks() bool { return len(d.dom.QueryAll(`[role="alertdialog"]`)) > 0 }

// save presses the button and waits until the write is under way. A refusal can be read a moment before
// the form is free again, and until then it ignores a press.
func (d *lateDrawer) save() {
	d.t.Helper()
	d.waitFor("form that is free", func() bool { return len(d.dom.QueryAll(`button[type="submit"][aria-busy="true"]`)) == 0 })
	clickButton(d.t, d.dom, "Save")
	d.waitFor("write", func() bool { return len(d.started) > 0 })
	<-d.started
}

// closeSlow closes the drawer over a save that takes long.
func (d *lateDrawer) closeSlow() {
	d.t.Helper()
	d.waitFor("note that saving is slow", func() bool { return d.says("Saving takes longer than usual.") })
	clickButton(d.t, d.dom, "Cancel")
	d.flush()
	if d.key.Peek() != "" {
		d.t.Fatal("the drawer stayed open over a slow save")
	}
}

// TestLateAnswersFollowTheSpecification plays formal/saved/Drawer.tla on the real drawer: every answer
// of the store (Answer: ok, refused, conflict), when the form is still there, when its drawer is closed,
// and when that shows another record.
func TestLateAnswersFollowTheSpecification(t *testing.T) {
	const late, nobody = "The form you closed was not saved", ""
	refused := errors.New("it is refused")
	for _, c := range []struct {
		name   string
		answer error
		then   string // the record the drawer shows when the answer comes
		says   string // Told
	}{
		{"saved in the form", nil, "first", "It is saved"},
		{"saved after closing", nil, nobody, "It is saved"},
		{"saved behind another record", nil, "second", "It is saved"},
		{"refused in the form", refused, "first", "because it is refused"},
		{"refused after closing", refused, nobody, late},
		{"refused behind another record", refused, "second", late},
		{"changed by somebody else after closing", kernel.ErrConflict, nobody, late},
		{"changed by somebody else behind another record", kernel.ErrConflict, "second", late},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := openLateDrawer(t)
			d.dom.ByLabel("Name").Input("mine")
			d.flush()
			d.save()
			if c.then != "first" {
				d.closeSlow()
				d.open(c.then)
			}
			d.answer <- c.answer
			d.waitFor(c.says, func() bool { return d.says(c.says) })

			stays := c.then // OthersStay
			if c.then == "first" && c.answer == nil {
				stays = nobody
			}
			if got := d.key.Peek(); got != stays {
				t.Errorf("the drawer shows %q, not %q", got, stays)
			}
			if c.then != "first" && d.asks() { // AskedWhereSeen
				t.Error("a question is open for a form that is gone")
			}
			if len(d.started) != 0 { // Once
				t.Error("it was written again")
			}
			if c.then == "second" { // The failure of another form is not the failure of this one.
				if text := d.dom.QueryAll("form")[0].Text(); strings.Contains(text, "refused") || strings.Contains(text, "Saving takes") {
					t.Errorf("the other form says %q", text)
				}
				d.save()
				d.answer <- nil
				d.waitFor("the second record saved", func() bool { return d.key.Peek() == "" })
				if c.answer != nil && !d.says(late) {
					t.Error("the next save took the message about the lost one away")
				}
			}
		})
	}
}

// Pressing Save again while it is written, before and after it is slow, writes nothing twice (Once), and
// what was refused can be saved again.
func TestASlowSaveIsWrittenOnce(t *testing.T) {
	d := openLateDrawer(t)
	d.save()
	clickButton(t, d.dom, "Save")
	d.waitFor("note that saving is slow", func() bool { return d.says("Saving takes longer than usual.") })
	clickButton(t, d.dom, "Save")
	d.flush()
	time.Sleep(20 * time.Millisecond)
	if len(d.started) != 0 {
		t.Fatal("a second press wrote it twice")
	}
	d.answer <- errors.New("it is refused")
	d.waitFor("the refusal", func() bool { return d.says("because it is refused") })
	d.save()
	d.answer <- nil
	d.waitFor("the drawer to close", func() bool { return d.key.Peek() == "" })
}

// A form that saves nothing says what it waits for, and when it was closed meanwhile only why it failed.
func TestAFormSaysWhatItWaitsFor(t *testing.T) {
	d := openWaitingDrawer(t, kit.Msg("web.editor.slow.find"))
	d.save()
	d.waitFor("what it waits for", func() bool { return d.says("Still looking for the server.") })
	clickButton(t, d.dom, "Cancel")
	d.answer <- errors.New("nobody is there")
	d.waitFor("the reason", func() bool { return d.says("because nobody is there") })
	if d.says("Saving takes longer") || d.says("was not saved") {
		t.Errorf("it speaks of saving: %q", d.dom.Text())
	}
}

// The question which version to keep goes away with its form, and the save ends as not saved.
func TestTheQuestionEndsWithItsForm(t *testing.T) {
	d := openLateDrawer(t)
	d.dom.ByLabel("Name").Input("mine")
	d.flush()
	d.save()
	d.answer <- kernel.ErrConflict
	d.waitFor("the question", d.asks)
	time.Sleep(3 * slowSaveAfter)
	d.flush()
	if d.says("Saving takes longer than usual.") {
		t.Error("it says that saving is slow while it waits for the person")
	}
	d.open("") // an address without the record, such as Back
	d.waitFor("the lost change", func() bool { return d.says("The form you closed was not saved") })
}
