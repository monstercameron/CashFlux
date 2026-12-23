// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/buildinfo"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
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

// started tells index.html that this version works, so that nobody goes back to the one before. It returns
// when that is noted. Nothing may be saved earlier, because the version before could not read it.
func started() {
	noted := make(chan struct{})
	done := js.FuncOf(func(js.Value, []js.Value) any { close(noted); return nil })
	defer done.Release()
	js.Global().Call("hasStarted").Call("then", done)
	<-noted
}

// served reads build.json. The time in the address keeps stores on the way from answering.
func served(ctx context.Context) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "/build.json?at="+strconv.FormatInt(time.Now().Unix(), 10), nil)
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
