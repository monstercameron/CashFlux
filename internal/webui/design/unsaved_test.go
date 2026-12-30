// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A new version of the app may open by itself only while nobody would lose what they typed.
func TestUnsavedKnowsOfEveryDraftOnThePage(t *testing.T) {
	var app *design.Runtime
	open, order := rx.New(true), rx.New(false)
	store := &saver{}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		app = design.Use(ctx)
		design.GuardDirty(ctx, order.Get)
		return h.If(open.Get, func(ctx context.Context) h.Node {
			return design.Editor(ctx, design.EditorOpts[record]{
				Initial: savings(), Fields: recordFields, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
			})
		})
	})
	is := func(want bool, when string) {
		t.Helper()
		if app.Unsaved() != want {
			t.Errorf("%s: unsaved is %t", when, !want)
		}
	}
	is(false, "as the form opens")
	s.Fill("Name", "Rainy day")
	is(true, "with a new name")
	s.Fill("Name", "Savings")
	is(false, "with the old name again")
	order.Set(true)
	is(true, "with a draft outside the form")
	order.Set(false)
	s.Fill("Name", "Rainy day")
	open.Set(false)
	s.Flush()
	is(false, "with the form gone")
	open.Set(true)
	s.Flush()
	s.Fill("Name", "Rainy day")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	is(false, "after saving")
}

