// SPDX-License-Identifier: MIT

package billsched

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func boInt(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("atoi(%q): %v", s, err)
	}
	return n
}

func boInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

// TestOptimizeAndSuggestMatchTheProvedModel compares billsched.OptimizeChecked and Suggest against
// formal/lean/CashFlux/BillOptimize.lean via formal/lean/vectors/bill-optimize.tsv.
func TestOptimizeAndSuggestMatchTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "bill-optimize.tsv")
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	checked := 0
	for i, line := range rows {
		f := strings.Split(line, "\t")
		if f[0] != "0" {
			continue
		}
		checked++
		if len(f) != 12 {
			t.Fatalf("row %d: got %d cols, want 12", i+1, len(f))
		}
		start := boInt64(t, f[1])
		inc := boInt64(t, f[2])
		horizon := boInt(t, f[3])
		minKeep := boInt64(t, f[4])
		var paydays []time.Time
		if f[5] != "" {
			for _, p := range strings.Split(f[5], ",") {
				paydays = append(paydays, from.AddDate(0, 0, boInt(t, p)))
			}
		}
		var items []Item
		var totalBills int64
		if f[6] != "" {
			for _, spec := range strings.Split(f[6], ",") {
				p := strings.Split(spec, ":")
				id := "b" + p[0]
				amt := boInt64(t, p[1])
				due := from.AddDate(0, 0, boInt(t, p[2]))
				mov := p[3] == "1"
				items = append(items, Item{ID: id, Name: id, Amount: amt, Due: due, Movable: mov})
				totalBills += amt
			}
		}
		wantRawLow := boInt64(t, f[7])
		wantSmartLow := boInt64(t, f[8])
		wantFloor := boInt64(t, f[9])
		wantAssignParts := strings.Split(f[10], ",")

		res, err := OptimizeChecked(start, items, paydays, inc, from, horizon, minKeep)
		if err != nil {
			t.Fatalf("row %d: OptimizeChecked error: %v", i+1, err)
		}
		if res.Raw.Low != wantRawLow {
			t.Fatalf("row %d: Raw.Low=%d, want %d", i+1, res.Raw.Low, wantRawLow)
		}
		if res.Smart.Low != wantSmartLow {
			t.Fatalf("row %d: Smart.Low=%d, want %d", i+1, res.Smart.Low, wantSmartLow)
		}
		if res.Smart.Low < wantFloor {
			t.Fatalf("row %d: Smart.Low=%d dipped below floor=%d", i+1, res.Smart.Low, wantFloor)
		}
		// Conservation: raw and smart period loads must both sum to totalBills.
		var rawSum, smartSum int64
		for _, l := range res.Raw.Loads {
			rawSum += l.Total
		}
		for _, l := range res.Smart.Loads {
			smartSum += l.Total
		}
		if rawSum != totalBills || smartSum != totalBills {
			t.Fatalf("row %d: load conservation failed raw=%d smart=%d total=%d", i+1, rawSum, smartSum, totalBills)
		}
		// Exact assigned pay dates match proved model.
		for j, it := range items {
			wantDay := from.AddDate(0, 0, boInt(t, wantAssignParts[j]))
			if got := res.PayOnByID[it.ID]; !got.Equal(wantDay) {
				t.Fatalf("row %d item %s: PayOn=%s, want %s", i+1, it.ID, got.Format(time.DateOnly), wantDay.Format(time.DateOnly))
			}
		}
		// Suggestions match proved model (set of id -> (newDay, gain)).
		wantSugs := map[string][2]int64{}
		if f[11] != "" {
			for _, spec := range strings.Split(f[11], ",") {
				p := strings.Split(spec, ":")
				wantSugs["b"+p[0]] = [2]int64{boInt64(t, p[1]), boInt64(t, p[2])}
			}
		}
		if len(res.Suggestions) != len(wantSugs) {
			t.Fatalf("row %d: len(Suggestions)=%d, want %d", i+1, len(res.Suggestions), len(wantSugs))
		}
		for _, sg := range res.Suggestions {
			w, ok := wantSugs[sg.Item.ID]
			if !ok {
				t.Fatalf("row %d: unexpected suggestion for %s", i+1, sg.Item.ID)
			}
			wantDate := from.AddDate(0, 0, int(w[0]))
			if !sg.NewDue.Equal(wantDate) || sg.LowGainMinor != w[1] {
				t.Fatalf("row %d suggestion %s: got (%s, %d), want (%s, %d)",
					i+1, sg.Item.ID, sg.NewDue.Format(time.DateOnly), sg.LowGainMinor, wantDate.Format(time.DateOnly), w[1])
			}
		}
	}
	if checked < 30 {
		t.Fatalf("only checked %d optimize rows", checked)
	}
}
