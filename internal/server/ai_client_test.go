// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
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
