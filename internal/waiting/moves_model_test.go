// SPDX-License-Identifier: MIT

package waiting_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// TestMovesMatchTheProvedModel compares what a transfer into another currency settles with every kind-5 line that
// CashFlux.Coming.movedEntries wrote.
func TestMovesMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "coming.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	number := func(s string) int64 {
		t.Helper()
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	account := func(id string) (domain.Account, bool) {
		i := slices.IndexFunc(abroadAccounts, func(a domain.Account) bool { return a.ID == id })
		return abroadAccounts[max(i, 0)], i >= 0
	}
	checked := 0
	for line := range strings.Lines(string(raw)) {
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if f[0] != "5" {
			continue
		}
		var decided []domain.Earmark
		for i, one := range strings.Split(f[1], ";") {
			part := strings.Split(one, ":")
			from := "more"
			if part[1] == "1" {
				from = "euros"
			}
			e := abroad(strconv.Itoa(i), from, number(part[0]), 1+i)
			arrives := usd(number(part[2]))
			e.Arrives = &arrives
			decided = append(decided, e)
		}
		var want []string
		if f[4] != "" {
			want = strings.Split(f[4], ",")
		}
		sides := moved("t", "euros", number(f[2]), number(f[3]), 20, 20)
		got, err := waiting.Made(decided, []waiting.Move{{In: sides[1], Out: &sides[0]}}, account, rates)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v are done, want %v", strings.TrimSpace(line), got, want)
		}
		checked++
	}
	if checked < 100 {
		t.Errorf("checked only %d lines", checked)
	}
}
