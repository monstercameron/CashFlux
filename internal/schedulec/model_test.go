// SPDX-License-Identifier: MIT

package schedulec

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func parseI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt(%q): %v", s, err)
	}
	return v
}

func lineKeyForIndex(idx int) string {
	if idx == 0 {
		return ""
	}
	if idx < 1 || idx > len(lines) {
		return "99z"
	}
	return lines[idx-1].Key
}

func TestScheduleCMatchesTheProvedModel(t *testing.T) {
	lineOfCount := 0
	for idx, line := range leanvectors.Lines(t, "schedule-c.tsv") {
		fields := strings.Split(line, "\t")
		if fields[0] != "lineof" {
			continue
		}
		if len(fields) != 5 {
			t.Fatalf("line %d: lineof has %d fields, want 5", idx+1, len(fields))
		}
		lineOfCount++
		year := int(parseI64(t, fields[1]))
		keyIdx := int(parseI64(t, fields[2]))
		wantFormLen := int(parseI64(t, fields[3]))
		wantSlot := int(parseI64(t, fields[4]))

		form := Form(year)
		if len(form) != wantFormLen {
			t.Fatalf("line %d: len(Form(%d)) = %d, want %d", idx+1, year, len(form), wantFormLen)
		}
		got, ok := LineOf(lineKeyForIndex(keyIdx), year)
		if wantSlot == 0 {
			if ok {
				t.Fatalf("line %d: LineOf(%d, %d) = (%+v, true), want false", idx+1, keyIdx, year, got)
			}
			continue
		}
		if !ok {
			t.Fatalf("line %d: LineOf(%d, %d) = false, want slot %d", idx+1, keyIdx, year, wantSlot)
		}
		wantCode := code(lines[wantSlot-1].Key, year)
		if got.Code != wantCode {
			t.Fatalf("line %d: LineOf(%d, %d).Code = %q, want %q", idx+1, keyIdx, year, got.Code, wantCode)
		}
	}
	if lineOfCount < 100 {
		t.Fatalf("too few lineof vectors exercised: %d", lineOfCount)
	}
}
