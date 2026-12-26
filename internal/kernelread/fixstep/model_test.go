// SPDX-License-Identifier: MIT

package fixstep_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/money"
)

func stateCode(s fixstep.State) int64 {
	switch s {
	case fixstep.Done:
		return 0
	case fixstep.ToDo:
		return 1
	case fixstep.Ask:
		return 2
	case fixstep.FindOut:
		return 3
	case fixstep.Unknown:
		return 4
	case fixstep.NoEnd:
		return 5
	default:
		return -1
	}
}

func kindCode(k fixstep.StepKind) int64 {
	switch k {
	case fixstep.Deductibles:
		return 0
	case fixstep.Match:
		return 1
	case fixstep.ExpensiveDebt:
		return 2
	case fixstep.AllDebts:
		return 3
	case fixstep.CheapDebt:
		return 4
	case fixstep.Home:
		return 5
	case fixstep.Starter:
		return 6
	case fixstep.Reserve:
		return 7
	case fixstep.RothAndHealth:
		return 8
	case fixstep.Limits:
		return 9
	case fixstep.Quarter:
		return 10
	case fixstep.Fifteen:
		return 11
	case fixstep.Ahead:
		return 12
	case fixstep.College:
		return 13
	case fixstep.Give:
		return 14
	default:
		return -1
	}
}

func decodeAnswer(v int64) fixstep.Answer {
	switch v {
	case 1:
		return fixstep.Yes
	case 2:
		return fixstep.No
	case 3:
		return fixstep.Unsure
	case 4:
		return fixstep.NotMine
	default:
		return fixstep.Open
	}
}

func debtSlotID(debts []fixstep.Debt, idx int) int64 {
	if idx >= len(debts) {
		return -1
	}
	id := debts[idx].AccountID
	if !strings.HasPrefix(id, "d") {
		return -2
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(id, "d"), 10, 64)
	if err != nil {
		return -2
	}
	return n
}

func debtBaseSum(debts []fixstep.Debt) int64 {
	var total int64
	for _, d := range debts {
		if d.Owed.Currency == "USD" {
			total += d.Owed.Amount
		}
	}
	return total
}

func debtAccount(id string, amt, apr, kind int64) (domain.Account, bool) {
	if amt <= 0 {
		return domain.Account{}, false
	}
	var acct domain.Account
	switch kind {
	case 0:
		acct = account(id, domain.ClassAsset, domain.TypeChecking, -amt)
	case 1:
		acct = account(id, domain.ClassLiability, domain.TypeLoan, -amt)
	case 2:
		acct = account(id, domain.ClassLiability, domain.TypeMortgage, -amt)
	case 3:
		acct = domain.Account{
			ID: id, Name: id, Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "JPY", OpeningBalance: money.New(-amt, "JPY"),
		}
	}
	if kind != 0 && apr >= 0 {
		acct = acct.WithRateAPR(float64(apr) / 100.0)
	}
	return acct, true
}

func stepByKind(book fixstep.Book, kind fixstep.StepKind) fixstep.Step {
	for _, s := range book.Steps {
		if s.Kind == kind {
			return s
		}
	}
	return fixstep.Step{}
}

