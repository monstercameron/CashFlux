// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	recurringkernel "github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// withRecurring calls the recurring area of the kernel. It returns the wording of what went wrong,
// or "" when it worked. The kernel saves and redraws by itself.
func withRecurring(run func(ctx context.Context, api recurringkernel.API) error) string {
	host, err := uistate.Kernel()
	if err == nil {
		err = run(context.Background(), host.Recurring)
	}
	if err != nil {
		return uistate.KernelProblem(err)
	}
	return ""
}

// doRecurring is withRecurring for an action whose problem is shown as a notice. It says whether
// the action worked.
func doRecurring(run func(ctx context.Context, api recurringkernel.API) error) bool {
	problem := withRecurring(run)
	if problem != "" {
		uistate.PostNotice(problem, true)
	}
	return problem == ""
}

// openRecurring reads an item the way its form shows it. The stamp in it tells a later save that
// somebody else was faster. A form for a new item gets an empty one with a fresh id.
func openRecurring(id string) (form recurringkernel.Form, problem string) {
	problem = withRecurring(func(ctx context.Context, api recurringkernel.API) (err error) {
		form, err = api.Form(ctx, id)
		return err
	})
	return form, problem
}

// postDueRecurring books what is due and returns how many due dates that were.
func postDueRecurring() (count int, problem string) {
	problem = withRecurring(func(ctx context.Context, api recurringkernel.API) error {
		posted, err := api.PostDue(ctx)
		count = posted.Count
		return err
	})
	return count, problem
}

// payRecurring books one due date. It says whether the due date is paid now.
func payRecurring(payment recurringkernel.Payment) bool {
	payment.Note = uistate.T("recurring.paymentFor", uistate.LoadPrefs().FormatDate(payment.Due))
	return doRecurring(func(ctx context.Context, api recurringkernel.API) error {
		_, err := api.Pay(ctx, payment)
		return err
	})
}

// cancelSubscriptions records that subscriptions were cancelled today.
func cancelSubscriptions(names ...string) string {
	return withRecurring(func(ctx context.Context, api recurringkernel.API) error {
		_, err := api.Cancel(ctx, names...)
		return err
	})
}
