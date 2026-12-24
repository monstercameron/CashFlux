// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// counted is a figure, a list or a chart with a sentence about what it counts and what it leaves out.
type counted struct{ id, title, about string }

// countedIn explains everything a tile shows. Words, pictures and files explain themselves.
func (p *page) countedIn(ctx context.Context, draft studio.Draft) ([]counted, error) {
	switch draft.Kind {
	case studio.Steps:
		return p.countedInSteps(ctx, draft.Steps)
	case studio.Records:
		title, about := "web.studio.records."+string(draft.List.Of), "web.studio.counts."+string(draft.List.Of)
		if draft.List.Of == studio.Transactions && draft.List.Only != studio.Both {
			title, about = "web.studio.side."+string(draft.List.Only), about+"."+string(draft.List.Only)
		}
		return []counted{{id: string(draft.List.Of), title: i18n.T(ctx, title), about: i18n.T(ctx, about)}}, nil
	case studio.Chart:
		if draft.Chart.Over != studio.OfFigure {
			return []counted{{
				id: string(draft.Chart.Over), title: i18n.T(ctx, "web.studio.over."+string(draft.Chart.Over)),
				about: i18n.T(ctx, "web.studio.counts."+string(draft.Chart.Over)),
			}}, nil
		}
		return p.countedBy(ctx, draft.Chart.Formula)
	case studio.Figure:
		var formulas []string
		for _, line := range draft.Lines {
			formulas = append(formulas, line.Formula, line.Target)
		}
		return p.countedBy(ctx, formulas...)
	}
	return nil, nil
}

// countedBy explains the figures in formulas, each once. For one of the household's own without an
// explanation it goes on with what that is made of.
func (p *page) countedBy(ctx context.Context, formulas ...string) ([]counted, error) {
	var out []counted
	var seen []string
	for len(formulas) > 0 {
		formula := formulas[0]
		formulas = formulas[1:]
		if formula == "" {
			continue
		}
		checked, err := p.Made.Check(ctx, formula)
		if err != nil {
			return nil, err
		}
		for _, part := range checked.Parts {
			if slices.Contains(seen, part.Name) {
				continue
			}
			seen = append(seen, part.Name)
			figure, err := p.Made.Figure(ctx, part.Name)
			switch {
			case errors.Is(err, kernel.ErrNotFound):
				continue
			case err != nil:
				return nil, err
			}
			about := labelText(ctx, figure.About)
			if about == "" && figure.Formula != "" {
				formulas = append(formulas, figure.Formula)
				continue
			}
			if about != "" {
				out = append(out, counted{part.Name, labelText(ctx, part.Title), about})
			}
		}
	}
	return out, nil
}

// counts says below a tile what its figures count and what they leave out.
func (p *page) counts(ctx context.Context, by rx.Getter[string], explain func(context.Context) ([]counted, error)) h.Node {
	data := design.ReadBy(ctx, by, func(ctx context.Context, _ string) ([]counted, error) { return explain(ctx) })
	return h.If(func(t *rx.Track) bool { found, _ := data.Get(t); return len(found) > 0 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Title: kit.Msg("web.studio.counts"), Label: kit.Msg("web.studio.counts"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			found, _ := data.Get(t)
			rows := make([]design.Row, len(found))
			for i, one := range found {
				rows[i] = design.Row{ID: one.id, Title: one.title, Detail: one.about}
			}
			return rows
		}})
	})
}

// countedKey changes when a tile may need another explanation.
func countedKey(draft studio.Draft) string {
	parts := []string{string(draft.Kind), string(draft.List.Of), string(draft.List.Only), string(draft.Chart.Over), draft.Chart.Formula}
	for _, line := range draft.Lines {
		parts = append(parts, line.Formula, line.Target)
	}
	for _, step := range draft.Steps {
		parts = append(parts, string(step.Kind), string(step.Of), string(step.List.Only), string(step.Chart.Over), step.Chart.Formula, step.Formula)
	}
	return strings.Join(parts, "\n")
}