// Pressing Close or Cancel on a drawer while a save or command is still in flight must not ask
// about unsaved changes or abort the save; once saving finishes, the drawer closes cleanly (#856).
func TestClosingDrawerWhileSavingIsHarmless(t *testing.T) {
	t.Run("editor submit", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan error, 1)
		t.Cleanup(func() {
			select {
			case release <- nil:
			default:
			}
		})
		var closeAttempts atomic.Int32
		var savedCount atomic.Int32
		var app *design.Runtime
		var rc *router.Context

		s := webuitest.New(t).Open(t, "/t", "/t?open=a", func(ctx context.Context, r *router.Context) h.Node {
			app, rc = design.Use(ctx), r
			closeDrawer := func() {
				closeAttempts.Add(1)
				r.SetQuery(design.OpenKey, "", router.WithScroll(false))
			}
			return design.Drawer(ctx, design.DrawerOpts{
				Key:   func(tr *rx.Track) string { return r.Query(tr, design.OpenKey) },
				Close: closeDrawer,
				Title: func(string) kit.Text { return kit.Lit("Edit") },
				Body: func(ctx context.Context, key string, leave func()) h.Node {
					if key == "" {
						return h.Fragment()
					}
					return design.Editor(ctx, design.EditorOpts[record]{
						Initial: savings(), Fields: recordFields, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: leave,
						Save: func(saveCtx context.Context, _ record) (kernel.Receipt, error) {
							close(started)
							select {
							case err := <-release:
								if err == nil {
									savedCount.Add(1)
								}
								return kernel.Receipt{}, err
							case <-saveCtx.Done():
								return kernel.Receipt{}, saveCtx.Err()
							}
						},
					})
				},
			})
		}, copyText)

		s.Fill("Name", "Rainy day")
		s.Press("button", "Save")
		<-started

		// Attempt to close via the drawer close button and via Cancel while saving is in flight.
		s.Press("button", "Close")
		s.Press("button", "Cancel")
		if got := closeAttempts.Load(); got != 0 {
			t.Fatalf("close was called %d time(s) while saving was still in flight", got)
		}

		// Finish saving; the editor closes the drawer cleanly with no dirty prompt.
		release <- nil
		s.WaitFor("drawer to close after save", func() bool { return rc.PeekQuery(design.OpenKey) == "" })
		if savedCount.Load() != 1 || app.Unsaved() {
			t.Fatalf("savedCount=%d unsaved=%v", savedCount.Load(), app.Unsaved())
		}
	})

	t.Run("failed submit re-enables close", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan error, 1)
		t.Cleanup(func() {
			select {
			case release <- nil:
			default:
			}
		})
		var closeAttempts atomic.Int32

		s := webuitest.New(t).Open(t, "/t", "/t?open=a", func(ctx context.Context, r *router.Context) h.Node {
			closeDrawer := func() {
				closeAttempts.Add(1)
				r.SetQuery(design.OpenKey, "", router.WithScroll(false))
			}
			return design.Drawer(ctx, design.DrawerOpts{
				Key:   func(tr *rx.Track) string { return r.Query(tr, design.OpenKey) },
				Close: closeDrawer,
				Title: func(string) kit.Text { return kit.Lit("Edit") },
				Body: func(ctx context.Context, key string, leave func()) h.Node {
					if key == "" {
						return h.Fragment()
					}
					return design.Editor(ctx, design.EditorOpts[record]{
						Initial: savings(), Fields: recordFields, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: leave,
						Save: func(_ context.Context, _ record) (kernel.Receipt, error) {
							close(started)
							return kernel.Receipt{}, <-release
						},
					})
				},
			})
		}, copyText)

		s.Fill("Name", "Rainy day")
		s.Press("button", "Save")
		<-started
		release <- errors.New("save failed")
		s.WaitFor("error alert to appear", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })

		s.Press("button", "Cancel")
		if got := closeAttempts.Load(); got != 1 {
			t.Fatalf("after failed save, Cancel called close %d times, want 1", got)
		}
	})

	t.Run("command inside drawer", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		released := false
		finish := func() {
			if !released {
				released = true
				close(release)
			}
		}
		t.Cleanup(finish)
		var closeAttempts atomic.Int32
		var rc *router.Context

		s := webuitest.New(t).Open(t, "/t", "/t?open=a", func(ctx context.Context, r *router.Context) h.Node {
			rc = r
			closeDrawer := func() {
				closeAttempts.Add(1)
				r.SetQuery(design.OpenKey, "", router.WithScroll(false))
			}
			return design.Drawer(ctx, design.DrawerOpts{
				Key:   func(tr *rx.Track) string { return r.Query(tr, design.OpenKey) },
				Close: closeDrawer,
				Title: func(string) kit.Text { return kit.Lit("Order") },
				Body: func(ctx context.Context, key string, leave func()) h.Node {
					if key == "" {
						return h.Fragment()
					}
					cmd := design.NewCommand(ctx)
					saved := rx.New(false)
					design.GuardDirty(ctx, func(tr *rx.Track) bool { return !saved.Get(tr) })
					return kit.Button(ctx, kit.ButtonOpts{
						Label: kit.Lit("Save order"), Busy: cmd.IsBusy,
						OnClick: func() {
							cmd.Run(design.RunOpts{
								Do: func(context.Context) (kernel.Receipt, error) {
									close(started)
									<-release
									return kernel.Receipt{}, nil
								},
								Then: func(kernel.Receipt) { saved.Set(true); leave() },
							})
						},
					})
				},
			})
		}, copyText)

		s.Press("button", "Save order")
		<-started
		s.Press("button", "Close")
		if got := closeAttempts.Load(); got != 0 {
			t.Fatalf("close was called %d time(s) while command was running", got)
		}
		finish()
		s.WaitFor("drawer to close after command", func() bool { return rc.PeekQuery(design.OpenKey) == "" })
	})
}

// A form that starts with what somebody typed elsewhere has something to lose as it opens, and nothing
// more once it is saved.
func TestWhatWasTypedElsewhereIsUnsaved(t *testing.T) {
	var app *design.Runtime
	store := &saver{}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		app = design.Use(ctx)
		return design.Editor(ctx, design.EditorOpts[record]{
			Initial: savings(), Brought: true, Fields: recordFields, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
		})
	})
	if !app.Unsaved() {
		t.Error("nothing counts as unsaved when the form opens")
	}
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if app.Unsaved() {
		t.Error("it still counts as unsaved after saving")
	}
}
