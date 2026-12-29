// SPDX-License-Identifier: MIT

package domain

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func stdDecodeTxn(data []byte) (Transaction, error) {
	var d transactionJSON
	if err := json.Unmarshal(data, &d); err != nil {
		return Transaction{}, err
	}
	out := Transaction(d)
	out.NormalizeOwners()
	return out, nil
}

func assertDecodeParity(t *testing.T, label string, raw []byte) {
	t.Helper()
	want, wantErr := stdDecodeTxn(raw)
	var got Transaction
	gotErr := DecodeTransaction(raw, &got)
	if (gotErr != nil) != (wantErr != nil) {
		t.Fatalf("%s: err mismatch: got=%v want=%v raw=%s", label, gotErr, wantErr, raw)
	}
	if wantErr != nil {
		if gotErr.Error() != wantErr.Error() {
			t.Fatalf("%s: err text mismatch: got=%q want=%q", label, gotErr.Error(), wantErr.Error())
		}
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: value mismatch:\n got=%+v\nwant=%+v\n raw=%s", label, got, want, raw)
	}
}

func TestDecodeTransactionRandomAndEdgeCases(t *testing.T) {
	edges := []string{
		`{}`,
		`{"id":"x","unknownField":123,"accountId":"a1","amount":{"Amount":-10,"Currency":"USD"}}`,
		`{"ID":"upper","AccountID":"a2","Amount":{"Amount":500,"Currency":"EUR"}}`,
		`{"id":"esc","desc":"caf\u00e9 \"quote\" \\slash","amount":{"Amount":-5,"Currency":"USD"}}`,
		`{"id":"utf8","payee":"Zürich Ramen","amount":{"Amount":-1200,"Currency":"CHF"}}`,
		`{"id":"frac","date":"2026-06-15T12:34:56.789Z","amount":{"Amount":100,"Currency":"USD"}}`,
		`{"id":"tz","date":"2026-06-15T12:34:56+02:00","amount":{"Amount":100,"Currency":"USD"}}`,
		`{"id":"leg","memberId":"alice","memberIds":null,"amount":{"Amount":-1,"Currency":"USD"}}`,
		`{"id":"dup","desc":"first","desc":"second","memberIds":["bob","alice","alice"],"tags":[],"splits":[]}`,
		`{"id":"nulls","payee":null,"cleared":null,"tags":null,"splits":null,"date":null,"amount":null}`,
		`{"id":"split","splits":[{"categoryId":"c1","amount":{"Amount":-50,"Currency":"USD"},"memberId":"a"},{"categoryId":"c2","amount":{"Amount":-50,"Currency":"USD"}}]}`,
		`{"id":"badnum","amount":{"Amount":1e3,"Currency":"USD"}}`,
		`{"id":"badnum2","amount":{"Amount":01,"Currency":"USD"}}`,
		`{"id":"baddate","date":"2026-02-30T00:00:00Z"}`,
		`{"id":"trail","desc":"ok"} trailing`,
		`{"id":"unclosed"`,
		`{"id":"badtype","cleared":"yes"}`,
		`{"id":"badjson",}`,
		`not json at all`,
		``,
		`[]`,
		`null`,
		`{"id":"custom","custom":{"k":"v"},"attachments":[{"artifactId":"art1","name":"r.png"}],"debtMark":{"kind":"converted"}}`,
		`{"id":"max","amount":{"Amount":9223372036854775807,"Currency":"USD"}}`,
		`{"id":"min","amount":{"Amount":-9223372036854775808,"Currency":"USD"}}`,
		`{"id":"ovf","amount":{"Amount":9223372036854775808,"Currency":"USD"}}`,
	}
	for i, s := range edges {
		assertDecodeParity(t, fmt.Sprintf("edge-%d", i), []byte(s))
	}

	// Ensure dst is not partially mutated when damaged JSON fails.
	sentinel := Transaction{ID: "keep", Desc: "original"}
	got := sentinel
	if err := DecodeTransaction([]byte(`{"id":"broken","desc":"changed",`), &got); err == nil {
		t.Fatal("expected error for broken JSON")
	}
	if !reflect.DeepEqual(got, sentinel) {
		t.Fatalf("dst mutated on error: got=%+v want=%+v", got, sentinel)
	}

	// Random valid transactions matching real-world shapes.
	rng := rand.New(rand.NewPCG(485, 917))
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 500 {
		tx := Transaction{
			ID:                 fmt.Sprintf("rnd-%04d", i),
			AccountID:          fmt.Sprintf("acct-%d", rng.IntN(5)),
			Date:               base.AddDate(0, 0, rng.IntN(3650)),
			Payee:              fmt.Sprintf("Shop %d", rng.IntN(20)),
			Desc:               fmt.Sprintf("Line %d", i),
			CategoryID:         fmt.Sprintf("cat-%d", rng.IntN(12)),
			Amount:             money.New(rng.Int64N(200000)-100000, []string{"USD", "EUR", "JPY"}[rng.IntN(3)]),
			Cleared:            rng.IntN(2) == 0,
			Reviewed:           rng.IntN(3) == 0,
			ExcludeFromReports: rng.IntN(10) == 0,
			Source:             []TxnSource{"", "manual", "csv"}[rng.IntN(3)],
		}
		if rng.IntN(3) == 0 {
			tx.Tags = []string{"t1", fmt.Sprintf("t%d", rng.IntN(5))}
		}
		if rng.IntN(3) == 0 {
			tx.MemberIDs = []string{[]string{"alice", "bob"}[rng.IntN(2)]}
		} else if rng.IntN(4) == 0 {
			tx.MemberID = "legacy"
		}
		if rng.IntN(5) == 0 {
			tx.Splits = []CategorySplit{
				{CategoryID: "c1", Amount: money.New(tx.Amount.Amount/2, tx.Amount.Currency)},
				{CategoryID: "c2", Amount: money.New(tx.Amount.Amount-tx.Amount.Amount/2, tx.Amount.Currency), MemberID: "bob"},
			}
		}
		if rng.IntN(4) == 0 {
			tx.ClearedAt = base.Add(time.Duration(rng.IntN(100000)) * time.Second)
		}
		raw, err := json.Marshal(tx)
		if err != nil {
			t.Fatal(err)
		}
		assertDecodeParity(t, fmt.Sprintf("rnd-%d", i), raw)
	}
}

