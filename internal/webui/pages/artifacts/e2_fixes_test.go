// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package artifacts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
)

func TestUnknownKindDoesNotRenderRawKey(t *testing.T) {
	f := fake{
		API: examples(),
		file: func(file *artifacts.File) {
			file.Kind = ""
		},
	}
	s := open(t, f, "/artifacts?open=market")
	s.WaitFor("details section", func() bool { return strings.Contains(s.Text(), "Details") })
	if strings.Contains(s.Text(), "web.artifacts.kind.") {
		t.Fatalf("raw key web.artifacts.kind. leaked into details: %s", s.Text())
	}
}
