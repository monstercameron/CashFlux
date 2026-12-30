// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReconciliationAfterEffects(t *testing.T) {
	openOne := []accounts.StatementRow{{ID: "t1"}}
	openTwo := []accounts.StatementRow{{ID: "t1"}, {ID: "t2"}}

	cases := []struct {
		name string
		rec  accounts.Reconciliation
		call func(accounts.Reconciliation) accounts.AfterEffect
		want accounts.AfterEffect
	}{
		{
			name: "not compared stays empty",
			rec:  accounts.Reconciliation{Today: usd(100_00), After: usd(90_00), Open: openOne},
			call: accounts.Reconciliation.AfterFinish,
		},
		{
			name: "unchanged balance stays empty",
			rec:  accounts.Reconciliation{Compared: true, Today: usd(100_00), After: usd(100_00), Open: openOne},
			call: accounts.Reconciliation.AfterFinish,
		},
		{
			name: "asset holds with open payments",
			rec:  accounts.Reconciliation{Compared: true, Today: usd(100_00), After: usd(80_00), Open: openTwo},
			call: accounts.Reconciliation.AfterFinish,
			want: accounts.AfterEffect{Standing: accounts.Standing{Kind: accounts.Holds, Amount: usd(80_00)}, Reason: accounts.AfterOpen, Open: 2},
		},
		{
			name: "asset overdrawn when replacing correction",
			rec:  accounts.Reconciliation{Compared: true, Today: usd(10_00), AfterAdjust: usd(-25_00), ReplacingCorrections: true},
			call: accounts.Reconciliation.AfterAdjusting,
			want: accounts.AfterEffect{Standing: accounts.Standing{Kind: accounts.BelowZero, Amount: usd(25_00)}, Reason: accounts.AfterReplaced},
		},
		{
			name: "debt owes with open payment",
			rec:  accounts.Reconciliation{Compared: true, Debt: true, Today: usd(-100_00), AfterAdjust: usd(-140_00), Open: openOne},
			call: accounts.Reconciliation.AfterAdjusting,
			want: accounts.AfterEffect{Standing: accounts.Standing{Kind: accounts.Owes, Amount: usd(140_00)}, Reason: accounts.AfterOpen, Open: 1},
		},
		{
			name: "debt in favor when replacing correction",
			rec:  accounts.Reconciliation{Compared: true, Debt: true, Today: usd(-20_00), After: usd(15_00), ReplacingCorrections: true},
			call: accounts.Reconciliation.AfterFinish,
			want: accounts.AfterEffect{Standing: accounts.Standing{Kind: accounts.InFavor, Amount: usd(15_00)}, Reason: accounts.AfterReplaced},
		},
		{
			name: "accepting ignores open payments and uses replaced when present",
			rec:  accounts.Reconciliation{Compared: true, Today: usd(1_000_00), After: usd(1_060_00), Open: openOne, ReplacingCorrections: true},
			call: accounts.Reconciliation.AfterAccepting,
			want: accounts.AfterEffect{Standing: accounts.Standing{Kind: accounts.Holds, Amount: usd(1_060_00)}, Reason: accounts.AfterReplaced},
		},
		{
			name: "accepting with open payments and no replaced correction stays empty",
			rec:  accounts.Reconciliation{Compared: true, Today: usd(1_000_00), After: usd(960_00), Open: openOne},
			call: accounts.Reconciliation.AfterAccepting,
		},
		{
			name: "debt zero after balance reads as owes zero",
			rec:  accounts.Reconciliation{Compared: true, Debt: true, Today: usd(-50_00), After: money.New(0, "USD"), ReplacingCorrections: true},
			call: accounts.Reconciliation.AfterFinish,
			want: accounts.AfterEffect{Standing: accounts.Standing{Kind: accounts.Owes, Amount: money.New(0, "USD")}, Reason: accounts.AfterReplaced},
		},
		{
			name: "loan adjustment recalculating later interest reports AfterInterest",
			rec:  accounts.Reconciliation{Compared: true, Debt: true, Today: usd(-9_348_50), AfterAdjust: usd(-9_147_50), AdjustInterestMonths: 1},
			call: accounts.Reconciliation.AfterAdjusting,
			want: accounts.AfterEffect{Standing: accounts.Standing{Kind: accounts.Owes, Amount: usd(9_147_50)}, Reason: accounts.AfterInterest, InterestMonths: 1},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.call(tc.rec); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestReconciliationReadyToFinish(t *testing.T) {
	row := []accounts.StatementRow{{ID: "t1"}}
	cases := []struct {
		name string
		rec  accounts.Reconciliation
		want bool
	}{
		{"matches with nothing open", accounts.Reconciliation{Matches: true}, true},
		{"does not match", accounts.Reconciliation{Matches: false}, false},
		{"has open rows", accounts.Reconciliation{Matches: true, Open: row}, false},
		{"keeping corrections with ticked rows needs review", accounts.Reconciliation{Matches: true, KeepingCorrections: true, Ticked: row}, false},
		{"keeping corrections with no ticked rows", accounts.Reconciliation{Matches: true, KeepingCorrections: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.rec.ReadyToFinish(); got != tc.want {
				t.Errorf("ReadyToFinish() = %v, want %v", got, tc.want)
			}
		})
	}
}
