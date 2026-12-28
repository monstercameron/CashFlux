// SPDX-License-Identifier: MIT

package holdings

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// FuzzReadIndex reads any text as a table of days and values. Its days are in order and each is there
// once, and every value is a number above zero.
func FuzzReadIndex(f *testing.F) {
	for _, seed := range []string{"Date,Close\n2026-01-02,4700.5", "2026-01-02 1\n2026-01-02 2", "01/02/2026;1,5\n13/02/2026;1.500,25", "date\tnav\n0000-00-00\t1e999", "2026-01-02 " + "9999999999999999999999999999999999999999", "\"", "a", ",,,", "\x00\xff"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		read, err := ReadIndex("x", text)
		if err != nil {
			return
		}
		for i, point := range read.Index.Points {
			if value := float64(point.Value); !(value > 0) || math.IsInf(value, 0) {
				t.Errorf("%q: the value %v", text, point.Value)
			}
			if i > 0 && !read.Index.Points[i-1].Day.Before(point.Day) {
				t.Errorf("%q: %s comes twice or out of order", text, point.Day)
			}
			if dateutil.Mistyped(point.Day) {
				t.Errorf("%q: the day %s", text, point.Day)
			}
		}
	})
}
