// SPDX-License-Identifier: MIT

package main

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/websync"
)

// newWebSync builds the settings.Sync implementation for cmd/cashflux-web.
// While AllowUpload is false it returns nil so device.Options.Sync stays nil and the app runs without
// sync or storage.
func newWebSync(o websync.Options) *websync.Sync {
	if !o.AllowUpload {
		return nil
	}
	o.DeviceLabel, o.Log = "This browser", o.App.Log()
	return websync.New(o)
}

// canEditHost reports whether the open host allows household mutations.
// Before host is initialized it returns false (fail closed).
func canEditHost(host *apphost.Host) bool {
	return host != nil && host.Kernel.Allows(kernel.EditRecords)
}
