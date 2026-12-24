// SPDX-License-Identifier: MIT

package main

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/websync"
)

// syncConfig gathers the platform pieces wired into websync.New by cmd/cashflux-web.
type syncConfig struct {
	App         *appstate.App
	Tab         connection.Tab
	Drawer      device.Drawer
	Lock        websync.Lock
	Cipher      websync.Cipher
	Copies      websync.Copies
	Household   websync.SyncHousehold
	Save        func(ctx context.Context) error
	Alone       func(ctx context.Context, do func() error) error
	ListenAlone func(ctx context.Context, name string, do func()) error
	CanEdit     func() bool
	AllowUpload bool
	SameSite    string
	Observers   []kernel.Observer
	OnSynced    func()
}

// newWebSync builds the settings.Sync implementation for cmd/cashflux-web.
// While AllowUpload (keepsHousehold) is false it returns nil so device.Options.Sync
// stays nil and the app runs without sync or storage.
func newWebSync(cfg syncConfig) *websync.Sync {
	if !cfg.AllowUpload {
		return nil
	}
	return websync.New(websync.Options{
		App:         cfg.App,
		Tab:         cfg.Tab,
		Drawer:      cfg.Drawer,
		Lock:        cfg.Lock,
		Cipher:      cfg.Cipher,
		Copies:      cfg.Copies,
		Household:   cfg.Household,
		Save:        cfg.Save,
		Alone:       cfg.Alone,
		ListenAlone: cfg.ListenAlone,
		CanEdit:     cfg.CanEdit,
		AllowUpload: cfg.AllowUpload,
		SameSite:    cfg.SameSite,
		DeviceLabel: "This browser",
		Observers:   cfg.Observers,
		OnSynced:    cfg.OnSynced,
		Log:         cfg.App.Log(),
	})
}

// canEditHost reports whether the open host allows household mutations.
// Before host is initialized it returns false (fail closed).
func canEditHost(host *apphost.Host) bool {
	return host != nil && host.Kernel.Allows(kernel.EditRecords)
}
