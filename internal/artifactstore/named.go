// SPDX-License-Identifier: MIT

package artifactstore

import (
	"fmt"
	"regexp"
	"strings"
)

// sealed finds what is encrypted inside of a value that was read, such as a household in a copy that an
// earlier version closed with a passcode, also when the value is a text in a text.
var sealed = regexp.MustCompile(`\x00cf1\x00|u0000cf1\\*u0000|format\\*"\s*:\s*\\*"cashflux-atrest`)

// plainID is an ID that looks the same in every text that names it.
var plainID = regexp.MustCompile(`^[A-Za-z0-9_-]{4,}$`)

// NamedIn is the NamedElsewhere of kernel.Files for a device that keeps these values, and failed says
// which others are there and cannot be read. It looks for the IDs as text, and so finds them in whatever
// a version of the app keeps under whatever name: households, copies, journals, and changes that wait to
// be sent. An ID that is in there by chance only means that a file stays.
//
// It fails when a value cannot be read, or holds something encrypted, because a name may be in there.
func NamedIn(values map[string]string, failed map[string]error, ids []string) (map[string]bool, error) {
	for name, err := range failed {
		return nil, fmt.Errorf("artifactstore: read %s: %w", name, err)
	}
	out := make(map[string]bool)
	for _, id := range ids {
		if !plainID.MatchString(id) {
			out[id] = true
		}
	}
	for name, value := range values {
		if sealed.MatchString(value) {
			return nil, fmt.Errorf("artifactstore: %s holds something encrypted: %w", name, ErrUnavailable)
		}
		for _, id := range ids {
			if !out[id] && (strings.Contains(value, id) || strings.Contains(name, id)) {
				out[id] = true
			}
		}
	}
	return out, nil
}
