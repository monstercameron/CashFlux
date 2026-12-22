// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/money"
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
		MemberID:  ActiveIdentityID,
		Observers: []kernel.Observer{redraw{}},
	})
	if err != nil {
		return nil, err
	}
	kernelHost, kernelHostOf = host, app.InstanceID()
	return host, nil
}

type redraw struct{}

func (redraw) Committed(_ context.Context, receipt kernel.Receipt) {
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
	texts := make([]string, len(notices))
	for i, notice := range notices {
		texts[i] = T(notice.Code, copyArgs(notice.Args)...)
	}
	return strings.Join(texts, " ")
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
func KernelProblem(err error) string {
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) && len(invalid.Problems) > 0 {
		return T(invalid.Problems[0].Code, copyArgs(invalid.Problems[0].Args)...)
	}
	for _, known := range []struct {
		err error
		key string
	}{
		{kernel.ErrConflict, "kernel.conflict"},
		{kernel.ErrNotFound, "kernel.notFound"},
		{kernel.ErrForbidden, "kernel.forbidden"},
		{kernel.ErrBusy, "kernel.busy"},
	} {
		if errors.Is(err, known.err) {
			return T(known.key)
		}
	}
	return T("kernel.failed")
}

// copyArgs turns the values a problem carries into text.
func copyArgs(args []any) []any {
	out := make([]any, len(args))
	for i, arg := range args {
		switch value := arg.(type) {
		case time.Time:
			out[i] = value.Format("Jan 2, 2006")
		case money.Money:
			out[i] = money.FormatAccounting(value.Amount, currency.Decimals(value.Currency), currency.Symbol(value.Currency))
		default:
			out[i] = arg
		}
	}
	return out
}
