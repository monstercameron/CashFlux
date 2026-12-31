// SPDX-License-Identifier: MIT

package studio

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// firstRuns is how many runs stand on the page, and moreRuns how many each press adds.
const (
	firstRuns = 6
	moreRuns  = 12
)

// whatTheyDid is the history of all workflows. Without any it is left out.
func (p *page) whatTheyDid(ctx context.Context) h.Node {
	limit := rx.New(firstRuns)
	data := design.ReadBy(ctx, limit.Get, p.Workflows.Runs)
	return design.Load(ctx, design.LoadOpts[workflows.Runs]{Data: data, Lines: 4, View: func(ctx context.Context, now rx.Getter[workflows.Runs]) h.Node {
		return h.If(func(t *rx.Track) bool { return len(now(t).Runs) > 0 }, func(ctx context.Context) h.Node {
			return p.history(ctx, now, func() { limit.Update(func(n int) int { return n + moreRuns }) })
		})
	}})
}

func (p *page) history(ctx context.Context, now rx.Getter[workflows.Runs], older func()) h.Node {
	return stacked(ctx,
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.flow.history"), Title: kit.Msg("web.studio.flow.history"), Rows: func(t *rx.Track) []design.Row {
				did := now(t)
				rows := make([]design.Row, len(did.Runs))
				for i, run := range did.Runs {
					rows[i] = runRow(ctx, run, did.Today)
					rows[i].Facts = append([]design.Fact{{Text: rows[i].Title}}, rows[i].Facts...)
					if run.Deleted {
						rows[i].Title = i18n.T(ctx, "web.studio.flow.deletedName")
					} else {
						rows[i].Title, rows[i].Href = flowName(ctx, run.WorkflowID, run.Name), showFlow(run.WorkflowID).href()
					}
				}
				return rows
			}})
		},
		func(ctx context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return now(t).More }, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "older"}, Label: kit.Msg("web.studio.flow.older"), Variant: kit.Ghost, OnClick: older})
			})
		})
}
