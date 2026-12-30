// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"weak"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// The menu as somebody arranged it must be there in the first drawing, not a moment later.
func TestReadNowHasItInTheFirstDrawing(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want bool
	}{"there": {want: true}, "refused": {err: errors.New("locked")}} {
		t.Run(name, func(t *testing.T) {
			var got string
			var there bool
			draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				data := design.ReadNow(ctx, func(context.Context) (string, error) { return "arranged", c.err })
				got, there = data.Get(rx.Untracked())
				return h.P(h.T("A page"))
			})
			if there != c.want || there && got != "arranged" {
				t.Errorf("the first drawing has %q, %v", got, there)
			}
		})
	}
}

type readPayload struct{ body []byte }

func newReadPayload(size int) (*readPayload, weak.Pointer[readPayload]) {
	p := &readPayload{body: make([]byte, size)}
	return p, weak.Make(p)
}

func TestReadReleasesPayloadOnDispose(t *testing.T) {
	show := rx.New(true)
	var data *design.Data[*readPayload]
	var wp weak.Pointer[readPayload]
	var ready atomic.Bool
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.If(show.Get, func(ctx context.Context) h.Node {
			data = design.Read(ctx, func(context.Context) (*readPayload, error) {
				p, w := newReadPayload(64 << 10)
				wp = w
				return p, nil
			})
			return h.P(h.Text(func(t *rx.Track) string {
				if _, ok := data.Get(t); ok {
					ready.Store(true)
					return "loaded"
				}
				return "loading"
			}))
		})
	})
	s.WaitFor("loaded", ready.Load)
	if data.Peek() == nil {
		t.Fatal("expected loaded payload before dispose")
	}

	// Simulate leaving the page while data is still referenced.
	show.Set(false)
	s.WaitFor("disposed", func() bool { return s.Text() == "" })

	if data.Ready(rx.Untracked()) {
		t.Errorf("data.Ready() is still true after dispose")
	}
	if got, ok := data.Get(rx.Untracked()); ok || got != nil {
		t.Errorf("data.Get() returned (%p, %v) after dispose, want (nil, false)", got, ok)
	}
	for range 5 {
		runtime.GC()
		if wp.Value() == nil {
			break
		}
	}
	if wp.Value() != nil {
		t.Errorf("payload remained reachable after dispose and GC")
	}
}

func TestReadSlowAnswerAfterLeave(t *testing.T) {
	show := rx.New(true)
	started := make(chan struct{})
	release := make(chan struct{})
	canceled := make(chan bool, 1)
	var data *design.Data[*readPayload]

	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.If(show.Get, func(ctx context.Context) h.Node {
			data = design.Read(ctx, func(fctx context.Context) (*readPayload, error) {
				close(started)
				<-release
				canceled <- errors.Is(fctx.Err(), context.Canceled)
				return &readPayload{body: make([]byte, 1024)}, nil
			})
			return h.P(h.T("waiting"))
		})
	})
	<-started
	show.Set(false)
	s.WaitFor("left page", func() bool { return s.Text() == "" })
	close(release)

	if wasCanceled := <-canceled; !wasCanceled {
		t.Errorf("in-flight fetch context was not canceled after leaving page")
	}
	// Give the goroutine a chance to try publishing the late result.
	runtime.Gosched()
	if data.Ready(rx.Untracked()) || data.Peek() != nil {
		t.Errorf("late fetch answer populated disposed data: ready=%v peek=%v", data.Ready(rx.Untracked()), data.Peek())
	}
}

