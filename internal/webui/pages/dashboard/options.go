// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (p *home) configure(tileID, done string, settings map[string]string) {
	p.change(done, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Configure(ctx, tileID, settings) })
}

// toggle is a switch that shows what is saved.
func (p *home) toggle(ctx context.Context, label string, saved func(sheet) bool, set func(bool)) h.Node {
	on := rx.New(false)
	rx.WatchSync(ctx, func(t *rx.Track) { s, _ := p.data.Get(t); on.Set(saved(s)) })
	return kit.Switch(ctx, kit.SwitchOpts{Label: kit.Msg(label), On: on, OnChange: set})
}

// choice is a number a person can choose, with its wording.
type choice struct {
	number int
	label  string
}

// number offers a few numbers under their name, and the saved one is pressed.
func (p *home) number(ctx context.Context, label string, choices []choice, saved func(sheet) int, set func(int)) h.Node {
	value := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { s, _ := p.data.Get(t); value.Set(strconv.Itoa(saved(s))) })
	options := make([]kit.Option, len(choices))
	for i, c := range choices {
		options[i] = kit.Option{Value: strconv.Itoa(c.number), Label: kit.Msg(c.label)}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return h.P(kit.Msg(label).Node(ctx)) },
		func(ctx context.Context) h.Node {
			return kit.Segmented(ctx, kit.SegmentedOpts{Label: kit.Msg(label), Value: value, Options: options, OnChange: func(chosen string) {
				if number, err := strconv.Atoi(chosen); err == nil {
					set(number)
				}
			}})
		},
	}})
}
