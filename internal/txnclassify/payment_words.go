// SPDX-License-Identifier: MIT

package txnclassify

import "strings"

// notAPayment are words of money that comes back to a card without being a payment.
var notAPayment = []string{
	"refund", "return", "rebate", "cashback", "cash back",
	"reward", "reversal", "dispute", "merchant credit", "statement credit",
	"credit adjustment", "price adjustment",
}

var paymentWords = []string{
	"payment", "principal", "autopay", "auto pay", "auto-pay",
	"online pmt", "card pmt", "ach pmt", "bill pay", "billpay",
	"epay", "e-pay", "thank you", "payoff", "pay off",
}

// ReadsLikeDebtPayment reports whether the words of an entry on a card or loan, or the name of its
// category, speak for a payment on that debt.
func ReadsLikeDebtPayment(words string) bool {
	lower := strings.ToLower(words)
	has := func(list []string) bool {
		for _, w := range list {
			if strings.Contains(lower, w) {
				return true
			}
		}
		return false
	}
	return !has(notAPayment) && has(paymentWords)
}
