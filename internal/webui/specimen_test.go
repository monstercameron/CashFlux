// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

func TestSpecimenIsOnlyThereWhenAskedFor(t *testing.T) {
	const missing = "There is no page here"
	if res := testkit.RenderSSR(t, sample(t, Options{}), "/specimen"); !strings.Contains(res.HTML, missing) {
		t.Error("people can open the specimen")
	}
	if res := testkit.RenderSSR(t, sample(t, Options{Specimen: true}), "/specimen"); strings.Contains(res.HTML, missing) {
		t.Error("the specimen is not there")
	}
}
