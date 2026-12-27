// SPDX-License-Identifier: MIT

package debtpay

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDebtPayMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-pay.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	period := Period{
		ID:    "p1",
		Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}
	when := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)

	lines := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); lines++ {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 17 {
			t.Fatalf("debt-pay.tsv line %d has %d fields, want 17", lines+1, len(fields))
		}
		var v [17]int64
		for i, f := range fields {
			v[i], err = strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", lines+1, i+1, err)
			}
		}
		kind, payAmt, bal, aprBps := v[0], v[1], v[2], v[3]
		sp, si, sf, se := v[4], v[5], v[6], v[7]
		wantPrin, wantInt, wantFees, wantEscrow, wantOver := v[8], v[9], v[10], v[11], v[12]
		wantAggCash, wantAggPrin, wantAggInt, wantAggFees := v[13], v[14], v[15], v[16]

		pay := Payment{TxnID: "t1", Date: when, AmountMinor: payAmt, Currency: "USD"}
		var got Allocation
		var classified []ClassifiedPayment

		switch kind {
		case 0:
			loan := Loan{AccountID: "l1", Kind: AccountLoan, BalanceMinor: bal, APRBasisPoints: aprBps, HasAPR: true}
			got, err = Allocate(pay, loan, nil)
			if err != nil {
				t.Fatalf("line %d amortized Allocate: %v", lines+1, err)
			}
			cardAlloc, err := Allocate(pay, Loan{AccountID: "c1", Kind: AccountCard, BalanceMinor: bal}, nil)
			if err != nil {
				t.Fatalf("line %d companion card Allocate: %v", lines+1, err)
			}
			classified = []ClassifiedPayment{
				{TxnID: "t1", DebtAccountID: "l1", Date: when, Currency: "USD", Allocation: got},
				{TxnID: "t2", DebtAccountID: "c1", Date: when, Currency: "USD", Allocation: cardAlloc},
			}
		case 1:
			card := Loan{AccountID: "c1", Kind: AccountCard, BalanceMinor: bal}
			got, err = Allocate(pay, card, nil)
			if err != nil {
				t.Fatalf("line %d card Allocate: %v", lines+1, err)
			}
			classified = []ClassifiedPayment{
				{TxnID: "t1", DebtAccountID: "c1", Date: when, Currency: "USD", Allocation: got},
			}
		case 2:
			loan := Loan{AccountID: "l1", Kind: AccountLoan, BalanceMinor: bal}
			stmt := &Split{PrincipalMinor: sp, InterestMinor: si, FeesMinor: sf, EscrowMinor: se}
			got, err = Allocate(pay, loan, stmt)
			if err != nil {
				t.Fatalf("line %d statement Allocate: %v", lines+1, err)
			}
			cardAlloc, err := Allocate(pay, Loan{AccountID: "c1", Kind: AccountCard, BalanceMinor: bal}, nil)
			if err != nil {
				t.Fatalf("line %d companion card Allocate: %v", lines+1, err)
			}
			classified = []ClassifiedPayment{
				{TxnID: "t1", DebtAccountID: "l1", Date: when, Currency: "USD", Allocation: got},
				{TxnID: "t2", DebtAccountID: "c1", Date: when, Currency: "USD", Allocation: cardAlloc},
			}
		default:
			t.Fatalf("line %d unexpected kind %d", lines+1, kind)
		}

		if got.PrincipalMinor != wantPrin || got.InterestMinor != wantInt ||
			got.FeesMinor != wantFees || got.EscrowMinor != wantEscrow ||
			got.OverpaymentMinor != wantOver || got.Overpayment != (wantOver > 0) {
			t.Fatalf("line %d: Allocate = %+v, want prin=%d int=%d fees=%d escrow=%d over=%d",
				lines+1, got, wantPrin, wantInt, wantFees, wantEscrow, wantOver)
		}

		totals, err := Aggregate(classified, []Period{period})
		if err != nil || len(totals) != 1 {
			t.Fatalf("line %d: Aggregate = (%+v, %v)", lines+1, totals, err)
		}
		gotAgg := totals[0]
		if gotAgg.CashPaidMinor != wantAggCash || gotAgg.PrincipalMinor != wantAggPrin ||
			gotAgg.InterestMinor != wantAggInt || gotAgg.FeesMinor != wantAggFees {
			t.Fatalf("line %d: Aggregate = %+v, want cash=%d prin=%d int=%d fees=%d",
				lines+1, gotAgg, wantAggCash, wantAggPrin, wantAggInt, wantAggFees)
		}
	}
	if lines < 1000 {
		t.Fatalf("debt-pay.tsv has only %d lines, want >= 1000", lines)
	}
}
