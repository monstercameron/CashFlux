// SPDX-License-Identifier: MIT

package dashboard

import (
	"maps"
	"net/url"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// address completes an address with the id of a record, and with the member whose figures are shown.
func (s sheet) address(to, id string) string {
	return design.ForMember(to+url.QueryEscape(id), s.member)
}

// linkKey is the label of a link. When the figures are those of one member and the page behind it cannot show one,
// the label says that it is about the household.
func (s sheet) linkKey(label, href string) string {
	if s.member != "" && !design.ShowsMember(href) {
		return label + ".household"
	}
	return label
}

// How addresses write a day and a month.
const (
	isoDay   = "2006-01-02"
	isoMonth = "2006-01"
)

// monthReport is the address of the report on this month. Without the month Reports shows the time that was used last.
func (s sheet) monthReport() string { return "/reports?month=" + s.Today.Format(isoMonth) }

// transactionsOf is the address of this month's transactions up to today, narrowed down by more.
func (s sheet) transactionsOf(more url.Values) string {
	query := url.Values{"from": {s.Today.Format(isoMonth) + "-01"}, "to": {s.Today.Format(isoDay)}}
	maps.Copy(query, more)
	if s.member != "" {
		query.Set(design.MemberKey, s.member)
	}
	return "/transactions?" + query.Encode()
}
