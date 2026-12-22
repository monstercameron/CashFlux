// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	kernelpages "github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// ChangePages runs one command on the pages people made and says why when it was refused.
func ChangePages(run func(context.Context, kernelpages.API) (kernel.Receipt, error)) bool {
	host, err := uistate.Kernel()
	if err == nil {
		_, err = run(context.Background(), host.Pages)
	}
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
	}
	return err == nil
}
