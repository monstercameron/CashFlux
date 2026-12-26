// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// rule is what a rule fits and what saving it would do.
func (t trial) rule(ctx context.Context, d draft) ([]design.Sentence, error) {
	found, err := t.page.area.Try(ctx, d.filledIn())
	if err != nil {
		t.remember(ctx, tried{})
		return nil, err
	}
	if d.Past == rules.Leave {
		t.remember(ctx, tried{fitting: found.Fitting})
	} else {
		t.remember(ctx, tried{changes: found.Past.List, always: true})
	}
	out := []design.Sentence{design.Say("web.rules.try.none")}
	if found.Fits > 0 {
		out[0] = design.SayCount("web.rules.try.fits", found.Fits, design.Word("names", strings.Join(found.Names, say(ctx, "sep"))))
	}
	switch {
	case d.Past != rules.Leave:
		out = append(out, saysPast(found.Past, d.Past)...)
		if found.Past.Categories > 0 {
			out = append(out, design.Say("web.rules.try.wide", number("categories", found.Past.Categories)))
		}
	case found.Past.Fillable > 0:
		out = append(out, design.SayCount("web.rules.try.could", found.Past.Fillable))
	}
	if found.Above != "" {
		out = append(out, design.Say("web.rules.try.above", design.Word("rule", found.Above)))
	}
	return out, nil
}

// past is what a pass over saved transactions would do.
func (t trial) past(ctx context.Context, past rules.Past) ([]design.Sentence, error) {
	found, err := t.page.area.TryPast(ctx, past)
	if err != nil {
		t.remember(ctx, tried{})
		return nil, err
	}
	t.remember(ctx, tried{changes: found.List})
	return saysPast(found, past.How), nil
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
