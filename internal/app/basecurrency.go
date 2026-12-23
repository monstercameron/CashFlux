// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// changeBaseCurrency makes code the main currency once the person has seen every rate and amount that
// changes with it. It asks for the exchange rate when there is none. done is called at the end,
// whether or not anything was saved.
func changeBaseCurrency(from, code string, done func()) {
	host, err := uistate.Kernel()
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
		done()
		return
	}
	previewBaseCurrency(host.Settings, from, settings.BaseDraft{Code: code}, done)
}

func previewBaseCurrency(area settings.API, from string, draft settings.BaseDraft, done func()) {
	change, err := area.PreviewBase(context.Background(), draft)
	var invalid *kernel.InvalidError
	if draft.Worth == "" && errors.As(err, &invalid) && invalid.Problems[0].Code == settings.ProblemRate {
		uistate.PromptModalResult(uistate.T("settings.baseRatePrompt", draft.Code, from), "", func(ok bool, worth string) {
			if !ok || worth == "" {
				done()
				return
			}
			draft.Worth = worth
			previewBaseCurrency(area, from, draft, done)
		})
		return
	}
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
		done()
		return
	}
	uistate.ConfirmModalList(uistate.T("settings.baseConfirm", draft.Code), baseChangeLines(from, draft.Code, change),
		uistate.T("settings.baseConfirmBtn", draft.Code), func(ok bool) {
			defer done()
			if !ok {
				return
			}
			receipt, err := area.SetBase(context.Background(), draft, change.Stamp)
			if err != nil {
				uistate.PostNotice(uistate.KernelProblem(err), true)
				return
			}
			uistate.PostKernelUndo(uistate.T("settings.baseSaved"), receipt)
		})
}

// baseChangeLines writes every rate and amount as it is and as it will be.
func baseChangeLines(from, to string, change settings.BaseChange) []string {
	var lines []string
	for _, rate := range change.Rates {
		after, _ := rateTexts(rate.After)
		if rate.Before == nil {
			lines = append(lines, uistate.T("settings.baseRateNew", rate.Code, after, to))
			continue
		}
		before, _ := rateTexts(*rate.Before)
		lines = append(lines, uistate.T("settings.baseRateMove", rate.Code, before, from, after, to))
	}
	for _, amount := range change.Amounts {
		var names []any
		for _, name := range []string{amount.Name, amount.Part} {
			if name != "" {
				names = append(names, name)
			}
		}
		lines = append(lines, uistate.T("settings.baseAmountMove",
			uistate.T("settings.baseAmount."+string(amount.Kind), names...), amountText(amount.Before), amountText(amount.After)))
	}
	if len(change.Missing) > 0 {
		lines = append(lines, uistate.T("settings.baseMissing", strings.Join(change.Missing, ", ")))
	}
	return lines
}

func amountText(m money.Money) string {
	text, _ := uiw.FormatMoneyFig(m, uiw.MoneyAccounting, false)
	return text
}
