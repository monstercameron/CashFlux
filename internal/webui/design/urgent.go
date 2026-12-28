// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// LatePayment is a payment whose day has passed, as the kernel names it.
type LatePayment struct {
	BillID, Name string
	// ToDebt means that BillID is a debt, and a transfer to it pays the bill.
	ToDebt bool
	Day    time.Time
	Amount money.Money
}

// MoveTo is the form that moves money to an account, with the amount filled in when there is one.
func MoveTo(accountID string, amount money.Money) string {
	href := "/accounts?open=transfer&to=" + url.QueryEscape(accountID)
	if abs := amount.Abs(); abs.IsPositive() {
		href += "&amount=" + url.QueryEscape(money.FormatMinor(abs.Amount, currency.Decimals(abs.Currency)))
	}
	return href
}

// PayLate is the form that pays it: the one of its bill, or a transfer to the debt when no bill stands for that.
func PayLate(late LatePayment) string {
	if late.ToDebt {
		return MoveTo(late.BillID, late.Amount)
	}
	return "/recurring?pay=" + url.QueryEscape(late.BillID) + "&due=" + late.Day.Format(time.DateOnly)
}

// LateAttention says that a payment is late and leads to where it is paid. Whoever may not pay it sees it on Bills.
// prefix keeps the ids of a drawer apart from those of the page below it.
func LateAttention(ctx context.Context, late LatePayment, today time.Time, canEdit bool, prefix string) Attention {
	id := prefix + "late-" + late.BillID
	out := Attention{ID: id, Tone: Bad,
		Text:   LateSentence(ctx, late, today),
		Action: widgets.Action{ID: "do-" + id, Label: kit.Msg("web.late.pay"), Href: PayLate(late)}}
	if !late.ToDebt {
		out.Action.Label = kit.Msg("web.late.record")
	}
	if !canEdit {
		out.Action.Label, out.Action.Href = kit.Msg("web.late.see"), "/recurring?open="+url.QueryEscape(late.BillID)
	}
	out.ActionLabel = labelFor(ctx, out.Action.Label, late.Name)
	return out
}

// Passed returns the key of a text about a day, and the one for a day that lies in the past when it does: nothing is due
// on a day that is over.
func Passed(key string, day, today time.Time) string {
	if day.Before(today) {
		return key + ".passed"
	}
	return key
}

// LateSentence says that a payment is late. A payment on a debt is named by its amount: the debt itself was not due.
func LateSentence(ctx context.Context, late LatePayment, today time.Time) Sentence {
	said := "web.late.payment"
	if late.ToDebt {
		said = "web.late.debt"
	}
	return Say(said, Word("name", late.Name), Word("amount", AmountText(late.Amount)), Word("day", Day(ctx, late.Day, today)))
}

// DueSentence says it of a payment whose day is today or ahead.
func DueSentence(ctx context.Context, due LatePayment, today time.Time) Sentence {
	said := "web.due.payment"
	if due.ToDebt {
		said = "web.due.debt"
	}
	return Say(said, Word("name", due.Name), Word("amount", AmountText(due.Amount)), Word("day", Day(ctx, due.Day, today)))
}

// LateFact says it on the row of the debt that waits for the payment.
func LateFact(ctx context.Context, late LatePayment, today time.Time) Fact {
	return Fact{Text: i18n.T(ctx, "web.late.fact", i18n.Str("amount", AmountText(late.Amount)), i18n.Str("day", Day(ctx, late.Day, today))), Tone: Bad}
}

// OverdrawnAttention says by how much an account is below zero and leads to the form that moves money to it.
func OverdrawnAttention(ctx context.Context, accountID, name string, by money.Money, canEdit bool) Attention {
	id := "overdrawn-" + accountID
	out := Attention{ID: id, Tone: Bad, Text: Say("web.late.overdrawn", Word("name", name), Word("amount", AmountText(by))),
		Action: widgets.Action{ID: "do-" + id, Label: kit.Msg("web.late.move"), Href: MoveTo(accountID, by)}}
	if !canEdit {
		out.Action.Label, out.Action.Href = kit.Msg("web.late.see"), "/accounts?open="+url.QueryEscape(accountID)
	}
	out.ActionLabel = labelFor(ctx, out.Action.Label, name)
	return out
}

func labelFor(ctx context.Context, label kit.Text, name string) kit.Text {
	return kit.Msg("web.late.for", i18n.Str("action", label.Resolve(ctx)), i18n.Str("name", name))
}
