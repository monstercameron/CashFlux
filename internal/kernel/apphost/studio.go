// SPDX-License-Identifier: MIT

package apphost

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

// studioDeeds are what the buttons in tiles do in the areas that own the records.
func studioDeeds(k *kernel.Kernel) studio.Deeds {
	filing, payments, todo := rules.New(k), recurring.New(k), tasks.New(k)
	return studio.Deeds{
		ApplyRules: func(ctx context.Context) (kernel.Receipt, error) {
			return filing.FilePast(ctx, rules.Past{Since: rules.Always, How: rules.Fill})
		},
		BookDue: func(ctx context.Context) (kernel.Receipt, error) {
			posted, err := payments.PostDue(ctx)
			return posted.Receipt, err
		},
		AddTask: func(ctx context.Context, id, title string) (kernel.Receipt, error) {
			return todo.Add(ctx, tasks.Draft{ID: id, Fields: tasks.Fields{Title: title}})
		},
	}
}
