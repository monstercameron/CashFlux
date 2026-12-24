// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// timeQuestions puts a clock around the questions a page asks the kernel. A page that is measured
// gets a type like timedReports here. Without one its share of the kernel is only in the profile.
func timeQuestions(host *apphost.Host) {
	host.Reports = timedReports{host.Reports}
}

func now() float64 { return js.Global().Get("performance").Call("now").Float() }

// took notes a question that began at start. It is deferred: defer took("Page", now()).
func took(name string, start float64) {
	js.Global().Get("speedCalls").Call("push", map[string]any{"name": name, "start": start, "time": now() - start})
}

type timedReports struct{ reports.API }

func (r timedReports) Page(ctx context.Context, view reports.View) (reports.Page, error) {
	defer took("Page", now())
	return r.API.Page(ctx, view)
}

func (r timedReports) Choose(ctx context.Context, time reports.Time, against reports.Against) (kernel.Receipt, error) {
	defer took("Choose", now())
	return r.API.Choose(ctx, time, against)
}
