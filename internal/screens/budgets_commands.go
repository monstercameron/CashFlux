// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"reflect"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	budgetkernel "github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// openBudget reads a budget the way its form shows it, with the amount of the period of day. A
// form keeps the result: its stamp is what tells a later save that somebody else was faster.
func openBudget(id string, day time.Time) (budgetkernel.Form, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return budgetkernel.Form{}, err
	}
	return host.Budgets.Form(context.Background(), id, day)
}

// budgetStamps returns the stamp of every budget by id.
func budgetStamps(day time.Time) (map[string]kernel.Stamp, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return nil, err
	}
	forms, err := host.Budgets.Forms(context.Background(), day)
	if err != nil {
		return nil, err
	}
	stamps := make(map[string]kernel.Stamp, len(forms))
	for _, form := range forms {
		stamps[form.ID] = form.Stamp
	}
	return stamps, nil
}

// runBudgets does one budget command. The kernel saves and redraws by itself.
func runBudgets(command func(context.Context, budgetkernel.API) (kernel.Receipt, error)) (kernel.Receipt, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return kernel.Receipt{}, err
	}
	return command(context.Background(), host.Budgets)
}

// runBudgetsNoticed does one budget command and shows a notice when it fails.
func runBudgetsNoticed(command func(context.Context, budgetkernel.API) (kernel.Receipt, error)) (kernel.Receipt, bool) {
	receipt, err := runBudgets(command)
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
	}
	return receipt, err == nil
}

// SetBudgetMethod changes how the household budgets, and reports whether it did.
func SetBudgetMethod(method string) bool {
	_, done := runBudgetsNoticed(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) {
		return api.SetMethod(ctx, budgetkernel.Method(method))
	})
	return done
}

// proposedBudget is a monthly budget of the whole household for one category.
func proposedBudget(b domain.Budget) budgetkernel.Draft {
	return budgetkernel.Draft{
		ID: kernel.NewID(), Name: b.Name, OwnerID: b.OwnerID, CategoryIDs: b.TrackedCategoryIDs(),
		Period: budgetkernel.Period(b.Period), Amount: b.Limit, Saving: b.IsSaving(),
	}
}

// coverBudgets moves money between budgets, all of the moves or none.
func coverBudgets(requests []budgeting.CoverRequest, day time.Time) (kernel.Receipt, error) {
	stamps, err := budgetStamps(day)
	if err != nil {
		return kernel.Receipt{}, err
	}
	cover := budgetkernel.Cover{Day: day}
	for _, request := range requests {
		cover.ForGood = cover.ForGood || request.Permanent
		cover.Moves = append(cover.Moves, budgetkernel.Move{
			ToID: request.DestinationID, Stamp: stamps[request.DestinationID], From: request.Shares, FromNext: request.BorrowNext,
		})
	}
	return runBudgets(func(ctx context.Context, api budgetkernel.API) (kernel.Receipt, error) { return api.Cover(ctx, cover) })
}

// currentBudgetForm returns what an open form saves with. What a budget counts has its own editor,
// which opens on top of this form, so a change there does not make the form outdated.
func currentBudgetForm(opened, now budgetkernel.Form) budgetkernel.Form {
	same := now
	same.Stamp, same.CategoryIDs, same.Tags = opened.Stamp, opened.CategoryIDs, opened.Tags
	if reflect.DeepEqual(same, opened) {
		return now
	}
	return opened
}
