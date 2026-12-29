// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webuitest

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// patience is how long to wait for something that loads or saves. Only a failing test waits that long.
const patience = 10 * time.Second

// App is a kernel fixture whose commits refresh the pages opened on it.
type App struct {
	*kerneltest.Fixture
	commits *design.Commits
	// CannotSave is design.Runtime.CannotSave.
	CannotSave rx.Getter[bool]
	// Visit is wired into design.Runtime.Visit for tests that verify visit-on-mount flows.
	Visit func(context.Context, func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error)
	// InSteps is design.Runtime.InSteps: the page draws only its first part until Rest is called.
	InSteps bool
}

// oneThread runs page tests on one processor, because a browser has one thread. On several, an answer
// from the kernel draws the page while the test types or presses, and the press can be lost. Counted
// on GitHub with -race and shuffled, on the page packages with the most failures:
//
//	all processors                                       46 of 1420 runs failed
//	all processors, Werks#231 and Werks#232 repaired     16 of 816
//	one processor                                         0 of 1840
//
// It has two limits: Go can still switch in the middle of a drawing, only far more rarely, and races
// between two threads are harder to see. It can go when testkit draws answers only between two actions
// of a test.
func oneThread() { runtime.GOMAXPROCS(1) }

// New returns an App for the household's owner.
func New(tb testing.TB) *App {
	oneThread()
	commits := design.NewCommits()
	return &App{commits: commits, Fixture: kerneltest.New(tb, func(c *kernel.Config) {
		c.Observers = append(c.Observers, commits)
	})}
}

// Tell lets the open pages read again after a change that is no record, such as who is using the app.
func (a *App) Tell(ctx context.Context, command string) {
	a.commits.Committed(ctx, kernel.Receipt{Command: command})
}

// NewDay tells the open pages that a new day may have begun, as the app does when it looks at the clock.
func (a *App) NewDay() { a.commits.NewDay() }

// rest waits until answers that were on their way have ended, so that none is still drawn when the
// test is over. before is how much ran before the page was opened.
func rest(before int) {
	for range 200 {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// formTB lets the form of Widgets ask what testkit cannot answer since GoWebFrameWerks v1.22.0. It finds
// nothing then, as before. Any other selector still fails the test.
// Stands in for monstercameron/GoWebFrameWidgets#323.
type formTB struct{ testing.TB }

func (tb formTB) Errorf(format string, args ...any) {
	tb.Helper()
	if len(args) == 2 && strings.HasPrefix(format, "testkit: %s %q uses a selector") {
		switch args[1] {
		case "input:invalid", `input[type="radio"]:checked:enabled`, `input[type="radio"]:enabled`:
			return
		}
	}
	tb.TB.Errorf(format, args...)
}

// Screen is an open page.
type Screen struct {
	*testkit.TestDOM
	User *testkit.UserEvent
	tb   testing.TB
	rt   *rx.Runtime
}

// plainText removes invisible line-break joiners (U+2060) and turns non-breaking spaces (U+00A0)
// into ordinary spaces so page tests read screen text the way a person does.
var plainText = strings.NewReplacer("\u2060", "", "\u00a0", " ")

// PlainText normalizes invisible line-break characters (U+2060 and U+00A0) for readable assertions.
func PlainText(text string) string { return plainText.Replace(text) }

// Text returns the page's visible text with invisible line-break characters normalized.
func (s *Screen) Text() string { return PlainText(s.TestDOM.Text()) }

// Open opens a page at address, which may have a query. path is where the page lives.
func (a *App) Open(tb testing.TB, path, address string, page router.PageFunc, copy i18n.Catalog) *Screen {
	tb.Helper()
	return a.open(tb, address, copy, func(mux *router.Mux, frame router.LayoutFunc) {
		mux.Layout(frame, func(mux *router.Mux) { mux.Handle(path, page) })
	})
}

// OpenAmong is Open with several pages by their paths, for what leads from one to another. As in the app, what stands
// around the page is kept while one page takes the place of another.
func (a *App) OpenAmong(tb testing.TB, pages map[string]router.PageFunc, address string, copy i18n.Catalog) *Screen {
	tb.Helper()
	return a.open(tb, address, copy, func(mux *router.Mux, frame router.LayoutFunc) {
		mux.Handle("/{rest...}", func(ctx context.Context, rc *router.Context) h.Node {
			var all []h.Item
			for path, page := range pages {
				all = append(all, h.If(func(t *rx.Track) bool { return rc.Path(t) == path }, func(ctx context.Context) h.Node { return page(ctx, rc) }))
			}
			return frame(ctx, rc, h.Div(all...))
		}, router.KeepAlive())
	})
}

func (a *App) open(tb testing.TB, address string, copy i18n.Catalog, mount func(*router.Mux, router.LayoutFunc)) *Screen {
	tb.Helper()
	// CashFlux starts in the browser, and testkit can only mount an app over what a server rendered.
	// So the server renders nothing (monstercameron/GoWebFrameWerks#211).
	started := rx.New(false)
	mux := router.New()
	mount(mux, func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
		design.FollowAddress(ctx, rc)
		return h.Div(h.If(started.Get, func(ctx context.Context) h.Node {
			return h.Div(outlet, design.Messages(ctx))
		}), h.Div(h.ID("modal-root")))
	})
	translate := kerneltext.Say
	var rt *rx.Runtime
	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(copy)}),
		app.WithSetup(func(ctx context.Context) context.Context {
			rt, _ = rx.RuntimeFromContext(ctx)
			return design.Provide(ctx, &design.Runtime{
				Kernel: a.Kernel, Commits: a.commits.Version(), Alerts: a.commits.Alerts(), Days: a.commits.Days(),
				Problem: func(err error) string { return kernelcopy.Problem(err, translate) },
				Notices: func(notices []kernel.Notice) string { return kernelcopy.Notices(notices, translate) },
				Visit:   a.Visit, CannotSave: a.CannotSave, InSteps: a.InSteps,
			})
		}),
	)
	before := runtime.NumGoroutine()
	tb.Cleanup(func() { rest(before) }) // runs after testkit has put the page away
	env := testkit.New(formTB{tb}, testkit.WithApp(ui))
	env.SetReducedMotion(true) // what closes is gone at once
	dom := env.HydrateSSR(address)
	started.Set(true)
	env.Flush()
	return &Screen{TestDOM: dom, User: testkit.NewUser(env), tb: tb, rt: rt}
}

