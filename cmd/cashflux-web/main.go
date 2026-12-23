// SPDX-License-Identifier: MIT

//go:build js && wasm

// Command cashflux-web is the new interface in the browser. It runs on the sample household and
// saves nothing until keepsHousehold is set.
package main

import (
	"context"
	"os"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/aiservice"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/version"
	"github.com/monstercameron/CashFlux/internal/webui"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
)

// keepsHousehold makes the app open and save the household of this browser, which is that of the current
// app. Without it the app shows the sample household and forgets everything when the window closes.
//
// Before it is set, the contents of files have to be kept on the device as well, and what this version writes
// must be refused by versions that would drop a part of it (store.SchemaVersion).
const keepsHousehold = false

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
	if !startsEmpty() {
		// Setup, Settings and Help tell a household of one's own from the sample by this.
		if err := state.SetKV("cashflux:sampleActive", "1"); err != nil {
			return err
		}
		if !keepsHousehold {
			if err := addExamples(state); err != nil {
				return err
			}
		}
	}
	commits, words := design.NewCommits(), i18n.DefaultBundle()
	observers := []kernel.Observer{commits}
	// The AI service sends nothing until the person switched AI on in Settings, and then only to the
	// address there.
	service := aiservice.New()
	devices := device.Options{Version: version.Version, Texts: words.ExportJSON, AI: service}
	web := webui.Options{Specimen: true, Translate: func(key string, args ...any) string { return words.T(i18n.English, key, args...) }}
	var keeper *keep.Keeper
	if keepsHousehold {
		browserstore.Init()
		place, status := keep.NewPlace(browserdisk.Disk{}, nil), rx.New(settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleUnread})
		keeper = keep.New(place, keep.Options{Tell: status.Set, Log: state.Log()})
		observers, devices.Drawer = append(observers, keeper), place
		web.Saving = &saving.Options{Saving: keeper, Status: status.Get, Reload: browserdisk.Reload}
	}
	devices.Observers = observers
	here := device.New(state, devices)
	host, err := apphost.New(state, apphost.Options{
		Observers: observers,
		Files:     artifactstore.NewMemoryFiles(state.ClockNow),
		Settings:  here,
		Asker:     service,
	})
	if err != nil {
		return err
	}
	service.Follow(here)
	if keeper != nil {
		ctx := context.Background()
		if _, err := keeper.Open(ctx, here); err != nil {
			state.Log().WarnContext(ctx, "the window saves nothing until the person decides", "err", err)
		}
		browserdisk.Attach(ctx, keeper)
	}
	return webui.New(host, commits, web).Mount("#app")
}

// addExamples adds what the sample household lacks, so that every page has something to show: four
// weeks of changes by its two adults, and three events.
func addExamples(state *appstate.App) error {
	return apphost.AddSampleHistory(context.Background(), state)
}
