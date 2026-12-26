// SPDX-License-Identifier: MIT

package webui

import (
	"context"
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	debtarea "github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/credit"
	"github.com/monstercameron/CashFlux/internal/webui/pages/debt"
	"github.com/monstercameron/CashFlux/internal/webui/pages/loans"
)

// debtPage puts the views Loans and Cards into Debt. A view without its area is shown on made-up
// records only where the whole page is, because the page says so for all of it.
func debtPage(host *apphost.Host) func(debtarea.API) router.PageFunc {
	owing, cards := host.Loans, host.Credit
	if host.Debt == nil {
		if owing == nil && loansExample != nil {
			owing = loansExample()
		}
		if cards == nil && creditExample != nil {
			cards = creditExample()
		}
	}
	var views debt.Views
	if owing != nil {
		views.Loans = func(ctx context.Context, rc *router.Context, onOpening func(*design.Opening)) h.Node {
			return loans.ViewWith(ctx, rc, owing, onOpening)
		}
	}
	if cards != nil {
		views.Cards = func(ctx context.Context, rc *router.Context, onOpening func(*design.Opening)) h.Node {
			return credit.ViewWith(ctx, rc, cards, onOpening)
		}
	}
	return func(plan debtarea.API) router.PageFunc { return debt.With(plan, views) }
}

// debtCopy is the wording of the page with that of its views, which have no address of their own.
func debtCopy() i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range []i18n.Catalog{debt.Copy, loans.Copy, credit.Copy} {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}
