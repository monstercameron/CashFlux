// SPDX-License-Identifier: MIT

package txncsv

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
)

// subjects are the columns that can say what a payment is about, best first. Every payment has an account.
var subjects = []string{"payee", "desc", "category_path", "transfer_account_name", "note", "subscription_name", "account_name", "account_id"}

// Name lets a reader of any table take the payee as what a payment is about, and changes row for that. In a file of
// CashFlux a payment can have none, such as a transfer or one that has only a category; then the payee is the first of
// subjects that the row has. Its texts lose the quote that Write puts before what a spreadsheet would calculate. The
// rows of other files stay as they are.
func Name(header, row []string) {
	marker, payee := slices.Index(header, "cashflux_export"), slices.Index(header, "payee")
	if marker < 0 || payee < 0 || len(row) <= max(marker, payee) || row[marker] != Marker && row[marker] != MarkerV1 {
		return
	}
	for i, name := range header[:min(len(header), len(row))] {
		if !plain[name] {
			row[i] = csvsafe.Restore(row[i])
		}
	}
	for _, name := range subjects {
		if i := slices.Index(header, name); i >= 0 && i < len(row) { // a reader can leave out empty cells at the end
			row[payee] = cmp.Or(strings.TrimSpace(row[payee]), row[i])
		}
	}
}
