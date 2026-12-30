// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package loans_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/loans"
)

// behind is the example household with a loan whose last payment was not made.
type behind struct {
	loans.API
	canEdit bool
}

func (b behind) Page(ctx context.Context, view loans.View) (loans.Page, error) {
	p, err := b.API.Page(ctx, view)
	p.CanEdit = b.canEdit
	row := &p.Loans[0]
	late := loans.Late{BillID: row.AccountID, ToDebt: true, DebtID: row.AccountID, Name: row.Name, Day: p.Today.AddDate(0, 0, -9), Amount: money.New(320_00, "USD")}
	row.Late, p.Late = []loans.Late{late}, []loans.Late{late}
	if p.Loan != nil && p.Loan.Next != nil {
		p.Loan.Next.Day = late.Day
	}
	return p, err
}

func TestALatePayment(t *testing.T) {
	for _, canEdit := range []bool{true, false} {
		area := behind{page.Example(), canEdit}
		list, err := area.Page(t.Context(), loans.View{})
		if err != nil {
			t.Fatal(err)
		}
		s := open(t, area, "")
		says(t, s, "$320 on "+list.Loans[0].Name+" was due ", "Late: $320 was due ")
		var ends string
		for _, l := range list.Loans {
			if l.State == loans.Ends {
				ends = l.AccountID
			}
		}
		says(t, open(t, area, "&account="+ends), "$320 on ", " was due ", ", due since ")
	}
}
