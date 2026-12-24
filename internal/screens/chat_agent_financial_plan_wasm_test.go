// SPDX-License-Identifier: MIT
//go:build js && wasm

package screens

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/toolperm"
)

func assistantFinancialPlanFixture(t *testing.T, app *appstate.App, code string) {
	t.Helper()
	now := app.ClockNow()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	ds := store.Dataset{Settings: store.Settings{BaseCurrency: code}, Accounts: []domain.Account{{ID: "cash", Name: "Recorded cash", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: code, OpeningBalance: money.New(300000, code)}}}
	for i := 1; i <= 4; i++ {
		date := month.AddDate(0, -i, 10)
		ds.Transactions = append(ds.Transactions, domain.Transaction{ID: date.Format("2006-01") + "-in", AccountID: "cash", Date: date, Amount: money.New(100000, code)}, domain.Transaction{ID: date.Format("2006-01") + "-out", AccountID: "cash", Date: date, Amount: money.New(-50000, code)})
	}
	if err := app.Store().Load(ds); err != nil {
		t.Fatal(err)
	}
}

func assistantFinancialPlanResult(t *testing.T, tool chatTool) assistantPlan {
	t.Helper()
	out := tool.run(json.RawMessage(`{}`))
	var response struct {
		Assessment assistantPlan `json:"assessment"`
		Notes      string        `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.Assessment.ID == "" || !strings.Contains(response.Notes, "USD 1,000") || !strings.Contains(response.Notes, "no proof of contributions") {
		t.Fatal("missing assessment/evidence contract", out, err)
	}
	return response.Assessment
}

func TestAssistantFinancialPlanReadsItsOwnDatasetAfresh(t *testing.T) {
	first := primaryAccountsGoalsApp(t)
	assistantFinancialPlanFixture(t, first, "USD")
	for key, value := range map[string]string{"plan.framework": "foo", "plan.q.match": "yes", "plan.q.deductible": "no"} {
		if err := first.Store().SetKV(key, value); err != nil {
			t.Fatal(err)
		}
	}
	tool := assistantFinanceTestTool(t, agToolsFinancialPlan(first), "assess_financial_plan")
	if tool.effect() != toolperm.EffectLocalRead || tool.preview != nil {
		t.Fatal("assessment unexpectedly writes")
	}
	second := primaryAccountsGoalsApp(t)
	if err := second.Store().SetKV("plan.framework", "ramsey"); err != nil {
		t.Fatal(err)
	}
	rev := first.Rev()
	result := assistantFinancialPlanResult(t, tool)
	if result.Plan != fixplan.OrderOfOperations || result.First != 1 || result.Steps[0].State != fixplan.ToDo || result.Steps[0].Savings.Cash.Amount.Amount != 500000 || first.Rev() != rev {
		t.Fatal("another dataset, or wrong figures", result)
	}
	if reserve := result.Steps[3]; reserve.State != fixplan.Done || reserve.Savings.Month.Amount != 50000 || reserve.Savings.Tenths != 100 {
		t.Fatal("the reserve is not judged by what has to be paid", reserve)
	}
	if err := first.Store().SetKV("plan.q.deductible", "yes"); err != nil {
		t.Fatal(err)
	}
	if result = assistantFinancialPlanResult(t, tool); result.Steps[0].Answer != fixplan.Yes || result.Steps[0].State != fixplan.Done {
		t.Fatal("an answer stayed stale", result)
	}
	page := assistantFinancialPage(t, assistantDataTool(t, first, "query_data"), "financial_plan_config")
	if page.Total != 1 || !strings.Contains(string(page.Records[0].Data), `"answer":"yes"`) {
		t.Fatal("the plan cannot be queried", page)
	}
}

func TestAssistantFinancialPlanNamesWhatIsMissing(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	assistantFinancialPlanFixture(t, app, "EUR")
	if err := app.Store().SetKV("plan.framework", "ramsey"); err != nil {
		t.Fatal(err)
	}
	tool := assistantFinanceTestTool(t, agToolsFinancialPlan(app), "assess_financial_plan")
	result := assistantFinancialPlanResult(t, tool)
	if starter := result.Steps[0]; starter.State != fixplan.Unknown || starter.Lack.Kind != fixplan.ExchangeRate || result.Steps[2].State != fixplan.Done {
		t.Fatal("a missing dollar rate became a verdict, or hid the reserve", result)
	}
	if err := app.Store().SetKV("plan.framework", "foo"); err != nil {
		t.Fatal(err)
	}
	card := domain.Account{ID: "card", Name: "Unknown rate", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "EUR", OpeningBalance: money.New(-100, "EUR")}
	if err := app.Store().PutAccount(card); err != nil {
		t.Fatal(err)
	}
	if debt := assistantFinancialPlanResult(t, tool).Steps[2]; debt.State != fixplan.Unknown || debt.Lack.Kind != fixplan.InterestRate || debt.Debts[0].RateBips != nil {
		t.Fatal("a rate nobody entered became low interest", debt)
	}
	card.InterestRateAPR = domain.APR(9.99)
	if err := app.Store().PutAccount(card); err != nil {
		t.Fatal(err)
	}
	if debt := assistantFinancialPlanResult(t, tool).Steps[2]; debt.State != fixplan.ToDo || debt.Debts[0].RateBips == nil || *debt.Debts[0].RateBips != 999 {
		t.Fatal("the new rate is not used", debt)
	}
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	if out := tool.run(json.RawMessage(`{}`)); !strings.Contains(out, `"error"`) || strings.Contains(out, `"assessment"`) {
		t.Fatal("a closed store became an assessment without data", out)
	}
}

func TestAssistantFinancialPlanWithoutRecordsAndStrictArguments(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	if err := app.Store().Load(store.Dataset{Settings: store.Settings{BaseCurrency: "USD"}}); err != nil {
		t.Fatal(err)
	}
	tool := assistantFinanceTestTool(t, agToolsFinancialPlan(app), "assess_financial_plan")
	if result := assistantFinancialPlanResult(t, tool); !result.Empty || len(result.Steps) != 0 {
		t.Fatal("a household without accounts was judged", result)
	}
	for _, raw := range []string{"null", "[]", "{bad", `{"framework":"ramsey"}`, "{} {}"} {
		if out := tool.run(json.RawMessage(raw)); !strings.Contains(out, `"error"`) || strings.Contains(out, `"assessment"`) {
			t.Fatal("invalid/override arguments accepted", raw, out)
		}
	}
}
