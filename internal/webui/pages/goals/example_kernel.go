// SPDX-License-Identifier: MIT

package goals

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
)

func (e *example) AnswerDebt(context.Context, string, string, bool) (goals.Freed, error) {
	return goals.Freed{}, nil
}

func (e *example) AddPhoto(context.Context, string, goals.Photo) (kernel.Receipt, error) {
	return kernel.Receipt{}, nil
}

func (e *example) SetPhotoText(context.Context, string, string) (kernel.Receipt, error) {
	return kernel.Receipt{}, nil
}
