// SPDX-License-Identifier: MIT

package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

const overview, waiting = "/v1/admin/overview", "/v1/admin/pending-devices"

// said is what the pretend server answers to a path.
type said struct {
	status int
	body   string
	err    error
}

// server is a server that nobody has to run.
type server struct {
	on    admin.Connection
	says  map[string]said
	asked []string
	// before runs while a request is on its way.
	before func(path string)
}

func (s *server) Connection() admin.Connection { return s.on }

func (s *server) Get(_ context.Context, on admin.Connection, path string) (int, []byte, error) {
	s.asked = append(s.asked, path)
	if s.before != nil {
		s.before(path)
	}
	answer, ok := s.says[path]
	if !ok {
		return 404, nil, nil
	}
	return answer.status, []byte(answer.body), answer.err
}

func newServer() *server {
	return &server{
		on:   admin.Connection{Address: "https://money.example", SignIn: "mine"},
		says: map[string]said{overview: {200, `{"totalUsers":7}`, nil}, waiting: {200, `[]`, nil}},
	}
}

func look(t *testing.T, api admin.API) admin.Overview {
	t.Helper()
	out, err := api.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func problemOf(t *testing.T, err error) kernel.Problem {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 {
		t.Fatalf("error = %v, want one problem", err)
	}
	return invalid.Problems[0]
}

func TestWhoMayLook(t *testing.T) {
	f := kerneltest.New(t)
	if out := look(t, admin.New(f.Kernel, nil)); !reflect.DeepEqual(out, admin.Overview{Access: admin.NoServer}) {
		t.Errorf("an app without a server = %+v", out)
	}
	for name, tc := range map[string]struct {
		change func(*server)
		want   admin.Access
	}{
		"no address":        {func(s *server) { s.on.Address = "" }, admin.NoServer},
		"no sign-in":        {func(s *server) { s.on.SignIn = "" }, admin.SignedOut},
		"sign-in ran out":   {func(s *server) { s.says[overview] = said{status: 401} }, admin.SignedOut},
		"not an owner":      {func(s *server) { s.says[overview] = said{status: 403} }, admin.Refused},
		"older server":      {func(s *server) { delete(s.says, overview) }, admin.Unsupported},
		"owner":             {func(*server) {}, admin.Granted},
		"ran out meanwhile": {func(s *server) { s.says[waiting] = said{status: 401} }, admin.SignedOut},
		"refused meanwhile": {func(s *server) { s.says[waiting] = said{status: 403} }, admin.Refused},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer()
			tc.change(s)
			out := look(t, admin.New(f.Kernel, s))
			if out.Access != tc.want {
				t.Fatalf("access = %q, want %q", out.Access, tc.want)
			}
			if tc.want != admin.Granted && !reflect.DeepEqual(out, admin.Overview{Access: tc.want}) {
				t.Errorf("whoever may not look sees %+v", out)
			}
		})
	}
}

func TestOverviewReadsWhatTheServerSends(t *testing.T) {
	f := kerneltest.New(t)
	s := newServer()
	s.on.Address = "https://me:pass@money.example/cash?key=1#x"
	s.says[overview] = said{200, `{"totalUsers":1204,"totalBlobBytes":52428800,"todayRequests":312,"todayTokens":48000,
		"subsActive":3,"subsTrialing":2,"subsPastDue":1,"subsCanceled":4,"estimatedMrrCents":999,
		"income":{"cents":1090,"currency":"USD","unpriced":1}}`, nil}
	out := look(t, admin.New(f.Kernel, s))
	files, income := int64(52428800), money.New(1090, "USD")
	want := admin.Overview{
		Access: admin.Granted, ConsoleURL: "https://money.example/cash/console/", Checked: f.Now(), Today: f.Today(),
		Users: 1204, Waiting: &admin.Waiting{}, Files: &files, AI: &admin.AIUse{Requests: 312, Tokens: 48000},
		Billing: &admin.Billing{Active: 3, Trial: 2, Late: 1, Canceled: 4, Income: &income, Unpriced: 1},
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("overview = %+v, want %+v", out, want)
	}
}