func TestReadOpenedTwiceInARow(t *testing.T) {
	show := rx.New(false)
	version := rx.New("first")
	var first, second *design.Data[string]
	var loaded atomic.Value // the page writes it on a thread of its own
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.If(show.Get, func(ctx context.Context) h.Node {
			want := version.Peek()
			d := design.Read(ctx, func(context.Context) (string, error) { return want, nil })
			if want == "first" {
				first = d
			} else {
				second = d
			}
			return h.P(h.Text(func(t *rx.Track) string {
				if v, ok := d.Get(t); ok {
					loaded.Store(v)
					return v
				}
				return ""
			}))
		})
	})
	show.Set(true)
	s.WaitFor("first loaded", func() bool { return loaded.Load() == "first" })
	show.Set(false)
	s.WaitFor("first left", func() bool { return first != nil && !first.Ready(rx.Untracked()) })

	version.Set("second")
	show.Set(true)
	s.WaitFor("second loaded", func() bool { return loaded.Load() == "second" })
	if second == nil || second.Peek() != "second" {
		t.Fatalf("second open got %v, want second", second)
	}
	if first.Ready(rx.Untracked()) || first.Peek() != "" {
		t.Errorf("first data was affected by second open: %q", first.Peek())
	}
	show.Set(false)
	s.WaitFor("second left", func() bool { return !second.Ready(rx.Untracked()) })
}

func TestReadWithClosingDrawer(t *testing.T) {
	show := rx.New(true)
	openKey := rx.New("item-1")
	var data *design.Data[string]
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.If(show.Get, func(ctx context.Context) h.Node {
			data = design.Read(ctx, func(context.Context) (string, error) { return "row-data", nil })
			return h.Div(
				design.Load(ctx, design.LoadOpts[string]{
					Data: data,
					View: func(_ context.Context, v rx.Getter[string]) h.Node { return h.P(h.Text(v)) },
				}),
				design.Drawer(ctx, design.DrawerOpts{
					Key:   openKey.Get,
					Ready: data.Ready,
					Close: func() { openKey.Set("") },
					Title: func(string) kit.Text { return kit.Lit("Details") },
					Body: func(_ context.Context, _ string, _ func()) h.Node {
						return h.P(h.Text(design.Field(data, func(v string) string { return v })))
					},
				}),
			)
		})
	})
	s.WaitFor("data loaded", func() bool { return data != nil && data.Peek() == "row-data" })

	// Closing the drawer while staying on the page keeps the page's data intact.
	openKey.Set("")
	if !data.Ready(rx.Untracked()) || data.Peek() != "row-data" {
		t.Errorf("closing drawer cleared page data: ready=%v peek=%q", data.Ready(rx.Untracked()), data.Peek())
	}

	// Reopening and leaving the page while the drawer is open/closing disposes cleanly.
	openKey.Set("item-1")
	show.Set(false)
	s.WaitFor("page left", func() bool { return !data.Ready(rx.Untracked()) })
	if data.Peek() != "" {
		t.Errorf("data still held after leaving page with drawer: %q", data.Peek())
	}
}

func TestReadUncomparableTypesAndReload(t *testing.T) {
	type payload struct {
		items []string
		meta  map[string]int
	}
	var want atomic.Int32
	want.Store(1)
	var data *design.Data[payload]
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		data = design.Read(ctx, func(context.Context) (payload, error) {
			return payload{items: []string{"a"}, meta: map[string]int{"n": int(want.Load())}}, nil
		})
		return h.P(h.T("ok"))
	})
	s.WaitFor("first load", func() bool {
		got, ok := data.Get(rx.Untracked())
		return ok && got.meta["n"] == 1 && slices.Equal(got.items, []string{"a"})
	})
	want.Store(2)
	data.Reload()
	s.WaitFor("reload", func() bool {
		got, ok := data.Get(rx.Untracked())
		return ok && got.meta["n"] == 2
	})
}

func TestReadTypedNilInterface(t *testing.T) {
	var data *design.Data[error]
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		data = design.Read(ctx, func(context.Context) (error, error) { return nil, nil })
		return h.P(h.T("ok"))
	})
	s.WaitFor("nil interface ready", func() bool {
		got, ok := data.Get(rx.Untracked())
		return ok && got == nil
	})
}

func TestReadByKeyChange(t *testing.T) {
	key := rx.New("first")
	var data *design.Data[string]
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		data = design.ReadBy(ctx, key.Get, func(_ context.Context, k string) (string, error) {
			return "val:" + k, nil
		})
		return h.P(h.T("ok"))
	})
	s.WaitFor("first key", func() bool { return data.Peek() == "val:first" })
	key.Set("second")
	s.WaitFor("second key", func() bool { return data.Peek() == "val:second" })
}
