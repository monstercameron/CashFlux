// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

// DebtsUnsynced reports whether sync is on and has not brought what other devices sent since the app was
// opened. It is accounts.DebtQuery.Unsynced. The app sets it.
var DebtsUnsynced = func() bool { return false }

// DebtNotice says what a person will notice about converted debts: other balances, and months that
// count differently. It names those that could not be converted, whose balances can still be wrong. It
// is empty when there is nothing to notice.
func DebtNotice(converted, failed []accounts.DebtRepairRow) string {
	const named = 3
	var lines []string
	months := map[int64]bool{}
	more := 0
	for _, row := range converted {
		for _, m := range row.Months {
			months[m.Month.Unix()] = true
		}
		if row.Before == row.After {
			continue
		}
		if len(lines) == named {
			more++
			continue
		}
		key := "accounts.debtRaised"
		if row.After.Amount > row.Before.Amount {
			key = "accounts.debtLowered"
		}
		was := debtText(row.Before)
		if row.Before.IsNegative() && row.After.IsNegative() {
			was = amountText(row.Before)
		}
		lines = append(lines, T(key, row.Account, debtText(row.After), was))
	}
	if more > 0 {
		lines = append(lines, TN("accounts.debtMoreOne", "accounts.debtMore", more))
	}
	if len(months) > 0 {
		lines = append(lines, TN("accounts.debtMonthsOne", "accounts.debtMonths", len(months)))
	}
	if len(lines) > 0 {
		lines = append(lines, T("accounts.debtCopy"))
	}
	switch more := len(failed) - 1; {
	case more == 0:
		lines = append(lines, T("accounts.debtFailed", failed[0].Account))
	case more == 1:
		lines = append(lines, T("accounts.debtFailedTwo", failed[0].Account, failed[1].Account))
	case more > 1:
		lines = append(lines, T("accounts.debtFailedMore", failed[0].Account, more))
	}
	return strings.Join(lines, " ")
}

// debtText writes a balance of a debt: "$720.00 owed".
func debtText(balance money.Money) string {
	key := "accounts.debtOwed"
	if balance.Amount > 0 {
		key = "accounts.debtCredit"
	}
	return T(key, amountText(balance))
}

func amountText(balance money.Money) string {
	size := balance.Abs()
	return money.FormatAccounting(size.Amount, currency.Decimals(size.Currency), currency.Symbol(size.Currency))
}
