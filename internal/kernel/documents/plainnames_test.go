// SPDX-License-Identifier: MIT

package documents

import (
	"testing"
	"time"
)

// A line with a control character in its text was another payment than the one typed in, and showed the same text.
func TestALineIsReadWithoutControlCharacters(t *testing.T) {
	h := newHome(t)
	h.typed("mine", on(time.June, 15), "RENT", -900_00)
	const file = "06/15/2026,RE\x00NT,-900.00\n06/16/2026,\"CAFE\nMAIN ST\",-5.50\n06/18/2026,GYM\x1f,-30.00\n"
	r := h.read("june", "checking", file)
	if r.Counts != (Counts{Lines: 3, New: 2, Here: 1}) {
		t.Fatalf("got %+v", r.Counts)
	}
	h.add("june")
	h.want("checking 06-15 RENT -900.00", "checking 06-16 CAFE MAIN ST -5.50", "checking 06-18 GYM -30.00")
	// The same lines come again, as they were and without the characters.
	if r := h.read("same", "checking", file+"06/30/2026,PAY,2000.00\n"); r.Counts != (Counts{Lines: 4, New: 1, Here: 3}) {
		t.Errorf("the same lines: %+v", r.Counts)
	}
	if r := h.read("plain", "checking", "06/15/2026,RENT,-900.00\n06/18/2026,GYM,-30.00\n"); r.Counts != (Counts{Lines: 2, Here: 2}) {
		t.Errorf("without the characters: %+v", r.Counts)
	}
	// One with nothing else in its text is asked about, as every line without a text.
	if r := h.read("none", "checking", "06/17/2026,\x00,-7.00\n06/18/2026,GYM,-30.00\n"); r.Counts != (Counts{Lines: 2, Here: 1, Need: 1}) {
		t.Errorf("without a text: %+v", r.Counts)
	}
}
