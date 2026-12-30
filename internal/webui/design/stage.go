// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

var stageRoom = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("height: var(--stage-h)")) }}

// StageOptions configures a Stage.
type StageOptions struct {
	// Initial is how many leading items mount synchronously before yielding.
	Initial int
	// Step is how many additional items mount on each macrotask yield (defaults to 1).
	Step int
	// Delay is how long to wait between yields (defaults to defaultStageDelay on browser builds).
	Delay time.Duration
	// Enabled overrides the platform default when non-nil.
	Enabled *bool
}

// Stage mounts leading items synchronously and yields to the browser between remaining items so
// opening a long page or board does not form one uninterrupted main-thread block. Callers pass a
// positive heightPx to Wrap to keep a fixed-height placeholder while waiting (preventing layout
// jumps and preserving scrollHeight), or 0 where no height can be reserved (Stacked/Beside).
// Disabled on native builds (!js || !wasm) unless explicitly enabled in StageOptions or by Runtime.InSteps.
type Stage struct {
	ctx     context.Context
	enabled bool
	step    int
	delay   time.Duration

	budget *rx.Signal[int]
	all    *rx.Signal[bool]

	mu      sync.Mutex
	maxSeen int
	pacer   pacer
}

// NewStage creates a Stage bound to ctx. Any scheduled yield is cancelled when ctx finishes.
// When the URL has a #hash fragment and Enabled is unset, staging is skipped and the target is
// scrolled into view after commit.
func NewStage(ctx context.Context, opts StageOptions) *Stage {
	enabled := defaultStageEnabled || drawsInSteps(ctx)
	if opts.Enabled != nil {
		enabled = *opts.Enabled
	} else if hasURLHash() {
		enabled = false
		if ctx != nil {
			rx.AfterCommit(ctx, scrollToURLHash)
		}
	}
	step := max(1, opts.Step)
	delay := opts.Delay
	if delay <= 0 {
		delay = defaultStageDelay
	}
	initial := max(0, opts.Initial)
	s := &Stage{
		ctx:     ctx,
		enabled: enabled,
		step:    step,
		delay:   delay,
		budget:  rx.New(initial),
		all:     rx.New(!enabled),
	}
	if enabled && ctx != nil {
		context.AfterFunc(ctx, s.stop)
		onReturn(ctx, func() { s.ExpandAll() })
	}
	return s
}

// drawsInSteps reports Runtime.InSteps.
func drawsInSteps(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	rt, ok := rx.Use(ctx, runtimeKey)
	return ok && rt.InSteps
}

// MountFolded is when the body of a closed disclosure is mounted: in a browser once somebody opens it, so that
// opening the page does not wait for what nobody sees.
func MountFolded(ctx context.Context) kit.DisclosureMount {
	if defaultStageEnabled || drawsInSteps(ctx) {
		return kit.DisclosureLazyOnce
	}
	return kit.DisclosureEager
}

// Ready returns a reactive getter reporting whether the item at index should mount.
// Registering index ensures the stage schedules macrotask yields until index is mounted.
func (s *Stage) Ready(index int) rx.Getter[bool] {
	if !s.enabled {
		return rx.Const(true)
	}
	s.mu.Lock()
	if index+1 > s.maxSeen {
		s.maxSeen = index + 1
	}
	needSchedule := !s.all.Peek() && s.budget.Peek() <= index
	s.mu.Unlock()
	if needSchedule {
		s.schedule()
	}
	return func(t *rx.Track) bool {
		return s.all.Get(t) || index < s.budget.Get(t)
	}
}

// Wrap returns a node that mounts build once index is ready. When heightPx > 0 it renders an
// aria-hidden spacer of heightPx pixels until then so the layout reserves space without jumping;
// when heightPx <= 0 it renders nothing until ready (no extra wrapper or gap).
func (s *Stage) Wrap(ctx context.Context, index, heightPx int, build func(context.Context) h.Node) h.Node {
	ready := s.Ready(index)
	if !s.enabled {
		return build(ctx)
	}
	if heightPx <= 0 {
		return h.If(ready, build)
	}
	height := strconv.Itoa(heightPx) + "px"
	return h.IfElse(ready, build, func(context.Context) h.Node {
		return h.Div(stageRoom.Sheet(), css.BindProp("--stage-h", rx.Const(height)), h.Aria("hidden", "true"))
	})
}

// ExpandAll immediately allows every staged item to mount and stops any pending timer.
func (s *Stage) ExpandAll() bool {
	if !s.enabled || s.all.Peek() {
		return false
	}
	s.finish()
	return true
}

// Step advances the mount budget by Step items. It reports whether more items remain deferred.
func (s *Stage) Step() bool {
	if !s.enabled || s.all.Peek() || (s.ctx != nil && s.ctx.Err() != nil) {
		return false
	}
	s.mu.Lock()
	maxSeen := s.maxSeen
	s.mu.Unlock()
	next := s.budget.Peek() + s.step
	if next >= maxSeen {
		s.finish()
		return false
	}
	s.budget.Set(next)
	s.schedule()
	return true
}

// Listeners expands all staged items immediately on print, hashchange, or browser Find (Ctrl+F / Cmd+F).
func (s *Stage) Listeners() h.Item {
	if !s.enabled {
		return h.Group()
	}
	return h.If(func(t *rx.Track) bool { return !s.all.Get(t) }, func(context.Context) h.Node {
		return h.Span(h.Attr("hidden", ""),
			h.OnWindow("beforeprint", func(h.Event) { s.ExpandAll() }),
			h.OnWindow("hashchange", func(h.Event) { s.ExpandAll() }),
			h.OnWindow("keydown", func(e h.Event) {
				if (e.CtrlKey() || e.MetaKey()) && !e.AltKey() && (e.Key() == "f" || e.Key() == "F") {
					s.ExpandAll()
				}
			}),
		)
	})
}

func (s *Stage) finish() {
	s.stop()
	s.all.Set(true)
	if s.ctx != nil {
		rx.AfterCommit(s.ctx, tryRestoreScroll)
	}
}

func (s *Stage) schedule() {
	if s.delay <= 0 || s.all.Peek() {
		return
	}
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	s.pacer.after(ctx, s.delay, func() { s.Step() })
}

func (s *Stage) stop() { s.pacer.stop() }
