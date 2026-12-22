// SPDX-License-Identifier: MIT

package notifications

import (
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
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
	other       = "other"
)

// kindOf reads the kind of an alert from what settles it, what it is about and where it leads,
// because the kernel does not name it yet.
func kindOf(a notifications.Alert) string {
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
	case kind == low:
		href = "/accounts?open=" + about
	case kind == budget && may && a.Severity == notifications.Critical:
		word, href = "move", "/budgets?cover="+about
	case kind == budget:
		word, href = "budget", "/budgets?open="+about
	case kind == task:
		word, href = "todo", "/todo?open="+about
	case kind == transaction:
		word, href = "transaction", "/transactions?open="+about
	case kind == report:
		word = "report"
	case kind == rate:
		href = "/settings?view=currencies"
		if may {
			word = "rate"
		}
	}
	return widgets.Action{ID: "settle", Label: kit.Msg("web.notifications.do." + word), Variant: kit.Secondary, Href: href}, href != ""
}

func openAddress(id string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(id) }
