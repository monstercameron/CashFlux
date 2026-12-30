// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// firstField is where filling in begins. A form may name one field via data-start-field; otherwise
// it is the first enabled control. Of radio buttons that is the chosen one, as with Tab, or the
// arrow keys would start from another choice than the one that is made.
func firstField(body *h.ElRef) *h.ElRef {
	if holder := body.Find(`[data-start-field]`); holder != nil {
		if name := holder.Data("start-field"); name != "" {
			if target := fieldByName(holder, name); target != nil && target.IsConnected() && !target.Closest("[disabled]").IsConnected() {
				return target
			}
		}
	}
	const radio = `input[type="radio"]`
	first := firstEnabled(body, "input, select, textarea")
	if first == nil {
		return firstEnabled(body, "button, a[href]")
	}
	if group := first.Closest(radio).Closest("fieldset"); group != nil {
		if chosen := chosenIn(group); chosen != nil {
			return chosen
		}
	}
	return first
}

// firstEnabled passes over what cannot take the focus, such as "Up" on the first line of an order.
func firstEnabled(body *h.ElRef, selector string) *h.ElRef {
	for _, el := range body.FindAll(selector) {
		if el.IsConnected() && !el.Closest("[disabled]").IsConnected() {
			return el
		}
	}
	return nil
}

// Gone is shown in a drawer whose record no longer exists.
func Gone(ctx context.Context, close func()) h.Node {
	return EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: kit.Msg("web.gone.title"), Text: kit.Msg("web.gone.text"),
		Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: close}},
	})
}
