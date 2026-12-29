// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// cabinet keeps files and refuses the ones named in bad.
type cabinet struct {
	mu    sync.Mutex
	bad   map[string]bool
	files map[string]string // id to contents
	tried []string
}

func (c *cabinet) add(_ context.Context, id string, file design.PickedFile) (kernel.Receipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tried = append(c.tried, id)
	if c.bad[file.Name] {
		return kernel.Receipt{}, errors.New("no")
	}
	c.files[id] = file.Name + ":" + string(file.Data)
	return kernel.Receipt{}, nil
}

func TestPickFiles(t *testing.T) {
	c := &cabinet{bad: map[string]bool{"b.pdf": true}, files: map[string]string{}}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.PickFiles(ctx, design.PickFilesOpts{Label: kit.Lit("Add files"), Accept: "image/*,.pdf", Multiple: true, Add: c.add,
			Line: func(id string) *widgets.Action { return &widgets.Action{ID: "attach", Label: kit.Lit("Attach")} }})
	})
	expect(t, len(s.QueryAll("input")), 1) // no camera without a finger
	expect(t, strings.Contains(s.Text(), "choose them"), true)
	s.QueryAll("input")[0].SelectFiles(device.NewMemoryFile("a.png", "image/png", []byte("A")), device.NewMemoryFile("b.pdf", "application/pdf", []byte("B")), device.NewMemoryFile("c.png", "image/png", []byte("C")))
	s.WaitFor("two files, although one failed", func() bool { return strings.Count(s.Text(), "Attach") == 2 })
	expect(t, len(c.files), 2)

	c.mu.Lock()
	c.bad = nil
	c.mu.Unlock()
	s.Press("button", "Try again")
	s.WaitFor("the third file", func() bool { return strings.Count(s.Text(), "Attach") == 3 })
	if len(c.tried) != 4 || c.tried[1] != c.tried[3] {
		t.Errorf("trying again took another id: %v", c.tried)
	}
	if !strings.Contains(c.files[c.tried[1]], "b.pdf:B") {
		t.Errorf("kept %v", c.files)
	}
}

func TestPickFilesByCamera(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.Coarse, true)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		ctx = observers.WithMocks(ctx, window)
		return h.Div(design.PickFiles(ctx, design.PickFilesOpts{Label: kit.Lit("Receipts")}), design.PickFiles(ctx, design.PickFilesOpts{Label: kit.Lit("Statements"), Accept: ".csv"}))
	})
	if cameras := s.QueryAll("input[capture]"); len(cameras) != 1 {
		t.Errorf("%d cameras, want one: a statement is no photo", len(cameras))
	}
}

func TestPickFilesRefusesAHugeFile(t *testing.T) {
	c := &cabinet{files: map[string]string{}}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.PickFiles(ctx, design.PickFilesOpts{Label: kit.Lit("Add files"), Add: c.add})
	})
	expect(t, strings.Contains(s.Text(), "Drop a file here, or press to choose it"), true)
	file := device.NewMemoryFile("film.mov", "video/quicktime", nil)
	file.Size = 1 << 32
	s.QueryAll("input")[0].SelectFiles(file)
	s.WaitFor("the reason", func() bool { return strings.Contains(s.Text(), "larger than 20 MB") })
	expect(t, len(c.tried), 0)
}

func TestPickFilesAreScreenOnly(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.Div(
			design.PickFiles(ctx, design.PickFilesOpts{Label: kit.Lit("Add files")}),
			design.PickFilesQuiet(ctx, design.PickFilesOpts{Label: kit.Lit("Add receipt")}),
		)
	})
	if got := len(s.QueryAll("[data-screen]")); got != 2 {
		t.Fatalf("expected 2 [data-screen] pickers (PickFiles and PickFilesQuiet), got %d", got)
	}
}

func TestDropFilesOnAPage(t *testing.T) {
	c := &cabinet{bad: map[string]bool{"b.pdf": true}, files: map[string]string{}}
	open := rx.New(false)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Lit("Files"), Drop: &design.DropOpts{
			PickFilesOpts: design.PickFilesOpts{Label: kit.Lit("Drop to add"), Accept: "image/*,.pdf", Multiple: true, Add: c.add}, When: open.Get,
		}})
	})
	drag := func(event string) { s.DispatchWindowEventData(event, testkit.EventData{}) }
	veils := func() int { s.Flush(); return len(s.QueryAll("[data-veil]")) }
	drag("dragenter")
	expect(t, veils(), 0) // nobody may add files now
	open.Set(true)
	drag("dragstart")
	drag("dragenter")
	expect(t, veils(), 0) // a row of the page
	drag("dragend")
	drag("dragenter")
	expect(t, veils(), 1)
	s.QueryAll("[data-veil]")[0].DropFiles(device.NewMemoryFile("a.png", "image/png", []byte("A")), device.NewMemoryFile("b.pdf", "application/pdf", []byte("B")), device.NewMemoryFile("c.exe", "", []byte("C")))
	s.WaitFor("only the refused files", func() bool { return len(s.QueryAll("[data-row]")) == 2 && strings.Count(s.Text(), "Try again") == 1 })
	expect(t, veils(), 0)
	expect(t, len(c.files), 1)
	expect(t, len(c.tried), 2)
	if !strings.Contains(s.Text(), "This kind of file cannot be added here.") {
		t.Errorf("the page does not say why: %s", s.Text())
	}
	s.QueryAll("[data-row] button")[0].Click()
	s.WaitFor("a second try", func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.tried) == 3 })
}
