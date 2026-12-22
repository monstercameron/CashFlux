// SPDX-License-Identifier: MIT

package categoryids

import (
	"reflect"
	"strings"
	"testing"
)

func resolve(idOrName string) string {
	if idOrName == "Food" {
		return "food"
	}
	return idOrName
}

func TestMove(t *testing.T) {
	for _, tt := range []struct{ name, raw, want, gone string }{
		{"one id", `{"CategoryID":"food","n":12345678901234567890}`, `{"CategoryID":"eat","n":12345678901234567890}`, `{"CategoryID":"","n":12345678901234567890}`},
		{"a list", `{"budgetIncomeCategoryIds":["a","food"]}`, `{"budgetIncomeCategoryIds":["a","eat"]}`, `{"budgetIncomeCategoryIds":["a"]}`},
		{"a list with both", `{"categories":["eat","a","food"]}`, `{"categories":["eat","a"]}`, `{"categories":["eat","a"]}`},
		{"joined", `{"categories":"a,food,eat"}`, `{"categories":"a,eat"}`, `{"categories":"a,eat"}`},
		{"lines", `[{"splits":[{"categoryId":"food"},{"categoryId":"food"}]}]`, `[{"splits":[{"categoryId":"eat"},{"categoryId":"eat"}]}]`, `[{"splits":[{"categoryId":""},{"categoryId":""}]}]`},
		{"records under the name", `{"categories":[{"category":"food"},"food"]}`, `{"categories":[{"category":"eat"},"food"]}`, `{"categories":[{"category":""},"food"]}`},
		{"a chart by id", `{"filter":"cat:food"}`, `{"filter":"cat:eat"}`, `{"filter":""}`},
		{"a chart by name", `{"Filter":" cat:Food"}`, `{"Filter":"cat:eat"}`, `{"Filter":""}`},
		{"JSON in a text", `{"v1":"{\"name\":\"<b>\",\"view\":{\"category\":\"food\"}}"}`, `{"v1":"{\"name\":\"<b>\",\"view\":{\"category\":\"eat\"}}"}`, `{"v1":"{\"name\":\"<b>\",\"view\":{\"category\":\"\"}}"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for to, want := range map[string]string{"eat": tt.want, "": tt.gone} {
				got, err := Move([]byte(tt.raw), "food", to, resolve)
				if err != nil || string(got) != want {
					t.Errorf("to %q: %s, %v\nwant %s", to, got, err, want)
				}
				left, err := In(got, resolve)
				if err != nil || reflect.DeepEqual(left, []string{"food"}) || strings.Contains(strings.Join(left, ","), "food") {
					t.Errorf("to %q: %v is left, %v", to, left, err)
				}
			}
		})
	}
}

// What does not name the category stays as it was, to the byte.
func TestMoveLeavesTheRestAlone(t *testing.T) {
	for _, raw := range []string{
		"", " ", `{"b": 1, "a":"food"}`, `{"payee":"food","filter":"tag:food"}`, `{"filter":"cat:other"}`, `"food"`, `["food"]`,
		`{"text":"[food"}`, `{"text":"{\"payee\":\"food\"}"}`, `{"categories":["a","a"],"category":"a,a"}`, `{"category":7,"isCategory":true}`,
	} {
		got, err := Move([]byte(raw), "food", "eat", resolve)
		if err != nil || string(got) != raw {
			t.Errorf("%q became %q, %v", raw, got, err)
		}
	}
	if _, err := Move([]byte("{"), "food", "eat", resolve); err == nil {
		t.Error("damaged JSON was accepted")
	}
	if _, err := In([]byte("{"), resolve); err == nil {
		t.Error("damaged JSON was accepted")
	}
}

func TestIn(t *testing.T) {
	got, err := In([]byte(`{"categoryId":"b","categories":"c,a","x":[{"filter":"cat:Food"}],"none":{"category":""}}`), resolve)
	if want := []string{"a", "b", "c", "food"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
}
