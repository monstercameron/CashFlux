// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

var householdPages = newViewCache[*household.Page](2)

// readHousehold returns the household page, read again only after something changed. What went wrong
// comes back in words.
func readHousehold(app *appstate.App) (*household.Page, string) {
	host, err := uistate.Kernel()
	if err != nil {
		return nil, uistate.KernelProblem(err)
	}
	key := fmt.Sprintf("%s|%s|%+v", revKey(app), host.Kernel.Today(), host.Kernel.Actor())
	if page, ok := householdPages.Get(key); ok {
		return page, ""
	}
	page, err := host.Household.Page(context.Background(), household.View{})
	if err != nil {
		return nil, uistate.KernelProblem(err)
	}
	householdPages.Set(key, &page)
	return &page, ""
}

// askHousehold answers a question of a form. What is wrong comes back in words.
func askHousehold[T any](ask func(context.Context, household.API) (T, error)) (T, string) {
	host, err := uistate.Kernel()
	if err != nil {
		var none T
		return none, uistate.KernelProblem(err)
	}
	answer, err := ask(context.Background(), host.Household)
	if err != nil {
		return answer, uistate.KernelProblem(err)
	}
	return answer, ""
}

// changeHousehold runs one command. It returns what went wrong in words, and offers to undo what went
// right, which text describes. The kernel saves and redraws by itself.
func changeHousehold(text string, run func(context.Context, household.API) (kernel.Receipt, error)) string {
	receipt, problem := askHousehold(run)
	if problem == "" {
		uistate.PostKernelUndo(text, receipt)
	}
	return problem
}

// householdFigure writes a total, and names the currencies it leaves out.
func householdFigure(total kernel.Total) string {
	text := fmtMoney(total.Amount)
	if len(total.Missing) > 0 {
		text += " " + uistate.T("household.without", strings.Join(total.Missing, ", "))
	}
	return text
}

// householdFlow writes spending or income, which is nil when there was none.
func householdFlow(total *kernel.Total, zero string) string {
	if total == nil {
		return zero
	}
	return householdFigure(*total)
}

// householdProblem shows what went wrong in words, and nothing when all is well.
func householdProblem(testID, problem string) ui.Node {
	if problem == "" {
		return Fragment()
	}
	return P(css.Class("notice-danger"), Attr("role", "alert"), Attr("data-testid", testID), problem)
}
