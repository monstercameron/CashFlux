// SPDX-License-Identifier: MIT

package admin_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Whatever a server answers, it is one of: a problem, no access and nothing else, or access with only
// the figures that the server sent. No figure is made up.
func FuzzOverview(f *testing.F) {
	for _, body := range []string{
		`{"totalUsers":7,"totalBlobBytes":5,"todayRequests":1,"todayTokens":2,"subsActive":1,"subsTrialing":0,"subsPastDue":0,"subsCanceled":0,"income":{"cents":399,"currency":"USD","unpriced":0}}`,
		`{"totalUsers":7}`, `{"totalUsers":null}`, `[]`, `{"totalUsers":1e3,"totalBlobBytes":-0}`, `{"totalUsers":99999999999999999999}`, ``,
	} {
		f.Add(200, body, 200, `[{"deviceId":"a","requestedAt":"2026-01-01T00:00:00Z","expiresAt":"2099-01-01T00:00:00Z"}]`)
		f.Add(403, body, 500, body)
	}
	fixture := kerneltest.New(f)
	f.Fuzz(func(t *testing.T, status int, body string, waitingStatus int, waits string) {
		s := newServer()
		s.says[overview], s.says[waiting] = said{status, body, nil}, said{waitingStatus, waits, nil}
		out, err := admin.New(fixture.Kernel, s).Overview(context.Background())
		if err != nil {
			if problemOf(t, err); out != (admin.Overview{}) {
				t.Fatalf("a problem and an answer: %+v", out)
			}
			return
		}
		if out.Access != admin.Granted {
			if out != (admin.Overview{Access: out.Access}) || out.Access == "" {
				t.Fatalf("no access, and still %+v", out)
			}
			return
		}
		var sent map[string]json.RawMessage
		if json.Unmarshal([]byte(body), &sent) != nil {
			t.Fatalf("an answer from %q", body)
		}
		number := func(name string, got int64) {
			var n int64
			if raw, ok := sent[name]; !ok || json.Unmarshal(raw, &n) != nil || n != got || got < 0 {
				t.Errorf("%s is %d, the server sent %s", name, got, raw)
			}
		}
		number("totalUsers", int64(out.Users))
		if out.Files != nil {
			number("totalBlobBytes", *out.Files)
		}
		if out.AI != nil {
			number("todayRequests", out.AI.Requests)
			number("todayTokens", out.AI.Tokens)
		}
		if b := out.Billing; b != nil {
			number("subsActive", int64(b.Active))
			number("subsTrialing", int64(b.Trial))
			number("subsPastDue", int64(b.Late))
			number("subsCanceled", int64(b.Canceled))
			if _, ok := sent["income"]; !ok && b.Income != nil || b.Income == nil && b.Unpriced != 0 {
				t.Errorf("billing = %+v", b)
			}
		}
		if w := out.Waiting; w != nil && (waitingStatus/100 != 2 || len(w.Requests) != min(w.Count, 10)) {
			t.Errorf("waiting = %+v", w)
		}
	})
}
