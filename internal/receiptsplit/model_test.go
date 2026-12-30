// SPDX-License-Identifier: MIT

package receiptsplit

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func classifyNote(note string) int {
	switch {
	case note == "":
		return 0
	case strings.Contains(note, "more than this transaction"):
		return 1
	case strings.Contains(note, "less than this transaction"):
		return 2
	default:
		return 3
	}
}

func TestProposeMatchesTheProvedModel(t *testing.T) {
	checked := 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-splits.tsv") {
		f := strings.Split(line, "\t")
		if f[0] != "rc" {
			continue
		}
		lineNo := idx + 1
		if len(f) != 10 {
			t.Fatalf("line %d: rc row has %d fields, want 10", lineNo, len(f))
		}
		checked++
		tgtCur, tgtCat := f[1], f[2]
		tgtAmt, _ := strconv.ParseInt(f[3], 10, 64)
		wantOK := f[5] == "1"
		wantRem, _ := strconv.ParseInt(f[7], 10, 64)
		wantMatched, _ := strconv.Atoi(f[8])
		wantNote, _ := strconv.Atoi(f[9])

		var items []LineItem
		if f[4] != "" {
			for _, raw := range strings.Split(f[4], ";") {
				p := strings.Split(raw, ":")
				amt, _ := strconv.ParseInt(p[2], 10, 64)
				items = append(items, LineItem{Name: p[0], CategoryID: p[0], Amount: money.New(amt, p[1])})
			}
		}
		got, ok := Propose(items, Target{Amount: money.New(tgtAmt, tgtCur), CategoryID: tgtCat}, nil)
		if ok != wantOK {
			t.Fatalf("line %d: Propose ok = %v, want %v (got=%+v)", lineNo, ok, wantOK, got)
		}
		if !ok {
			continue
		}
		var gotSplits []string
		var sum int64
		for _, s := range got.Splits {
			if s.Amount.Currency != tgtCur {
				t.Fatalf("line %d: split currency %q != %q", lineNo, s.Amount.Currency, tgtCur)
			}
			gotSplits = append(gotSplits, s.CategoryID+":"+strconv.FormatInt(s.Amount.Amount, 10))
			sum += s.Amount.Amount
		}
		if sum != tgtAmt {
			t.Fatalf("line %d: sum(Splits) = %d != target %d", lineNo, sum, tgtAmt)
		}
		if strings.Join(gotSplits, ";") != f[6] || got.Remainder != wantRem ||
			got.Matched != wantMatched || classifyNote(got.Note) != wantNote {
			t.Fatalf("line %d: Propose = (splits=%q rem=%d matched=%d note=%d), want (%q %d %d %d)",
				lineNo, strings.Join(gotSplits, ";"), got.Remainder, got.Matched, classifyNote(got.Note),
				f[6], wantRem, wantMatched, wantNote)
		}
		if got.Remainder != 0 && got.Note == "" {
			t.Fatalf("line %d: non-zero remainder %d had empty Note", lineNo, got.Remainder)
		}
	}
	if checked < 90 {
		t.Fatalf("too few receiptsplit vectors checked: %d", checked)
	}
}
