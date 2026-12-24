// SPDX-License-Identifier: MIT

package fuzzexternal

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
)

const (
	defaultFuzzSeed uint64 = 20261223
	maxMutatedBytes        = 32 * 1024
	maxFuzzInput           = 256 * 1024
	parseTimeLimit         = 2 * time.Second
	sqliteTimeLimit        = 3 * time.Second
)

// fuzzConfig returns a deterministic RNG and iteration count, logging the seed
// so any failure can be replayed with CASHFLUX_FUZZ_SEED=<seed>.
func fuzzConfig(t *testing.T, defaultIters int) (*rand.Rand, int) {
	t.Helper()
	seed := defaultFuzzSeed
	if raw := os.Getenv("CASHFLUX_FUZZ_SEED"); raw != "" {
		if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
			seed = parsed
		} else {
			t.Fatalf("invalid CASHFLUX_FUZZ_SEED %q: %v", raw, err)
		}
	}
	iters := defaultIters
	if raw := os.Getenv("CASHFLUX_FUZZ_ITERS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			iters = parsed
		} else {
			t.Fatalf("invalid CASHFLUX_FUZZ_ITERS %q: %v", raw, err)
		}
	}
	t.Logf("external fuzz seed=%d iters=%d", seed, iters)
	return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), iters
}

// checkReadableError asserts that a refusal error has non-empty plain words and
// never leaks a Go runtime crash string or echoes unbounded input.
func checkReadableError(t *testing.T, surface string, err error) {
	t.Helper()
	if err == nil {
		return
	}
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		t.Fatalf("%s returned an empty error message", surface)
	}
	for _, bad := range []string{"runtime error:", "panic:", "goroutine ", "nil pointer dereference", "index out of range", "slice bounds out of range"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("%s returned crash-like error %q", surface, msg)
		}
	}
}

// checkElapsed enforces a per-input time bound so no parser stalls on small inputs.
func checkElapsed(t *testing.T, surface string, started time.Time, limit time.Duration) {
	t.Helper()
	if took := time.Since(started); took > limit {
		t.Fatalf("%s took %v (limit %v)", surface, took, limit)
	}
}

// randomSignedMinor returns a non-zero signed amount in minor units across
// small cents, ordinary transactions, and large balances.
func randomSignedMinor(rng *rand.Rand) int64 {
	var mag int64
	switch rng.IntN(4) {
	case 0:
		mag = 1 + rng.Int64N(99) // 0.01 .. 0.99
	case 1:
		mag = 100 + rng.Int64N(99_900) // 1.00 .. 999.99
	case 2:
		mag = 100_000 + rng.Int64N(99_900_000) // 1,000.00 .. 999,999.99
	default:
		// Binary-float edge cents (e.g. 42.37, 19.99, 0.10, 0.20, 0.30).
		traps := []int64{1, 10, 20, 30, 1999, 4237, 10005, 99999999}
		mag = traps[rng.IntN(len(traps))]
	}
	if rng.IntN(2) == 0 {
		return -mag
	}
	return mag
}

