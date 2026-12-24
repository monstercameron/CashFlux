// SPDX-License-Identifier: MIT

package fuzzexternal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/anthropic"
	"github.com/monstercameron/CashFlux/internal/changes"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/responses"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/smartai"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

func checkFormulaInput(t *testing.T, input string) {
	t.Helper()
	if len(input) > 16*1024 {
		return
	}
	started := time.Now()
	_, errTok := formula.Tokenize(input)
	checkReadableError(t, "formula.Tokenize", errTok)
	_, errParse := formula.Parse(input)
	checkReadableError(t, "formula.Parse", errParse)

	env := formula.Env{
		Vars: map[string]float64{"income": 5000, "expense": 2300.5, "zero": 0, "balance": 10000},
		Strs: map[string]string{"payee": "Coffee Shop", "currency": "USD"},
	}
	errVal := formula.Validate(input, func(name string) bool {
		_, okV := env.Vars[name]
		_, okS := env.Strs[name]
		return okV || okS
	})
	checkReadableError(t, "formula.Validate", errVal)

	evalVal, evalErr := formula.Eval(input, env)
	checkReadableError(t, "formula.Eval", evalErr)
	if evalErr == nil {
		if f, ok := evalVal.(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
			t.Fatalf("formula.Eval(%q) returned non-finite float %v with nil error", input, f)
		}
	}
	if prog, err := formula.Compile(input); err == nil {
		_ = prog.References()
		progVal, progErr := prog.Eval(env)
		checkReadableError(t, "Program.Eval", progErr)
		if (evalErr == nil) != (progErr == nil) || (evalErr == nil && !reflect.DeepEqual(evalVal, progVal)) {
			t.Fatalf("Eval vs Program.Eval mismatch on %q: (%v,%v) vs (%v,%v)", input, evalVal, evalErr, progVal, progErr)
		}
		if progErr == nil {
			if f, ok := progVal.(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
				t.Fatalf("Program.Eval(%q) returned non-finite float %v with nil error", input, f)
			}
		}
	} else {
		checkReadableError(t, "formula.Compile", err)
	}
	if fig, err := figures.Read(input); err == nil {
		_ = fig.Names()
	} else {
		checkReadableError(t, "figures.Read", err)
		var prob *figures.Problem
		if errors.As(err, &prob) {
			n := len([]rune(input))
			if prob.Start < 0 || prob.End < prob.Start || prob.End > n {
				t.Fatalf("figures.Read(%q) invalid problem span [%d,%d] for %d runes", input, prob.Start, prob.End, n)
			}
		}
	}
	checkElapsed(t, "Formula", started, parseTimeLimit)
}

func checkRulesInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	var rs []rules.Rule
	if err := json.Unmarshal(data, &rs); err != nil {
		var one rules.Rule
		if err2 := json.Unmarshal(data, &one); err2 != nil {
			return
		}
		rs = []rules.Rule{one}
	}
	if len(rs) > 200 {
		rs = rs[:200]
	}
	list := rules.NewList(rs, "USD")
	knownIDs := make(map[string]bool, len(rs))
	for _, r := range rs {
		if r.ID != "" {
			knownIDs[r.ID] = true
		}
	}
	day := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	facts := rules.Facts{
		Payee:     "SQ *Corner Coffee #42",
		Shown:     "Corner Coffee",
		Desc:      "Morning latte",
		Amount:    money.New(-575, "USD"),
		AccountID: "a1",
		Day:       day,
	}
	d1 := list.Decide(facts)
	d2 := list.Decide(facts)
	if !reflect.DeepEqual(d1.Deciders(), d2.Deciders()) {
		t.Fatalf("rules.List.Decide is non-deterministic: %v vs %v", d1.Deciders(), d2.Deciders())
	}
	for id := range d1.Deciders() {
		if !knownIDs[id] {
			t.Fatalf("rules.List.Decide returned unknown rule ID %q", id)
		}
	}

	// JSON round-trip of rules produces the exact same decision.
	if encoded, err := json.Marshal(rs); err == nil {
		var back []rules.Rule
		if err := json.Unmarshal(encoded, &back); err != nil {
			t.Fatalf("rules JSON round-trip unmarshal failed: %v", err)
		}
		d3 := rules.NewList(back, "USD").Decide(facts)
		if !reflect.DeepEqual(d1.Deciders(), d3.Deciders()) {
			t.Fatalf("rules JSON round-trip changed decision: %v vs %v", d1.Deciders(), d3.Deciders())
		}
	}

	// Filing a transaction through arbitrary rules must never alter its amount (size/sign), account, or date.
	filer := ruleapply.New(ruleapply.Household{
		Rules:      rs,
		Categories: []domain.Category{{ID: "c1", Name: "Groceries", Kind: domain.KindExpense}},
		Accounts:   []domain.Account{{ID: "a1", Name: "Checking", Currency: "USD"}},
		Members:    []domain.Member{{ID: "m1", Name: "Owner"}},
		Currency:   "USD",
	})
	txn := domain.Transaction{
		ID: "t1", AccountID: "a1", Date: day, Payee: "Corner Coffee",
		Desc: "Morning latte", Amount: money.New(-575, "USD"),
	}
	filed, _ := filer.File(txn)
	if filed.Amount != txn.Amount || filed.AccountID != txn.AccountID || !filed.Date.Equal(txn.Date) {
		t.Fatalf("ruleapply.File mutated protected transaction fields: before=%+v after=%+v", txn, filed)
	}
	checkElapsed(t, "Rules", started, time.Second)
}

func checkAIAnswersInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	raw := string(data)
	cats := []string{"Groceries", "Dining", "Utilities", "Income"}
	catIDs := map[string]string{"groceries": "c1", "dining": "c2", "utilities": "c3"}
	existing := map[string]bool{"groceries": true, "dining": true}

	if rows, err := extract.ParseRows(raw); err == nil {
		rec := extract.ReceiptFromRows(rows, "2026-03-10", "Shop", "", 2)
		_, _ = rec.Residual(2)
		_ = rec.Reconciles(2)
		_ = importai.ValidateReceiptRows(rows, "USD", nil)
		_ = importai.ValidateRows(rows, importai.ValidationOptions{
			AccountIDs:      map[string]bool{"a1": true},
			DefaultCurrency: "USD",
			Today:           time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC),
		})
	} else {
		checkReadableError(t, "extract.ParseRows", err)
	}
	_, errDec := importai.DecodeExtraction(raw)
	checkReadableError(t, "importai.DecodeExtraction", errDec)
	_, _, errStmt := importai.DecodeStatementExtraction(raw)
	checkReadableError(t, "importai.DecodeStatementExtraction", errStmt)
	_, errDoc := importai.DecodeDocument(raw, cats)
	checkReadableError(t, "importai.DecodeDocument", errDoc)
	_, errCat := importai.DecodeCategorySuggestions(raw, 5, cats)
	checkReadableError(t, "importai.DecodeCategorySuggestions", errCat)
	_, errResp := responses.ParseResponse(data)
	checkReadableError(t, "responses.ParseResponse", errResp)
	_, errAnth := anthropic.ParseResponse(data)
	checkReadableError(t, "anthropic.ParseResponse", errAnth)

	_ = smartai.ParseRuleSuggestions(raw, catIDs)
	_ = smartai.ParseCategorySuggestions(raw, existing)
	_ = smartai.ParseCategoryAssignments(raw, 10, smartai.Catalog{})
	checkElapsed(t, "AI answers", started, parseTimeLimit)
}

type fuzzAsker struct {
	reply aidesk.Answer
}

func (a fuzzAsker) Connection(context.Context) (aidesk.Connection, error) {
	return aidesk.Connection{
		State: aidesk.Ready, Name: "TestAI", Address: "https://ai.example", Model: "small",
		Price: &aidesk.Price{In: 10, Out: 10},
	}, nil
}

