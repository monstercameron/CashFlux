// SPDX-License-Identifier: MIT

//go:build js && wasm

// Command cashflux-web is the new interface in the browser. It runs on the sample household and
// saves nothing until every page is rebuilt and it takes over from the main package.
package main

import (
	"context"
	"os"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/webui"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func main() {
	if err := run(); err != nil {
		os.Stderr.WriteString("cashflux-web: " + err.Error() + "\n")
		os.Exit(1)
	}
	select {}
}

func run() error {
	state, err := appstate.New(os.Stderr, true)
	if err != nil {
		return err
	}
	if err := state.LoadSample(); err != nil {
		return err
	}
	commits := design.NewCommits()
	host, err := apphost.New(state, apphost.Options{Observers: []kernel.Observer{commits}})
	if err != nil {
		return err
	}
	if err := addExamples(host); err != nil {
		return err
	}
	words := i18n.DefaultBundle()
	return webui.New(host, commits, webui.Options{Specimen: true, Translate: func(key string, args ...any) string {
		return words.T(i18n.English, key, args...)
	}}).Mount("#app")
}

// addExamples adds what the sample household lacks, so that every page has something to show.
func addExamples(host *apphost.Host) error {
	ctx, today := context.Background(), host.Kernel.Today()
	for _, draft := range []events.Draft{
		{ID: "example-kitchen", Name: "New kitchen", FirstDay: today.AddDate(0, 0, -20), Note: "Cabinets first, then the floor"},
		{ID: "example-trip", Name: "Portugal trip", FirstDay: today.AddDate(0, -2, 0), LastDay: today.AddDate(0, -2, 9)},
		{ID: "example-wedding", Name: "Wedding", FirstDay: today.AddDate(0, 3, 0), LastDay: today.AddDate(0, 3, 1)},
	} {
		if _, err := host.Events.Add(ctx, draft); err != nil {
			return err
		}
	}
	return nil
}
