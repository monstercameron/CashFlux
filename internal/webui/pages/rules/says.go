// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// saysRule is what a rule fits and what saving it would do.
func (p *page) saysRule(ctx context.Context, d draft) ([]design.Sentence, error) {
	trial, err := p.area.Try(ctx, d.filledIn())
	if err != nil {
		return nil, err
	}
	out := []design.Sentence{design.Say("web.rules.try.none")}
	if trial.Fits > 0 {
		out[0] = design.SayCount("web.rules.try.fits", trial.Fits, design.Word("names", strings.Join(trial.Names, ", ")))
	}
	switch {
	case d.Past != rules.Leave:
		out = append(out, saysPast(trial.Past, d.Past)...)
		if trial.Past.Categories > 0 {
			out = append(out, design.Say("web.rules.try.wide", number("categories", trial.Past.Categories)))
		}
	case trial.Past.Fillable > 0:
		out = append(out, design.SayCount("web.rules.try.could", trial.Past.Fillable))
	}
	if trial.Above != "" {
		out = append(out, design.Say("web.rules.try.above", design.Word("rule", trial.Above)))
	}
	return out, nil
}

// saysAll is what a pass over saved transactions would do.
func (p *page) saysAll(ctx context.Context, past rules.Past) ([]design.Sentence, error) {
	trial, err := p.area.TryPast(ctx, past)
	if err != nil {
		return nil, err
	}
	return saysPast(trial, past.How), nil
}

func saysPast(trial rules.PastTrial, how rules.How) []design.Sentence {
	if trial.Changes == 0 {
		return []design.Sentence{design.Say("web.rules.try.nothing")}
	}
	switch {
	case how == rules.Fill:
		return []design.Sentence{design.SayCount("web.rules.try.fill", trial.Changes)}
	case trial.Replaced == trial.Changes:
		return []design.Sentence{design.SayCount("web.rules.try.move", trial.Changes)}
	}
	out := []design.Sentence{design.SayCount("web.rules.try.change", trial.Changes)}
	if trial.Replaced > 0 {
		out = append(out, design.SayCount("web.rules.try.replace", trial.Replaced))
	}
	return out
}

// saysName is how much a merchant's name changes the look of.
func (p *page) saysName(ctx context.Context, name rules.NameDraft) ([]design.Sentence, error) {
	n, err := p.area.TryName(ctx, name)
	if err != nil || n == 0 {
		return nil, err
	}
	return []design.Sentence{design.SayCount("web.rules.names.try", n)}, nil
}
