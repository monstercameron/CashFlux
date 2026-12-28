// SPDX-License-Identifier: MIT

package notifications

import (
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// words are the last words of the copy keys for several alerts of a kind.
var words = map[notifications.Kind]string{
	notifications.BillDue:       "bill",
	notifications.BudgetOver:    "budget",
	notifications.BudgetNear:    "budget",
	notifications.BalanceOld:    "old",
	notifications.BalanceLow:    "low",
	notifications.Overdrawn:     "low",
	notifications.RunsShort:     "low",
	notifications.OverLimit:     "low",
	notifications.LargeCharge:   "transaction",
	notifications.UnusualCharge: "transaction",
	notifications.Paycheck:      "transaction",
	notifications.PayAbsent:     "transaction",
	notifications.TaskDue:       "task",
	notifications.Summary:       "report",
	notifications.BackupDue:     "backup",
	notifications.RateMissing:   "rate",
	notifications.Posted:        "other",
}

// button leads to where an alert is settled, with the record already chosen. An alert that is only
// news has none. Whoever may not settle it gets the way to the record.
func (p *page) button(a notifications.Alert) (widgets.Action, bool) {
	about, settles := url.QueryEscape(a.About.ID), url.QueryEscape(a.Action.ID)
	word, href := "open", a.Link
	may := p.kernel.Allows(kernel.EditRecords)
	switch a.Kind {
	case notifications.BillDue:
		switch {
		case !may:
			href = "/recurring?open=" + settles
		case strings.HasPrefix(a.Action.ID, "recurring:"):
			word, href = "pay", "/recurring?pay="+settles+"&due="+a.Action.Day.Format(time.DateOnly)
		default:
			word, href = "move", transferTo(settles, a.Amount)
		}
	case notifications.BalanceOld:
		href = "/accounts?open=" + settles
		if may {
			word, href = "balance", "/accounts?confirm="+settles
		}
	case notifications.BalanceLow, notifications.Overdrawn:
		href = "/accounts?open=" + about
		if may {
			var lacks *money.Money
			if a.Amount != nil && a.Amount.IsNegative() {
				lacks = a.Amount
			}
			word, href = "move", transferTo(about, lacks)
		}
	case notifications.RunsShort, notifications.OverLimit:
		href = "/accounts?open=" + about
		if may {
			word, href = "move", transferTo(about, a.Amount)
		}
	case notifications.BudgetOver, notifications.BudgetNear:
		word, href = "budget", "/budgets?open="+about
		if may && a.Severity == notifications.Critical && about != budgets.EverydayID {
			word, href = "move", "/budgets?cover="+about
		}
	case notifications.PayAbsent:
		word, href = "review", "/recurring?open=check"
	case notifications.TaskDue:
		word, href = "todo", "/todo?open="+about
	case notifications.LargeCharge, notifications.UnusualCharge, notifications.Paycheck:
		word, href = "transaction", "/transactions?open="+about
	case notifications.Summary:
		word = "report"
		if !a.About.From.IsZero() && !a.About.To.IsZero() {
			href = "/reports?from=" + a.About.From.Format(time.DateOnly) + "&to=" + a.About.To.Format(time.DateOnly)
		}
	case notifications.BackupDue:
		href = "/settings?view=data"
		if may {
			word, href = "backup", "/settings?view=data&open=backup"
		}
	case notifications.RateMissing:
		href = "/settings?view=currencies"
		if may {
			word = "rate"
		}
	}
	return widgets.Action{ID: "settle", Label: kit.Msg("web.notifications.do." + word), Variant: kit.Secondary, Href: href}, href != ""
}

// transferTo opens the form that moves money to an account, with the amount filled in when there is one.
func transferTo(account string, amount *money.Money) string {
	href := "/accounts?open=transfer&to=" + account
	if amount != nil && !amount.IsZero() {
		abs := amount.Abs()
		href += "&amount=" + url.QueryEscape(money.FormatMinor(abs.Amount, currency.Decimals(abs.Currency)))
	}
	return href
}

func (p *page) doneButton(a notifications.Alert, then func()) (widgets.Action, bool) {
	if a.Kind != notifications.TaskDue || p.tasks == nil || !p.kernel.Allows(kernel.EditRecords) || a.Action.ID == "" {
		return widgets.Action{}, false
	}
	taskID := a.Action.ID
	return widgets.Action{
		ID:      "done-" + a.ID,
		Label:   kit.Msg("web.notifications.do.done"),
		Variant: kit.Secondary,
		OnClick: func() { p.completeTask(taskID, then) },
	}, true
}

func openAddress(id string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(id) }
