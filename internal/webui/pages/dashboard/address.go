// SPDX-License-Identifier: MIT

package dashboard

import (
	"maps"
	"net/url"
	"strings"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// address completes an address with the id of a record, and with the member whose figures are shown.
func (s sheet) address(to, id string) string {
	to += url.QueryEscape(id)
	switch {
	case s.member == "":
		return to
	case strings.Contains(to, "?"):
		return to + "&member=" + url.QueryEscape(s.member)
	}
	return to + "?member=" + url.QueryEscape(s.member)
}

// How addresses write a day and a month.
const (
	isoDay   = "2006-01-02"
	isoMonth = "2006-01"
)

// transactionsOf is the address of this month's transactions up to today, narrowed down by more.
func (s sheet) transactionsOf(more url.Values) string {
	query := url.Values{"from": {s.Today.Format(isoMonth) + "-01"}, "to": {s.Today.Format(isoDay)}}
	maps.Copy(query, more)
	if s.member != "" {
		query.Set(design.MemberKey, s.member)
	}
	return "/transactions?" + query.Encode()
}
