// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// usualWeights are the weights people can pick, in tenths. Another one that is in use stays on offer.
var usualWeights = []int{0, 5, 10, 15, 20, 30, 40, 50, 100}

// startRules is the record the form opens with. A mix of one's own begins as the mix chosen now.
func startRules(form allocation.RulesForm) allocation.Rules {
	rules := form.Rules
	if i := slices.IndexFunc(form.Mixes, func(m allocation.Mix) bool { return m.ID == rules.MixID }); i >= 0 && rules.MixID != "" {
		rules.Weights = form.Mixes[i].Weights
	}
	return rules
}

// alwaysChoiceInput renders radios for up to four options and a dropdown with no empty placeholder
// for five or more.
func alwaysChoiceInput(m *validate.TypedForm[allocation.Rules], field widgets.Field, get func(allocation.Rules) string, set func(*allocation.Rules, string), opts []kit.Option) widgets.FormField[allocation.Rules] {
	if len(opts) <= 4 {
		return design.ChoiceInput(m, field, get, set, opts)
	}
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

// weightFields say how much each thing counts, while "Your own mix" is chosen.
func weightFields(ctx context.Context, model *validate.TypedForm[allocation.Rules]) []widgets.FormField[allocation.Rules] {
	var fields []widgets.FormField[allocation.Rules]
	for _, criterion := range []struct {
		by   allocation.Criterion
		pick func(*allocation.Weights) *int
	}{
		{allocation.ByInterest, func(w *allocation.Weights) *int { return &w.Interest }},
		{allocation.BySafe, func(w *allocation.Weights) *int { return &w.Safe }},
		{allocation.ByAccess, func(w *allocation.Weights) *int { return &w.Access }},
		{allocation.ByDebt, func(w *allocation.Weights) *int { return &w.Debt }},
		{allocation.ByGoal, func(w *allocation.Weights) *int { return &w.Goal }},
	} {
		get := func(r allocation.Rules) string { return strconv.Itoa(*criterion.pick(&r.Weights)) }
		weights := usualWeights
		if now, _ := strconv.Atoi(get(model.Peek())); !slices.Contains(weights, now) {
			weights = append(slices.Clone(weights), now)
			slices.Sort(weights)
		}
		options := make([]kit.Option, len(weights))
		for i, weight := range weights {
			options[i] = kit.Option{Value: strconv.Itoa(weight), Label: kit.Lit(counts(ctx, weight))}
		}
		fields = append(fields, alwaysChoiceInput(model, widgets.Field{
			Name: "weights." + string(criterion.by), Label: kit.Msg("web.allocate.by." + string(criterion.by)),
			Hidden: func(_ *rx.Track, values func(string) string) bool { return values("mixId") != "" },
		}, get, func(r *allocation.Rules, text string) { *criterion.pick(&r.Weights), _ = strconv.Atoi(text) }, options))
	}
	return fields
}

// pointFields say what the household thinks of each kind of place. Few people change it.
func pointFields(ctx context.Context, model *validate.TypedForm[allocation.Rules], _ allocation.RulesForm) []widgets.FormField[allocation.Rules] {
	var fields []widgets.FormField[allocation.Rules]
	help := kit.Msg("web.allocate.points.help") // once, for all of them
	add := func(i int, by allocation.Criterion, pick func(*allocation.Points) *int) {
		kind := model.Peek().Points[i].Kind
		fields = append(fields, design.NumberInput(model, widgets.Field{
			Name: "points." + string(kind) + "." + string(by), Required: true, Help: help,
			Label: kit.Msg("web.allocate.points."+string(by), i18n.Str("kind", i18n.T(ctx, "web.allocate.kind."+string(kind)))),
		}, func(r allocation.Rules) *int { points := *pick(&r.Points[i]); return &points }, func(r *allocation.Rules, points *int) {
			if points != nil {
				r.Points = slices.Clone(r.Points) // the record as the form opened it shares them
				*pick(&r.Points[i]) = *points
			}
		}))
		help = kit.Text{}
	}
	for i := range model.Peek().Points {
		add(i, allocation.BySafe, func(p *allocation.Points) *int { return &p.Safe })
		add(i, allocation.ByAccess, func(p *allocation.Points) *int { return &p.Access })
	}
	return fields
}

// ownMix gives saved weights a name, or removes a mix that has one.
func (p *page) ownMix(_ context.Context, now rx.Getter[allocation.RulesForm], currentWeights func() allocation.Weights) h.Node {
	mix := func(t *rx.Track) allocation.Mix {
		form := now(t)
		if i := slices.IndexFunc(form.Mixes, func(m allocation.Mix) bool { return m.ID == form.Rules.MixID && m.Name != "" }); i >= 0 {
			return form.Mixes[i]
		}
		return allocation.Mix{ID: form.Rules.MixID}
	}
	return h.Key(func(t *rx.Track) string { m := mix(t); return m.ID + m.Name }, func(ctx context.Context, _ string) h.Node {
		chosen := mix(rx.Untracked())
		switch {
		case chosen.ID == "":
			return p.nameMix(ctx, currentWeights)
		case chosen.Name == "":
			return h.Fragment()
		}
		name := i18n.Str("mix", chosen.Name)
		return h.Div(design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "mix-remove", Disabled: p.do.IsBusy}, Label: kit.Msg("web.allocate.own.remove", name), Variant: kit.Outline,
			OnClick: func() {
				p.run(kit.Msg("web.allocate.own.removed", name), p.close, func(ctx context.Context) (kernel.Receipt, error) {
					return p.area.RemoveMix(ctx, chosen.ID, chosen.Stamp)
				})
			},
		}))
	})
}

func (p *page) nameMix(ctx context.Context, currentWeights func() allocation.Weights) h.Node {
	id, name, missing := rx.New(kernel.NewID()), rx.New(""), rx.New(false)
	save := func() {
		typed := strings.TrimSpace(name.Peek())
		missing.Set(typed == "")
		if typed == "" {
			return
		}
		mix := allocation.Mix{ID: id.Peek(), Name: typed, Weights: currentWeights()}
		reset := func() {
			name.Set("")
			missing.Set(false)
			id.Set(kernel.NewID())
		}
		p.run(kit.Msg("web.allocate.own.saved", i18n.Str("mix", typed)), reset, func(ctx context.Context) (kernel.Receipt, error) { return p.area.AddMix(ctx, mix) })
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.TextField(ctx, kit.TextFieldOpts{
				Common: kit.Common{ID: "mix-name", Description: kit.Msg("web.allocate.own.help")}, Label: kit.Msg("web.allocate.own.name"), Value: name,
				Invalid: missing.Get, Error: kit.Msg("web.allocate.own.nameMissing"),
			})
		},
		func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "mix-save"}, Busy: p.do.IsBusy, Label: kit.Msg("web.allocate.own.save"), Variant: kit.Outline, OnClick: save}))
		},
	}})
}
