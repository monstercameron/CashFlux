// SPDX-License-Identifier: MIT

package screens

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// TxnEditHeading returns the row description and, when it adds information, its
// payee subtitle for the Edit dialog header.
func TxnEditHeading(txn domain.Transaction) (title, subtitle string) {
	title = strings.TrimSpace(txn.Desc)
	payee := strings.TrimSpace(txn.Payee)
	if title == "" {
		title = payee
	}
	if payee != "" && payee != title {
		subtitle = payee
	}
	return title, subtitle
}
