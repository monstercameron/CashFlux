// SPDX-License-Identifier: MIT

package settings

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// notHere is the answer about something that this version of the app cannot do yet.
const notHere = "settings.problem.notHere"

// absent are the sections that this version of the app cannot do yet.
type absent map[string]bool

// missing asks each part of the app that may not be there. Another failure is shown by the section
// itself.
func (p *page) missing(ctx context.Context) (absent, error) {
	// Nothing reads the look yet: a change of it would be saved and never seen.
	out := absent{appearance: true}
	ask := func(err error, sections ...string) {
		for _, id := range sections {
			out[id] = refusedWith(err, notHere)
		}
	}
	_, err := p.area.Service(ctx)
	ask(err, service)
	_, err = p.area.Safety(ctx)
	ask(err, files, erase)
	_, err = p.area.SyncStatus(ctx)
	ask(err, cloud)
	_, err = p.area.LockStatus(ctx)
	ask(err, vault)
	_, err = p.area.Books(ctx)
	ask(err, workspaces)
	return out, nil
}

// orNotYet shows a section, or one sentence that it is not there yet instead of controls that do
// nothing.
func orNotYet(id string, missing *design.Data[absent], body func(context.Context) h.Node) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Load(ctx, design.LoadOpts[absent]{Data: missing, Lines: 4, View: func(_ context.Context, now rx.Getter[absent]) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return now(t)[id] }, func(ctx context.Context) h.Node {
				return h.P(ds.Prose, kit.Msg("web.settings."+id+".notYet").Node(ctx))
			}, body)
		}})
	}
}
