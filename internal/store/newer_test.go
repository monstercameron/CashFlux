// SPDX-License-Identifier: MIT

package store

import (
	"errors"
	"testing"
)

func TestImportSaysThatADatasetIsNewer(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"schemaVersion":999}`:                              true,
		`{"schemaVersion":999,"accounts":"in another form"}`: true,
		`{"schemaVersion":1,"accounts":"no list"}`:           false,
		`{"schemaVersion":"999"}`:                            false,
		`{`:                                                  false,
	} {
		if _, err := Import([]byte(raw)); err == nil || errors.Is(err, ErrNewer) != want {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
