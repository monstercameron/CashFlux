// SPDX-License-Identifier: MIT

package gate

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	// before is how long before the lock a person hears of it.
	before = 30 * time.Second
	soonID = "locks-soon"
)

// often is how often it looks whether that is now.
var often = 5 * time.Second

// tellBefore says that CashFlux is about to lock while something is typed on the page that is not saved,
// because that goes with the lock. The message goes when somebody is there again.
func tellBefore(ctx context.Context, o Options) {
	if o.Left == nil {
		return
	}
	runtime := design.Use(ctx)
	stayed := make(chan struct{}, 1)
	app.Go(ctx, func(ctx context.Context) {
		told := false
		defer func() {
			if told {
				runtime.Toasts.Dismiss(soonID)
			}
		}()
		tick := time.NewTicker(often)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stayed:
				told = false
				if o.Stay != nil {
					_ = o.Stay(ctx)
				}
				continue
			case <-tick.C:
			}
			soon := false
			if runtime.Unsaved() {
				left, ok := o.Left()
				soon = ok && left <= before
			}
			switch {
			case soon && !told && ctx.Err() == nil:
				runtime.Toasts.Show(widgets.Toast{
					ID: soonID, Tone: widgets.ToneWarning, Duration: -1,
					Title: kit.Msg("web.gate.soon"), Text: kit.Msg("web.gate.soon.text"), ActionLabel: kit.Msg("web.gate.stay"),
					OnAction: func() {
						select {
						case stayed <- struct{}{}:
						default:
						}
					},
				})
			case !soon && told:
				runtime.Toasts.Dismiss(soonID)
			}
			told = soon
		}
	})
}
