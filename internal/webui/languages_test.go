// SPDX-License-Identifier: MIT

package webui

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	words "github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
)

// empty is an app without records.
func empty(t *testing.T) *apphost.Host {
	t.Helper()
	state, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(state, apphost.Options{Settings: device.New(state, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	return host
}

// written are all English texts of the pages.
func written(t *testing.T) i18n.Catalog {
	t.Helper()
	host := empty(t)
	all := append(design.Texts(), shell.Copy, saving.Copy, gate.Copy)
	for _, p := range pages(host, accounts.Device{}, settings.Device{}, false, false) {
		all = append(all, p.copy)
	}
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, catalog := range all {
		maps.Copy(out.Messages, catalog.Messages)
		maps.Copy(out.Plurals, catalog.Plurals)
		if len(catalog.Selects)+len(catalog.Ordinals) > 0 {
			t.Error("texts in several forms besides plurals: the files of the languages have no place for them")
		}
	}
	return out
}

var (
	argument = regexp.MustCompile(`\{\w+\}`)
	verb     = regexp.MustCompile(`%(\.\d)?(\[\d\])?[a-z]`)
)

// slots are the places of a text that values go to. Their order is free, and one can come twice.
func slots(text string) string {
	found := argument.FindAllString(text, -1)
	slices.Sort(found)
	return strings.Join(slices.Compact(found), " ")
}

func TestLanguagesSayEverything(t *testing.T) {
	english := written(t)
	for _, tag := range language.Tags() {
		texts, err := language.Read(tag)
		if err != nil {
			t.Fatal(err)
		}
		for key, text := range english.Messages {
			switch said, ok := texts.Messages[key]; {
			case !ok && text != "":
				t.Errorf("%s has no words for %s: %q", tag, key, text)
			case slots(said) != slots(text):
				t.Errorf("%s puts other values into %s: %q instead of %q", tag, key, said, text)
			}
		}
		for key := range texts.Messages {
			if _, ok := english.Messages[key]; !ok {
				t.Errorf("%s has %s, which no page says", tag, key)
			}
		}
		for key, forms := range english.Plurals {
			said := texts.Plurals[key]
			if said["other"] == "" || said["one"] == "" || (forms.Zero != "") != (said["zero"] != "") {
				t.Errorf("%s has not all forms of %s: %v", tag, key, said)
			}
			if slots(said["other"]) != slots(forms.Other) {
				t.Errorf("%s puts other values into %s: %q instead of %q", tag, key, said["other"], forms.Other)
			}
		}
		for key := range texts.Plurals {
			if _, ok := english.Plurals[key]; !ok {
				t.Errorf("%s has %s, which no page says", tag, key)
			}
		}
	}
}

// said are the codes of the kernel that have words, from its source. They are the keys of internal/i18n.
func said(t *testing.T) []string {
	t.Helper()
	code, lead, english := regexp.MustCompile(`"([a-z]+(?:\.[a-zA-Z0-9]+)+)"`), regexp.MustCompile(`leadText\("([^"]+)"`), words.DefaultBundle()
	var out []string
	for _, pattern := range []string{"../kernel/*.go", "../kernel/*/*.go", "../kernelcopy/*.go", "../notifyfeed/*.go", "../routines/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("no source at %s: %v", pattern, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range code.FindAllSubmatch(source, -1) {
				if key := string(match[1]); english.T(words.English, key) != key {
					out = append(out, key)
				}
			}
			for _, match := range lead.FindAllSubmatch(source, -1) {
				base := string(match[1])
				for _, suffix := range []string{"", "None", "One"} {
					if key := base + suffix; english.T(words.English, key) != key {
						out = append(out, key)
					}
				}
			}
		}
	}
	// Those of the kernel and routines are put together from parts in some places.
	for _, key := range english.MissingKeys("") {
		if strings.HasPrefix(key, "kernel.") || strings.HasPrefix(key, "routines.") {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// The values in what the kernel says are those of fmt, so their order counts.
func TestLanguagesSayWhatTheKernelSays(t *testing.T) {
	codes, english := said(t), words.DefaultBundle()
	for _, tag := range language.Tags() {
		texts, err := language.Read(tag)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range codes {
			text, own := english.T(words.English, key), texts.Kernel[key]
			if own == "" {
				t.Errorf("%s has no words for %s: %q", tag, key, text)
				continue
			}
			if want, got := verb.FindAllString(text, -1), verb.FindAllString(own, -1); !slices.Equal(got, want) {
				t.Errorf("%s puts other values into %s: %q instead of %q", tag, key, own, text)
			}
		}
		for key := range texts.Kernel {
			if !slices.Contains(codes, key) {
				t.Errorf("%s has %s, which the kernel does not say", tag, key)
			}
		}
	}
}

// A person can choose the languages there are texts for, and no other.
func TestLanguagesCanBeChosen(t *testing.T) {
	calendar, err := empty(t).Settings.Calendar(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var offered []string
	for _, choice := range calendar.Languages {
		if choice.Tag != language.English {
			offered = append(offered, choice.Tag)
		}
	}
	if have := language.Tags(); !slices.Equal(offered, have) {
		t.Errorf("Settings offers %v, and there are texts for %v", offered, have)
	}
}
