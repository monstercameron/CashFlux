// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"errors"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
)

var (
	kernelHost   *apphost.Host
	kernelHostOf uint64
)

// Kernel returns the kernel on the open dataset, or an error before the dataset is ready. Its
// commits are saved and redraw the screens by themselves.
func Kernel() (*apphost.Host, error) {
	app := appstate.Default
	if app == nil {
		return nil, errors.New("uistate: the dataset is not open yet")
	}
	if kernelHost != nil && kernelHostOf == app.InstanceID() {
		return kernelHost, nil
	}
	host, err := apphost.New(app, apphost.Options{
		Device:     memberDevice{},
		FileReader: fileReader{app},
		Observers:  []kernel.Observer{redraw{}},
	})
	if err != nil {
		return nil, err
	}
	kernelHost, kernelHostOf = host, app.InstanceID()
	return host, nil
}

type redraw struct{}

func (redraw) Committed(_ context.Context, receipt kernel.Receipt) {
	followPrefs()
	RequestPersist()
	BumpDataRevision()
	// What a reaction decided for the person, for example that a task closed by itself. A page
	// that says something about the same command afterwards takes the notice's place.
	if text := KernelNotices(receipt.Notices); text != "" {
		PostNotice(text, false)
	}
}

// KernelNotices returns the wording for a receipt's notices. Notice codes are copy keys.
func KernelNotices(notices []kernel.Notice) string {
	return kernelcopy.Notices(notices, T)
}

// PostKernelUndo shows a toast whose Undo button takes a kernel command back.
func PostKernelUndo(text string, receipt kernel.Receipt) {
	PostUndoableAction(text, func() {
		host, err := Kernel()
		if err == nil {
			_, err = host.Kernel.Undo(context.Background(), receipt)
		}
		if err != nil {
			PostNotice(KernelProblem(err), true)
		}
	})
}

// KernelProblem returns the wording for an error from the kernel. Problem codes are copy keys.
func KernelProblem(err error) string { return kernelcopy.Problem(err, T) }
