// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package about_test

import (
	"os"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/version"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/about"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func open(t *testing.T) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/about", "/about", page.Page(), page.Copy)
}

// words is a text with every line break and run of spaces as one space.
func words(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestAnswerVersionAndTitle(t *testing.T) {
	s := open(t)
	for _, want := range []string{
		"CashFlux is a budgeting app that keeps your data on this device. Cloud sync is off by default.",
		version.Label(),
	} {
		if !strings.Contains(words(s.Text()), want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if s.Title() != "About" {
		t.Errorf("title %q", s.Title())
	}
}

func TestPrivacyComesFirst(t *testing.T) {
	var got []string
	for _, heading := range open(t).QueryAll("h2") {
		got = append(got, words(heading.Text()))
	}
	want := "Privacy and your data, Cloud sync, AI features, This app"
	if strings.Join(got, ", ") != want {
		t.Errorf("sections %q, want %q", got, want)
	}
}

func TestLinks(t *testing.T) {
	s := open(t)
	for name, address := range map[string]string{
		"Back up your data":       "/settings?view=data",
		"Set up or turn off sync": "/settings?view=cloud",
		"Add or remove your key":  "/settings?view=ai",
	} {
		if got, _ := s.Find("link", name).Attr("href"); got != address {
			t.Errorf("%s leads to %q, want %q", name, got, address)
		}
	}
	outside := map[string]bool{
		"https://github.com/monstercameron/CashFlux":                        false,
		"https://github.com/monstercameron/CashFlux/blob/main/CHANGELOG.md": false,
	}
	for _, link := range s.QueryAll(`a[target="_blank"]`) {
		address, _ := link.Attr("href")
		if _, known := outside[address]; !known {
			t.Errorf("a link to %q nobody asked for", address)
		}
		outside[address] = true
	}
	for address, found := range outside {
		if !found {
			t.Errorf("no link to %s that opens a new tab", address)
		}
	}
}

func TestLicenseIsTheFileWordForWord(t *testing.T) {
	file, err := os.ReadFile("../../../../LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	var shown []string
	for _, paragraph := range open(t).QueryAll(`details p[lang="en"]`) {
		shown = append(shown, paragraph.Text())
	}
	if got, want := words(strings.Join(shown, " ")), words(string(file)); got != want {
		t.Errorf("the page shows\n%s\nbut LICENSE says\n%s", got, want)
	}
}

func TestEveryMessageIsShown(t *testing.T) {
	text := words(open(t).Text())
	for key, message := range page.Copy.Messages {
		if before, _, _ := strings.Cut(message, "{"); !strings.Contains(text, words(before)) {
			t.Errorf("%s is not on the page", key)
		}
	}
}
