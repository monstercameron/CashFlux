// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A test that compares pages waits until nothing loads any more. However slow the computer is, an answer that
// is still to come is known, until it is there or its part of the page is gone.
func TestWhatIsStillToComeIsKnown(t *testing.T) {
	answer, shown, loading := make(chan struct{}), rx.New(true), rx.New(false)
	var running *design.Runtime
	var page context.Context
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		page, running = ctx, design.Use(ctx)
		slow := design.Read(ctx, func(ctx context.Context) (string, error) { <-answer; return "it is there", nil })
		return h.Div(h.Text(func(t *rx.Track) string { value, _ := slow.Get(t); return value }), h.If(shown.Get, func(ctx context.Context) h.Node {
			design.Loading(ctx, loading.Get)
			return h.P(h.T("a part"))
		}))
	})
	is := func(when string, want bool) {
		t.Helper()
		if s.Flush(); running.ReadsPending() != want {
			t.Errorf("%s: loading is %t", when, !want)
		}
	}
	is("before the answer", true)
	close(answer)
	s.WaitFor("the answer", func() bool { return strings.Contains(s.Text(), "it is there") })
	is("after the answer", false)
	loading.Set(true)
	is("a part loads by itself", true)
	rx.Batch(page, func() {
		loading.Set(false)
		if !running.ReadsPending() {
			t.Error("the answer is there and not drawn: nothing is loading")
		}
	})
	is("its answer is drawn", false)
	loading.Set(true)
	is("it loads again", true)
	shown.Set(false)
	is("that part is gone", false)
}

// Whatever loads without Read says so with Loading.
func TestEverythingThatLoadsSaysSo(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		source := string(raw)
		if loads, said := strings.Count(source, "rx.NewResource"), strings.Count(source, "Loading(ctx, "); loads > said {
			t.Errorf("%s loads something in %d places and says so in %d. Use design.Read, or design.Loading beside it", filepath.ToSlash(path), loads, said)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
