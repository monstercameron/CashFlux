// SPDX-License-Identifier: MIT

package smartengine

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/smart"
)

func TestRunAnomaliesMatchesFilteredFreeFindings(t *testing.T) {
	populated := goldenInput()
	for _, month := range []time.Month{time.March, time.April, time.May} {
		populated.Transactions = append(populated.Transactions,
			desc("subscription-"+month.String(), "chk", time.Date(2026, month, 5, 0, 0, 0, 0, time.UTC), -1599, "Streaming"))
	}
	day := time.Date(2026, time.June, 10, 0, 0, 0, 0, time.UTC)
	populated.Transactions = append(populated.Transactions,
		desc("duplicate-a", "chk", day, -1000000, "Purchase"),
		desc("duplicate-b", "chk", day, -1000000, "Purchase"))

	for _, tc := range []struct {
		name string
		in   Input
	}{
		{name: "empty", in: baseInput()},
		{name: "populated", in: populated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want []smart.Insight
			for _, finding := range Run(tc.in, smart.EnableFreeOnly(smart.Settings{})) {
				switch finding.Feature {
				case "SMART-A1", "SMART-T2", "SMART-T6", "SMART-T7":
					want = append(want, finding)
				}
			}
			got := RunAnomalies(tc.in)
			if len(got) == 0 && len(want) == 0 {
				if tc.name == "populated" {
					t.Fatal("populated fixture produced no anomaly findings")
				}
				return
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("anomaly findings differ from filtered full pass\ngot:  %+v\nwant: %+v", got, want)
			}
			if tc.name == "populated" {
				for _, code := range []string{"SMART-A1", "SMART-T2", "SMART-T7"} {
					if _, ok := findInsight(got, code); !ok {
						t.Errorf("fixture did not exercise %s", code)
					}
				}
			}
		})
	}
}
