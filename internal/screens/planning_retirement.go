// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	planningkernel "github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

var retirementAnswers = newViewCache[planningAnswer[planningkernel.Retirement]](1)

// retirementTile says what the savings for retirement become and how long they last. The assumptions
// stand on the tile and can be changed there, because a guess that nobody sees is taken for a fact.
func retirementTile(base string) ui.Node {
	_ = uistate.UseDataRevision().Get()
	changes := retirementChanges(base)
	answer, err := askPlanning(retirementAnswers, "", func(ctx context.Context, api planningkernel.API) (planningkernel.Retirement, error) {
		return api.Retirement(ctx, nil)
	})
	var body ui.Node
	switch {
	case err != nil:
		body = planText("plan-retire-unavailable", uistate.KernelProblem(err))
	case answer.State == planningkernel.RetirementNoAccount:
		body = planText("plan-retire-none", uistate.T("retire.noAccounts"))
	default:
		body = Fragment(
			If(answer.State != planningkernel.RetirementNoRate, planText("plan-retire-basis", uistate.T("retire.now", fmtMoney(answer.Now.Amount)))),
			retirementInputs(answer, base, changes),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "plan-retire-shared"), uistate.T("retire.inflationShared")),
			retirementResult(answer),
			planLeftOut(answer.Now.Missing),
		)
	}
	return planTile("plan-retirement", planSection("plan-retirement-sec", uistate.T("retire.title"), Fragment(), body))
}

func retirementResult(answer planningkernel.Retirement) ui.Node {
	switch answer.State {
	case planningkernel.RetirementNoRate:
		return planText("plan-retire-unavailable", uistate.T("retire.balancesUnavailable"))
	case planningkernel.RetirementNoYear:
		return planText("plan-retire-unset", uistate.T("retire.needsHorizon"))
	}
	then := ui.Node(Fragment())
	if answer.Then != nil {
		then = Fragment(
			P(css.Class("muted", tw.FontXS), Attr("data-testid", "plan-retire-nominal"), uistate.T("retire.potNominal", fmtMoney(answer.Then.Total))),
			P(css.Class("muted", tw.FontXS), Attr("data-testid", "plan-retire-split"),
				uistate.T("retire.split", fmtMoney(answer.Then.Now), fmtMoney(answer.Then.Added), fmtMoney(answer.Then.Growth))),
		)
	}
	return Fragment(
		P(css.Class("retire-headline"), Attr("data-testid", "plan-retire-pot"),
			uistate.T("retire.potReal", fmtMoney(answer.End), retirementYears(answer))),
		then,
		retirementLasts(answer),
		retirementNeeded(answer),
	)
}

// retirementYears is how many years are left until work ends.
func retirementYears(answer planningkernel.Retirement) int {
	if answer.Saved.Year == nil {
		return 0
	}
	return *answer.Saved.Year - answer.Today.Year()
}

// retirementLasts says how long the money lasts, at the assumed return and across the simulated futures.
func retirementLasts(answer planningkernel.Retirement) ui.Node {
	class, text := "retire-read retire-short", ""
	switch answer.State {
	case planningkernel.RetirementShort:
		text = uistate.T("retire.lastsYears", answer.LastsYears)
	case planningkernel.RetirementLasts:
		class = "retire-read retire-ok"
		text = uistate.T("retire.lastsBeyond", answer.Horizon, fmtMoney(answer.Years[len(answer.Years)-1].Amount))
	default:
		return Fragment()
	}
	futures := ui.Node(Fragment())
	if answer.Futures != nil {
		var likely ui.Node = Fragment()
		if n := len(answer.Likely); n > 0 && n == len(answer.Years) {
			last := answer.Likely[n-1]
			likely = P(css.Class("muted", tw.FontXS), Attr("data-testid", "plan-retire-range"),
				uistate.T("retire.likelyRange", answer.Years[n-1].Day.Year(), fmtMoney(last.From), fmtMoney(last.To)))
		}
		futures = Fragment(
			P(css.Class("retire-read"), Attr("data-testid", "plan-retire-mc"), uistate.T("retire.futures", *answer.Futures, answer.Horizon)),
			likely,
			P(css.Class("muted", tw.FontXS), Attr("data-testid", "plan-retire-mc-method"), uistate.T("retire.futuresMethod", answer.Simulated)),
		)
	}
	return Fragment(P(ClassStr(class), Attr("data-testid", "plan-retire-lasts"), text), futures)
}

