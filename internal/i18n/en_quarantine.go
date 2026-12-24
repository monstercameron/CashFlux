// SPDX-License-Identifier: MIT

package i18n

var quarantineKeys = Catalog{
	"datasetQuarantine.message":       "We couldn't read your saved data. It is kept safe and nothing has been overwritten.",
	"datasetQuarantine.detailLive":    "Affected workspace: %s. Your currently open ledger is still saving normally; download the saved recovery copy before resetting.",
	"datasetQuarantine.detailPaused":  "Affected workspace: %s. Automatic saving is paused until you download the recovery copy or start fresh.",
	"datasetQuarantine.download":      "Download the unreadable copy",
	"datasetQuarantine.downloadNote":  "The downloaded copy holds everything as saved on this device, including connection details, and is meant for you only.",
	"datasetQuarantine.startFresh":    "Start fresh (keeps the unreadable copy)",
	"datasetQuarantine.hideForNow":    "Hide for now",
	"datasetQuarantine.started":       "A fresh, empty dataset is ready. Your unreadable copy is still kept safe.",
	"datasetQuarantine.confirm":       "Start with an empty dataset? Your unreadable copy will stay saved.",
	"datasetQuarantine.confirmButton": "Start fresh",
}

func init() {
	for k, v := range quarantineKeys {
		english[k] = v
	}
}
