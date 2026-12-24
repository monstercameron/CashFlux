// SPDX-License-Identifier: MIT

package saved

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
)

// BeforePrefix is followed by the version of a form and the id of a workspace. There lies the household
// as it was before this app first saved it in a newer form, which the version before cannot read.
const BeforePrefix = "cashflux:before:"

// BeforeName is where the copy lies of a workspace that had this version.
func BeforeName(version int, workspace string) string {
	return BeforePrefix + strconv.Itoa(version) + ":" + workspace
}

// Before is a workspace as it was in an earlier form.
type Before struct {
	Version   int       `json:"version"`
	Workspace string    `json:"workspace"`
	At        time.Time `json:"at"`
	// Values are the records as they were, under their names. A workspace that was not open is in one
	// record, under ParkedPrefix.
	Values map[string]string `json:"values"`
}

// Encode returns the text of b.
func (b Before) Encode() string {
	raw, _ := json.Marshal(b)
	return string(raw)
}

// Version returns the form in which a household is saved, as an export or with the checkpoint around it.
// It is 0 when there is none, when it is damaged, and when an early version closed it with a passcode.
// What decides is the outer number, because it is what an earlier app goes by. It stands at the beginning,
// so that the whole text need not be read.
func Version(raw string) int {
	if raw == "" || cryptobox.IsEnvelope([]byte(raw)) {
		return 0
	}
	var header struct {
		Schema  *int `json:"schemaVersion"`
		Wrapped int  `json:"cashfluxRecordCheckpoint"`
	}
	if schema, wrapped, ok := beginning(raw); ok {
		header.Schema, header.Wrapped = &schema, wrapped
	} else if json.Unmarshal([]byte(raw), &header) != nil {
		return 0
	}
	switch {
	case header.Wrapped != 0 && header.Schema == nil:
		return 0
	case header.Wrapped != 0:
		return *header.Schema - 1
	case header.Schema == nil:
		return 1 // the first version did not write it
	}
	return max(1, *header.Schema)
}

// beginning reads the first two fields, where both numbers stand in everything that CashFlux writes.
func beginning(raw string) (schema, wrapped int, ok bool) {
	dec := json.NewDecoder(strings.NewReader(raw))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return 0, 0, false
	}
	if name, err := dec.Token(); err != nil || name != "schemaVersion" || dec.Decode(&schema) != nil {
		return 0, 0, false
	}
	if name, err := dec.Token(); err == nil && name == "cashfluxRecordCheckpoint" && dec.Decode(&wrapped) != nil {
		return 0, 0, false
	}
	return schema, wrapped, true
}
