// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions

import (
	"net/url"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMovedTransferURLOmitsPayeeAndNote(t *testing.T) {
	amt := money.New(125_50, "USD")
	day := time.Date(2026, time.March, 14, 0, 0, 0, 0, time.UTC)
	got := movedTransferURL(entry{Draft: transactions.Draft{
		Amount:    &amt,
		AccountID: "checking",
		Day:       day,
		Payee:     "Secret Payee",
		Note:      "Private note",
	}})
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parse %q: %v", got, err)
	}
	if u.Path != "/accounts" {
		t.Fatalf("path = %q, want /accounts", u.Path)
	}
	q := u.Query()
	if q.Get("open") != "transfer" || q.Get("amount") != "125.50" || q.Get("account") != "checking" || q.Get("day") != "2026-03-14" {
		t.Errorf("query = %v", q)
	}
	if q.Get("payee") != "" || q.Get("note") != "" {
		t.Errorf("URL leaked payee/note: %v", q)
	}
	if len(q) != 4 {
		t.Errorf("unexpected extra query params: %v", q)
	}
}
