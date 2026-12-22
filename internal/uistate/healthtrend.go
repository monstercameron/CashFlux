// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

// HealthSnapshot is a health score that earlier versions saved once a month, under
// "cashflux:health:trend". Nothing adds to them now: Health works out earlier scores from the records.
type HealthSnapshot struct {
	Month string `json:"month"` // "YYYY-MM"
	Score int    `json:"score"`
	Band  string `json:"band"`
}
