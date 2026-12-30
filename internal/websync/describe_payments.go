// SPDX-License-Identifier: MIT

package websync

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

// namingPayments adds the names of all payments to a dropped change that was about several of them, oldest first:
// the name of the first one alone would hide the others. A change that is about something else, such as the category
// that was deleted, keeps the name of that.
func namingPayments(dc settings.DroppedChange, e auditlog.Entry, datasets ...store.Dataset) settings.DroppedChange {
	var payments []domain.Transaction
	for _, c := range e.Changes {
		switch c.Table {
		case "transactions":
			t := paymentOf(c, datasets...)
			if repay.IsShare(t.AccountID, t.ID) {
				continue // it goes with the payment of its loan
			}
			t.Payee = cmp.Or(t.Payee, t.Desc, c.Name, lookupRecordName("accounts", t.AccountID, datasets...))
			at := slices.IndexFunc(payments, func(p domain.Transaction) bool {
				return t.TransferGroupID != "" && p.TransferGroupID == t.TransferGroupID
			})
			if at < 0 { // the two sides of a transfer are one payment
				payments = append(payments, t)
			}
		case "appkv", "settingskv":
		default:
			if !strings.HasPrefix(e.Command, "transactions.") {
				return dc
			}
		}
	}
	if len(payments) < 2 {
		return dc
	}
	slices.SortStableFunc(payments, func(a, b domain.Transaction) int { return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.ID, b.ID)) })
	dc.Count = len(payments)
	for _, t := range payments {
		dc.Payments = append(dc.Payments, t.Payee)
	}
	return dc
}

// paymentOf returns the payment that a change was about, as somebody still has it or as it was deleted.
func paymentOf(c auditlog.RecordChange, datasets ...store.Dataset) domain.Transaction {
	for _, ds := range datasets {
		if at := slices.IndexFunc(ds.Transactions, func(t domain.Transaction) bool { return t.ID == c.ID }); at >= 0 {
			return ds.Transactions[at]
		}
	}
	t := domain.Transaction{}
	_ = json.Unmarshal(c.Record, &t) // without its values only the name is known
	t.ID = c.ID
	return t
}

// withDrops adds those changes to a list that it does not name yet.
func withDrops(list, more []settings.DroppedChange) []settings.DroppedChange {
	for _, dc := range more {
		if !slices.ContainsFunc(list, func(told settings.DroppedChange) bool { return sameDrop(told, dc) }) {
			list = append(list, dc)
		}
	}
	return list
}

func sameDrop(a, b settings.DroppedChange) bool { return reflect.DeepEqual(a, b) }
