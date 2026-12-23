// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
)

// answersWithin is a time for a whole answer that no test reaches by accident.
const answersWithin = time.Minute

// askingAt is a household that asks the AI service at an address, with the client the server uses.
func askingAt(t *testing.T, address string, silence, all time.Duration) (*AIService, context.Context) {
	t.Helper()
	store, master := openTestStore(t), []byte("0123456789abcdef0123456789abcdef")
	if err := store.UpsertUser(User{ID: "u1", Provider: "token", Subject: "u1", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutAIKey("u1", "openai", "sk-server-secret", master); err != nil {
		t.Fatal(err)
	}
	svc := NewAIService(store, AIServiceConfig{MasterKey: master, BaseURL: address, UpstreamTimeout: silence, AnswerTimeout: all, UpstreamRetries: 2})
	return svc, ContextWithAuthUser(context.Background(), AuthUser{ID: "u1"})
}

func TestRedirectsAreRefused(t *testing.T) {
	var here, there atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { there.Add(1) }))
	defer other.Close()
	hello := []ai.Message{{Role: ai.RoleUser, Content: "hello"}}
	for _, code := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			here.Add(1)
			http.Redirect(w, r, other.URL+r.URL.Path, code)
		}))
		svc, ctx := askingAt(t, service.URL, 0, 0)
		for name, ask := range map[string]func() error{
			"question": func() error { _, err := svc.Chat(ctx, AIChatRequest{Model: "gpt-4o", Messages: hello}); return err },
			"stream": func() error {
				_, err := svc.ChatStream(ctx, AIChatRequest{Model: "o4-mini", Messages: hello}, func(string) {})
				return err
			},
			"picture": func() error {
				_, err := svc.Vision(ctx, AIVisionRequest{Model: "gpt-4o", SystemPrompt: "You read receipts.", UserText: "read it", ImageURL: "data:image/png;base64,AAAA"})
				return err
			},
		} {
			here.Store(0)
			err := ask()
			if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "Whoever looks after your server can check its address") {
				t.Errorf("%s after %d: %v", name, code, err)
			}
			if here.Load() != 1 {
				t.Errorf("%s after %d: asked %d times", name, code, here.Load())
			}
		}
		if got := svc.ListModels(ctx); len(got) != len(defaultAIModels) {
			t.Errorf("the models after %d are %v", code, got)
		}
		if used, _, err := svc.store.GetUsage("u1", svc.now()); err != nil || used.Requests != 0 {
			t.Errorf("%d requests count after %d: %v", used.Requests, code, err)
		}
		service.Close()
	}
	if there.Load() != 0 {
		t.Errorf("the other address got %d requests", there.Load())
	}
}

// The limit is for silence: an answer may take longer than it as long as it goes on.
func TestLongAnswersMayGoOn(t *testing.T) {
	const silence = 600 * time.Millisecond
	events := strings.SplitAfter(responsesStream([]string{"It ", "goes ", "on ", "and ", "on."}, 2, 3), "\n\n")
	for name, c := range map[string]struct {
		events int
		all    time.Duration
		want   codes.Code
	}{
		"goes on":        {len(events), answersWithin, codes.OK},
		"stops half-way": {2, answersWithin, codes.DeadlineExceeded},
		"never begins":   {0, answersWithin, codes.DeadlineExceeded},
		"never ends":     {len(events), silence, codes.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				for _, event := range events[:c.events] {
					time.Sleep(silence / 3)
					fmt.Fprint(w, event)
					w.(http.Flusher).Flush()
				}
				if c.events < len(events) {
					<-r.Context().Done()
				}
			}))
			defer service.Close()
			svc, ctx := askingAt(t, service.URL, silence, c.all)
			begin := time.Now()
			got, err := svc.ChatStream(ctx, AIChatRequest{Model: "o4-mini", Messages: []ai.Message{{Role: ai.RoleUser, Content: "hello"}}}, func(string) {})
			if status.Code(err) != c.want {
				t.Fatalf("%v after %s", err, time.Since(begin))
			}
			if c.want == codes.OK && (got.Content != "It goes on and on." || time.Since(begin) < silence) {
				t.Errorf("%q after %s", got.Content, time.Since(begin))
			}
		})
	}
}

