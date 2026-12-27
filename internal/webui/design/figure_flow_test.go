// SPDX-License-Identifier: MIT

package design

import (
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/money"
)

func ends(cents ...int64) []FlowEnd {
	out := make([]FlowEnd, len(cents))
	for i, amount := range cents {
		out[i] = FlowEnd{ID: string(rune('a' + i)), Amount: money.New(amount, "USD")}
	}
	return out
}

func planned(from, to []FlowEnd, through int64) (a, b []ribbon, tall float64) {
	return FlowOpts{From: rx.Const(from), To: rx.Const(to), Through: rx.Const(FlowEnd{Amount: money.New(through, "USD")})}.plan(rx.Untracked())
}

// Ribbons fill the bar without a gap, names never stand on each other, and everything stays on the
// drawing, whatever the amounts are.
func TestFlowHasRoomForEveryName(t *testing.T) {
	small := make([]int64, 11)
	for i := range small {
		small[i] = 1
	}
	for name, amounts := range map[string]struct{ from, to []int64 }{
		"a year":          {[]int64{6790000, 1440000, 1247900, 183000}, []int64{4012154, 756000, 674007, 648942, 485159, 356400, 324367, 324000, 221160, 1858711}},
		"one end each":    {[]int64{100}, []int64{100}},
		"many tiny ones":  {[]int64{1000011}, append(small, 1000000)},
		"equal ones":      {[]int64{600, 600}, []int64{100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100}},
		"no source":       {nil, []int64{70, 30}},
		"nothing at all":  {[]int64{0}, []int64{0}},
		"very large ones": {[]int64{math.MaxInt64 / 4}, []int64{math.MaxInt64 / 8, math.MaxInt64 / 8}},
	} {
		var whole int64
		for _, amount := range amounts.to {
			whole += amount
		}
		from, to, tall := planned(ends(amounts.from...), ends(amounts.to...), whole)
		lines := flowLines(len(from), len(to))
		if tall <= 0 || tall > flowTallest {
			t.Errorf("%s: the bar is %f high", name, tall)
		}
		for _, side := range [][]ribbon{from, to} {
			at, bar := -1.0, flowMiddle-tall/2
			for i, r := range side {
				if r.side-r.thick/2 < -1e-9 || r.side+r.thick/2 > 1+1e-9 {
					t.Errorf("%s: end %d leaves the drawing: %+v", name, i, r)
				}
				if i > 0 && r.side-at < 1/lines-1e-9 {
					t.Errorf("%s: the names %d and %d are only %f apart", name, i-1, i, r.side-at)
				}
				if math.Abs(r.bar-r.thick/2-bar) > 1e-9 {
					t.Errorf("%s: ribbon %d begins at %f, want %f", name, i, r.bar-r.thick/2, bar)
				}
				at, bar = r.side, bar+r.thick
			}
			if whole > 0 && len(side) > 0 && math.Abs(bar-flowMiddle-tall/2) > 1e-6 {
				t.Errorf("%s: the ribbons end at %f of a bar that ends at %f", name, bar, flowMiddle+tall/2)
			}
		}
	}
}

func TestFlowPathIsClosedAndMirrored(t *testing.T) {
	at := []float64{0.25, 0.5, 0.1}
	if got, want := flowPath(at, false), "M0 200.0C500 200.0 500 450.0 1000 450.0L1000 550.0C500 550.0 500 300.0 0 300.0Z"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, want := flowPath(at, true), "M1000 200.0C500 200.0 500 450.0 0 450.0L0 550.0C500 550.0 500 300.0 1000 300.0Z"; got != want {
		t.Errorf("mirrored: got  %s\nwant %s", got, want)
	}
}

// R6-L4: narrow flow bar lists offset their row hover padding with negative inline margin so bar rows
// align flush with the totals above them.
func TestFlowSidePullsHoverPaddingOutWhenNarrow(t *testing.T) {
	var all string
	for _, entry := range flowSide.Sheet().StyleEntries() {
		all += strings.ReplaceAll(entry.CSS, " ", "")
	}
	if !strings.Contains(all, "margin:0calc(-1*var(--fw-space-xs))") {
		t.Errorf("flowSide narrow rule missing negative inline margin in:\n%s", all)
	}
	if !strings.Contains(all, "@container(min-width:46rem)") || !strings.Contains(all, "margin:0") {
		t.Errorf("flowSide wide rule missing margin reset in:\n%s", all)
	}
}
