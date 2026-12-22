// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// investYear is the window of the tiles that are not about growth.
const investYear = 12

var (
	investPages  = newViewCache[investments.OldPage]()
	investCharts = newViewCache[[]investments.OldChart]()
)

func investWindow(months int) investments.View {
	return investments.View{Months: months, Adjustment: uistate.T("accounts.balanceAdjustment")}
}

// investToday is the day the kernel calls today.
func investToday() time.Time {
	host, err := uistate.Kernel()
	if err != nil {
		return time.Time{}
	}
	return host.Kernel.Today()
}

// readInvestments returns everything the screen shows over a window of so many months, read again only
// after something changed.
func readInvestments(app *appstate.App, months int) (investments.OldPage, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return investments.OldPage{}, err
	}
	key := fmt.Sprintf("%s|%s|%d", revKey(app), host.Kernel.Today(), months)
	if page, ok := investPages.Get(key); ok {
		return page, nil
	}
	page, err := host.OldInvestments.OldPage(context.Background(), investWindow(months))
	if err == nil {
		investPages.Set(key, page)
	}
	return page, err
}

// readInvestCharts returns the development of each list of accounts.
func readInvestCharts(app *appstate.App, months int, accountIDs [][]string) ([]investments.OldChart, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s|%s|%d|%q", revKey(app), host.Kernel.Today(), months, accountIDs)
	if charts, ok := investCharts.Get(key); ok {
		return charts, nil
	}
	charts, err := host.OldInvestments.OldCharts(context.Background(), investWindow(months), accountIDs...)
	if err == nil {
		investCharts.Set(key, charts)
	}
	return charts, err
}

// askInvestments answers a question of a form. What is wrong comes back in words.
func askInvestments[T any](ask func(context.Context, investments.API) (T, error)) (T, string) {
	host, err := uistate.Kernel()
	if err != nil {
		var none T
		return none, uistate.KernelProblem(err)
	}
	answer, err := ask(context.Background(), host.Investments)
	if err != nil {
		return answer, uistate.KernelProblem(err)
	}
	return answer, ""
}

// changeInvestments runs one command. It returns what went wrong in words, and offers to undo what
// went right, which text describes. The kernel saves and redraws by itself.
func changeInvestments(text string, run func(context.Context, investments.API) (kernel.Receipt, error)) string {
	receipt, problem := askInvestments(run)
	if problem == "" {
		uistate.PostKernelUndo(text, receipt)
	}
	return problem
}

// changeInvestmentsNoticed is changeInvestments for a button, which has no place for a problem.
func changeInvestmentsNoticed(text string, run func(context.Context, investments.API) (kernel.Receipt, error)) bool {
	problem := changeInvestments(text, run)
	if problem != "" {
		uistate.PostNotice(problem, true)
	}
	return problem == ""
}
