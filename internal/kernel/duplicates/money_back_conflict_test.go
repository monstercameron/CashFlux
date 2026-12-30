// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func moneyBackQuestion(t *testing.T, c duplicates.Comparison) duplicates.Question {
	t.Helper()
	at := slices.IndexFunc(c.Questions, func(q duplicates.Question) bool { return q.Field == duplicates.FieldMoneyBack })
	if at < 0 {
		t.Fatalf("expected FieldMoneyBack question, got %+v", c.Questions)
	}
	return c.Questions[at]
}

func moneyBackLine(c duplicates.Comparison) (duplicates.Line, bool) {
	at := slices.IndexFunc(c.Lines, func(l duplicates.Line) bool { return l.Field == duplicates.FieldMoneyBack })
	if at < 0 {
		return duplicates.Line{}, false
	}
	return c.Lines[at], true
}

func TestMoneyBackConflictChoicesAndUndo(t *testing.T) {
	refund := func(id string, src domain.TxnSource, doc string, back bool) domain.Transaction {
		return domain.Transaction{
			ID: id, AccountID: "chk", Payee: "Store", Date: day(10),
			Amount: usd(40_00), Source: src, SourceDocID: doc, MoneyBack: back,
		}
	}
	cases := []struct {
		name      string
		manual    bool
		imported  bool
		pick      string
		wantFinal bool
		wantKeep  string
	}{
		{"manual income, file money back, default keeps money back", false, true, "", true, "typed"},
		{"manual income, file money back, pick income", false, true, "typed", false, "typed"},
		{"manual income, file money back, pick money back", false, true, "filed", true, "typed"},
		{"manual money back, file income, default keeps money back", true, false, "", true, "typed"},
		{"manual money back, file income, pick income", true, false, "filed", false, "typed"},
		{"manual money back, file income, pick money back", true, false, "typed", true, "typed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, api := household(t,
				refund("typed", domain.TxnSourceManual, "", tc.manual),
				refund("filed", domain.TxnSourceImported, "march", tc.imported),
			)
			c := compare(t, api, "typed")
			q := moneyBackQuestion(t, c)
			if len(q.Options) != 2 || q.Options[0].Value.On == nil || !*q.Options[0].Value.On {
				t.Fatalf("unexpected FieldMoneyBack question: %+v", q)
			}
			line, ok := moneyBackLine(c)
			if !ok || line.Match != duplicates.MatchDiffers {
				t.Fatalf("expected differing FieldMoneyBack line, got %+v (ok=%v)", line, ok)
			}
			var right map[duplicates.Field]string
			if tc.pick != "" {
				right = map[duplicates.Field]string{duplicates.FieldMoneyBack: tc.pick}
			}
			rows, rec := merge(t, f, api, "typed", right)
			wantRows(t, rows, tc.wantKeep)
			if got := rows[tc.wantKeep].MoneyBack; got != tc.wantFinal {
				t.Fatalf("merged MoneyBack = %v, want %v", got, tc.wantFinal)
			}
			if _, err := f.Undo(t.Context(), rec); err != nil {
				t.Fatalf("Undo: %v", err)
			}
			restored := map[string]domain.Transaction{}
			for _, row := range kerneltest.All(t, f, kernel.Transactions) {
				restored[row.ID] = row
			}
			wantRows(t, restored, "typed", "filed")
			if restored["typed"].MoneyBack != tc.manual || restored["filed"].MoneyBack != tc.imported {
				t.Fatalf("after Undo got typed=%v filed=%v, want %v %v", restored["typed"].MoneyBack, restored["filed"].MoneyBack, tc.manual, tc.imported)
			}
		})
	}
}

func TestMoneyBackNoSpuriousQuestionOrLine(t *testing.T) {
	pos := func(id string, src domain.TxnSource, doc string, back bool) domain.Transaction {
		return domain.Transaction{
			ID: id, AccountID: "chk", Payee: "Employer", Date: day(10),
			Amount: usd(100_00), Source: src, SourceDocID: doc, MoneyBack: back,
		}
	}
	t.Run("both income", func(t *testing.T) {
		_, api := household(t, pos("typed", domain.TxnSourceManual, "", false), pos("filed", domain.TxnSourceImported, "march", false))
		c := compare(t, api, "typed")
		if slices.ContainsFunc(c.Questions, func(q duplicates.Question) bool { return q.Field == duplicates.FieldMoneyBack }) {
			t.Fatalf("unexpected FieldMoneyBack question: %+v", c.Questions)
		}
		if line, ok := moneyBackLine(c); ok {
			t.Fatalf("unexpected FieldMoneyBack line for two income rows: %+v", line)
		}
	})
	t.Run("both money back", func(t *testing.T) {
		f, api := household(t, pos("typed", domain.TxnSourceManual, "", true), pos("filed", domain.TxnSourceImported, "march", true))
		c := compare(t, api, "typed")
		if slices.ContainsFunc(c.Questions, func(q duplicates.Question) bool { return q.Field == duplicates.FieldMoneyBack }) {
			t.Fatalf("unexpected FieldMoneyBack question: %+v", c.Questions)
		}
		if line, ok := moneyBackLine(c); !ok || line.Match != duplicates.MatchSame {
			t.Fatalf("expected MatchSame FieldMoneyBack line, got %+v (ok=%v)", line, ok)
		}
		rows, _ := merge(t, f, api, "typed", nil)
		if !rows["typed"].MoneyBack {
			t.Fatal("expected merged row to keep MoneyBack=true when both agree")
		}
	})
	t.Run("transfer and money back file line", func(t *testing.T) {
		line := with(filed("line", 12), func(t *domain.Transaction) {
			t.AccountID, t.Payee, t.Amount, t.MoneyBack = "sav", "DEPOSIT", usd(12_00), true
		})
		_, api := household(t, append(moved("a", 10, ""), line)...)
		c := compare(t, api, "line")
		if slices.ContainsFunc(c.Questions, func(q duplicates.Question) bool { return q.Field == duplicates.FieldMoneyBack }) {
			t.Fatalf("unexpected FieldMoneyBack question for transfer merge: %+v", c.Questions)
		}
		if slices.ContainsFunc(c.Carried, func(k duplicates.Carried) bool { return k.Field == duplicates.FieldMoneyBack }) {
			t.Fatalf("transfer merge must not promise to carry FieldMoneyBack: %+v", c.Carried)
		}
	})
}