// TestFixPlanMatchesTheProvedModel checks every row emitted by formal/lean/generate/FixPlan.lean
// against fixstep.Read and Book.ToDo across both plans, savings targets/shortfalls/tenths, debt
// classification/ranking/conservation, and whole-plan progression.
func TestFixPlanMatchesTheProvedModel(t *testing.T) {
	path := filepath.Join("..", "..", "..", "formal", "lean", "vectors", "fix-plan.tsv")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("fix-plan.tsv has only %d lines, want at least 1000", len(lines))
	}

	for lineIdx, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != 40 {
			t.Fatalf("line %d has %d fields, want 40", lineIdx+1, len(parts))
		}
		v := make([]int64, 40)
		for j, part := range parts {
			if v[j], err = strconv.ParseInt(part, 10, 64); err != nil {
				t.Fatalf("line %d field %d: %v", lineIdx+1, j, err)
			}
		}

		planKind := fixstep.OrderOfOperations
		if v[0] == 1 {
			planKind = fixstep.BabySteps
		}
		orderMode := v[1]
		cashCents := v[2]
		cashComplete := v[3] == 1
		monthCost := v[4]

		f := kerneltest.New(t)
		f.Store.Write(t, "appkv", fixstep.PlanKey, string(planKind))
		switch orderMode {
		case 1:
			f.Store.Write(t, "appkv", kernelread.DebtPlanKey, `{"defaultStrategy":"avalanche"}`)
		case 2:
			f.Store.Write(t, "appkv", kernelread.DebtPlanKey, `{"defaultStrategy":"snowball"}`)
		}

		accounts := []domain.Account{
			account("checking", domain.ClassAsset, domain.TypeChecking, cashCents),
		}
		if !cashComplete {
			accounts = append(accounts, domain.Account{
				ID: "yen-cash", Name: "yen-cash", Class: domain.ClassAsset, Type: domain.TypeSavings,
				Currency: "JPY", OpeningBalance: money.New(5000, "JPY"),
			})
		}
		for i := range 3 {
			base := 5 + 3*i
			if acct, ok := debtAccount("d"+strconv.Itoa(i), v[base], v[base+1], v[base+2]); ok {
				accounts = append(accounts, acct)
			}
		}
		kerneltest.Seed(t, f, kernel.Accounts, accounts...)

		txns := make([]domain.Transaction, 0, 6)
		for i, month := range []time.Time{on(0, 1), on(1, 1), on(2, 1)} {
			tag := strconv.Itoa(i)
			txns = append(txns,
				domain.Transaction{ID: "spend-" + tag, AccountID: "checking", Date: month, Amount: usd(-monthCost)},
				domain.Transaction{ID: "pay-" + tag, AccountID: "checking", Date: month, Amount: usd(monthCost)},
			)
		}
		kerneltest.Seed(t, f, kernel.Transactions, txns...)

		writeAns := func(kind fixstep.StepKind, code int64) {
			if ans := decodeAnswer(code); ans != fixstep.Open {
				f.Store.Write(t, "appkv", fixstep.AnswerKey(kind), string(ans))
			}
		}
		if planKind == fixstep.BabySteps {
			writeAns(fixstep.Fifteen, v[14])
			writeAns(fixstep.College, v[15])
		} else {
			writeAns(fixstep.Deductibles, v[14])
			writeAns(fixstep.Match, v[15])
			writeAns(fixstep.RothAndHealth, v[16])
			writeAns(fixstep.Limits, v[17])
			writeAns(fixstep.Quarter, v[16])
			writeAns(fixstep.Ahead, v[17])
		}

		book := query(t, f, fixstep.Read)

		reserve := stepByKind(book, fixstep.Reserve)
		if reserve.Savings == nil || reserve.Savings.Target == nil {
			t.Fatalf("line %d: Reserve missing savings/target: %+v", lineIdx+1, reserve)
		}
		gotResShort := int64(0)
		if reserve.Savings.Short != nil {
			gotResShort = reserve.Savings.Short.Amount
		}
		if reserve.Savings.Target.Amount != v[18] || gotResShort != v[19] ||
			int64(reserve.Savings.Percent) != v[20] || reserve.Savings.Tenths != v[21] ||
			stateCode(reserve.State) != v[22] {
			t.Fatalf("line %d: Reserve got target=%d short=%d pct=%d tenths=%d state=%d; want %d %d %d %d %d",
				lineIdx+1, reserve.Savings.Target.Amount, gotResShort, reserve.Savings.Percent,
				reserve.Savings.Tenths, stateCode(reserve.State), v[18], v[19], v[20], v[21], v[22])
		}

		if planKind == fixstep.BabySteps {
			starter := stepByKind(book, fixstep.Starter)
			if starter.Savings == nil || starter.Savings.Target == nil {
				t.Fatalf("line %d: Starter missing savings/target: %+v", lineIdx+1, starter)
			}
			gotStShort := int64(0)
			if starter.Savings.Short != nil {
				gotStShort = starter.Savings.Short.Amount
			}
			if gotStShort != v[23] || int64(starter.Savings.Percent) != v[24] || stateCode(starter.State) != v[25] {
				t.Fatalf("line %d: Starter got short=%d pct=%d state=%d; want %d %d %d",
					lineIdx+1, gotStShort, starter.Savings.Percent, stateCode(starter.State), v[23], v[24], v[25])
			}
		}

		pKind, sKind := fixstep.ExpensiveDebt, fixstep.CheapDebt
		if planKind == fixstep.BabySteps {
			pKind, sKind = fixstep.AllDebts, fixstep.Home
		}
		pStep, sStep := stepByKind(book, pKind), stepByKind(book, sKind)
		if stateCode(pStep.State) != v[26] || stateCode(sStep.State) != v[27] {
			t.Fatalf("line %d: debt states got primary=%d secondary=%d; want %d %d",
				lineIdx+1, stateCode(pStep.State), stateCode(sStep.State), v[26], v[27])
		}
		for i := range 3 {
			if got := debtSlotID(pStep.Debts, i); got != v[28+i] {
				t.Fatalf("line %d: primary debt slot %d got %d, want %d (debts=%+v)", lineIdx+1, i, got, v[28+i], pStep.Debts)
			}
			if got := debtSlotID(sStep.Debts, i); got != v[31+i] {
				t.Fatalf("line %d: secondary debt slot %d got %d, want %d (debts=%+v)", lineIdx+1, i, got, v[31+i], sStep.Debts)
			}
		}
		if gotP, gotS := debtBaseSum(pStep.Debts), debtBaseSum(sStep.Debts); gotP != v[34] || gotS != v[35] {
			t.Fatalf("line %d: debt base sums got primary=%d secondary=%d; want %d %d", lineIdx+1, gotP, gotS, v[34], v[35])
		}

		gotTodo := int64(-1)
		if step, ok := book.ToDo(); ok {
			gotTodo = kindCode(step.Kind)
		}
		if int64(book.Now) != v[36] || int64(book.Done) != v[37] || int64(book.Questions) != v[38] || gotTodo != v[39] {
			t.Fatalf("line %d: plan progress got now=%d done=%d questions=%d todo=%d; want %d %d %d %d",
				lineIdx+1, book.Now, book.Done, book.Questions, gotTodo, v[36], v[37], v[38], v[39])
		}
	}
}
