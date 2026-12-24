// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/bills"
)

// BillsSmartConfigGet returns the effective config: the persisted override
// layered over the defaults.
func BillsSmartConfigGet() BillsSmartConfig {
	cfg, err := ParseBillsSmartConfig(kvGet(bills.PlanKey))
	if err != nil {
		cfg, _ = bills.ParsePlan("")
		return cfg
	}
	return cfg
}

// SetBillsSmartConfig persists the smart-schedule config.
func SetBillsSmartConfig(cfg BillsSmartConfig) {
	if data, err := json.Marshal(cfg); err == nil {
		kvSet(bills.PlanKey, string(data))
	}
}
