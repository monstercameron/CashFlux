// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/anim"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Whoever deletes the record in the drawer is never told that it was removed on another device, not
// when the new data could be there first, and not while the drawer slides out.
func TestADeletedRecordIsLeftBeforeItIsGone(t *testing.T) {
	for name, motion := range map[string]anim.ReducedMotionPolicy{"at once": anim.ReducedMotionAlways, "sliding out": anim.ReducedMotionNever} {
		t.Run(name, func(t *testing.T) {
			var deleted, saidGone atomic.Bool
			open := rx.New("rent")
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				ctx = anim.WithReducedMotionPolicy(ctx, motion)
				data := design.Read(ctx, func(context.Context) (bool, error) { return deleted.Load(), nil })
				gone := func(t *rx.Track) bool { is, _ := data.Get(t); return is }
				command, commits := design.NewCommand(ctx), design.Use(ctx).Commits
				remove := func(context.Context) (kernel.Receipt, error) {
					deleted.Store(true)
					commits.Update(func(n uint64) uint64 { return n + 1 })
					time.Sleep(20 * time.Millisecond) // long enough for the page to read it
					return kernel.Receipt{}, nil
				}
				drawer := design.Drawer(ctx, design.DrawerOpts{
					Key: open.Get, Ready: data.Ready, Close: func() { open.Set("") }, Title: func(string) kit.Text { return kit.Lit("Rent") },
					Body: func(ctx context.Context, _ string, close func()) h.Node {
						return h.IfElse(gone, func(ctx context.Context) h.Node {
							saidGone.Store(true)
							return design.Gone(ctx, close)
						}, func(ctx context.Context) h.Node {
							return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), OnClick: func() {
								command.Run(design.RunOpts{Do: remove, Then: func(kernel.Receipt) { close() }})
							}})
						})
					},
				})
				return h.Div(drawer, h.If(gone, func(context.Context) h.Node { return h.P(h.T("No payments")) }))
			})
			s.Press("button", "Delete")
			s.WaitFor("the list", func() bool { return strings.Contains(s.Text(), "No payments") })
			if saidGone.Load() {
				t.Error("the drawer said that the record no longer exists")
			}
		})
	}
}

// A command that goes on after a commit does not keep the page from showing it.
func TestALongCommandDoesNotHoldTheDataBack(t *testing.T) {
	end := make(chan struct{})
	defer close(end)
	var made atomic.Bool
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		data := design.Read(ctx, func(context.Context) (bool, error) { return made.Load(), nil })
		command, commits := design.NewCommand(ctx), design.Use(ctx).Commits
		return h.Div(
			kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Ask"), OnClick: func() {
				command.Run(design.RunOpts{Do: func(context.Context) (kernel.Receipt, error) {
					made.Store(true)
					commits.Update(func(n uint64) uint64 { return n + 1 })
					<-end
					return kernel.Receipt{}, nil
				}})
			}}),
			h.If(func(t *rx.Track) bool { is, _ := data.Get(t); return is }, func(context.Context) h.Node { return h.P(h.T("The question")) }))
	})
	s.Press("button", "Ask")
	s.WaitFor("the question", func() bool { return strings.Contains(s.Text(), "The question") })
}
