// SPDX-License-Identifier: MIT

package transactions

import (
	"net/url"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestLookReadsTheWordsOnce compares what a look keeps with what its words say.
func TestLookReadsTheWordsOnce(t *testing.T) {
	for _, address := range []string{"", "by=shop", "by=amount", "by=amount&sort=payee", "by=nonsense", "sort=-amount", "sort=day", "sort=-nonsense", "sort=-",
		"by=category&sort=-day", "view=calendar&by=account", "review=waiting&sort=-payee", "month=2026-03&account=a,b&sort=category&page=3"} {
		for _, wide := range []bool{false, true} {
			words, err := url.ParseQuery(address)
			if err != nil {
				t.Fatal(err)
			}
			got := newLook(words, wide)
			by, down := sortIn(got.values())
			if got.by != known(orders, got.values().Get(byKey)) || got.sort != by || got.down != down {
				t.Errorf("%q: by %q, sort %q %v", address, got.by, got.sort, got.down)
			}
			paged := got.layout == listing && (got.by == transactions.ByDay || got.by == transactions.ByAmount)
			if got.paged() != paged || got.flat() != (paged && (wide || by != "")) || got.table() != (paged && wide) {
				t.Errorf("%q wide %v: paged %v, flat %v, table %v", address, wide, got.paged(), got.flat(), got.table())
			}
			if same := newLook(words, wide); same != got {
				t.Errorf("%q: two looks of one address differ", address)
			}
			view := got.view()
			if view.By != got.by || view.Table && (view.Sort != by || view.Down != down) {
				t.Errorf("%q: the kernel is asked for %q %q %v", address, view.By, view.Sort, view.Down)
			}
			gotDay, gotStrip := got.hasStrip()
			_, wantDay, wantStrip := got.strip()
			if gotStrip != wantStrip || !gotDay.Equal(wantDay) {
				t.Errorf("%q: hasStrip = (%v, %v), want (%v, %v)", address, gotDay, gotStrip, wantDay, wantStrip)
			}
		}
	}
}

func TestLinkerForMatchesQueryEncode(t *testing.T) {
	queries := []string{
		"",
		"open=old",
		"account=checking",
		"q=coffee",
		"account=checking&q=coffee&tag=a,b",
		"account=checking&edit=old&amount=12&q=coffee",
	}
	for _, raw := range queries {
		base, err := url.ParseQuery(raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range seedKeys {
			base.Del(k)
		}
		for _, k := range verbs {
			base.Del(k)
		}
		for _, verb := range []string{openVerb, fileVerb, splitVerb} {
			linker := linkerFor("/transactions", base, verb)
			for _, id := range []string{"n0010", "a/b c+d&e=f"} {
				wantQ, _ := url.ParseQuery(raw)
				for _, k := range seedKeys {
					wantQ.Del(k)
				}
				for _, k := range verbs {
					wantQ.Del(k)
				}
				wantQ.Set(verb, id)
				want := strings.TrimSuffix("/transactions?"+wantQ.Encode(), "?")
				if got := linker.of(id); got != want {
					t.Errorf("raw=%q verb=%q id=%q: got %q, want %q", raw, verb, id, got, want)
				}
			}
		}
	}
}

func TestReviewTableDependsOnFrameRoomNotOnlyWindow(t *testing.T) {
	reviewWords, _ := url.ParseQuery("review=all")
	listWords, _ := url.ParseQuery("months=all")

	r := newLook(reviewWords, true)
	r.reviewWide = false
	if r.reviewTable() {
		t.Errorf("review with wide window but narrow frame must render as list, not table")
	}
	if r.view().Table {
		t.Errorf("review list view must not request paged table mode")
	}
	r.reviewWide = true
	if !r.reviewTable() || !r.view().Table {
		t.Errorf("review with wide frame must render as table")
	}

	m := newLook(listWords, true)
	m.reviewWide = false
	if !m.table() || !m.view().Table {
		t.Errorf("main table must stay on window width (wide), unaffected by reviewWide")
	}
}