// What a server leaves out, or sends in a form nobody expects, is not known. It is never 0.
func TestWhatTheServerLeavesOut(t *testing.T) {
	f := kerneltest.New(t)
	for name, body := range map[string]string{
		"nothing":    `{"totalUsers":7}`,
		"wrong form": `{"totalUsers":7,"totalBlobBytes":"many","todayRequests":-1,"todayTokens":5,"subsActive":1.5,"subsTrialing":0,"subsPastDue":0,"subsCanceled":0}`,
		"half":       `{"totalUsers":7,"totalBlobBytes":null,"todayRequests":4,"subsActive":3}`,
		"no billing": `{"totalUsers":7,"subsActive":0,"subsTrialing":0,"subsPastDue":0,"subsCanceled":0,"estimatedMrrCents":0}`,
	} {
		s := newServer()
		s.says[overview], s.says[waiting] = said{200, body, nil}, said{500, "", nil}
		out := look(t, admin.New(f.Kernel, s))
		if out.Users != 7 || out.Files != nil || out.AI != nil || out.Billing != nil || out.Waiting != nil {
			t.Errorf("%s: %+v", name, out)
		}
	}
	const counts = `{"totalUsers":7,"subsActive":3,"subsTrialing":0,"subsPastDue":0,"subsCanceled":0,"estimatedMrrCents":999`
	for name, income := range map[string]string{
		"older server":      ``,
		"mixed currencies":  `,"income":{"cents":0,"unpriced":3}`,
		"unknown currency":  `,"income":{"cents":5,"currency":"XQQ","unpriced":0}`,
		"negative":          `,"income":{"cents":-5,"currency":"USD","unpriced":0}`,
		"more than exist":   `,"income":{"cents":5,"currency":"USD","unpriced":4}`,
		"unpriced is gone":  `,"income":{"cents":5,"currency":"USD"}`,
		"not even a record": `,"income":12`,
	} {
		s := newServer()
		s.says[overview] = said{200, counts + income + "}", nil}
		b := look(t, admin.New(f.Kernel, s)).Billing
		if b == nil || b.Active != 3 || b.Income != nil || b.Unpriced != 0 {
			t.Errorf("%s: billing = %+v, want the counts without an income", name, b)
		}
	}
	// A server that takes payments and has no subscription yet says so with its income.
	s := newServer()
	s.says[overview] = said{200, `{"totalUsers":7,"subsActive":0,"subsTrialing":0,"subsPastDue":0,"subsCanceled":0,"income":{"cents":0,"currency":"USD","unpriced":0}}`, nil}
	if b := look(t, admin.New(f.Kernel, s)).Billing; b == nil || b.Income == nil || *b.Income != money.New(0, "USD") {
		t.Errorf("billing without a subscription = %+v", b)
	}
}

