// SPDX-License-Identifier: MIT

package extract

import "testing"

// FuzzParseRows reads any answer of the service. It never ends the app, and a row that comes out says
// what was bought or how much it was.
func FuzzParseRows(f *testing.F) {
	for _, seed := range []string{`[{"date":"2026-01-02","description":"Tea","amount":-3.5}]`, `{"transactions":[{"amount":1e999}]}`, "```json\n[]\n```", `{"rows":{"a":1}}`, `[null,{"amount":{"a":[1]}},{"pending":"no"}]`, `[[[[`, `{`, "", "\x00"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, reply string) {
		rows, err := ParseRows(reply)
		if err != nil && len(rows) > 0 {
			t.Errorf("%q: rows with the error %v", reply, err)
		}
		for _, row := range rows {
			if row.Description == "" && row.Amount == "" {
				t.Errorf("%q: a row that says nothing", reply)
			}
		}
	})
}
