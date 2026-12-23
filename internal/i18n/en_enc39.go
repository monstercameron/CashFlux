// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, text := range (Catalog{
		"enc39.revokeFailed":                    "Signed out on this device, but the server could not be reached. The session there can stay valid for up to 30 days; to end it sooner, sign in on another device and remove this device in Settings under Cloud -> Devices.",
		"authCards.signOutOfflineTitle":         "Signed out on this device only",
		"authCards.signOutOfflineReason":        "The server %s could not be reached to end the session there.",
		"authCards.signOutOfflineReasonGeneric": "The server could not be reached to end the session there.",
		"authCards.signOutOfflineExpiry":        "That session can stay valid on the server for up to 30 days.",
		"authCards.signOutOfflineHow":           "To end it sooner, sign in on another device and remove this device in Settings under Cloud -> Devices.",
		"authCards.signOutOfflineOK":            "OK",
	}) {
		english[key] = text
	}
}