// retirementNeeded says how much is enough to stop working, and when the savings get there.
func retirementNeeded(answer planningkernel.Retirement) ui.Node {
	if answer.Needed == nil {
		return Fragment()
	}
	needed := fmtMoney(*answer.Needed)
	text := uistate.T("retire.fireUnreachable", needed)
	switch answer.Reach {
	case planningkernel.ReachNow:
		text = uistate.T("retire.enoughNow", needed)
	case planningkernel.ReachLater:
		text = uistate.T("retire.fireYears", needed, answer.ReachYear-answer.Today.Year())
	}
	return Fragment(
		P(css.Class("retire-read"), Attr("data-testid", "plan-retire-fire"), text),
		P(css.Class("muted", tw.FontXS), uistate.T("retire.fireSource", planPercentage(answer.NeededShare))),
	)
}

// retirementHandlers are the handlers of the fields.
type retirementHandlers struct{ years, added, spent, returns, inflation ui.Handler }

func retirementChanges(base string) retirementHandlers {
	amount := func(set func(*planningkernel.Assumptions, *money.Money)) ui.Handler {
		return ui.UseEvent(func(text string) {
			if value, ok := planMoney(text, base); ok {
				changeRetirement(func(a *planningkernel.Assumptions, _ int) { set(a, value) })
			}
		})
	}
	percent := func(set func(*planningkernel.Assumptions, *int)) ui.Handler {
		return ui.UseEvent(func(text string) {
			if value, ok := planPercent(text); ok {
				changeRetirement(func(a *planningkernel.Assumptions, _ int) { set(a, value) })
			}
		})
	}
	return retirementHandlers{
		years: ui.UseEvent(func(text string) {
			text = strings.TrimSpace(text)
			years, err := strconv.Atoi(text)
			if err != nil && text != "" {
				return // half typed
			}
			changeRetirement(func(a *planningkernel.Assumptions, thisYear int) {
				if a.Year = nil; text != "" {
					year := thisYear + years
					a.Year = &year
				}
			})
		}),
		added:     amount(func(a *planningkernel.Assumptions, m *money.Money) { a.Added = m }),
		spent:     amount(func(a *planningkernel.Assumptions, m *money.Money) { a.Spent = m }),
		returns:   percent(func(a *planningkernel.Assumptions, p *int) { a.Return = p }),
		inflation: percent(func(a *planningkernel.Assumptions, p *int) { a.Inflation = p }),
	}
}

// changeRetirement saves one changed assumption beside the others.
func changeRetirement(change func(a *planningkernel.Assumptions, thisYear int)) {
	problem := withPlanning(func(ctx context.Context, api planningkernel.API) error {
		now, err := api.Retirement(ctx, nil)
		if err != nil {
			return err
		}
		next := now.Saved
		change(&next, now.Today.Year())
		_, err = api.SetRetirement(ctx, next)
		return err
	})
	if problem != "" {
		uistate.PostNotice(problem, true)
	}
}

func retirementInputs(answer planningkernel.Retirement, base string, on retirementHandlers) ui.Node {
	field := func(label, testID, value, step string, handler ui.Handler) ui.Node {
		return Label(css.Class("retire-field"),
			Span(css.Class("t-caption"), label),
			Input(css.Class("field"), Type("number"), Attr("step", step), Attr("data-testid", testID), Attr("aria-label", label),
				DisabledIf(!answer.CanEdit), uiw.FieldValue(value), OnChange(handler)))
	}
	years := ""
	if answer.Saved.Year != nil {
		years = strconv.Itoa(retirementYears(answer))
	}
	return Div(css.Class("retire-inputs"),
		field(uistate.T("retire.years"), "plan-retire-years", years, "1", on.years),
		field(uistate.T("retire.contribution", base), "plan-retire-contrib", planAmountText(answer.Saved.Added), "100", on.added),
		field(uistate.T("retire.spend", base), "plan-retire-spend", planAmountText(answer.Saved.Spent), "100", on.spent),
		field(uistate.T("retire.return"), "plan-retire-return", retirementPercent(answer.Saved.Return), "0.1", on.returns),
		field(uistate.T("retire.inflation"), "plan-retire-inflation", retirementPercent(answer.Saved.Inflation), "0.1", on.inflation),
	)
}

// planAmountText is an amount as a field shows it. No amount is an empty field.
func planAmountText(amount *money.Money) string {
	if amount == nil {
		return ""
	}
	return money.FormatMinor(amount.Amount, currency.Decimals(amount.Currency))
}

func retirementPercent(hundredths *int) string {
	if hundredths == nil {
		return ""
	}
	return strconv.FormatFloat(planPercentage(*hundredths), 'f', -1, 64)
}
