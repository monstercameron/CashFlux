// SPDX-License-Identifier: MIT

//go:build js && wasm

// Command cashflux-web is the new interface in the browser. It runs on the sample household and
// saves nothing until every page is rebuilt and it takes over from the main package.
package main

import (
	"os"

	"github.com/monstercameron/CashFlux/internal/aiservice"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/version"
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
	state, err := appstate.New(os.Stderr, !startsEmpty())
	if err != nil {
		return err
	}
	if err := addExamples(state); err != nil {
		return err
	}
	commits, words := design.NewCommits(), i18n.DefaultBundle()
	observers := []kernel.Observer{commits}
	// The AI service sends nothing until the person switched AI on in Settings, and then only to the
	// address there.
	service := aiservice.New()
	settings := device.New(state, device.Options{Observers: observers, Version: version.Version, Texts: words.ExportJSON, AI: service})
	service.Follow(settings)
	host, err := apphost.New(state, apphost.Options{
		Observers: observers,
		Files:     artifactstore.NewMemoryFiles(state.ClockNow),
		Settings:  settings,
		Asker:     service,
	})
	if err != nil {
		return err
	}
	return webui.New(host, commits, webui.Options{Specimen: true, Translate: func(key string, args ...any) string {
		return words.T(i18n.English, key, args...)
	}}).Mount("#app")
}

// addExamples adds what the sample household lacks, so that every page has something to show. They
// are part of the example and nobody's changes, so they go past the kernel, which would record them.
func addExamples(state *appstate.App) error {
	if startsEmpty() {
		return nil
	}
	// Setup, Settings and Help tell a household of one's own from the sample by this.
	if err := state.SetKV("cashflux:sampleActive", "1"); err != nil {
		return err
	}
	now := state.ClockNow()
	today := dateutil.CalendarDayUTC(now)
	for _, event := range []domain.Event{
		{ID: "example-kitchen", Name: "New kitchen", Start: today.AddDate(0, 0, -20), Note: "Cabinets first, then the floor", CreatedAt: now},
		{ID: "example-trip", Name: "Portugal trip", Start: today.AddDate(0, -2, 0), End: today.AddDate(0, -2, 9), CreatedAt: now},
		{ID: "example-wedding", Name: "Wedding", Start: today.AddDate(0, 3, 0), End: today.AddDate(0, 3, 1), CreatedAt: now},
	} {
		if err := state.Store().PutEvent(event); err != nil {
			return err
		}
	}
	return nil
}