var interestingTokens = [][]byte{
	{0x00},
	{0xff},
	{0xef, 0xbb, 0xbf}, // UTF-8 BOM
	{0xff, 0xfe},       // UTF-16LE BOM
	[]byte(`"`),
	[]byte(`\`),
	[]byte(`{}`),
	[]byte(`[]`),
	[]byte(`<>`),
	[]byte("\r\n"),
	[]byte("\t"),
	[]byte(","),
	[]byte(";"),
	[]byte("="),
	[]byte("-9223372036854775808"),
	[]byte("9223372036854775807"),
	[]byte("1e309"),
	[]byte("NaN"),
	[]byte("Infinity"),
	[]byte("0000-00-00"),
	[]byte("9999-99-99"),
	[]byte("2026-03-18"),
	[]byte("../../../etc/passwd"),
	[]byte("(((((((((("),
	[]byte("PK\x03\x04"),
	[]byte("%PDF-1.4\n"),
}

// mutateBytes derives a mutated byte slice from corpus using 1..4 random edits.
func mutateBytes(rng *rand.Rand, corpus [][]byte) []byte {
	base := corpus[rng.IntN(len(corpus))]
	buf := append([]byte(nil), base...)
	ops := 1 + rng.IntN(4)
	for range ops {
		switch rng.IntN(6) {
		case 0: // flip a byte or bit
			if len(buf) > 0 {
				i := rng.IntN(len(buf))
				if rng.IntN(2) == 0 {
					buf[i] ^= 1 << uint(rng.IntN(8))
				} else {
					buf[i] = byte(rng.IntN(256))
				}
			}
		case 1: // truncate or delete a slice
			if len(buf) > 1 {
				a := rng.IntN(len(buf))
				b := a + 1 + rng.IntN(len(buf)-a)
				buf = append(buf[:a], buf[b:]...)
			}
		case 2: // insert an interesting token
			tok := interestingTokens[rng.IntN(len(interestingTokens))]
			at := 0
			if len(buf) > 0 {
				at = rng.IntN(len(buf) + 1)
			}
			if len(buf)+len(tok) <= maxMutatedBytes {
				out := make([]byte, 0, len(buf)+len(tok))
				out = append(out, buf[:at]...)
				out = append(out, tok...)
				out = append(out, buf[at:]...)
				buf = out
			}
		case 3: // duplicate a subslice
			if len(buf) > 0 && len(buf) < maxMutatedBytes/2 {
				a := rng.IntN(len(buf))
				b := a + 1 + rng.IntN(min(64, len(buf)-a))
				chunk := append([]byte(nil), buf[a:b]...)
				buf = append(buf, chunk...)
			}
		case 4: // splice with another corpus entry
			other := corpus[rng.IntN(len(corpus))]
			if len(buf) > 0 && len(other) > 0 {
				cutA := rng.IntN(len(buf) + 1)
				cutB := rng.IntN(len(other) + 1)
				if cutA+(len(other)-cutB) <= maxMutatedBytes {
					out := make([]byte, 0, cutA+len(other)-cutB)
					out = append(out, buf[:cutA]...)
					out = append(out, other[cutB:]...)
					buf = out
				}
			}
		case 5: // pure random bytes
			n := rng.IntN(128)
			buf = make([]byte, n)
			for i := range buf {
				buf[i] = byte(rng.IntN(256))
			}
		}
	}
	if len(buf) > maxMutatedBytes {
		buf = buf[:maxMutatedBytes]
	}
	return buf
}

func mutateString(rng *rand.Rand, corpus []string) string {
	raw := make([][]byte, len(corpus))
	for i, s := range corpus {
		raw[i] = []byte(s)
	}
	return string(mutateBytes(rng, raw))
}

func makeZip(files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			panic(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			panic(err)
		}
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func makeXLSXWithAmount(amountStr string) []byte {
	return makeZip(map[string]string{
		"[Content_Types].xml":  `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>Date</t></si><si><t>Description</t></si><si><t>Amount</t></si><si><t>Coffee Shop</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>` +
			`<row r="2"><c r="A2" t="inlineStr"><is><t>2026-03-10</t></is></c><c r="B2" t="s"><v>3</v></c><c r="C2"><v>` + amountStr + `</v></c></row>` +
			`</sheetData></worksheet>`,
	})
}

func makeXLSXSeed() []byte { return makeXLSXWithAmount("-4.75") }

func makeDOCXWithAmount(amountStr string) []byte {
	return makeZip(map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`,
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:tbl>` +
			`<w:tr><w:tc><w:p><w:r><w:t>Date</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Description</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Amount</w:t></w:r></w:p></w:tc></w:tr>` +
			`<w:tr><w:tc><w:p><w:r><w:t>2026-03-11</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Bakery</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>` + amountStr + `</w:t></w:r></w:p></w:tc></w:tr>` +
			`</w:tbl></w:body></w:document>`,
	})
}

func makeDOCXSeed() []byte { return makeDOCXWithAmount("-12.50") }

func makePDFWithAmount(amountStr string) []byte {
	streamText := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (Date\tDescription\tAmount) Tj 0 -14 Td (2026-03-12\tBookstore\t%s) Tj ET\n", amountStr)
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write([]byte(streamText))
	_ = zw.Close()

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	pdf.WriteString(fmt.Sprintf("1 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n", compressed.Len()))
	pdf.Write(compressed.Bytes())
	pdf.WriteString("\nendstream\nendobj\n%%EOF\n")
	return pdf.Bytes()
}

func makePDFSeed() []byte { return makePDFWithAmount("-18.99") }

func sampleDatasetWithAmounts(opening, txnAmount int64) store.Dataset {
	day := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	return store.Dataset{
		SchemaVersion: store.SchemaVersion,
		Members:       []domain.Member{{ID: "m1", Name: "Owner", Role: domain.RoleOwner, IsDefault: true}},
		Accounts: []domain.Account{{
			ID: "a1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(opening, "USD"), BalanceAsOf: day,
		}},
		Categories: []domain.Category{{ID: "c1", Name: "Groceries", Kind: domain.KindExpense}},
		Transactions: []domain.Transaction{{
			ID: "t1", AccountID: "a1", Date: day, Payee: "Market", Desc: "Weekly shop",
			CategoryID: "c1", Amount: money.New(txnAmount, "USD"),
		}},
		Rules: []rules.Rule{{ID: "r1", Match: "market", SetCategoryID: "c1"}},
	}
}

func sampleDataset() store.Dataset { return sampleDatasetWithAmounts(100000, -4250) }

func makeJSONBackupSeed() []byte {
	b, err := store.Export(sampleDataset())
	if err != nil {
		panic(err)
	}
	return b
}

func makeEnvelopeSeed() []byte {
	dsJSON := string(makeJSONBackupSeed())
	reg, _ := json.Marshal(map[string]any{
		"activeId":   "ws-1",
		"workspaces": []map[string]any{{"id": "ws-1", "name": "Home"}},
	})
	b, err := backup.MarshalEnvelope(backup.Envelope{
		Datasets:          []string{dsJSON},
		WorkspaceRegistry: string(reg),
	})
	if err != nil {
		panic(err)
	}
	return b
}

func makeSQLiteFromDataset(ds store.Dataset) []byte {
	s, err := store.NewMemory()
	if err != nil {
		panic(err)
	}
	defer func() { _ = s.Close() }()
	if err := s.Load(ds); err != nil {
		panic(err)
	}
	b, err := s.SerializeSQLite()
	if err != nil {
		panic(err)
	}
	return b
}

func makeSQLiteSeed() []byte { return makeSQLiteFromDataset(sampleDataset()) }
