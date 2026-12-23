// SPDX-License-Identifier: MIT

package prefs

import "encoding/json"

// Saved preferences also say which server this device is connected to. That is about the device and not
// about the household, so it is in no file that leaves the device, and none is taken from a file.

// StorageKey is the name under which the preferences are saved.
const StorageKey = "cashflux:prefs"

// credentials are the fields that lead to a server. They are in no file.
var credentials = []string{"serverUrl", "serverToken", "serverCsrf"}

// choices are the fields that say how this device uses a server. A file may have them, but the device
// keeps its own.
var choices = []string{"serverMode", "connectionSegment", "backendDisabled"}

// HasConnection reports whether saved preferences lead to a server, or cannot be read, so that they may.
func HasConnection(saved string) bool {
	fields := read(saved)
	for _, name := range credentials {
		if _, ok := fields[name]; ok {
			return true
		}
	}
	return fields == nil && saved != ""
}

// WithoutConnection returns saved preferences without the server they are connected to. Everything else
// stays, also what this version does not know. Preferences that cannot be read come back empty, because
// nobody can say what is in them.
func WithoutConnection(saved string) string {
	fields := read(saved)
	for _, name := range credentials {
		delete(fields, name)
	}
	return write(fields)
}

// WithConnectionOf returns saved preferences with the connection of own, the preferences of this device,
// in place of the one they have. When own has none, the result has none.
func WithConnectionOf(saved, own string) string {
	fields, mine := read(saved), read(own)
	for _, names := range [][]string{credentials, choices} {
		for _, name := range names {
			delete(fields, name)
			if value, ok := mine[name]; ok {
				if fields == nil {
					fields = make(map[string]json.RawMessage)
				}
				fields[name] = value
			}
		}
	}
	return write(fields)
}

func read(saved string) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(saved), &fields) != nil {
		return nil
	}
	return fields
}

func write(fields map[string]json.RawMessage) string {
	if fields == nil {
		return ""
	}
	out, err := json.Marshal(fields)
	if err != nil { // cannot happen: every value was read as JSON
		return ""
	}
	return string(out)
}
