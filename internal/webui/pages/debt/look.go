// SPDX-License-Identifier: MIT

package debt

import (
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address that try a plan without keeping it.
const (
	extraKey = "extra"
	orderKey = "by"
)

// openKey holds the account whose debt the drawer shows, or the word for a sheet to try things out.
const (
	openKey      = "open"
	openCombine  = "combine"
	openEstimate = "estimate"
)

const addDebt = "/accounts?open=" + design.OpenNew

// ratesHref is where exchange rates are kept.
const ratesHref = "/settings?view=currencies"

// asked is the plan the address names.
func asked(rc *router.Context) rx.Getter[debt.View] {
	return func(t *rx.Track) debt.View {
		return debt.View{Extra: rc.Query(t, extraKey), By: debt.Order(rc.Query(t, orderKey))}
	}
}

// try puts another amount or order in the address. It replaces the entry in the history: going back
// through every amount somebody looked at helps nobody.
func (d *debts) try(key, value string) {
	d.rc.SetQuery(key, value, router.WithReplace(), router.WithScroll(false))
}

// goBack leaves what was tried.
func (d *debts) goBack() {
	at := d.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	query.Del(extraKey)
	query.Del(orderKey)
	to := at.Path
	if len(query) > 0 {
		to += "?" + query.Encode()
	}
	d.rc.Navigate(to, router.WithReplace(), router.WithScroll(false))
}

// decimal writes an amount for an address: "290.00".
func decimal(m money.Money) string {
	return money.FormatMinor(m.Amount, currency.Decimals(m.Currency))
}

// toPay is all of the next payment, with the taxes and insurance in it.
func toPay(next debt.Next) money.Money {
	return money.New(next.Amount.Amount+next.Includes.Amount, next.Amount.Currency)
}

// payHref is the form of Accounts that records a payment.
func payHref(next debt.Next) string {
	return "/accounts?" + url.Values{"open": {"transfer"}, "to": {next.AccountID}, "amount": {decimal(toPay(next))}}.Encode()
}

// moveHref is the same form for an account that needs money, with the amount left open.
func moveHref(accountID string) string {
	return "/accounts?" + url.Values{"open": {"transfer"}, "to": {accountID}}.Encode()
}

// editHref is the form of Accounts with the rate and the minimum payment.
func editHref(accountID string) string {
	return "/accounts?" + url.Values{"edit": {accountID}}.Encode()
}

// confirmHref asks for the balance that the lender gives.
func confirmHref(accountID string) string {
	return "/accounts?" + url.Values{"confirm": {accountID}}.Encode()
}

// openHref shows one debt in the drawer, on the plan that is looked at.
func openHref(accountID string) string { return "?" + url.Values{openKey: {accountID}}.Encode() }

// accountHref shows the account.
func accountHref(accountID string) string {
	return "/accounts?" + url.Values{"open": {accountID}}.Encode()
}
