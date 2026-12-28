// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PriceTool answers the tool of the old chat about a price with what Planning says, in English words for
// the AI service. input holds amount, an exact text or a JSON decimal in the main currency, and months,
// how many months from now it is for. It goes when the old chat goes.
func PriceTool(ctx context.Context, h *Host, input json.RawMessage) (string, error) {
	var asked struct {
		Amount json.Number `json:"amount"`
		Months int         `json:"months"`
	}
	if err := json.Unmarshal(input, &asked); err != nil {
		return "", fmt.Errorf("%w: %w", kernel.ErrInvalid, err)
	}
	try := planning.PurchaseTry{Price: asked.Amount.String()}
	if asked.Months != 0 {
		try.Month = dateutil.AddMonths(dateutil.MonthStart(h.Kernel.Today()), asked.Months)
	}
	says, err := h.Planning.Purchase(ctx, try)
	switch {
	case err != nil:
		return "", err
	case says.Price == nil:
		return "", fmt.Errorf("%w: the amount has to be above zero, in the main currency and without parts of its smallest coin", kernel.ErrInvalid)
	case says.State != planning.PurchaseNoAccount && says.Month.IsZero() != try.Month.IsZero():
		return "", fmt.Errorf("%w: months has to be between 0 and %d", kernel.ErrInvalid, len(says.Months))
	}
	units, err := kernel.Query(ctx, h.Kernel, kernelread.Units)
	if err != nil {
		return "", err
	}
	return purchaseWords(says, units)
}

func purchaseWords(p planning.Purchase, units currency.Units) (string, error) {
	when := "now"
	if !p.Month.IsZero() {
		when = "in " + monthWords(p.Month)
	}
	var says string
	switch p.State {
	case planning.PurchaseFits:
		says = fmt.Sprintf("it fits, and %s is left to spend.", amountWords(p.Left, units))
	case planning.PurchaseLater:
		says = fmt.Sprintf("it does not fit then, %s is missing. At the usual pace it fits from %s.", amountWords(p.Short, units), monthWords(p.By))
	case planning.PurchaseNever:
		says = fmt.Sprintf("it does not fit then, %s is missing, and the usual pace does not get there.", amountWords(p.Short, units))
	case planning.PurchaseNotNow:
		says = fmt.Sprintf("it does not fit, %s is missing. From when it does is not known before %s, because there is no usual month yet.", amountWords(p.Short, units), p.Ready.Format(dateutil.Layout))
	case planning.PurchaseNoPace:
		says = fmt.Sprintf("that is not known before %s, because there is no usual month yet.", p.Ready.Format(dateutil.Layout))
	case planning.PurchaseNoAccount:
		says = "there is no account with cash to pay from."
		if len(p.Missing) > 0 {
			says = "there is no account with cash that has an exchange rate, so nobody knows."
		}
	default:
		return "", fmt.Errorf("%w: planning says %q about a price", kernel.ErrInternal, p.State)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Planning, about paying %s %s, for the whole household: %s", amountWords(*p.Price, units), when, says)
	if p.Sooner != nil {
		first := "now"
		if !p.Sooner.Month.IsZero() {
			first = "in " + monthWords(p.Sooner.Month)
		}
		fmt.Fprintf(&b, " It fits %s, with %s left to spend, and later it would not.", first, amountWords(p.Sooner.Left, units))
	}
	for _, line := range p.Lines {
		name, ok := lineWords[line.Kind]
		if !ok {
			return "", fmt.Errorf("%w: planning has a line %q about a price", kernel.ErrInternal, line.Kind)
		}
		if line.Kind == planning.LineDebts && line.Amount.IsPositive() {
			name = "interest that counts as spending already"
		}
		if line.Months > 0 {
			name += fmt.Sprintf(", months: %d", line.Months)
		}
		fmt.Fprintf(&b, "\n- %s: %s", name, amountWords(line.Amount, units))
	}
	if len(p.Missing) > 0 {
		b.WriteString("\nIncomplete: amounts in " + strings.Join(p.Missing, ", ") + " are left out, because there is no exchange rate.")
	}
	return b.String(), nil
}

// lineWords says what the lines of an answer are.
var lineWords = map[planning.LineKind]string{
	planning.LineFree:    "can be spent until the end of this month",
	planning.LineUsual:   "kept in usual months",
	planning.LineDebts:   "for debts",
	planning.LineGoals:   "for goals",
	planning.LineKeep:    "missing of the amount to keep back",
	planning.LineHave:    "can be spent then",
	planning.LinePrice:   "price",
	planning.LineLeft:    "left",
	planning.LineMissing: "missing",
}

func amountWords(m money.Money, units currency.Units) string {
	return money.FormatAccounting(m.Amount, units.Decimals(m.Currency), currency.Symbol(m.Currency))
}

func monthWords(month time.Time) string { return month.Format("January 2006") }