// Whoever closes the page while an answer is being written ends the request at the AI service as well.
func TestLeavingEndsTheRequest(t *testing.T) {
	over := make(chan struct{})
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, strings.SplitAfter(responsesStream([]string{"It goes on"}, 2, 3), "\n\n")[0])
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(over)
	}))
	defer service.Close()
	const master = "0123456789abcdef0123456789abcdef"
	store := openTestStore(t)
	bridge := httptest.NewServer(NewMux(Config{AuthMode: "token", Token: "dev-token", MasterKey: master, OpenAIBaseURL: service.URL, AppOrigin: "*"}, store))
	defer bridge.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	conn, err := syncbridge.Dial(ctx, syncbridge.Config{ServerURL: bridge.URL, Token: "dev-token"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var stored backendrpc.SetKeyResponse
	if err := conn.Invoke(ctx, backendrpc.MethodAISetKey, backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-server-secret"}, &stored, backendrpc.JSONCallOptions()...); err != nil {
		t.Fatal(err)
	}
	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, backendrpc.MethodAIChatStream, backendrpc.JSONCallOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.SendMsg(&backendrpc.ChatRequest{Model: "o4-mini", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "hello"}}}); err != nil {
		t.Fatal(err)
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatal(err)
	}
	var first backendrpc.CompletionChunk
	if err := stream.RecvMsg(&first); err != nil || first.Content != "It goes on" {
		t.Fatalf("%+v, %v", first, err)
	}
	if err := conn.Close(); err != nil { // the page is gone, without a word
		t.Fatal(err)
	}
	select {
	case <-over:
	case <-ctx.Done():
		t.Error("the AI service goes on writing for nobody")
	}
}

// The address of another service can hold a name, a password, a port and a path. Only the host is for the
// members of the household, whatever goes wrong.
func TestHouseholdReadsOnlyTheHost(t *testing.T) {
	const address, host = "https://user:secret@llm.example.com:8443/v1", "llm.example.com"
	answer := func(code int, body io.Reader) roundTripFunc {
		return func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(body)}, nil
		}
	}
	for name, c := range map[string]struct {
		client roundTripFunc
		says   string
	}{
		"refused key":   {answer(401, strings.NewReader("")), host},
		"refused":       {answer(403, strings.NewReader("")), host},
		"no such model": {answer(404, strings.NewReader("")), host},
		"odd answer":    {answer(418, strings.NewReader("")), host},
		"too many":      {answer(429, strings.NewReader("")), host},
		"no credit":     {answer(429, strings.NewReader(`{"error":{"message":"You exceeded your quota"}}`)), host},
		"trouble":       {answer(500, strings.NewReader("")), host},
		"redirect": {func(r *http.Request) (*http.Response, error) {
			return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: errRedirected}
		}, "at another address"},
		"not reached": {func(r *http.Request) (*http.Response, error) {
			return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: errors.New("dial tcp 10.0.0.7:8443: refused")}
		}, "couldn't reach the AI service"},
		"broke off early": {answer(200, iotest.ErrReader(errors.New("read tcp 10.0.0.7:8443: reset"))), "couldn't reach the AI service"},
	} {
		svc, ctx := askingAt(t, address, 0, 0)
		svc.client, svc.upstreamRetries = c.client, 0
		_, err := svc.Chat(ctx, AIChatRequest{Model: "gpt-4o", Messages: []ai.Message{{Role: ai.RoleUser, Content: "hello"}}})
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v does not say %q", name, err, c.says)
			continue
		}
		for _, private := range []string{"user:", "secret", "8443", "/v1", "https:", "10.0.0.7"} {
			if strings.Contains(err.Error(), private) {
				t.Errorf("%s: %q holds %s", name, err, private)
			}
		}
	}
	for address, want := range map[string]string{"": "", "https://api.openai.com/v1": "", address: host, "http://[::1]:80/v1": "::1", "/v1": "The AI service", "::": "The AI service"} {
		if got := publicAddress(address); got != want {
			t.Errorf("%q is %q, not %q", address, got, want)
		}
	}
}