// Rest lets a page that is drawn in steps draw all the rest, as it does when somebody prints it.
func (s *Screen) Rest() {
	s.DispatchWindowEventData("beforeprint", testkit.EventData{})
	s.Flush()
}

// Find waits for a control or text by its role and name.
func (s *Screen) Find(role, name string) *testkit.TestEl {
	s.tb.Helper()
	return s.User.FindByRole(role, name, patience)
}

// Press presses the button or link with this name, once it can be pressed. While something is being
// saved a form takes no press, and that lasts a moment longer than the message about it.
func (s *Screen) Press(role, name string) {
	s.tb.Helper()
	ready := func(el *testkit.TestEl) bool {
		if el == nil || !el.Exists() {
			return false
		}
		busy, _ := el.Attr("aria-busy")
		_, disabled := el.Attr("disabled")
		return busy != "true" && !disabled
	}
	for {
		s.WaitFor("the "+role+" "+name+" to take a press", func() bool {
			return ready(s.ByRole(role, name))
		})
		// Batch defers foreign rx.Resource flushes while Click runs so a background reload cannot
		// unmount the button or its owning form between lookup and submit (GoWebFrameWerks#299).
		clicked := false
		s.rt.Batch(func() {
			s.Flush()
			if control := s.ByRole(role, name); ready(control) {
				s.User.Click(control)
				clicked = true
			}
		})
		if clicked {
			return
		}
	}
}

// PressInDrawer presses the button of the drawer with this name. The page behind it often has one with the same
// name: "Add event" opens the form, and "Add event" is what the form ends in.
func (s *Screen) PressInDrawer(name string) {
	s.tb.Helper()
	find := func() *testkit.TestEl {
		for _, button := range s.QueryAll(`[role="dialog"] button`) {
			busy, _ := button.Attr("aria-busy")
			_, disabled := button.Attr("disabled")
			label := strings.TrimSpace(strings.TrimSuffix(button.Text(), "▾"))
			if label == name && busy != "true" && !disabled {
				if id, ok := button.Attr("id"); ok && id != "" {
					if byID := s.QueryAll(`[id="` + id + `"]`); len(byID) == 1 {
						return byID[0]
					}
				}
				return button
			}
		}
		return nil
	}
	for {
		s.WaitFor("the button "+name+" of the drawer to take a press", func() bool {
			return find() != nil
		})
		clicked := false
		s.rt.Batch(func() {
			s.Flush()
			if control := find(); control != nil {
				s.User.Click(control)
				clicked = true
			}
		})
		if clicked {
			return
		}
	}
}

// Field waits for the field with this label.
func (s *Screen) Field(label string) *testkit.TestEl {
	s.tb.Helper()
	var field *testkit.TestEl
	find := func() bool {
		field = s.fieldNow(label)
		return field != nil
	}
	s.WaitFor("the field "+label, find)
	if last := field; !find() { // it may have been drawn anew since
		return last
	}
	return field
}

// Fill replaces what is in a field. Letters that get lost on the way fail the test: a person who types
// loses them too.
func (s *Screen) Fill(label, text string) {
	s.tb.Helper()
	s.Field(label)
	s.rt.Batch(func() {
		s.Flush()
		if f := s.fieldNow(label); f != nil {
			s.User.Clear(f)
		}
	})
	s.Field(label)
	s.rt.Batch(func() {
		s.Flush()
		if f := s.fieldNow(label); f != nil {
			s.User.Type(f, text)
		}
	})
	s.Flush()
	if now := s.Field(label).Value(); lost(text, now) {
		s.tb.Fatalf("letters were lost: %q became %q in the field %s", text, now, label)
	}
}

func (s *Screen) fieldNow(label string) *testkit.TestEl {
	var field *testkit.TestEl
	for _, l := range s.QueryAll("label") {
		if name, _, _ := strings.Cut(l.Text(), " *"); strings.TrimSpace(name) != label {
			continue
		}
		id, _ := l.Attr("for")
		if id == "" {
			continue
		}
		if found := s.QueryAll(`[id="` + id + `"]`); len(found) > 0 {
			field = found[0]
		}
	}
	return field
}

// lost reports whether a field has only some of the letters that were typed, in the same order. A
// field may write a text in its own way, such as "1,200" for "1200", and that is not a loss.
func lost(typed, now string) bool {
	left := []rune(now)
	for _, letter := range typed {
		if len(left) > 0 && left[0] == letter {
			left = left[1:]
		}
	}
	return len(left) == 0 && len(now) < len(typed)
}

// WaitFor waits until the page is as expected and has drawn everything that comes with it, or what
// is pressed next might be replaced under the finger. It shows the page when that does not happen.
func (s *Screen) WaitFor(what string, done func() bool) {
	s.tb.Helper()
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(time.Millisecond) {
		s.Flush()
		if done() {
			s.Flush()
			return
		}
	}
	s.tb.Fatalf("waited in vain for %s; the page says:\n%s", what, s.Text())
}
