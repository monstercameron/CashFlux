// SPDX-License-Identifier: MIT

package importai

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/extract"
)

func TestDecodeDocument(t *testing.T) {
	const row = `{"day":"2026-06-14","text":"SHOP","amount":"-3.20","category":"Made up","currency":"usd"}`
	account := func(name, number, rows string) string {
		return `{"name":"` + name + `","number":"` + number + `","currency":"usd","from":"2026-06-01","to":"2026-06-30","balance_at_start":"10.00","balance_at_end":"6.80","rows":[` + rows + `]}`
	}
	reply := func(kind, total, rows, accounts string) string {
		return `{"kind":"` + kind + `","shop":"","day":"","total":"` + total + `","currency":"","rows":[` + rows + `],"accounts":[` + accounts + `]}`
	}
	read := []extract.Row{{Date: "2026-06-14", Description: "SHOP", Amount: "-3.20", Currency: "USD"}}
	checking := Account{Name: "Checking", Number: "6789", Currency: "USD", From: "2026-06-01", To: "2026-06-30", Start: "10.00", End: "6.80", Rows: read}
	savings := checking
	savings.Name, savings.Number = "Savings", ""
	for name, tc := range map[string]struct {
		raw  string
		want Document
		bad  bool
	}{
		"receipt": {
			raw: `{"kind":"receipt","shop":"Corner\u202e Market","day":"2026-06-14","total":"4.10","currency":"usd","accounts":[],
				"rows":[{"day":"","text":"Bread","amount":"3.20","category":"food","currency":""},{"day":"","text":"","amount":"","category":"","currency":""}]}`,
			want: Document{Receipt: true, Shop: "Corner Market", Day: "2026-06-14", Total: "4.10", Currency: "USD",
				Rows: []extract.Row{{Description: "Bread", Amount: "3.20", Category: "Food"}}},
		},
		// Only the end of a number is kept, whatever the service gives.
		"two accounts, and one without a row": {
			raw:  reply("statement", "", "", account("Checking", "000 12345-6789", row)+","+account("Card", "1111", "")+","+account("Savings", "", row)),
			want: Document{Accounts: []Account{checking, savings}},
		},
		"a receipt's total":         {raw: reply("receipt", "5.00", "", ""), want: Document{Receipt: true, Total: "5.00"}},
		"no lines":                  {raw: reply("statement", "", "", account("Checking", "", "")), bad: true},
		"no accounts":               {raw: reply("statement", "", "", ""), bad: true},
		"an empty receipt":          {raw: reply("receipt", "", "", ""), bad: true},
		"rows of no account":        {raw: reply("statement", "", row, account("Checking", "", row)), bad: true},
		"a receipt with an account": {raw: reply("receipt", "5.00", "", account("Checking", "", row)), bad: true},
		"another kind":              {raw: reply("letter", "", row, ""), bad: true},
		"something else":            {raw: `{"answer":"no"}`, bad: true},
		"two answers":               {raw: reply("receipt", "5.00", "", "") + " {}", bad: true},
		"half an answer":            {raw: strings.TrimSuffix(reply("receipt", "5.00", "", ""), "]}"), bad: true},
		"text and no JSON":          {raw: "I cannot read this.", bad: true},
	} {
		got, err := DecodeDocument(tc.raw, []string{"Food"})
		if (err != nil) != tc.bad || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}

// A service that holds to the schema leaves out no property, and adds none. OpenAI takes no other schema for
// that, and at most 1000 names to choose from in all of it.
func TestDocumentSchemaIsStrict(t *testing.T) {
	names := make([]string, 200)
	for i := range names {
		names[i] = "Category " + strconv.Itoa(i)
	}
	var schema any
	if err := json.Unmarshal(DocumentSchema(names), &schema); err != nil {
		t.Fatal(err)
	}
	objects, choices := 0, 0
	var walk func(any)
	walk = func(at any) {
		node, _ := at.(map[string]any)
		if node["type"] == "object" {
			objects++
			properties, _ := node["properties"].(map[string]any)
			required, _ := node["required"].([]any)
			if node["additionalProperties"] != false || len(required) != len(properties) {
				t.Errorf("an object is open: %v", required)
			}
			for _, name := range required {
				if _, ok := properties[name.(string)]; !ok {
					t.Errorf("%v is required and not there", name)
				}
				walk(properties[name.(string)])
			}
		}
		if node["type"] == "array" {
			walk(node["items"])
		}
		some, _ := node["enum"].([]any)
		choices += len(some)
	}
	walk(schema)
	if objects != 4 || choices > 1000 {
		t.Errorf("%d objects, %d names to choose from", objects, choices)
	}
}

func TestDocumentSchemaNamesTheCategories(t *testing.T) {
	for _, names := range [][]string{nil, {"Food", " Food ", "Rent"}} {
		var schema struct {
			Properties struct {
				Rows struct {
					Items struct {
						Properties struct{ Category struct{ Enum []string } }
					}
				}
			}
			Required []string
		}
		if err := json.Unmarshal(DocumentSchema(names), &schema); err != nil || len(schema.Required) != 7 {
			t.Fatalf("got %+v, %v", schema, err)
		}
		want := []string{"", "Food", "Rent"}
		if got := schema.Properties.Rows.Items.Properties.Category.Enum; names != nil && !reflect.DeepEqual(got, want) {
			t.Errorf("got %v", got)
		}
	}
}
