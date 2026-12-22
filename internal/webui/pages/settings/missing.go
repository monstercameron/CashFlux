// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// notHere is the answer about something that this version of the app cannot do yet.
const notHere = "settings.problem.notHere"

// saves is false as long as a reload brings back what was there before. Restoring a backup, another
// workspace and starting over would not last, so they are not offered.
const saves = false

// absent are the sections that this version of the app cannot do yet.
type absent map[string]bool

// sections are those in the order of the index.
func (a absent) sections() []string {
	all := []string{appearance, service, files, cloud, vault, workspaces, erase}
	return slices.DeleteFunc(all, func(id string) bool { return !a[id] })
}

// missing asks each part of the app that may not be there. Another failure is shown by the section
// itself.
func (p *page) missing(ctx context.Context) (absent, error) {
	out := absent{}
	ask := func(err error, sections ...string) {
		for _, id := range sections {
			out[id] = refusedWith(err, notHere)
		}
	}
	_, err := p.area.Appearance(ctx)
	ask(err, appearance)
	ai, err := p.area.Service(ctx)
	ask(err, service)
	if err == nil {
		out[service] = !ai.CanReach && !ai.OldWebKey
	}
	_, err = p.area.Safety(ctx)
	ask(err, files, erase)
	_, err = p.area.SyncStatus(ctx)
	ask(err, cloud)
	_, err = p.area.LockStatus(ctx)
	ask(err, vault)
	_, err = p.area.Books(ctx)
	ask(err, workspaces)
	if !p.saves {
		out[files], out[workspaces], out[erase] = true, true, true
	}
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

// allNotYet lists the sections that are not there yet, each with its sentence.
func allNotYet(ctx context.Context, missing *design.Data[absent]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: title(later), Rows: func(t *rx.Track) []design.Row {
		gone, _ := missing.Get(t)
		var rows []design.Row
		for _, id := range gone.sections() {
			rows = append(rows, design.Row{ID: id, Title: i18n.T(ctx, "web.settings."+id+".title"), Detail: i18n.T(ctx, "web.settings."+id+".notYet")})
		}
		return rows
	}})
}
