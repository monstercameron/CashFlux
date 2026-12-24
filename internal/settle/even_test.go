// SPDX-License-Identifier: MIT

package settle

import (
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBalances(t *testing.T) {
	got, err := Balances([]Paid{
		{By: "ana", Parts: []Part{{"ana", 34}, {"ben", 33}, {"cleo", 33}}},
		{By: "ben", Parts: []Part{{"ana", 10}}},
		{By: "cleo", Parts: []Part{{"ana", 33}}, Payment: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Balance{
		{Person: "ana", Paid: 100, Part: 44, Got: 33, Net: 23},
		{Person: "ben", Paid: 10, Part: 33, Net: -23},
		{Person: "cleo", Part: 33, Gave: 33},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestBalancesThatDoNotFit(t *testing.T) {
	half := int64(math.MaxInt64/2 + 1)
	for name, all := range map[string][]Paid{
		"one sum":    {{By: "a", Parts: []Part{{"b", half}, {"c", half}}}},
		"laid out":   {{By: "a", Parts: []Part{{"b", half}}}, {By: "a", Parts: []Part{{"c", half}}, Payment: true}},
		"borne":      {{By: "b", Parts: []Part{{"a", half}}}, {By: "c", Parts: []Part{{"a", half}}, Payment: true}},
		"below zero": {{By: "a", Parts: []Part{{"b", -1}}}},
	} {
		_, err := Balances(all)
		if err == nil || name != "below zero" && !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The numbers come from formal/lean/generate/Settle.lean.
func TestEvenMatchesTheProof(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/settle.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		nets, want, _ := strings.Cut(strings.TrimSuffix(row, "\r"), "\t")
		var balances []Balance
		for person, field := range strings.Split(nets, ",") {
			if field == "" {
				continue
			}
			net, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			balances = append(balances, Balance{Person: strconv.Itoa(person), Net: net})
		}
		var got []string
		for _, owed := range Even(balances) {
			got = append(got, fmt.Sprintf("%s>%s:%d", owed.From, owed.To, owed.Amount))
		}
		if strings.Join(got, ",") != want {
			t.Errorf("row %d: got %v, want %s", i+1, got, want)
		}
	}
}
