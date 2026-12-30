// SPDX-License-Identifier: MIT

package settle

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func TestBalancesAndRoundTripMatchTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-settle.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "bal" {
			continue
		}
		lineNo := idx + 1
		if len(f) != 5 {
			t.Fatalf("line %d: bal row has %d fields, want 5", lineNo, len(f))
		}
		checked++
		var all []Paid
		if f[2] != "" {
			for _, raw := range strings.Split(f[2], ";") {
				p := strings.Split(raw, ":")
				var parts []Part
				for _, pt := range strings.Split(p[2], ",") {
					kv := strings.Split(pt, "=")
					amt, _ := strconv.ParseInt(kv[1], 10, 64)
					parts = append(parts, Part{Person: "p" + kv[0], Amount: amt})
				}
				all = append(all, Paid{By: "p" + p[1], Parts: parts, Payment: p[0] == "1"})
			}
		}
		bals, err := Balances(all)
		if err != nil {
			t.Fatalf("line %d: Balances err = %v", lineNo, err)
		}
		var gotBals []string
		var netSum int64
		for _, b := range bals {
			pid := strings.TrimPrefix(b.Person, "p")
			gotBals = append(gotBals, fmt.Sprintf("%s:%d:%d:%d:%d:%d", pid, b.Paid, b.Part, b.Gave, b.Got, b.Net))
			netSum += b.Net
		}
		if netSum != 0 {
			t.Fatalf("line %d: sum(Net) = %d != 0", lineNo, netSum)
		}
		if strings.Join(gotBals, ";") != f[3] {
			t.Fatalf("line %d: Balances = %q, want %q", lineNo, strings.Join(gotBals, ";"), f[3])
		}
		owed := Even(bals)
		var gotPays []string
		settled := append([]Paid(nil), all...)
		for _, o := range owed {
			from := strings.TrimPrefix(o.From, "p")
			to := strings.TrimPrefix(o.To, "p")
			gotPays = append(gotPays, fmt.Sprintf("%s>%s:%d", from, to, o.Amount))
			settled = append(settled, Paid{By: o.From, Parts: []Part{{Person: o.To, Amount: o.Amount}}, Payment: true})
		}
		if strings.Join(gotPays, ",") != f[4] {
			t.Fatalf("line %d: Even = %q, want %q", lineNo, strings.Join(gotPays, ","), f[4])
		}
		after, err := Balances(settled)
		if err != nil {
			t.Fatalf("line %d: post-settle Balances err = %v", lineNo, err)
		}
		for _, b := range after {
			if b.Net != 0 {
				t.Fatalf("line %d: after settling %s still has Net=%d", lineNo, b.Person, b.Net)
			}
		}
	}
	if checked < 80 {
		t.Fatalf("too few settle vectors checked: %d", checked)
	}
}
