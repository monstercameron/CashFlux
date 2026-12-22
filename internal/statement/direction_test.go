// SPDX-License-Identifier: MIT

package statement

import (
	"slices"
	"testing"
)

func amounts(t *testing.T, text string) ([]int64, []RowError) {
	t.Helper()
	st, err := Parse(text, 2)
	if err != nil {
		t.Fatal(err)
	}
	got := []int64{}
	for _, row := range st.Rows {
		got = append(got, row.Amount)
	}
	return got, st.Errors
}

// Mint wrote no minus sign and kept the direction in "Transaction Type":
// https://beancount.io/tools/csv-to-beancount/mint.md (#659).
func TestAColumnForTheDirectionSignsAmountsWithoutASign(t *testing.T) {
	for name, tc := range map[string]struct {
		text   string
		want   []int64
		errors int
	}{
		"Mint": {"Date,Description,Original Description,Amount,Transaction Type,Category,Account Name\n" +
			"6/15/2026,Market,MARKET 12,45.10,debit,Groceries,Checking\n" +
			"6/16/2026,Employer,ACME PAYROLL,1200.00,credit,Paycheck,Checking\n", []int64{-4510, 120000}, 0},
		"a column for both words before the amount": {"Date,Debit/Credit,Amount,Memo\n2026-06-15,DR,45.10,Market\n2026-06-16,CR,12.00,Refund\n", []int64{-4510, 1200}, 0},
		"an indicator after the amount":             {"Date,Memo,Amount,Credit Debit Indicator\n2026-06-15,Market,45.10,DBIT\n2026-06-16,Refund,12.00,CRDT\n", []int64{-4510, 1200}, 0},
		"amounts with signs": {"Date,Description,Type,Amount\n2026-06-15,Market,Sale,-45.10\n" +
			"2026-06-16,Payment thank you,Payment,500.00\n2026-06-17,Correction,Fee,3.00\n", []int64{-4510, 50000, 300}, 0},
		"a word that says nothing":              {"Date,Description,Type,Amount\n2026-06-15,Market,Debit,45.10\n2026-06-16,Something,Transfer,7.00\n", []int64{-4510}, 1},
		"no word that says anything":            {"Date,Description,Type,Amount\n2026-06-15,Market,Card,45.10\n", []int64{4510}, 0},
		"a column with signed amounts for both": {"Date,Description,Debit/Credit\n2026-06-15,Market,-45.10\n2026-06-16,Refund,12.00\n", []int64{-4510, 1200}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			got, errors := amounts(t, tc.text)
			if !slices.Equal(got, tc.want) || len(errors) != tc.errors {
				t.Errorf("got %v with errors %v, want %v with %d", got, errors, tc.want, tc.errors)
			}
		})
	}
}

func TestTheCurrencyOfARowIsKept(t *testing.T) {
	st, err := Parse("Date,Description,Amount,Currency\n2026-06-15,Hotel,-80.00,eur\n2026-06-16,Taxi,-9.00,\n2026-06-17,Bus,-2.00,cash\n", 2)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"EUR", "", ""} {
		if got := st.Rows[i].Currency; got != want {
			t.Errorf("row %d has currency %q, want %q", i+1, got, want)
		}
	}
}