func (a fuzzAsker) Ask(context.Context, aidesk.Talk, func(string)) (aidesk.Answer, error) {
	return a.reply, nil
}

// checkAssistantToolCallInput verifies arbitrary AI tool calls never panic and
// never mutate household records prior to explicit approval.
func checkAssistantToolCallInput(t *testing.T, toolName string, input json.RawMessage) {
	t.Helper()
	f := kerneltest.New(t)
	day := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Everyday", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(100000, "USD"), BalanceAsOf: day,
	})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "t1", AccountID: "chk", Date: day, Payee: "Market", Desc: "Market", CategoryID: "food", Amount: money.New(-2000, "USD"),
	})

	api := assistant.NewWith(f.Kernel, assistant.Outside{
		Talker: fuzzAsker{reply: aidesk.Answer{
			Text:    "Suggested changes.",
			Calls:   []aidesk.Call{{Tool: toolName, Input: input}},
			Counted: true, In: 100, Out: 50,
		}},
		Make: func(context.Context, assistant.Planned) error {
			t.Fatal("Make was called during Send without explicit approval")
			return nil
		},
	})
	if _, err := api.Ask(t.Context(), assistant.Question{
		ID: "q1", AnswerID: "a1", ConversationID: "c1", Text: "why is the sky blue",
	}); err != nil {
		t.Fatal(err)
	}
	preview, err := api.Preview(t.Context(), "a1", assistant.Detail)
	if err != nil {
		t.Fatal(err)
	}
	beforeAccounts := kerneltest.All(t, f, kernel.Accounts)
	beforeTxns := kerneltest.All(t, f, kernel.Transactions)
	beforeTasks := kerneltest.All(t, f, kernel.Tasks)
	beforeRules := kerneltest.All(t, f, kernel.Rules)
	beforeGoals := kerneltest.All(t, f, kernel.Goals)

	_, _ = api.Send(t.Context(), assistant.Sending{MessageID: "a1", Share: assistant.Detail, Stamp: preview.Stamp}, nil)

	if !reflect.DeepEqual(beforeAccounts, kerneltest.All(t, f, kernel.Accounts)) ||
		!reflect.DeepEqual(beforeTxns, kerneltest.All(t, f, kernel.Transactions)) ||
		!reflect.DeepEqual(beforeTasks, kerneltest.All(t, f, kernel.Tasks)) ||
		!reflect.DeepEqual(beforeRules, kerneltest.All(t, f, kernel.Rules)) ||
		!reflect.DeepEqual(beforeGoals, kerneltest.All(t, f, kernel.Goals)) {
		t.Fatalf("Send mutated household records on tool=%q input=%q", toolName, string(input))
	}
}

