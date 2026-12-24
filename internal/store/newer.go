// SPDX-License-Identifier: MIT

package store

import (
	"encoding/json"
	"errors"
)

// ErrNewer means that a newer version of CashFlux wrote a dataset. It is not damaged, and only that
// version or a later one may write it.
var ErrNewer = errors.New("store: written by a newer version of CashFlux")

// Newer reports whether data says that a newer version wrote it. That one may have changed the form of
// a field, so the version is read by itself.
func Newer(data []byte) bool { return versionOf(data) > SchemaVersion }

// versionOf returns the version that data says it has, or 0.
func versionOf(data []byte) int {
	var header struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	if json.Unmarshal(data, &header) != nil {
		return 0
	}
	return header.SchemaVersion
}
