// SPDX-License-Identifier: MIT

package gate

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// deviceUnlock renders the passkey / biometric unlock button on the lock screen when this device has a
// registered passkey and supports it. Any failure shows a live alert and returns focus to the passcode input.
func deviceUnlock(ctx context.Context, o Options, lead func()) h.Node {
	if o.CanDeviceUnlock == nil || o.DeviceUnlock == nil {
		return nil
	}
	can, busy, problem := rx.New(false), rx.New(false), rx.New("")
	runtime := design.Use(ctx)
	app.Go(ctx, func(probe context.Context) {
		if ok := o.CanDeviceUnlock(probe); probe.Err() == nil {
			can.Set(ok)
		}
	})
	return h.If(can.Get, func(ctx context.Context) h.Node {
		return h.Fragment(
			h.If(func(t *rx.Track) bool { return problem.Get(t) != "" }, func(ctx context.Context) h.Node {
				return design.Notice(ctx, widgets.AlertOpts{
					Common: kit.Common{ID: "gate-device-error"}, Tone: widgets.ToneDanger, Live: true,
					Text: kit.Lit(problem.Get(rx.Untracked())),
				})
			}),
			kit.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "device-unlock"}, Label: kit.Msg("web.gate.device"),
				Variant: kit.Secondary, Block: true, Busy: busy.Get,
				OnClick: func() {
					if busy.Peek() {
						return
					}
					busy.Set(true)
					problem.Set("")
					app.Go(ctx, func(run context.Context) {
						err := o.DeviceUnlock(context.WithoutCancel(run))
						if run.Err() != nil {
							return
						}
						busy.Set(false)
						if err != nil {
							problem.Set(runtime.Problem(err))
							lead()
						}
					})
				},
			}),
		)
	})
}
