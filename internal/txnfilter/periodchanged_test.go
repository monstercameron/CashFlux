// SPDX-License-Identifier: MIT

package txnfilter

import "testing"

func TestPeriodChanged(t *testing.T) {
	july := Criteria{From: "2026-07-01", To: "2026-07-31", PeriodPreset: PeriodThisMonth}
	tests := []struct {
		name   string
		change func(*Criteria)
		want   bool
	}{
		{"nothing", func(*Criteria) {}, false},
		{"search text", func(c *Criteria) { c.Text = "rent" }, false},
		{"sort and page", func(c *Criteria) { c.Sort, c.Dir, c.Page = "amount", Asc, 3 }, false},
		{"start date", func(c *Criteria) { c.From = "2026-07-02" }, true},
		{"end date", func(c *Criteria) { c.To = "2026-07-30" }, true},
		{"same dates, another preset", func(c *Criteria) { c.PeriodPreset = PeriodCustom }, true},
		{"cleared", func(c *Criteria) { c.From, c.To, c.PeriodPreset = "", "", PeriodAllDates }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := july
			tt.change(&next)
			if got := PeriodChanged(july, next); got != tt.want {
				t.Errorf("PeriodChanged(%+v, %+v) = %v, want %v", july, next, got, tt.want)
			}
		})
	}
}
