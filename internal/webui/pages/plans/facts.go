// SPDX-License-Identifier: MIT

package plans

import (
	"context"
	"errors"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// facts are what the page asks the kernel. The zero value is true for everybody.
type facts struct {
	// known means that the kernel can tell about a subscription at all.
	known bool
	plan  settings.Plan
	// ai and sync are what this version of the app can do.
	ai, sync bool
}

func (f facts) onFree() bool {
	if !f.known {
		return false
	}
	switch f.plan.State {
	case settings.PlanNone, settings.PlanEnded, settings.PlanOwnServer:
		return true
	}
	return false
}

func (f facts) onCloud() bool {
	switch f.plan.State {
	case settings.PlanTrial, settings.PlanPaid, settings.PlanLate:
		return true
	}
	return false
}

// ask fails only when the page is left. What cannot be answered is left out, because the rest of the
// page needs no answer. A refusal means that this version of the app cannot do it yet.
func ask(ctx context.Context, area settings.API) (facts, error) {
	var out facts
	if area == nil {
		return out, nil
	}
	plan, err := area.Plan(ctx)
	switch {
	case err == nil:
		out.known, out.plan = true, plan
	case !errors.Is(err, kernel.ErrInvalid):
		out.known, out.plan.State = true, settings.PlanUnknown
	}
	service, err := area.Service(ctx)
	out.ai = err == nil && service.CanReach
	_, err = area.SyncStatus(ctx)
	out.sync = err == nil
	return out, ctx.Err()
}

// answer says what the person pays, and then what else they have to know about it.
func answer(ctx context.Context, now facts) []design.Sentence {
	plan := now.plan
	until := design.Figure("day", design.Day(ctx, plan.Until, plan.Today), design.Plain)
	freeCurrency := cloudoffer.Current().Year.Currency
	if plan.Offer.Valid() {
		freeCurrency = plan.Offer.Year.Currency
	}
	out := []design.Sentence{design.Say("web.plans.answer",
		design.Figure("price", design.AmountText(money.Zero(freeCurrency)), design.Plain))}

	if now.onCloud() {
		key := "web.plans.has"
		if plan.State == settings.PlanTrial {
			key = "web.plans.trial"
		}
		switch {
		case plan.Until.IsZero() || plan.State == settings.PlanLate:
			out[0] = design.Say(key)
		case plan.State == settings.PlanPaid && plan.Ends:
			out[0] = design.Say("web.plans.ends", until)
		default:
			out[0] = design.Say(key+".until", until)
		}
		switch {
		case plan.State == settings.PlanLate:
			out = append(out, design.Say("web.plans.late"))
		case plan.Ends && !plan.Until.IsZero():
			out = append(out, design.Say("web.plans.then"))
		}
	} else {
		switch plan.State {
		case settings.PlanEnded:
			out = append(out, design.Say("web.plans.ended"))
		case settings.PlanOwnServer:
			out = append(out, design.Say("web.plans.ownServer"))
		case settings.PlanUnknown:
			out = append(out, design.Say("web.plans.unknown"))
		}
		if !plan.CanSubscribe || !plan.Offer.Valid() {
			out = append(out, design.Say("web.plans.cloud.closed"))
		}
	}
	if now.known && !plan.Reachable && !plan.Checked.IsZero() {
		out = append(out, design.Say("web.plans.checked", design.Word("day", design.Day(ctx, plan.Checked, plan.Today))))
	}
	return out
}
