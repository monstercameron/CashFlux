// SPDX-License-Identifier: MIT

package smartengine

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/smart"
)

// TestSessionMatchesFreshRuns asks one session a sequence of questions — all
// pages, single pages, a dismissal, a mute, a feature turned off — and requires
// each answer to equal a fresh package-level Run/RunPage on its own Input.
func TestSessionMatchesFreshRuns(t *testing.T) {
	in := syntheticHousehold(30, 7)
	base := smart.Settings{}
	all := Run(in, base)
	if len(all) == 0 {
		t.Fatal("synthetic household produced no insights")
	}
	dismissed := base.Dismiss(all[0].Key)
	muted := base.SetMuted("SMART-U1", true)
	off := base.SetEnabled("SMART-T13", false)

	type question struct {
		name     string
		settings smart.Settings
		page     smart.Page
	}
	questions := []question{
		{"accounts page first", base, smart.PageAccounts},
		{"all pages", base, ""},
		{"transactions page", base, smart.PageTransactions},
		{"dismissed", dismissed, ""},
		{"muted unusual", muted, ""},
		{"muted unusual on transactions", muted, smart.PageTransactions},
		{"refunds off", off, ""},
		{"subscriptions page", base, smart.PageSubscriptions},
		{"bills page", base, smart.PageBills},
		{"all pages again", base, ""},
	}
	session := NewSession(in)
	for _, q := range questions {
		var got, want []smart.Insight
		if q.page == "" {
			got, want = session.Run(q.settings), Run(in, q.settings)
		} else {
			got, want = session.RunPage(q.settings, q.page), RunPage(in, q.settings, q.page)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: session answer differs from a fresh run", q.name)
		}
	}
}

// TestSessionRunsEachEngineOnce proves the reuse: after one all-pages run, a
// page run, a dismissal and a mute compute nothing new.
func TestSessionRunsEachEngineOnce(t *testing.T) {
	in := syntheticHousehold(12, 3)
	calls := map[string]int{}
	saved := map[string]engineFn{}
	for code, fn := range engines {
		saved[code] = fn
		engines[code] = func(in Input) []smart.Insight {
			calls[code]++
			return fn(in)
		}
	}
	t.Cleanup(func() {
		for code, fn := range saved {
			engines[code] = fn
		}
	})

	session := NewSession(in)
	first := session.Run(smart.Settings{})
	session.RunPage(smart.Settings{}, smart.PageAccounts)
	if len(first) > 0 {
		session.Run(smart.Settings{}.Dismiss(first[0].Key))
	}
	session.Run(smart.Settings{}.SetMuted("SMART-U1", true))
	for code, n := range calls {
		if n != 1 {
			t.Errorf("%s ran %d times; a session must run each engine at most once", code, n)
		}
	}
	if len(calls) == 0 {
		t.Fatal("no engine ran")
	}
}
