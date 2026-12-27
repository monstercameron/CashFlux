// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

// A record that opens over its page must not send the page back to its top, whether its link names
// the page or only the change of the query.
func TestALinkToTheSamePageKeepsTheScrollPosition(t *testing.T) {
	at := router.Location{Path: "/transactions", RawQuery: "month=2026-12"}
	for href, want := range map[string]bool{
		"?open=food":                    true,
		"/transactions":                 true,
		"/transactions?categorize=food": true,
		"/transactions/more":            false,
		"/budgets?open=food":            false,
	} {
		if got := samePage(at, addressOf(at, href)); got != want {
			t.Errorf("samePage(%q) = %v, want %v", href, got, want)
		}
	}
}

func TestAddressOfMatchesParseQuery(t *testing.T) {
	ref := func(at router.Location, href string) string {
		if !staysHere(href) {
			return href
		}
		query, _ := url.ParseQuery(at.RawQuery)
		changes, _ := url.ParseQuery(href[1:])
		for name, values := range changes {
			query[name] = values
		}
		return at.Path + "?" + query.Encode()
	}
	cases := []struct {
		at   router.Location
		href string
	}{
		{router.Location{Path: "/rules"}, "?open=past"},
		{router.Location{Path: "/rules", RawQuery: "open=r1"}, "?open=past"},
		{router.Location{Path: "/rules", RawQuery: "open=r1"}, "?edit=r1"},
		{router.Location{Path: "/rules", RawQuery: "category=food&open=r1"}, "?open=past"},
		{router.Location{Path: "/artifacts", RawQuery: "open=f-00"}, "?open=f-01"},
		{router.Location{Path: "/artifacts"}, "?open=a%20b"},
		{router.Location{Path: "/artifacts"}, "?open=a%2fb"},
		{router.Location{Path: "/artifacts"}, "?open=a b"},
		{router.Location{Path: "/artifacts"}, "?open=1&edit=2"},
		{router.Location{Path: "/"}, "?open=look"},
		{router.Location{Path: "/", RawQuery: "open=look"}, "/accounts?open=confirm"},
	}
	for _, tc := range cases {
		if got, want := addressOf(tc.at, tc.href), ref(tc.at, tc.href); got != want {
			t.Errorf("addressOf(%+v, %q) = %q, want %q", tc.at, tc.href, got, want)
		}
	}
}

func BenchmarkAddressOf(b *testing.B) {
	at := router.Location{Path: "/rules", RawQuery: "open=past"}
	b.ReportAllocs()
	for range b.N {
		_ = addressOf(at, "?open=r-01")
	}
}

func TestCrossPageLinkIgnoresSamePageQueryChanges(t *testing.T) {
	var evals int
	var at *router.Context
	mux := router.New()
	mux.Handle("/home", func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return link(ctx, func(*rx.Track) string {
			evals++
			return "/accounts?open=confirm"
		}, h.T("Confirm"))
	})
	dom := testkit.New(t, testkit.WithApp(app.New(mux))).HydrateSSR("/home")
	before := evals
	at.Navigate("/home?open=look", router.WithScroll(false))
	if evals != before {
		t.Fatalf("cross-page link re-evaluated %d times on ?open=look, want 0", evals-before)
	}
	if href, _ := dom.QueryAll("a")[0].Attr("href"); href != "/accounts?open=confirm" {
		t.Fatalf("href = %q, want /accounts?open=confirm", href)
	}
}
