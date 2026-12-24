// SPDX-License-Identifier: MIT

package applock

import (
	"errors"
	"testing"
)

func TestShouldReloadOnLock(t *testing.T) {
	saveErr := errors.New("write failed")
	cases := []struct {
		name      string
		saveErr   error
		formDirty bool
		want      bool
	}{
		{name: "clean save and no dirty form reloads", want: true},
		{name: "save error keeps gate over page", saveErr: saveErr, want: false},
		{name: "dirty form keeps gate over page", formDirty: true, want: false},
		{name: "save error and dirty form keeps gate over page", saveErr: saveErr, formDirty: true, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShouldReloadOnLock(tc.saveErr, tc.formDirty); got != tc.want {
				t.Fatalf("ShouldReloadOnLock(%v, %v) = %v, want %v", tc.saveErr, tc.formDirty, got, tc.want)
			}
		})
	}
}