// TestDecodeReadsTextTheFastWay compares texts of every kind with encoding/json, whole and broken, and checks
// that those people really write do not need it. It takes about ten times as long, and one payment with an
// ampersand or an accent was enough.
func TestDecodeReadsTextTheFastWay(t *testing.T) {
	common := []string{"Coffee & snacks", "Café Müller", "Peluquería Ñandú", "“Quoted” — with a dash", "寿司 🍣", "back\\slash \"q\" / tab\t line\n", "<b>", ""}
	for _, text := range common {
		raw, err := json.Marshal(Transaction{ID: "t", Payee: text, Desc: text, Note: text, Tags: []string{text}, Filing: FiledByApp, Amount: money.New(-5, "USD")})
		if err != nil {
			t.Fatal(err)
		}
		assertDecodeParity(t, text, raw)
		var got Transaction
		if !fastDecodeTransaction(raw, &got) || got.Payee != text || got.Tags[0] != text || got.Filing != FiledByApp {
			t.Errorf("%q was not read the fast way, or as %+v", text, got)
		}
	}
	for _, text := range []string{`\ud83c\udf63`, `\uD83C\uDF63 x`, `\ud83c`, `\udf63\ud83c`, `\ud83c\u0041`, `\ud83cx`, `\u12`, `\u12G4`, `\x41`, `\`, `\u0000`, `a\/b\b\f\n\r\t`, "\x01", "\xff\xfe", "ok \xc3", `\u00e9` + "\xc3", "\u2028"} {
		assertDecodeParity(t, text, []byte(`{"id":"t","desc":"`+text+`","payee":"after"}`))
		assertDecodeParity(t, "name "+text, []byte(`{"id":"t","`+text+`":1}`))
	}
	pieces := []string{"a", "é", "🍣", `\u0026`, `\u00e9`, `\ud83c\udf63`, `\"`, `\\`, `\n`, `\ud83c`, "\xff", `\q`, " "}
	random := rand.New(rand.NewPCG(3, 9))
	for range 3000 {
		text := ""
		for range random.IntN(7) {
			text += pieces[random.IntN(len(pieces))]
		}
		assertDecodeParity(t, text, []byte(`{"id":"t","desc":"`+text+`","tags":["`+text+`"]}`))
	}
}

func TestTransactionDecoderInterningAndDates(t *testing.T) {
	var dec TransactionDecoder
	// Verify fractional UTC timestamps use the fast path and match encoding/json.
	for _, ts := range []string{
		"0001-01-01T00:00:00Z",
		"1900-02-28T23:59:59Z",
		"1969-12-31T23:59:59.9Z",
		"1970-01-01T00:00:00.000000001Z",
		"2000-02-29T12:34:56.789Z",
		"2026-06-15T12:34:56.123456789Z",
		"2100-02-28T00:00:00Z",
		"9999-12-31T23:59:59Z",
	} {
		raw := []byte(`{"id":"d1","accountId":"a1","date":"` + ts + `","amount":{"Amount":-100,"Currency":"USD"}}`)
		want, err := stdDecodeTxn(raw)
		if err != nil {
			t.Fatalf("%s: stdDecodeTxn: %v", ts, err)
		}
		var got Transaction
		if !fastDecodeTransactionWith(&dec, "d1", raw, &got) {
			t.Fatalf("%s: did not use fast path", ts)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got=%+v want=%+v", ts, got, want)
		}
	}
	// Mutating one decoded record's empty MemberIDs via append must never affect another.
	var a, b Transaction
	if err := dec.DecodeWithID("a", []byte(`{"id":"a","accountId":"chk","amount":{"Amount":-5,"Currency":"USD"}}`), &a); err != nil {
		t.Fatal(err)
	}
	if err := dec.DecodeWithID("b", []byte(`{"id":"b","accountId":"chk","amount":{"Amount":-5,"Currency":"USD"}}`), &b); err != nil {
		t.Fatal(err)
	}
	a.MemberIDs = append(a.MemberIDs, "priya")
	if len(b.MemberIDs) != 0 {
		t.Fatalf("appending to a.MemberIDs affected b.MemberIDs: %v", b.MemberIDs)
	}
}

// FuzzDecodeTransactionParity checks that the fast streaming TransactionDecoder produces the exact
// same struct (field for field) and error status as encoding/json on arbitrary, damaged, empty,
// enormous and older records.
func FuzzDecodeTransactionParity(f *testing.F) {
	seeds := []string{
		`{}`,
		`{"id":"t1","accountId":"a1","date":"2026-03-01T00:00:00Z","amount":{"Amount":-100,"Currency":"USD"}}`,
		`{"id":"t1","date":"0000-02-29T00:00:00Z"}`,
		`{"id":"t1","date":"0001-01-01T00:00:00.000000000Z"}`,
		`{"id":"t1","date":"2026-03-01T00:00:00.1234567890Z"}`,
		`{"id":"t1","memberId":"old","memberIds":[]}`,
		`{"id":"t1","memberId":"old","memberIds":["","old"]}`,
		`{"id":"t1","memberId":"","memberIds":null}`,
		`{"id":"t1","tags":["a",null,"b"]}`,
		`{"id":"t1","splits":[{"categoryId":"c1","amount":{"Amount":-1,"Currency":"USD"},"memberId":"m1"}]}`,
		`{"id":"t1","amount":{"Amount":-0,"Currency":"USD"}}`,
		`{"id":"t1","amount":{"Amount":9223372036854775807,"Currency":"USD"}}`,
		`{"id":"t1","amount":{"Amount":-9223372036854775808,"Currency":"USD"}}`,
		`{"id":"t1","desc":"a\u0000b\ud83c\udf63c"}`,
		`{"id":"t1","desc":"first","desc":null}`,
		`{"id":"t1","cleared":true,"cleared":null}`,
		`{"id":"t1","tags":["a"],"tags":null}`,
		`{"id":"t1","splits":[{"categoryId":"c1"}],"splits":null}`,
		`{"id":"t1","amount":{"Amount":10,"Currency":"USD"},"amount":{"Amount":20}}`,
		`{"id":"t1","amount":{"Amount":10,"Currency":"USD"},"amount":null}`,
	}
	for _, s := range seeds {
		f.Add("t1", []byte(s))
	}
	f.Fuzz(func(t *testing.T, knownID string, raw []byte) {
		if len(raw) > 256<<10 {
			return
		}
		want, wantErr := stdDecodeTxn(raw)
		var dec TransactionDecoder
		var got Transaction
		gotErr := dec.DecodeWithID(knownID, raw, &got)
		if (gotErr != nil) != (wantErr != nil) {
			t.Fatalf("err mismatch: got=%v want=%v raw=%q", gotErr, wantErr, raw)
		}
		if wantErr != nil {
			return
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("value mismatch:\n got=%#v\nwant=%#v\n raw=%q", got, want, raw)
		}
	})
}