func TestProblems(t *testing.T) {
	f := kerneltest.New(t)
	for name, tc := range map[string]struct {
		says said
		want kernel.Problem
	}{
		"offline":        {said{err: errors.New("dial money.example")}, kernel.Problem{Code: admin.ProblemUnreachable}},
		"server error":   {said{status: 500}, kernel.Problem{Code: admin.ProblemFailed, Args: []any{500}}},
		"no users":       {said{status: 200, body: `{}`}, kernel.Problem{Code: admin.ProblemUnreadable}},
		"another page":   {said{status: 200, body: `<html>`}, kernel.Problem{Code: admin.ProblemUnreadable}},
		"empty":          {said{status: 204}, kernel.Problem{Code: admin.ProblemUnreadable}},
		"null":           {said{status: 200, body: `null`}, kernel.Problem{Code: admin.ProblemUnreadable}},
		"negative users": {said{status: 200, body: `{"totalUsers":-1}`}, kernel.Problem{Code: admin.ProblemUnreadable}},
	} {
		s := newServer()
		s.says[overview] = tc.says
		out, err := admin.New(f.Kernel, s).Overview(context.Background())
		if got := problemOf(t, err); !reflect.DeepEqual(got, tc.want) || out.Access != "" {
			t.Errorf("%s: %+v, %+v; want %+v", name, out, got, tc.want)
		}
	}
	for name, says := range map[string]said{
		"offline": {err: errors.New("no")}, "server error": {status: 503}, "another page": {status: 200, body: "<html>"},
		"no id": {status: 200, body: `{"users":[{"email":"a@example.test"}]}`}, "no list": {status: 200, body: `{}`},
	} {
		s := newServer()
		s.says[users("", 50, 0)] = says
		out, err := admin.New(f.Kernel, s).Users(context.Background(), admin.View{})
		if problemOf(t, err); out.Rows != nil || out.Access != "" {
			t.Errorf("%s: users = %+v", name, out)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	for _, at := range []string{overview, waiting} {
		s := newServer()
		s.before = func(path string) {
			if path == at {
				cancel()
			}
		}
		if _, err := admin.New(f.Kernel, s).Overview(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("canceled at %s: %v", at, err)
		}
		ctx, cancel = context.WithCancel(context.Background())
	}
	cancel()
	// The rest still counts when only the list of who waits does not come.
	s := newServer()
	s.says[waiting] = said{err: errors.New("no")}
	if out := look(t, admin.New(f.Kernel, s)); out.Users != 7 || out.Waiting != nil {
		t.Errorf("without the list of who waits = %+v", out)
	}
}

func TestWhoWaits(t *testing.T) {
	f := kerneltest.New(t)
	now := f.Now()
	request := func(id, label string, ends time.Duration) string {
		name, _ := json.Marshal(label)
		return fmt.Sprintf(`{"deviceId":%q,"label":%s,"requestedAt":%q,"expiresAt":%q}`,
			id, name, now.Add(-time.Minute).UTC().Format(time.RFC3339Nano), now.Add(ends).UTC().Format(time.RFC3339Nano))
	}
	list := []string{
		request("late", "Phone\u202e\n of  \tSam\u0007", 9*time.Minute),
		request("gone", "Old", 0),
		request("b", strings.Repeat("ä", 90), 2*time.Minute),
		request("a", "", 2*time.Minute),
	}
	for i := range 9 {
		list = append(list, request("more"+strconv.Itoa(i), "x", time.Hour))
	}
	s := newServer()
	s.says[waiting] = said{200, "[" + strings.Join(list, ",") + "]", nil}
	out := look(t, admin.New(f.Kernel, s)).Waiting
	if out == nil || out.Count != 12 || len(out.Requests) != 10 {
		t.Fatalf("waiting = %+v, want 12 with the first 10", out)
	}
	first := out.Requests[:3]
	if first[0].ID != "a" || first[0].Name != "" || first[1].ID != "b" || first[1].Name != strings.Repeat("ä", 80) || first[2].Name != "Phone of Sam" {
		t.Errorf("first = %+v, want the ones that end first, with clean names", first)
	}
	if !first[0].Ends.Equal(now.Add(2*time.Minute)) || !first[0].Asked.Equal(now.Add(-time.Minute)) || first[0].Ends.Location() != now.Location() {
		t.Errorf("times = %+v", first[0])
	}
	for _, broken := range []string{`{}`, `[{"deviceId":"x"}]`, `[{"deviceId":"","requestedAt":"2026-01-01T00:00:00Z","expiresAt":"2099-01-01T00:00:00Z"}]`, `null`} {
		s.says[waiting] = said{200, broken, nil}
		if out := look(t, admin.New(f.Kernel, s)); out.Waiting != nil || out.Users != 7 {
			t.Errorf("%s: %+v, want that nobody knows who waits", broken, out)
		}
	}
}

func TestAnswersAreKeptForHalfAMinute(t *testing.T) {
	f := kerneltest.New(t)
	s := newServer()
	api := admin.New(f.Kernel, s)
	start := f.Now()
	asks := func(what string, want int) {
		t.Helper()
		s.asked = nil
		if out := look(t, api); out.Access != admin.Granted {
			t.Errorf("%s: %+v", what, out)
		}
		if len(s.asked) != want {
			t.Errorf("%s: asked %v, want %d requests", what, s.asked, want)
		}
	}
	asks("first", 2)
	f.Clock.Set(start.Add(29 * time.Second))
	asks("fresh", 0)
	if out := look(t, api); !out.Checked.Equal(start) {
		t.Errorf("checked = %v, want when the server said it", out.Checked)
	}
	f.Clock.Set(start.Add(30 * time.Second))
	asks("too old", 2)
	f.Clock.Set(start)
	asks("the clock went back", 2)
	api.Forget()
	asks("forgotten", 2)
	s.on.SignIn = "somebody else"
	asks("another sign-in", 2)
	s.on.Address = "https://other.example"
	asks("another server", 2)
	s.on.SignIn = ""
	look(t, api)
	s.on.SignIn = "somebody else"
	asks("signed out between", 2)
	s.says[overview] = said{status: 500}
	api.Forget()
	for range 2 {
		s.asked = nil
		if _, err := api.Overview(context.Background()); err == nil || len(s.asked) != 1 {
			t.Errorf("an error was kept: %v, %v", s.asked, err)
		}
	}
}

// Nobody sees what a server said to somebody else, and Forget holds for what is still on its way.
func TestAnswersOnTheirWay(t *testing.T) {
	f := kerneltest.New(t)
	s := newServer()
	api := admin.New(f.Kernel, s)
	s.before = func(path string) {
		if path == overview {
			s.before = func(string) { s.says[overview] = said{200, `{"totalUsers":9}`, nil} }
			s.on.SignIn = "somebody else"
		}
	}
	if out := look(t, api); out.Users != 9 || len(s.asked) != 3 {
		t.Errorf("after a change of sign-in: %+v by %v, want it asked again", out, s.asked)
	}
	s.before = func(string) { s.on.SignIn += "!" }
	api.Forget()
	if _, err := api.Overview(context.Background()); problemOf(t, err).Code != admin.ProblemUnreachable {
		t.Errorf("a sign-in that changes all the time: %v", err)
	}
	if _, err := api.Users(context.Background(), admin.View{}); problemOf(t, err).Code != admin.ProblemUnreachable {
		t.Errorf("a sign-in that changes all the time: %v", err)
	}
	s.before = func(string) { api.Forget() }
	look(t, api)
	s.before, s.asked = nil, nil
	if look(t, api); len(s.asked) != 2 {
		t.Errorf("asked %v after Forget, want both again", s.asked)
	}
}

func TestConsoleAddress(t *testing.T) {
	f := kerneltest.New(t)
	for address, want := range map[string]string{
		"https://money.example":       "https://money.example/console/",
		"http://localhost:8080":       "http://localhost:8080/console/",
		"wss://money.example":         "",
		"javascript:alert(1)//x":      "",
		"https://a.example/x?k=v#top": "https://a.example/x/console/",
		"https://[":                   "",
	} {
		s := newServer()
		s.on.Address = address
		if got := look(t, admin.New(f.Kernel, s)).ConsoleURL; got != want {
			t.Errorf("console of %q = %q, want %q", address, got, want)
		}
	}
}

func users(search string, limit, offset int) string {
	q := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	if search != "" {
		q.Set("q", search)
	}
	return "/v1/admin/users?" + q.Encode()
}

// silent is a server that takes a question and says nothing until nobody waits any more.
type silent struct {
	*server
	to string
}

func (s silent) Get(ctx context.Context, on admin.Connection, path string) (int, []byte, error) {
	if path != s.to {
		return s.server.Get(ctx, on, path)
	}
	<-ctx.Done()
	return 0, nil, ctx.Err()
}

// The page stood on its gray lines for as long as such a server liked.
func TestAServerThatNeverAnswers(t *testing.T) {
	f := kerneltest.New(t)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		_, err := admin.New(f.Kernel, silent{newServer(), overview}).Overview(t.Context())
		if got := problemOf(t, err).Code; got != admin.ProblemUnreachable {
			t.Errorf("it says %q", got)
		}
		if waited := time.Since(start); waited != 15*time.Second {
			t.Errorf("it waited %v", waited)
		}
		// The rest counts when only the question about waiting devices has no answer.
		if out := look(t, admin.New(f.Kernel, silent{newServer(), waiting})); out.Users != 7 || out.Waiting != nil {
			t.Errorf("overview = %+v", out)
		}
		left, leave := context.WithCancel(t.Context())
		leave()
		if _, err := admin.New(f.Kernel, silent{newServer(), overview}).Overview(left); !errors.Is(err, context.Canceled) {
			t.Errorf("whoever left gets %v", err)
		}
	})
}