func checkSyncInput(t *testing.T, data []byte) {
	t.Helper()
	if len(data) > maxFuzzInput {
		return
	}
	started := time.Now()
	if batch, err := syncengine.DecodeChangeBatch(data); err == nil {
		if err := batch.Validate(); err != nil {
			t.Fatalf("DecodeChangeBatch succeeded but Validate failed: %v", err)
		}
		_ = syncengine.TouchedKeys(batch.Changes)
		// Round-trip: Encode coalesces net no-op changes (see #877); every non-no-op
		// batch must re-encode and decode back with identical identity and kind.
		if batch.Kind == syncengine.BatchKindSnapshot || len(store.CoalesceChanges(batch.Changes)) > 0 {
			reencoded, err := batch.Encode()
			if err != nil {
				t.Fatalf("ChangeBatch.Encode failed after DecodeChangeBatch: %v", err)
			}
			again, err := syncengine.DecodeChangeBatch(reencoded)
			if err != nil {
				t.Fatalf("DecodeChangeBatch failed on re-encoded batch: %v", err)
			}
			if again.ChangeID != batch.ChangeID || again.WorkspaceID != batch.WorkspaceID || again.DeviceID != batch.DeviceID || again.Kind != batch.Kind || again.BaseSeq != batch.BaseSeq {
				t.Fatalf("ChangeBatch round-trip header mismatch: got %+v, want %+v", again, batch)
			}
		}
	} else {
		checkReadableError(t, "syncengine.DecodeChangeBatch", err)
	}
	_, _, errSnap := syncengine.DatasetToCheckpointSnapshot(data)
	checkReadableError(t, "syncengine.DatasetToCheckpointSnapshot", errSnap)
	_, errCmp := syncengine.CompareDatasetSnapshots(data, data)
	checkReadableError(t, "syncengine.CompareDatasetSnapshots", errCmp)

	if batch, err := changes.UnmarshalBatch(data); err == nil {
		if err := batch.Validate(); err == nil {
			reencoded, err := batch.Marshal()
			if err != nil {
				t.Fatalf("changes.Batch.Marshal failed after valid UnmarshalBatch: %v", err)
			}
			again, err := changes.UnmarshalBatch(reencoded)
			if err != nil {
				t.Fatalf("changes.UnmarshalBatch failed on its own Marshal output: %v", err)
			}
			if again.ChangeID != batch.ChangeID || again.WorkspaceID != batch.WorkspaceID || len(again.Ops) != len(batch.Ops) {
				t.Fatalf("changes.Batch round-trip mismatch: got %+v, want %+v", again, batch)
			}
		} else {
			checkReadableError(t, "changes.Batch.Validate", err)
		}
	} else {
		checkReadableError(t, "changes.UnmarshalBatch", err)
	}

	clk := changes.NewClock(changes.ClockConfig{})
	if len(data) >= 8 {
		wall := int64(data[0])<<40 | int64(data[1])<<32 | int64(data[2])<<24 | int64(data[3])<<16 | int64(data[4])<<8 | int64(data[5])
		logical := uint32(data[6])<<8 | uint32(data[7])
		_, errObs := clk.Observe(changes.HLC{WallMillis: wall, Logical: logical})
		checkReadableError(t, "changes.Clock.Observe", errObs)
	}
	checkElapsed(t, "Sync entries", started, parseTimeLimit)
}

func FuzzFormula(f *testing.F) {
	for _, s := range []string{
		"income - expense", "round(income / 3, 2)", "safediv(1, zero, 0)",
		"if(income > expense, income - expense, 0)", "1 / 0", "1e308 * 10",
		strings.Repeat("(", 2100) + "1" + strings.Repeat(")", 2100),
		`payee == "Coffee Shop"`, "and(income > 0, expense < income)", "",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) { checkFormulaInput(t, input) })
}

func FuzzRules(f *testing.F) {
	f.Add([]byte(`[{"ID":"r1","Match":"coffee","SetCategoryID":"c1","Order":1}]`))
	f.Add([]byte(`[{"ID":"r2","Conditions":[{"field":"amount","op":">=","value":"500","currency":"USD"},{"field":"date","op":"in-month","value":"2026-03"},{"field":"flow","op":"equals","value":"outflow"}],"SetCategoryID":"c1","SetTags":["daily"]}]`))
	f.Add([]byte(`[{"ID":"r3","Conditions":[{"field":"amount","op":"==","value":"-9223372036854775808"},{"field":"date","op":"on","value":"not-a-date"}],"RenameDesc":"Clean"}]`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) { checkRulesInput(t, data) })
}

