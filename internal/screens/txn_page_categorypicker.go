// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type txnPageCategoryPickerProps struct {
	App   *appstate.App
	ID    string
	Close func()
}

func formatTxnPickerContext(app *appstate.App, txn domain.Transaction) string {
	label := strings.TrimSpace(txn.Payee)
	if label == "" {
		label = strings.TrimSpace(txn.Note)
	}
	if label == "" {
		label = "Transaction"
	}
	parts := []string{label, fmtMoney(txn.Amount)}
	if !txn.Date.IsZero() {
		parts = append(parts, txn.Date.Format("2006-01-02"))
	}
	if app != nil && txn.AccountID != "" {
		for _, acct := range app.Accounts() {
			if acct.ID == txn.AccountID && strings.TrimSpace(acct.Name) != "" {
				parts = append(parts, strings.TrimSpace(acct.Name))
				break
			}
		}
	}
	return strings.Join(parts, " · ")
}

// The ledger owns a single picker. Rows emit an ID and never subscribe to the
// picker's data revision or construct category options while the picker is closed.
func txnPageCategoryPicker(props txnPageCategoryPickerProps) ui.Node {
	if props.ID == "" || props.App == nil {
		return Fragment()
	}
	txn, ok := props.App.TransactionByID(props.ID)
	if !ok {
		return Fragment()
	}
	return ui.Portal(ui.PortalProps{Target: ui.PortalTarget{Selector: "body"},
		Child: ui.CreateElement(CategoryPicker, CategoryPickerProps{
			Kind:           txnCategoryKind(txn.Amount),
			Selected:       txn.CategoryID,
			ContextSummary: formatTxnPickerContext(props.App, txn),
			OnClose:        props.Close,
			OnPick:         func(categoryID string) { applyTxnManualCategory(props.ID, categoryID); props.Close() },
		}),
	})
}
