// SPDX-License-Identifier: MIT

package uistate

import "testing"

func TestReachable(t *testing.T) { // #732
	for address, want := range map[string]bool{
		"http://localhost:11434/v1": true, "http://192.168.1.20:8080": true, "https://api.openai.com/v1": false, "": false,
	} {
		if got := reachable(false, address); got != want {
			t.Errorf("%q without the internet: got %v", address, got)
		}
		if !reachable(true, address) {
			t.Errorf("%q with the internet cannot be reached", address)
		}
	}
}
