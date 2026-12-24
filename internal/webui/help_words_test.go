// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/help"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
)

// elsewhere are the names in Help that no page of the app has: those of a bank's website and of
// GitHub, and the ways within Help.
var elsewhere = map[string]bool{
	"Download": true, "Export": true, "Report it privately": true, "See what others reported": true, "Report a problem": true, "All keys": true,
}

// Whoever looks for a button that an answer names has to find it under that name.
func TestHelpNamesWhatIsThere(t *testing.T) {
	names := map[string]bool{}
	for _, text := range shell.Copy.Messages {
		names[text] = true
	}
	for _, text := range design.Copy.Messages {
		names[text] = true
	}
	for _, page := range pages(&apphost.Host{}, accounts.Device{}, settings.Device{}, false, false) {
		if page.id == "help" {
			continue
		}
		for _, text := range page.copy.Messages {
			names[text] = true
		}
	}
	quoted := regexp.MustCompile(`"([^"]+)"`)
	for key, text := range help.Copy.Messages {
		var named []string
		switch {
		case strings.HasPrefix(key, "web.help.to."), strings.HasPrefix(key, "web.help.step."):
			named = []string{text}
		case strings.HasSuffix(key, ".a"):
			for _, match := range quoted.FindAllStringSubmatch(text, -1) {
				named = append(named, match[1])
			}
		}
		for _, name := range named {
			if !names[name] && !elsewhere[name] {
				t.Errorf("%s names %q, and no page has that. Use the word of the page it leads to", key, name)
			}
		}
	}
}
