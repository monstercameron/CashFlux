// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

// The order of the goals and the tiles of Home begin with an "Up" that is switched off. The focus went nowhere there.
func TestADrawerBeginsAtAControlThatCanBeUsed(t *testing.T) {
	button := func(id string, items ...h.Item) h.Item {
		return h.Button(append([]h.Item{h.Data("name", id), h.Type("button"), h.T(id)}, items...)...)
	}
	for _, c := range []struct {
		name, want string
		items      []h.Item
	}{
		{"a button that is switched off", "down", []h.Item{button("up", h.Disabled(true)), button("down")}},
		{"a field that is switched off", "price", []h.Item{h.Input(h.Data("name", "name"), h.Disabled(true)), h.Input(h.Data("name", "price"))}},
		{"a field after a button", "name", []h.Item{button("back"), h.Input(h.Data("name", "name"))}},
		{"nothing to use", "", []h.Item{button("up", h.Disabled(true))}},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := &h.ElRef{}
			testkit.Mount(t, func(context.Context) h.Node { return h.Div(append([]h.Item{h.Ref(body)}, c.items...)...) })
			got := ""
			if field := firstField(body); field != nil {
				got = field.Data("name")
			}
			if got != c.want {
				t.Errorf("it begins at %q, want %q", got, c.want)
			}
		})
	}
}
