// SPDX-License-Identifier: MIT

package aiprovider

import (
	"errors"
	"testing"
)

func TestAddress(t *testing.T) {
	for set, want := range map[string]string{
		"":                               "https://api.openai.com/v1",
		"   ":                            "https://api.openai.com/v1",
		"http://localhost:11434/v1":      "http://localhost:11434/v1",
		"http://127.0.0.1:1234/v1/":      "http://127.0.0.1:1234/v1",
		"http://[::1]:8080":              "http://[::1]:8080",
		"http://192.168.1.20:11434/v1":   "http://192.168.1.20:11434/v1",
		"http://nas:11434":               "http://nas:11434",
		"http://mymac.local/v1":          "http://mymac.local/v1",
		"  https://Proxy.Example/v1//  ": "https://proxy.example/v1",
	} {
		if got, err := Address(set); err != nil || got != want {
			t.Errorf("Address(%q) = %q, %v, want %q", set, got, err, want)
		}
	}
	for _, set := range []string{
		"localhost:11434", "proxy.example/v1", "/v1", "https://", "https:///v1", "ftp://nas/v1", "javascript:alert(1)",
		"http://proxy.example/v1", "http://8.8.8.8/v1", "http://127.0.0.1.example.com/v1",
		"https://someone:secret@proxy.example/v1", "https://proxy.example/v1?to=x", "https://proxy.example/v1?",
		"https://proxy.example/#v1", "https://proxy .example", "%zz",
	} {
		if got, err := Address(set); !errors.Is(err, ErrAddress) || got != "" {
			t.Errorf("Address(%q) = %q, %v, want ErrAddress", set, got, err)
		}
	}
}

func TestNear(t *testing.T) {
	for address, want := range map[string]bool{
		"http://localhost:11434/v1": true, "https://192.168.1.20/v1": true, "http://nas:11434": true, "https://mymac.local/v1": true, "http://[::1]:8080": true,
		"https://api.openai.com/v1": false, "https://proxy.example/v1": false, "https://localhost.example/v1": false, "": false, "%zz": false,
	} {
		if Near(address) != want {
			t.Errorf("Near(%q) = %v", address, !want)
		}
	}
}

func TestSameService(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"https://proxy.example/v1", "https://PROXY.example/v2", true},
		{"https://proxy.example/v1", "http://proxy.example/v1", false},
		{"https://proxy.example/v1", "https://proxy.example:8443/v1", false},
		{"https://proxy.example/v1", "https://other.example/v1", false},
		{"", "", false},
		{"%zz", "https://proxy.example", false},
	} {
		if got := SameService(c.a, c.b); got != c.want {
			t.Errorf("SameService(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestIsLocalEndpoint(t *testing.T) {
	local := []string{
		"http://localhost:11434/v1",
		"http://127.0.0.1:1234/v1",
		"http://[::1]:8080",
		"http://mymac.local/v1",
		"https://host.docker.internal:1234",
	}
	for _, u := range local {
		if !IsLocalEndpoint(u) {
			t.Errorf("IsLocalEndpoint(%q) = false, want true", u)
		}
	}
	remote := []string{
		"https://api.openai.com/v1",
		"https://proxy.example.com/v1",
		"https://openrouter.ai/api/v1",
	}
	for _, u := range remote {
		if IsLocalEndpoint(u) {
			t.Errorf("IsLocalEndpoint(%q) = true, want false", u)
		}
	}
}
