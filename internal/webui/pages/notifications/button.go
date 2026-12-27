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

// The kinds of alert this page tells apart, as the last word of their copy keys.
const (
	bill        = "bill"
	oldBalance  = "old"
	task        = "task"
	budget      = "budget"
	low         = "low"
	transaction = "transaction"
	report      = "report"
	rate        = "rate"
	backup      = "backup"
	other       = "other"
)

// kindOf reads the kind of an alert from what settles it, what it is about and where it leads,
// because the kernel does not name it yet.
func kindOf(a notifications.Alert) string {
	if a.Kind == notifications.BackupDue {
		return backup
	}
	switch a.Action.Kind {
	case notifications.PayBill:
		return bill
	case notifications.ConfirmBalance:
		return oldBalance
	case notifications.CompleteTask:
		return task
	}
	switch a.About.Kind {
	case notifications.AboutBudget:
		return budget
	case notifications.AboutAccount:
		return low
	case notifications.AboutTransaction:
		return transaction
	case notifications.AboutTask:
		return task
	}
	switch a.Link {
	case "/reports":
		return report
	case "/settings":
		return rate
	}
	return other
}

// button leads to where an alert is settled, with the record already chosen. An alert that is only
// news has none. Whoever may not settle it gets the way to the record.
func (p *page) button(a notifications.Alert) (widgets.Action, bool) {
	about, settles := url.QueryEscape(a.About.ID), url.QueryEscape(a.Action.ID)
	word, href := "open", a.Link
	may := p.kernel.Allows(kernel.EditRecords)
	switch kind := kindOf(a); {
	case kind == bill && may && a.Action.ID != "" && !strings.HasPrefix(a.Action.ID, "recurring:"):
		word, href = "move", "/accounts?open=transfer&to="+settles
		if a.Amount != nil && !a.Amount.IsZero() {
			abs := a.Amount.Abs()
			href += "&amount=" + url.QueryEscape(money.FormatMinor(abs.Amount, currency.Decimals(abs.Currency)))
		}
	case kind == bill && may:
		word, href = "pay", "/recurring?pay="+settles+"&due="+a.Action.Day.Format(time.DateOnly)
	case kind == bill:
		href = "/recurring?open=" + settles
	case kind == oldBalance && may:
		word, href = "balance", "/accounts?confirm="+settles
	case kind == oldBalance:
		href = "/accounts?open=" + settles
	case kind == low && may:
		word, href = "move", "/accounts?open=transfer&to="+about
		if a.Amount != nil && a.Amount.IsNegative() {
			abs := a.Amount.Abs()
			href += "&amount=" + url.QueryEscape(money.FormatMinor(abs.Amount, currency.Decimals(abs.Currency)))
		}
	case kind == low:
		href = "/accounts?open=" + about
	case kind == budget && may && a.Severity == notifications.Critical && about != budgets.EverydayID:
		word, href = "move", "/budgets?cover="+about
	case kind == budget:
		word, href = "budget", "/budgets?open="+about
	case kind == task:
		word, href = "todo", "/todo?open="+about
	case kind == transaction:
		word, href = "transaction", "/transactions?open="+about
	case kind == report:
		word = "report"
		if !a.About.From.IsZero() && !a.About.To.IsZero() {
			href = "/reports?from=" + a.About.From.Format(time.DateOnly) + "&to=" + a.About.To.Format(time.DateOnly)
		}
	case kind == backup && may:
		word, href = "backup", "/settings?view=data&open=backup"
	case kind == backup:
		href = "/settings?view=data"
	case kind == rate:
		href = "/settings?view=currencies"
		if may {
			word = "rate"
		}
	}
	return widgets.Action{ID: "settle", Label: kit.Msg("web.notifications.do." + word), Variant: kit.Secondary, Href: href}, href != ""
}

func (p *page) doneButton(a notifications.Alert, then func()) (widgets.Action, bool) {
	if kindOf(a) != task || p.tasks == nil || !p.kernel.Allows(kernel.EditRecords) || a.Action.ID == "" {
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
