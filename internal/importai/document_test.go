// SPDX-License-Identifier: MIT

package importai

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/extract"
)

func TestDecodeDocument(t *testing.T) {
	empty := `"shop":"","day":"","total":"","currency":"","balance_at_start":"","balance_at_end":""`
	for name, tc := range map[string]struct {
		raw  string
		want Document
		bad  bool
	}{
		"receipt": {
			raw: `{"kind":"receipt","shop":"Corner\u202e Market","day":"2026-06-14","total":"4.10","currency":"usd","balance_at_start":"","balance_at_end":"",
				"rows":[{"day":"","text":"Bread","amount":"3.20","category":"food","currency":""},{"day":"","text":"","amount":"","category":"","currency":""}]}`,
			want: Document{Receipt: true, Shop: "Corner Market", Day: "2026-06-14", Total: "4.10", Currency: "USD",
				Rows: []extract.Row{{Description: "Bread", Amount: "3.20", Category: "Food"}}},
		},
		"statement": {
			raw: `{"kind":"statement","shop":"","day":"","total":"","currency":"","balance_at_start":"10.00","balance_at_end":"6.80",
				"rows":[{"day":"2026-06-14","text":"SHOP","amount":"-3.20","category":"Made up","currency":"USD"}]}`,
			want: Document{Start: "10.00", End: "6.80", Rows: []extract.Row{{Date: "2026-06-14", Description: "SHOP", Amount: "-3.20", Currency: "USD"}}},
		},
		"no lines":          {raw: `{"kind":"statement",` + empty + `,"rows":[]}`, bad: true},
		"something else":    {raw: `{"answer":"no"}`, bad: true},
		"two answers":       {raw: `{"kind":"statement",` + empty + `,"rows":[]} {}`, bad: true},
		"text and no JSON":  {raw: "I cannot read this.", bad: true},
		"a receipt's total": {raw: `{"kind":"receipt",` + strings.Replace(empty, `"total":""`, `"total":"5.00"`, 1) + `,"rows":[]}`, want: Document{Receipt: true, Total: "5.00"}},
	} {
		got, err := DecodeDocument(tc.raw, []string{"Food"})
		if (err != nil) != tc.bad || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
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
		if err := json.Unmarshal(DocumentSchema(names), &schema); err != nil || len(schema.Required) != 8 {
			t.Fatalf("got %+v, %v", schema, err)
		}
		want := []string{"", "Food", "Rent"}
		if got := schema.Properties.Rows.Items.Properties.Category.Enum; names != nil && !reflect.DeepEqual(got, want) {
			t.Errorf("got %v", got)
		}
	}
}
