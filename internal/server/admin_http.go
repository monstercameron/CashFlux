// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http"
	"time"
)

// AdminUsageResponse is a read-only support view of the authenticated user's daily usage.
type AdminUsageResponse struct {
	UserID               string `json:"userId"`
	Day                  string `json:"day"`
	Requests             int64  `json:"requests"`
	Tokens               int64  `json:"tokens"`
	EstimatedCostNanoUSD int64  `json:"estimatedCostNanoUsd"`
	CostIncomplete       bool   `json:"costIncomplete"`
}

func handleAdminUsage(cfg Config, store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := adminAuthorize(cfg, store, w, r, "admin.usage", "usage")
		if !ok {
			return
		}
		resp, aerr := loadAdminUsage(store, user.ID, r.URL.Query().Get("day"), time.Now().UTC())
		if aerr != nil {
			aerr.writeHTTP(w)
			return
		}
		writeJSON(w, resp)
	}
}
