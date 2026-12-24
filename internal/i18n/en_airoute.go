// SPDX-License-Identifier: MIT

package i18n

// aiRouteKeys says to which address a key and what is sent go.
var aiRouteKeys = Catalog{
	"settings.aiKeyWaits":       "Your key was entered for another address. It is not sent to this one until you confirm it or enter a new one.",
	"settings.aiKeyConfirm":     "Use my key for this address",
	"statementimport.keyGoesTo": "Your key is used directly from this browser to send your PDF to %s when you choose Read statement.",
}

func init() {
	for k, v := range aiRouteKeys {
		english[k] = v
	}
}
