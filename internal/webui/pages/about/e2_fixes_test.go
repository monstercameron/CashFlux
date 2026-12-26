// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package about_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/pages/about"
)

func TestAboutCopyMatchesSettingsViewNames(t *testing.T) {
	if got := about.Copy.Messages["web.about.privacy.export"]; !strings.Contains(got, "under Backup and files") {
		t.Errorf("privacy.export should say 'under Backup and files': %q", got)
	}
	if got := about.Copy.Messages["web.about.sync.on"]; !strings.Contains(got, "under Sync") {
		t.Errorf("sync.on should say 'under Sync': %q", got)
	}
}
