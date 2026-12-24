// SPDX-License-Identifier: MIT

package aicred

import "testing"

func TestAKeyStaysWithItsAddress(t *testing.T) {
	const openAI, own = "https://api.openai.com/v1", "http://localhost:11434/v1"
	var a Addresses
	if a.Fits("sk-1", openAI) {
		t.Error("a key nobody entered fits")
	}
	if !a.Fits(" ", own) {
		t.Error("a service without a key is refused")
	}
	a.Entered(" sk-1 ", "")
	if !a.Fits("sk-1", openAI) || a.Fits("sk-1", own) || a.Of("sk-1") != openAI {
		t.Error("a key entered for OpenAI has to fit OpenAI and nothing else")
	}
	a.Entered("sk-1", "http://not-allowed.example")
	if !a.Fits("sk-1", openAI) {
		t.Error("an address that cannot be used took the place of the old one")
	}
	a.Entered("sk-1", own)
	if a.Fits("sk-1", openAI) || !a.Fits("sk-1", "http://localhost:11434/other") {
		t.Error("a confirmed key has to move to the new address")
	}
	a.Entered("", own)
	if a.Of("") != "" {
		t.Error("an empty key was remembered")
	}
}
