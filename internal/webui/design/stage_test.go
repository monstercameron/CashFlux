// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestStageProgressiveAndExpandAll(t *testing.T) {
	on := true
	var stage *design.Stage
	built := make([]int, 3)

	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		stage = design.NewStage(ctx, design.StageOptions{Initial: 1, Step: 1, Delay: 0, Enabled: &on})
		items := []h.Item{stage.Listeners()}
		for i := range 3 {
			idx := i
			items = append(items, stage.Wrap(ctx, idx, 320, func(context.Context) h.Node {
				built[idx]++
				return h.Div(h.T("tile-" + string(rune('a'+idx))))
			}))
		}
		return h.Div(items...)
	})

	if txt := s.Text(); !strings.Contains(txt, "tile-a") || strings.Contains(txt, "tile-b") || strings.Contains(txt, "tile-c") {
		t.Fatalf("initial mount got %q, want only tile-a", txt)
	}
	if built[0] != 1 || built[1] != 0 || built[2] != 0 {
		t.Fatalf("initial built counts = %v, want [1 0 0]", built)
	}
	if spacers := s.QueryAll(`[aria-hidden="true"]`); len(spacers) != 2 {
		t.Fatalf("initial placeholders = %d, want 2", len(spacers))
	}

	if more := stage.Step(); !more {
		t.Fatal("expected more items after first step")
	}
	s.Flush()
	if txt := s.Text(); !strings.Contains(txt, "tile-b") || strings.Contains(txt, "tile-c") {
		t.Fatalf("after step got %q, want tile-a and tile-b", txt)
	}
	if built[0] != 1 || built[1] != 1 || built[2] != 0 {
		t.Fatalf("after step built counts = %v, want [1 1 0]", built)
	}

	if !stage.ExpandAll() {
		t.Fatal("expected ExpandAll to report pending items")
	}
	s.Flush()
	if txt := s.Text(); !strings.Contains(txt, "tile-c") {
		t.Fatalf("after ExpandAll got %q, want tile-c", txt)
	}
	if built[0] != 1 || built[1] != 1 || built[2] != 1 {
		t.Fatalf("after ExpandAll built counts = %v, want [1 1 1]", built)
	}
	if stage.ExpandAll() {
		t.Fatal("expected second ExpandAll to be a no-op")
	}
}

func TestStageZeroHeightOmitsPlaceholderAndShowsNewestData(t *testing.T) {
	on := true
	version := rx.New("old")
	var stage *design.Stage
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		stage = design.NewStage(ctx, design.StageOptions{Initial: 1, Enabled: &on})
		return h.Div(
			stage.Wrap(ctx, 0, 0, func(context.Context) h.Node {
				return h.P(h.Text(func(tr *rx.Track) string { return "First:" + version.Get(tr) }))
			}),
			stage.Wrap(ctx, 1, 0, func(context.Context) h.Node {
				return h.P(h.Text(func(tr *rx.Track) string { return "Second:" + version.Get(tr) }))
			}),
			stage.Wrap(ctx, 2, 0, func(context.Context) h.Node {
				return h.P(h.Text(func(tr *rx.Track) string { return "Third:" + version.Get(tr) }))
			}),
		)
	})

	if spacers := s.QueryAll(`[aria-hidden="true"]`); len(spacers) != 0 {
		t.Fatalf("height 0 placeholders = %d, want 0", len(spacers))
	}
	if got := s.Text(); !strings.Contains(got, "First:old") || strings.Contains(got, "Second:") {
		t.Fatalf("initial stage = %q, want only First:old", got)
	}
	version.Set("new")
	s.Flush()
	stage.Step()
	s.Flush()
	if got := s.Text(); !strings.Contains(got, "First:new") || !strings.Contains(got, "Second:new") || strings.Contains(got, "old") {
		t.Fatalf("after mid-stage update = %q, want First:new and Second:new (no old)", got)
	}
	stage.ExpandAll()
	s.Flush()
	if got := s.Text(); !strings.Contains(got, "Third:new") || strings.Contains(got, "old") {
		t.Fatalf("after ExpandAll = %q, want Third:new (no old)", got)
	}
}

func TestStageDisabledMountsAllSynchronously(t *testing.T) {
	off := false
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		stage := design.NewStage(ctx, design.StageOptions{Initial: 0, Enabled: &off})
		return h.Div(
			stage.Wrap(ctx, 0, 200, func(context.Context) h.Node { return h.P(h.T("one")) }),
			stage.Wrap(ctx, 1, 0, func(context.Context) h.Node { return h.P(h.T("two")) }),
		)
	})
	if txt := s.Text(); !strings.Contains(txt, "one") || !strings.Contains(txt, "two") {
		t.Fatalf("disabled stage got %q, want one and two", txt)
	}
}

func TestStackedAndBesideMountSynchronouslyNatively(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Stacked(ctx,
			func(context.Context) h.Node { return h.P(h.T("Top")) },
			func(context.Context) h.Node {
				return design.Beside(ctx,
					func(context.Context) h.Node { return h.P(h.T("Main")) },
					func(context.Context) h.Node { return h.P(h.T("Aside")) },
				)
			},
		)
	})
	got := s.Text()
	for _, want := range []string{"Top", "Main", "Aside"} {
		if !strings.Contains(got, want) {
			t.Fatalf("native Stacked/Beside got %q, missing %q", got, want)
		}
	}
}

func TestStageCancelStopsPendingTimer(t *testing.T) {
	on := true
	ctx, cancel := context.WithCancel(context.Background())
	stage := design.NewStage(ctx, design.StageOptions{Initial: 0, Step: 1, Delay: 40 * time.Millisecond, Enabled: &on})
	ready := stage.Ready(0)
	cancel()
	time.Sleep(80 * time.Millisecond)
	if ready(rx.Untracked()) {
		t.Fatal("cancelled stage mounted item 0 after ctx cancel")
	}
}

func TestBesideWhenKeepsMainMountedWhenAsideArrives(t *testing.T) {
	show := rx.New(false)
	mainMounts := 0
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.BesideWhen(ctx,
			func(context.Context) h.Node {
				mainMounts++
				return h.P(h.T("Main"))
			},
			func(context.Context) h.Node { return h.P(h.T("Aside")) },
			show.Get,
		)
	})
	initialMounts := mainMounts
	if initialMounts == 0 || !strings.Contains(s.Text(), "Main") || strings.Contains(s.Text(), "Aside") {
		t.Fatalf("initial: mounts=%d text=%q", initialMounts, s.Text())
	}
	show.Set(true)
	s.Flush()
	if mainMounts != initialMounts || !strings.Contains(s.Text(), "Aside") {
		t.Fatalf("after aside arrived: mounts=%d (was %d) text=%q", mainMounts, initialMounts, s.Text())
	}
}
