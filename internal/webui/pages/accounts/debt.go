// SPDX-License-Identifier: MIT

package accounts

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Which way a debt stands in forms that ask without a minus sign.
const (
	owedWay  = "owe"
	favorWay = "favor"
)

// ways are the two choices for a debt balance: "You owe" and "In your favor".
func ways() []kit.Option { return design.WordOptions("web.accounts.check.", owedWay, favorWay) }

// debtWay returns the side a debt form starts on for a ledger-signed balance (money owed is negative).
func debtWay(balance money.Money) string {
	if accounts.DebtSideOf(balance) == accounts.PaidTooMuch {
		return favorWay
	}
	return owedWay
}

// unsignedDebt refuses a minus sign on a debt form that already asks "You owe" / "In your favor".
func unsignedDebt(debt bool, field string, amount *money.Money) error {
	if debt && amount != nil && amount.IsNegative() {
		return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: accounts.ProblemDebtSign}}}
	}
	return nil
}

// debtBalance writes a ledger-signed balance (where debt owed is negative) in words instead of a
// minus sign when debt is true: "You owe $1,840" (starts=true) or "you owe $1,840" (starts=false),
// "$200 in your favor", or "$0". full keeps trailing cents for aligned lists and tables.
func debtBalance(ctx context.Context, debt bool, balance money.Money, starts, full bool) string {
	if !debt {
		if full {
			return design.FullAmount(balance)
		}
		return design.AmountText(balance)
	}
	return debtWords(ctx, accounts.DebtSideOf(balance), absMoney(balance), starts, full)
}

// debtListedBalance writes a listed-signed debt balance (where money owed is positive and credit is
// negative, as in Balance over time) in words instead of a minus sign.
func debtListedBalance(ctx context.Context, listed money.Money, full bool) string {
	side := accounts.NothingOwed
	switch {
	case listed.IsPositive():
		side = accounts.StillOwed
	case listed.IsNegative():
		side = accounts.PaidTooMuch
	}
	return debtWords(ctx, side, absMoney(listed), false, full)
}

func debtWords(ctx context.Context, side accounts.DebtSide, abs money.Money, starts, full bool) string {
	format := design.AmountText
	if full {
		format = design.FullAmount
	}
	switch side {
	case accounts.StillOwed:
		key := "web.accounts.debt.owe"
		if starts {
			key = "web.accounts.check.owing"
		}
		return i18n.T(ctx, key, i18n.Str("amount", format(abs)))
	case accounts.PaidTooMuch:
		return i18n.T(ctx, "web.accounts.check.favoring", i18n.Str("amount", format(abs)))
	default:
		return format(abs)
	}
}

// debtSideFact returns the fact describing which side of zero a ledger-signed debt balance stands
// on, or ok=false at exactly zero.
func debtSideFact(ctx context.Context, balance money.Money) (design.Fact, bool) {
	switch accounts.DebtSideOf(balance) {
	case accounts.StillOwed:
		return design.Fact{Text: i18n.T(ctx, "web.accounts.check.owe"), Tone: design.Plain}, true
	case accounts.PaidTooMuch:
		return design.Fact{Text: i18n.T(ctx, "web.accounts.fact.favor"), Tone: design.Good}, true
	default:
		return design.Fact{}, false
	}
}

// debtMeanwhileProblem reports that an account's balance changed before saving, wording a debt
// without a minus sign ("you now owe ..." / "you now have ... in your favor").
func debtMeanwhileProblem(debt bool, fresh money.Money) error {
	code, amount := accounts.ProblemMeanwhile, fresh
	if debt {
		switch accounts.DebtSideOf(fresh) {
		case accounts.StillOwed:
			code, amount = accounts.ProblemMeanwhileOwed, absMoney(fresh)
		case accounts.PaidTooMuch:
			code, amount = accounts.ProblemMeanwhileFavor, fresh
		}
	}
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "balance", Code: code, Args: []any{amount}}}}
}

// debtMatchCorrection words Step 3's "Add correction" explanation without a raw minus sign on debts.
func debtMatchCorrection(ctx context.Context, now accounts.Reconciliation) string {
	if !now.Debt {
		return i18n.T(ctx, "web.accounts.match.correctText", i18n.Str("amount", design.AmountText(now.Difference)))
	}
	by := now.Shift()
	var key string
	switch by.Kind {
	case accounts.OwesMore:
		key = "web.accounts.match.correctText.more.debt"
	case accounts.OwesLess:
		key = "web.accounts.match.correctText.less.debt"
	case accounts.FavorMore:
		key = "web.accounts.match.correctText.more.favor"
	case accounts.FavorLess:
		key = "web.accounts.match.correctText.less.favor"
	default:
		return i18n.T(ctx, "web.accounts.match.correctText", i18n.Str("amount", design.AmountText(now.Difference)))
	}
	return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(by.Amount)))
}

// becomes says what one account holds before and after a transfer. What is owed or in your favor on
// a debt is said in words, not with a minus.
func becomes(ctx context.Context, side accounts.TransferSide) string {
	key, before, after := "web.accounts.move.after", side.Before, side.After
	if side.Debt {
		before, after = absMoney(before), absMoney(after)
		beforeSide, afterSide := accounts.DebtSideOf(side.Before), accounts.DebtSideOf(side.After)
		switch {
		case side.Owing:
			key = "web.accounts.move.debt"
		case beforeSide == accounts.StillOwed && afterSide == accounts.PaidTooMuch:
			key = "web.accounts.move.debt.toFavor"
		case beforeSide == accounts.PaidTooMuch && afterSide == accounts.StillOwed:
			key = "web.accounts.move.debt.toOwed"
		default:
			key = "web.accounts.move.debt.favor"
		}
	}
	return i18n.T(ctx, key, design.Named("account", accountName(ctx, side.Account)), i18n.Str("before", design.AmountText(before)), i18n.Str("after", design.AmountText(after)))
}

// debtInterest explains how many later loan months change interest and the resulting balance today.
func debtInterest(ctx context.Context, months int, inFavor bool, amount money.Money) string {
	key := "web.accounts.check.interest.owes"
	if inFavor {
		key = "web.accounts.check.interest.favor"
	}
	return design.Plural(ctx, key, months, i18n.Str("amount", design.AmountText(absMoney(amount))))
}

// owed writes a ledger-signed debt balance for settling an old debt: "$495 owed", "$50 in your
// favor", or "nothing owed".
func owed(ctx context.Context, balance money.Money) string {
	return i18n.T(ctx, "web.accounts.settle."+string(accounts.DebtSideOf(balance)), i18n.Str("amount", design.AmountText(absMoney(balance))))
}
