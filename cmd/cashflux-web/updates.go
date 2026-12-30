// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/buildinfo"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/update"
)

// newUpdates looks for new versions of a release. Without a keeper the window would lose everything
// when it is loaded again, so then a new version only takes over once all windows are closed.
func newUpdates(keeper *keep.Keeper) *update.Updates {
	o := update.Options{
		Served: served, Now: time.Now, Reload: browserdisk.Reload,
		Alone: func(ctx context.Context, do func()) error { return browserdisk.OneWindow(ctx, "cashflux:version", do) },
	}
	if !buildinfo.IsDev() {
		o.Running = buildinfo.Running()
	}
	if keeper != nil {
		o.Save, o.Unsaved = keeper.SaveAll, keeper.Unsaved
	}
	return update.New(o)
}

// newStart tells index.html when this version works, so that nobody goes back to the one before, and lets
// keeper save after that. Without a keeper only the page counts.
func newStart(status func() settings.SavingStatus, lacks func() bool) *update.Start {
	return update.NewStart(update.StartOptions{
		Status: status,
		Lacks:  lacks,
		CanAsk: func(damaged bool) bool { return ask("canAsk", damaged) },
		Note:   func() { ask("hasStarted") },
	})
}

// ask calls a function of index.html and waits for its answer. A missing function (for example
// under fw dev, which serves its own host shell) or one that breaks has the answer no.
func ask(name string, args ...any) bool {
	fn := js.Global().Get(name)
	if fn.Type() != js.TypeFunction {
		return false
	}
	res := fn.Invoke(args...)
	if !res.Truthy() || res.Get("then").Type() != js.TypeFunction {
		return res.Equal(js.ValueOf(true))
	}
	answers := make(chan bool, 1)
	done := js.FuncOf(func(_ js.Value, got []js.Value) any {
		answers <- len(got) > 0 && got[0].Equal(js.ValueOf(true))
		return nil
	})
	defer done.Release()
	res.Call("then", done, done)
	return <-answers
}

// served reads build.json. The time in the address keeps stores on the way from answering.
// When the browser reports itself offline, skip the request so starting offline emits no network error.
func served(ctx context.Context) (string, error) {
	if nav := js.Global().Get("navigator"); nav.Truthy() {
		if online := nav.Get("onLine"); online.Type() == js.TypeBoolean && !online.Bool() {
			return "", errors.New("offline")
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, stopgap.BasePrefix()+"/build.json?at="+strconv.FormatInt(time.Now().Unix(), 10), nil)
	if err != nil {
		return "", err
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer func() { _ = answer.Body.Close() }()
	if answer.StatusCode != http.StatusOK {
		return "", fmt.Errorf("build.json: %s", answer.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(answer.Body, 1<<16))
	if err != nil {
		return "", err
	}
	info, err := buildinfo.ParseBuildJSON(raw)
	return info.BuildID, err
}
