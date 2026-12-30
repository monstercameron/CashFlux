// SPDX-License-Identifier: MIT

package lookback

import (
	"slices"
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Charge is a cost of having money somewhere, or of not having it.
type Charge int

// The charges.
const (
	NoCharge Charge = iota
	Fee
	Interest
)

var (
	feeWords      = []string{"fee", "fees", "nsf", "overdraft", "penalty", "surcharge", "comisión", "comision", "comisiones", "recargo", "recargos"}
	interestWords = []string{"interest", "apr", "interés", "interes", "intereses"}
)

// ChargeOf says from what a payment, its shop and its category are called whether it is a bank fee or
// interest. Only whole words count: "Late payment fee" is a fee, "Coffee shop" and "Pinterest" are
// not. Interest comes first, so that an "interest charge fee" is interest.
func ChargeOf(names ...string) Charge {
	words := strings.FieldsFunc(strings.ToLower(strings.Join(names, " ")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	among := func(list []string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return slices.Contains(list, word) })
	}
	finance := slices.Index(words, "finance") // "Finance charge" is what many banks call interest.
	switch {
	case among(interestWords), finance >= 0 && finance+1 < len(words) && strings.HasPrefix(words[finance+1], "charge"):
		return Interest
	case among(feeWords):
		return Fee
	}
	return NoCharge
}

// IsInterest reports whether an entry on an account is interest that its bank charged there, or gave back. category is
// the name of its category. A payment is never interest, and neither is a balance that somebody confirmed.
func IsInterest(t domain.Transaction, category string) bool {
	return !t.IsTransfer() && !t.OnlyCorrects() && ChargeOf(t.Payee, t.Desc, category) == Interest
}

// PaidWithDebt reports whether an entry is a charge on a debt that the payments on the debt cover: all that is booked on a
// loan, as interest, taxes and insurance, and the interest and fees of a card. Whatever counts such a payment must not count
// the charge beside it. What was bought with a card is no charge.
func PaidWithDebt(debt domain.Account, t domain.Transaction, category string) bool {
	if t.AccountID != debt.ID || !debt.IsLiability() || t.IsTransfer() || t.OnlyCorrects() {
		return false
	}
	return debt.IsInstallment() || IsCharge(t, category)
}

// IsCharge reports whether an entry on a card is interest or a fee, or one that was given back, and nothing that was bought.
func IsCharge(t domain.Transaction, category string) bool {
	return !t.IsTransfer() && !t.IsBalanceCheckpoint() && ChargeOf(t.Payee, t.Desc, category) != NoCharge
}
