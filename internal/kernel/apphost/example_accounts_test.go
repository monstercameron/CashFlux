// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestAccountsOfTheExample checks the balance and the cleared balance of every account against sums of
// its own, and the whole page against what is recorded.
func TestAccountsOfTheExample(t *testing.T) {
	e := theExample(t)
	api := accounts.New(e.Kernel)
	page, err := api.Page(t.Context(), accounts.View{By: accounts.ByKind, Archived: true})
	if err != nil {
		t.Fatal(err)
	}
	records := map[string]domain.Account{}
	for _, account := range e.Accounts {
		records[account.ID] = account
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "%d accounts, %s\n", page.Accounts, page.Opening.Case)
	seen := 0
	check := func(row accounts.Row) {
		seen++
		account := records[row.AccountID]
		sum := money.New(e.balance(account, e.tomorrow, nil), account.Currency)
		cleared := money.New(e.balance(account, e.tomorrow, func(one domain.Transaction) bool { return one.Cleared }), account.Currency)
		if row.Amount == nil || row.Amount.Currency != sum.Currency || row.Amount.Amount != sum.Amount && row.Amount.Amount != -sum.Amount {
			t.Errorf("%s has %v, and its transactions add up to %v", row.Name, row.Amount, sum)
			return
		}
		statement, err := api.Reconciliation(t.Context(), row.AccountID, nil)
		if err != nil && !account.Archived {
			t.Errorf("%s: %v", row.Name, err)
		}
		if err == nil && statement.Cleared.Amount != cleared.Amount && statement.Cleared.Amount != -cleared.Amount {
			t.Errorf("%s has %v cleared, and its transactions add up to %v", row.Name, statement.Cleared, cleared)
		}
		fmt.Fprintf(&out, "    %s: %v, cleared %v", row.Name, *row.Amount, statement.Cleared)
		if row.InBase != nil {
			fmt.Fprintf(&out, ", worth %v", *row.InBase)
		}
		fmt.Fprintf(&out, ", checked %s, old %t, left out %t, in favor %t, %q\n", day(row.Checked), row.Old, row.LeftOut, row.InFavor, row.Worst)
	}
	for _, side := range page.Sides {
		fmt.Fprintf(&out, "%s %s\n", side.Kind, total(*side.Total))
		for _, group := range side.Groups {
			fmt.Fprintf(&out, "  %s", group.Kind)
			if group.Total != nil {
				fmt.Fprintf(&out, " %s", total(*group.Total))
			}
			out.WriteByte('\n')
			for _, row := range group.Rows {
				check(row)
			}
		}
	}
	out.WriteString("put away\n")
	for _, row := range page.Archived {
		check(row)
	}
	if seen != len(e.Accounts) {
		t.Errorf("%d of %d accounts are on the page", seen, len(e.Accounts))
	}
	for _, concern := range page.Concerns {
		fmt.Fprintf(&out, "%s: %s %v\n", concern.Kind, concern.Account, concern.Amount)
	}
	compareWithRecorded(t, "accounts.txt", &out)
}

// TestThePagesAgreeOnTheExample checks that the pages that show the same figure show the same one.
func TestThePagesAgreeOnTheExample(t *testing.T) {
	e := theExample(t)
	own, owe := e.sheet(t, e.tomorrow)
	worth, err := networth.New(e.Kernel).Page(t.Context(), networth.View{Months: 1, Adjustment: corrected})
	if err != nil {
		t.Fatal(err)
	}
	home, err := dashboard.New(e.Kernel).Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	list, err := accounts.New(e.Kernel).Page(t.Context(), accounts.View{})
	if err != nil {
		t.Fatal(err)
	}
	debts, err := debt.New(e.Kernel).Page(t.Context(), debt.View{})
	if err != nil {
		t.Fatal(err)
	}
	owned, owedInAll := int64(0), int64(0)
	for _, share := range list.Own {
		owned += share.Amount.Amount
	}
	for _, share := range list.Owe {
		owedInAll += share.Amount.Amount
	}
	for name, figures := range map[string][2]int64{
		"Net worth, owned":         {worth.Own.Total.Amount.Amount, own},
		"Net worth, owed":          {worth.Owe.Total.Amount.Amount, owe},
		"Accounts, owned":          {owned, own},
		"Accounts, owed":           {owedInAll, owe},
		"Debt, planned and not":    {debts.Planned.Total.Amount.Amount + debts.Outside.Total.Amount.Amount, owe},
		"Home and Net worth, cash": {home.Spendable.Cash.Amount.Amount, worth.Reserve.Cash.Amount},
	} {
		if figures[0] != figures[1] {
			t.Errorf("%s: %d, expected %d", name, figures[0], figures[1])
		}
	}
}