func FuzzAIAnswers(f *testing.F) {
	f.Add([]byte(`{"transactions":[{"date":"2026-03-10","description":"Cafe","amount":"-4.50","category":"Dining","account_id":"a1","currency":"USD"}]}`))
	f.Add([]byte("```json\n[{\"date\":\"2026-03-10\",\"merchant\":\"Market\",\"amount\":-20.00}]\n```"))
	f.Add([]byte(`{"kind":"receipt","shop":"Bakery","day":"2026-03-10","total":"12.50","currency":"USD","accounts":[],"rows":[{"day":"","text":"Bread","amount":"12.50","category":"Groceries","currency":"USD"}]}`))
	f.Add([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Hello"}]},{"type":"function_call","name":"add_task","call_id":"c1","arguments":{"title":"Pay rent"}}],"usage":{"input_tokens":10,"output_tokens":5}}`))
	f.Add([]byte(`{"type":"message","content":[{"type":"text","text":"Done"},{"type":"tool_use","id":"t1","name":"add_payment","input":{"name":"Shop","amount":"5.00"}}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`))
	f.Add([]byte(`{"items":[{"i":0,"category":"Groceries"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) { checkAIAnswersInput(t, data) })
}

func FuzzSyncEntries(f *testing.F) {
	f.Add([]byte(`{"v":2,"changeId":"ch-1","workspaceId":"ws-1","deviceId":"dev-1","baseSeq":0,"kind":"records","changes":[{"table":"transactions","id":"t1","after":{"id":"t1"}}]}`))
	f.Add([]byte(`{"v":2,"changeId":"ch-noop","workspaceId":"ws-1","deviceId":"dev-1","baseSeq":0,"kind":"records","changes":[{"table":"transactions","id":"t1"}]}`))
	f.Add([]byte(`{"v":2,"changeId":"ch-2","workspaceId":"ws-1","deviceId":"dev-1","baseSeq":1,"kind":"snapshot","snapshotJson":{"schemaVersion":3}}`))
	f.Add([]byte(`{"v":99,"changeId":"future","workspaceId":"ws-1","deviceId":"dev-1","baseSeq":0,"kind":"records","changes":[{}]}`))
	f.Add(makeJSONBackupSeed())
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) { checkSyncInput(t, data) })
}

func TestFuzzLogicAndSyncDeterministic(t *testing.T) {
	rng, iters := fuzzConfig(t, 64)

	formulaCorpus := []string{
		"income - expense", "round(income / 3, 2)", "safediv(1, zero, 0)",
		"if(income > expense, 1, 0)", "1e308 * 10", "pow(2, 1024)",
		`payee == "Coffee Shop"`, "min(income, expense, balance)",
	}
	rulesCorpus := [][]byte{
		[]byte(`[{"ID":"r1","Match":"coffee","SetCategoryID":"c1","Order":1}]`),
		[]byte(`[{"ID":"r2","Conditions":[{"field":"amount","op":">=","value":"500","currency":"USD"},{"field":"date","op":"in-month","value":"2026-03"}],"SetCategoryID":"c1"}]`),
		[]byte(`[{"ID":"r3","Conditions":[{"field":"legacySignedAmount","op":"<","value":"-100"},{"field":"payee","op":"contains","value":"coffee"}],"RenameDesc":"Coffee"}]`),
	}
	aiCorpus := [][]byte{
		[]byte(`{"transactions":[{"date":"2026-03-10","description":"Cafe","amount":"-4.50","category":"Dining","account_id":"a1","currency":"USD"}]}`),
		[]byte("```json\n[{\"date\":\"2026-03-10\",\"merchant\":\"Market\",\"amount\":-20.00}]\n```"),
		[]byte(`{"kind":"statement","shop":"","day":"","total":"","currency":"","rows":[],"accounts":[{"name":"Checking","number":"1234","currency":"USD","from":"2026-03-01","to":"2026-03-31","balance_at_start":"100.00","balance_at_end":"80.00","rows":[{"day":"2026-03-10","text":"Cafe","amount":"-20.00","category":"Dining","currency":""}]}]}`),
		[]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Hi"}]}]}`),
		[]byte(`{"type":"message","content":[{"type":"text","text":"Hi"}]}`),
	}
	syncCorpus := [][]byte{
		[]byte(`{"v":2,"changeId":"ch-1","workspaceId":"ws-1","deviceId":"dev-1","baseSeq":0,"kind":"records","changes":[{"table":"transactions","id":"t1","after":{"id":"t1"}}]}`),
		[]byte(`{"v":2,"changeId":"ch-noop","workspaceId":"ws-1","deviceId":"dev-1","baseSeq":0,"kind":"records","changes":[{"table":"transactions","id":"t1"}]}`),
		[]byte(`{"v":2,"changeId":"ch-2","workspaceId":"ws-1","deviceId":"dev-1","baseSeq":1,"kind":"snapshot","snapshotJson":{"schemaVersion":3}}`),
		makeJSONBackupSeed(),
	}

	t.Run("Formulas", func(t *testing.T) {
		for _, seed := range formulaCorpus {
			checkFormulaInput(t, seed)
		}
		for range iters {
			checkFormulaInput(t, mutateString(rng, formulaCorpus))
		}
	})

	t.Run("Rules", func(t *testing.T) {
		for _, seed := range rulesCorpus {
			checkRulesInput(t, seed)
		}
		for range iters {
			checkRulesInput(t, mutateBytes(rng, rulesCorpus))
		}
	})

	t.Run("AIAnswers", func(t *testing.T) {
		for _, seed := range aiCorpus {
			checkAIAnswersInput(t, seed)
		}
		for range iters {
			checkAIAnswersInput(t, mutateBytes(rng, aiCorpus))
		}
		// Exact amount size and sign preservation across AI extraction decoders and receipts.
		for range max(16, iters/4) {
			a1 := randomSignedMinor(rng)
			a2 := randomSignedMinor(rng)
			s1, s2 := money.FormatMinor(a1, 2), money.FormatMinor(a2, 2)
			totStr := money.FormatMinor(a1+a2, 2)
			payload := fmt.Sprintf(`{"kind":"receipt","shop":"Market","day":"2026-03-10","total":%q,"currency":"USD","accounts":[],"rows":[{"day":"","text":"Item A","amount":%q,"category":"Groceries","currency":"USD"},{"day":"","text":"Item B","amount":%q,"category":"Dining","currency":"USD"}]}`, totStr, s1, s2)
			doc, err := importai.DecodeDocument(payload, []string{"Groceries", "Dining"})
			if err != nil || len(doc.Rows) != 2 {
				t.Fatalf("DecodeDocument failed for signed amounts (%s,%s): doc=%+v err=%v", s1, s2, doc, err)
			}
			rec := extract.ReceiptFromRows(doc.Rows, doc.Day, doc.Shop, doc.Total, 2)
			if !rec.Reconciles(2) {
				t.Fatalf("receipt with lines (%s,%s) and total %s failed reconciliation", s1, s2, totStr)
			}
			got1, err1 := rec.Lines[0].AmountMinor(2)
			got2, err2 := rec.Lines[1].AmountMinor(2)
			if err1 != nil || err2 != nil || got1 != a1 || got2 != a2 {
				t.Fatalf("AI receipt amounts = (%d,%d) errs=(%v,%v), want (%d,%d)", got1, got2, err1, err2, a1, a2)
			}
		}
		// Fuzz assistant tool calls with adversarial tool names and mutated JSON inputs.
		toolNames := []string{"add_task", "add_payment", "add_income", "set_category", "merge_payments", "add_rule", "move_money", "set_balance", "set_aside", "delete_all", ""}
		toolInputs := [][]byte{
			[]byte(`{"title":"Call bank","day":"2026-03-20"}`),
			[]byte(`{"name":"Shop","amount":"-9999999999999999999999","day":"2026-03-18","account":"a1"}`),
			[]byte(`{"payments":["p1","p1"]}`),
			[]byte(`{}`),
		}
		for range max(16, iters/4) {
			name := toolNames[rng.IntN(len(toolNames))]
			in := mutateBytes(rng, toolInputs)
			checkAssistantToolCallInput(t, name, json.RawMessage(in))
		}
	})

	t.Run("SyncEntries", func(t *testing.T) {
		for _, seed := range syncCorpus {
			checkSyncInput(t, seed)
		}
		for range iters {
			checkSyncInput(t, mutateBytes(rng, syncCorpus))
		}
	})
}
