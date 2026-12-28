// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// MemberKey is the word of the address that holds the id of the member a page is about.
const MemberKey = "member"

// MemberChoice is a member of the household to choose.
type MemberChoice struct{ ID, Name string }

// ofMember are the pages that show one member as Home does: what is theirs and what is the household's. The page of
// investments leaves shared accounts out, so it is not among them.
var ofMember = map[string]bool{
	"/": true, "/transactions": true, "/accounts": true, "/todo": true, "/budgets": true, "/goals": true,
	"/reports": true, "/networth": true, "/activity": true, "/notifications": true,
}

// ShowsMember reports whether the page of an address can show one member. Whoever leads to one that cannot, from
// the figures of a member, says that it is about the whole household.
func ShowsMember(to string) bool {
	path, query, _ := strings.Cut(to, "?")
	if path == "/debt" { // the plan is that of the whole household
		words, _ := url.ParseQuery(query)
		return words.Get("view") != ""
	}
	return ofMember[path]
}

// ForMember completes an address with the member a page is about, so that the page it leads to is about the same
// one. The address of a page that cannot show one member stays as it is.
func ForMember(to, memberID string) string {
	switch {
	case memberID == "" || !ShowsMember(to):
		return to
	case strings.Contains(to, "?"):
		return to + "&" + MemberKey + "=" + url.QueryEscape(memberID)
	}
	return to + "?" + MemberKey + "=" + url.QueryEscape(memberID)
}

// inFormWidth keeps a field that stands on a page from taking a whole line of it. In a drawer it fills the line.
func inFormWidth(field h.Node) h.Node { return h.Div(formWidth.Sheet(), field) }

var formWidth = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("min-width: 0"), css.Media(ds.AtMD, css.Decls("max-inline-size: var(--fw-size-col-form)")))
}}

// MemberFilter chooses whose records a page shows, everyone's to begin with. It shows nothing
// until there are two members. The address holds ?member=<id>.
func MemberFilter(ctx context.Context, rc *router.Context, members rx.Getter[[]MemberChoice]) h.Node {
	// A link may name somebody who has left. Without this the page would stay empty, and with one
	// member left there would be no way to see why.
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		id, all := rc.Query(t, MemberKey), members(t)
		if id != "" && len(all) > 0 && !slices.ContainsFunc(all, func(m MemberChoice) bool { return m.ID == id }) {
			SetWord(rc, MemberKey, "")
		}
	})
	several := func(t *rx.Track) bool { return len(members(t)) > 1 }
	return h.If(several, func(ctx context.Context) h.Node {
		chosen := rx.New("")
		rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(rc.Query(t, MemberKey)) })
		return inFormWidth(kit.Select(ctx, kit.SelectOpts{
			Common: kit.Common{ID: "member", AriaLabel: kit.Msg("web.member")}, Value: chosen,
			OptionsFn: func(t *rx.Track) []kit.Option {
				options := []kit.Option{{Label: kit.Msg("web.member.everyone")}}
				for _, m := range members(t) {
					options = append(options, kit.Option{Value: m.ID, Label: kit.Lit(m.Name)})
				}
				return options
			},
			OnChange: func(id string) { SetWord(rc, MemberKey, id) },
		}))
	})
}
