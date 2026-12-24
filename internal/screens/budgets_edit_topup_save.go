// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	budgetkernel "github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// budgetEditTopupSaveProps carries the explicit inputs for useBudgetEditTopupSave.
type budgetEditTopupSaveProps struct {
	app             *appstate.App
	done            func()
	topupAmt        ui.State[string]
	dec             int
	errS            ui.State[string]
	topupPermanentS ui.State[bool]
	b               domain.Budget
	opened          budgetkernel.Form
	coverSelS       ui.State[map[string]bool]
	coverSrcs       []budgetCoverSource
	cur             string
}

// useBudgetEditTopupSave registers funded and unfunded limit increases.
func useBudgetEditTopupSave(p budgetEditTopupSaveProps) ui.Handler {
	submitTopup := ui.UseEvent(Prevent(func() {
		if p.app == nil {
			p.done()
			return
		}
		amt, err := money.ParseMinor(strings.TrimSpace(p.topupAmt.Get()), p.dec)
		if err != nil || amt <= 0 {
			p.errS.Set(uistate.T("budgets.limitRequired"))
			return
		}
		permanent := p.topupPermanentS.Get()
		var receipt kernel.Receipt

		// Optional funding: pull the amount from other budgets (equal split across the
		// checked sources). Without any source, the top-up adds new limit from income.
		sel := p.coverSelS.Get()
		var funded bool
		for _, sc := range p.coverSrcs {
			if sel[sc.ID] {
				funded = true
				break
			}
		}
		if funded {
			weights := map[string]int{}
			for _, sc := range p.coverSrcs {
				if sel[sc.ID] {
					weights[sc.ID] = 1
				}
			}
			shares, shortMinor := splitCoverAmountShort(amt, p.coverSrcs, sel, weights, map[string]bool{})
			// C606: refuse a top-up the chosen sources cannot fund. The this-period
			// path had NO guard at all — it applied a negative period boost per
			// source, so an over-large share silently pushed a source's effective cap
			// below what it had already spent and left it overspent.
			if shortMinor > 0 {
				p.errS.Set(uistate.T("budgets.coverShortBy", fmtMoney(money.New(shortMinor, p.cur))))
				return
			}
			// A permanent move must leave each source with a positive base limit.
			if permanent {
				for _, sc := range p.coverSrcs {
					if share, ok := shares[sc.ID]; ok && share >= sc.LimitMinor {
						p.errS.Set(uistate.T("budgets.coverSourceShort", sc.Label))
						return
					}
				}
			}
			amounts := make(map[string]money.Money, len(shares))
			for id, share := range shares {
				if share > 0 {
					amounts[id] = money.New(share, p.cur)
				}
			}
			receipt, err = coverBudgets([]budgeting.CoverRequest{{DestinationID: p.b.ID, Shares: amounts, Permanent: permanent}}, p.opened.Day)
		} else {
			receipt, err = runBudgets(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) {
				return api.Raise(ctx, budgetkernel.Raise{ID: p.opened.ID, Stamp: p.opened.Stamp, Day: p.opened.Day, Amount: money.New(amt, p.cur), ForGood: permanent})
			})
		}
		if err != nil {
			p.errS.Set(uistate.KernelProblem(err))
			return
		}
		// G5: undoable — a mis-sized or mis-funded top-up reverts in one click.
		uistate.PostKernelUndo(uistate.T("br3dlg.raisedToast", p.b.Name), receipt)
		p.done()
	}))

	return submitTopup
}
