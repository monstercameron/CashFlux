// SPDX-License-Identifier: MIT

//go:build !js

package settings_test

import (
	"context"
	"errors"
	"testing"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// slowParts never says which parts of the app are there, and answers the page itself with err.
type slowParts struct {
	settings.API
	err error
}

func (slowParts) Appearance(ctx context.Context) (settings.Appearance, error) {
	<-ctx.Done()
	return settings.Appearance{}, ctx.Err()
}

func (s slowParts) Page(ctx context.Context) (settings.Page, error) {
	if s.err != nil {
		return settings.Page{}, s.err
	}
	return s.API.Page(ctx)
}

// The sentence at the top came only after every part of the app had been asked whether it is there, and
// moved the sections below it.
func TestTheAnswerWaitsForNothingElse(t *testing.T) {
	api := &fake{API: slowParts{API: page.WholeExample()}, index: &settings.Page{Opening: settings.Opening{Sample: true}}}
	s := webuitest.New(t).Open(t, "/settings", "/settings", page.Page(api), page.Copy)
	s.WaitFor("the answer", has(s, "You are looking at the sample household."))
}

// The room for an answer goes when none will come, or the reason would stand below a hole.
func TestAFailedLoadKeepsNoRoomForAnAnswer(t *testing.T) {
	s := webuitest.New(t).Open(t, "/settings", "/settings", page.Page(slowParts{page.WholeExample(), errors.New("disk")}), page.Copy)
	s.WaitFor("no room", func() bool { return len(s.QueryAll(`[data-pending="true"]`)) == 0 })
}

// A waiting page keeps room for two lines when it is wide and three on a phone. Measured in the app, that
// is a sentence of 53 to 80 letters.
func TestAnswersFitTheRoomThatIsKept(t *testing.T) {
	spanish, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	for name, texts := range map[string]map[string]string{"en": page.Copy.Messages, "es": spanish.Messages} {
		for key, filled := range map[string]string{
			"synced": "{day}", "local": "{day}", "synced.none": "{none}", "local.none": "{none}", "sample": "",
		} {
			value := "Dec 14"
			if filled == "{none}" {
				value = texts["web.settings.answer.none"]
			}
			text := texts["web.settings.answer."+key]
			if got := utf8.RuneCountInString(text) - len(filled) + utf8.RuneCountInString(value); got < 53 || got > 80 {
				t.Errorf("%s, %s: %d letters do not fill the room exactly: %q", name, key, got, text)
			}
		}
	}
}

// The switch for single keys stood on the page before the look above it had been read, and then moved down by
// more than a window.
func TestTheKeysWaitForTheLookAboveThem(t *testing.T) {
	api := &fake{API: slowParts{API: page.WholeExample()}, index: &settings.Page{}}
	s := webuitest.New(t).Open(t, "/settings", "/settings?view=appearance", page.Page(api), page.Copy)
	s.WaitFor("light or dark", has(s, "Light or dark"))
	if has(s, "Single-key shortcuts")() {
		t.Error("the switch for single keys is there before what stands above it")
	}
}
