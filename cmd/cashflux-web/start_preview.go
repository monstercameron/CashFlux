// SPDX-License-Identifier: MIT

//go:build js && wasm && preview

package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/airelay"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// isPreview reports whether development-only preview helpers and /specimen are compiled in.
const isPreview = true

// addExamples adds what the sample household lacks, so that every page has something to show: four
// weeks of changes by its two adults, and three events.
func addExamples(state *appstate.App) error {
	return apphost.AddSampleHistory(context.Background(), state)
}

// startsEmpty reports that the address asks for the app of a new person, who has entered nothing:
// /budgets?start=empty. It counts for the page load, and nothing keeps it.
func startsEmpty() bool {
	address, err := url.Parse(js.Global().Get("location").Get("href").String())
	return err == nil && address.Query().Get("start") == "empty"
}

// connectServices switches on the AI services that the development server (tools/webdev) has keys for. The
// page gets a stand-in for each key, so requests have to go through that server.
func connectServices(here *device.Device) {
	meta := js.Global().Get("document").Call("querySelector", `meta[name="cashflux-dev-ai"]`)
	if meta.IsNull() {
		return
	}
	services, key := strings.Fields(meta.Get("content").String()), meta.Get("dataset").Get("key").String()
	go func() {
		ctx := context.Background()
		for _, service := range services {
			var err error
			switch service {
			case airelay.OpenAI:
				err = errors.Join(here.SetRelay(ctx, true), here.SetKey(ctx, settings.KeyDraft{Key: key}), here.SetAIMode(ctx, settings.AIKey))
			case airelay.Jev:
				err = errors.Join(here.SetJevKey(ctx, key), here.SetJev(ctx, true))
			}
			if err != nil {
				os.Stderr.WriteString("cashflux-web: " + service + " of the development server: " + err.Error() + "\n")
			}
		}
	}()
}
