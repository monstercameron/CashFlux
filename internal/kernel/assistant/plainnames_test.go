// SPDX-License-Identifier: MIT

package assistant

import "testing"

// What the service calls something is shown on one line, and a category that it names is found.
func TestProposedNamesAreOnOneLine(t *testing.T) {
	h := household(t)
	got := h.propose(t, "q", Detail,
		call("add_task", `{"title":"Call\u0000 the\nbank\u0007"}`),
		call("add_payment", `{"name":"Ba\u0000ker","amount":"12.50","day":"2026-03-17","account":"a1"}`),
		call("set_category", `{"payment":"p1","category":"Fu\u0000n\n"}`),
		call("add_task", `{"title":"\u0000"}`)) // is nothing to do
	if len(got.Changes) != 3 || got.Changes[0].Says.Name != "Call the bank" || got.Changes[1].Says.Name != "Baker" || got.Changes[2].Says.Other != "Fun" {
		t.Fatalf("%+v", got.Changes)
	}
}
