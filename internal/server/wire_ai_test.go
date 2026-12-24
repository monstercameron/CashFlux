// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/airelay"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
	"github.com/monstercameron/CashFlux/internal/wireclient"
	"google.golang.org/grpc"
)

const testWireMasterKey = "0123456789abcdef0123456789abcdef"

func setupAIWireEnv(t *testing.T, cfg Config, upstream http.HandlerFunc) (*Frame, *httptest.Server, *Store, string) {
	t.Helper()
	fakeAI := httptest.NewServer(upstream)
	t.Cleanup(fakeAI.Close)
	if cfg.MasterKey == "" {
		cfg.MasterKey = testWireMasterKey
	}
	if cfg.OpenAIBaseURL == "" {
		cfg.OpenAIBaseURL = fakeAI.URL
	}
	if cfg.AppOrigin == "" {
		cfg.AppOrigin = "*"
	}
	cfg.RegistrationOpen = true
	frame, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	now := time.Now().UTC()
	if err := st.UpsertUser(User{ID: "ai-paid", Provider: "token", Subject: "ai-paid", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSubscription(Subscription{
		UserID: "ai-paid", Provider: "stripe", ProviderCustomer: "c-ai",
		ProviderSubscription: "s-ai", Plan: "cloud", Status: "active",
		CurrentPeriodEnd: now.Add(time.Hour), UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	tok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "ai-paid", 5*time.Minute)
	return frame, srv, st, tok
}

func TestAIWireAuthAndEntitlementGuards(t *testing.T) {
	_, srv, st, paidTok := setupAIWireEnv(t, Config{Billing: true}, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.4-mini"}]}`))
	})
	now := time.Now().UTC()
	if err := st.UpsertUser(User{ID: "ai-unpaid", Provider: "local", Subject: "unpaid", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	unpaidTok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "ai-unpaid", 5*time.Minute)
	ctx := context.Background()
	anon := accountrpc.NewClient(srv.URL, nil)
	unpaid := accountrpc.NewClient(srv.URL, func() string { return unpaidTok })
	paid := accountrpc.NewClient(srv.URL, func() string { return paidTok })

	if _, err := anon.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-abc"}); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon SetKey = %v", err)
	}
	if _, err := anon.ListModels(ctx, backendrpc.ListModelsRequest{}); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon ListModels = %v", err)
	}
	if _, err := anon.Chat(ctx, backendrpc.ChatRequest{}); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon Chat = %v", err)
	}
	if _, err := anon.Vision(ctx, backendrpc.VisionRequest{}); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon Vision = %v", err)
	}
	if err := anon.ChatStream(ctx, backendrpc.ChatRequest{}, nil); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon ChatStream = %v", err)
	}
	if err := anon.VisionStream(ctx, backendrpc.VisionRequest{}, nil); !errors.Is(err, accountrpc.ErrUnauthenticated) {
		t.Fatalf("anon VisionStream = %v", err)
	}
	for name, call := range map[string]func() error{
		"SetKey": func() error {
			_, err := unpaid.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-abc"})
			return err
		},
		"ListModels":   func() error { _, err := unpaid.ListModels(ctx, backendrpc.ListModelsRequest{}); return err },
		"Chat":         func() error { _, err := unpaid.Chat(ctx, backendrpc.ChatRequest{}); return err },
		"Vision":       func() error { _, err := unpaid.Vision(ctx, backendrpc.VisionRequest{}); return err },
		"ChatStream":   func() error { return unpaid.ChatStream(ctx, backendrpc.ChatRequest{}, nil) },
		"VisionStream": func() error { return unpaid.VisionStream(ctx, backendrpc.VisionRequest{}, nil) },
	} {
		if err := call(); !errors.Is(err, accountrpc.ErrForbidden) {
			t.Errorf("unpaid %s = %v, want ErrForbidden", name, err)
		}
	}
	if _, err := paid.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-paid-ok"}); err != nil {
		t.Fatalf("paid SetKey = %v", err)
	}
	if _, err := paid.ListModels(ctx, backendrpc.ListModelsRequest{}); err != nil {
		t.Fatalf("paid ListModels = %v", err)
	}
}

func TestAIWireRoundTripTruncatedAndNoSecretDebugLogs(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(syncWriter{mu: &mu, w: &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	const (
		secretKey    = "sk-ULTRA_SECRET_OPENAI_KEY_7731"
		secretJevKey = "jev-ULTRA_SECRET_JEV_KEY_8821"
		secretPrompt = "SECRET_PROMPT_MORTGAGE_9911"
		secretImage  = "data:image/png;base64,U0VDUkVUX0lNQUdFXzY2NTE="
		secretAnswer = "SECRET_ANSWER_BALANCE_5541"
	)
	var sawURLQuery atomic.Bool
	_, srv, _, tok := setupAIWireEnv(t, Config{Logger: logger, AIAllowedModels: []string{"gpt-4o", "gpt-5.4-mini"}}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || strings.Contains(r.URL.Path, "sk-") {
			sawURLQuery.Store(true)
		}
		if r.URL.Path == "/responses" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(responsesStream([]string{"part1-", secretAnswer}, 4, 5)))
			return
		}
		if r.URL.Path == "/chat/completions" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`, secretAnswer)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4o"},{"id":"gpt-5.4-mini"}]}`))
	})
	client := accountrpc.NewClient(srv.URL, func() string { return tok })
	exerciseAIWireCalls(t, client, secretKey, secretPrompt, secretImage, secretAnswer)
	exerciseAIRelayNoLeak(t, secretJevKey, secretPrompt, secretAnswer)
	if sawURLQuery.Load() {
		t.Fatal("upstream AI URL contained query string or key")
	}
	mu.Lock()
	logged := buf.String()
	mu.Unlock()
	for _, s := range []string{secretKey, secretJevKey, secretPrompt, secretImage, secretAnswer} {
		if strings.Contains(logged, s) {
			t.Fatalf("debug log leaked %q:\n%s", s, logged)
		}
	}
}

func exerciseAIWireCalls(t *testing.T, client *accountrpc.Client, secretKey, secretPrompt, secretImage, secretAnswer string) {
	t.Helper()
	ctx := context.Background()
	if _, err := client.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: secretKey}); err != nil {
		t.Fatal(err)
	}
	chatResp, err := client.Chat(ctx, backendrpc.ChatRequest{
		Model: "gpt-4o", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: secretPrompt}},
	})
	if err != nil || chatResp.FinishReason != "length" || chatResp.Content != secretAnswer {
		t.Fatalf("Chat = (%+v, %v), want finish_reason=length", chatResp, err)
	}
	visResp, err := client.Vision(ctx, backendrpc.VisionRequest{
		Model: "gpt-4o", SystemPrompt: "read", UserText: secretPrompt, ImageURL: secretImage,
	})
	if err != nil || visResp.FinishReason != "length" {
		t.Fatalf("Vision = (%+v, %v), want finish_reason=length", visResp, err)
	}
	var streamed strings.Builder
	var last backendrpc.CompletionChunk
	if err := client.ChatStream(ctx, backendrpc.ChatRequest{
		Model: "gpt-5.4-mini", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: secretPrompt}},
	}, func(ch backendrpc.CompletionChunk) {
		streamed.WriteString(ch.Content)
		if ch.Done {
			last = ch
		}
	}); err != nil || streamed.String() != "part1-"+secretAnswer || !last.Done {
		t.Fatalf("ChatStream = (%q, %+v, %v)", streamed.String(), last, err)
	}
	var visChunk backendrpc.CompletionChunk
	if err := client.VisionStream(ctx, backendrpc.VisionRequest{
		Model: "gpt-4o", SystemPrompt: "read", UserText: secretPrompt, ImageURL: secretImage,
	}, func(ch backendrpc.CompletionChunk) {
		visChunk = ch
	}); err != nil || !visChunk.Done || visChunk.FinishReason != "length" {
		t.Fatalf("VisionStream = (%+v, %v)", visChunk, err)
	}
}

func exerciseAIRelayNoLeak(t *testing.T, secretJevKey, secretPrompt, secretAnswer string) {
	t.Helper()
	fakeJev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"answer":%q}`, secretAnswer)
	}))
	defer fakeJev.Close()
	relay := airelay.New(map[string]string{airelay.Jev: fakeJev.URL})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, airelay.Path+airelay.Jev+"/systemone", strings.NewReader(`{"prompt":"`+secretPrompt+`"}`))
	req.Header.Set("Authorization", "Bearer "+secretJevKey)
	relay.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), secretJevKey) {
		t.Fatalf("airelay status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestAIWireRedactsProviderErrors(t *testing.T) {
	const leakedKey = "sk-ECHOED_BY_PROVIDER_9001"
	const leakedPII = "alice-ssn-123-45-6789"
	_, srv, _, tok := setupAIWireEnv(t, Config{}, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"error":{"message":"invalid key %s for %s"}}`, leakedKey, leakedPII)
	})
	client := accountrpc.NewClient(srv.URL, func() string { return tok })
	ctx := context.Background()
	if _, err := client.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: leakedKey}); err != nil {
		t.Fatal(err)
	}
	_, err := client.Chat(ctx, backendrpc.ChatRequest{
		Model: "gpt-4o", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "hello"}},
	})
	if err == nil {
		t.Fatal("expected error from provider 400")
	}
	if strings.Contains(err.Error(), leakedKey) || strings.Contains(err.Error(), leakedPII) {
		t.Fatalf("Wire AI error leaked provider text: %v", err)
	}
}

func TestAIWireSharedLimitsStreamStopExpiryAndCORS(t *testing.T) {
	started := make(chan struct{}, 2)
	releaseUpstream := make(chan struct{})
	_, srv, _, tok := setupAIWireEnv(t, Config{
		AppOrigin:             "*",
		GRPCMaxStreamsPerUser: 1,
		AIRequestsPerDay:      2,
	}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/responses" {
			started <- struct{}{}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: response.output_text.delta\ndata: {\"delta\":\"hi\"}\n\n"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case <-releaseUpstream:
			case <-r.Context().Done():
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	})
	// CORS preflight and foreign origin on AI streams match Watch.
	_, corsSrv, _, corsTok := setupAIWireEnv(t, Config{AppOrigin: "https://app.example.test"}, func(w http.ResponseWriter, r *http.Request) {})
	for _, proc := range []string{accountrpc.ProcAIChatStream, accountrpc.ProcAIVisionStream} {
		preReq, _ := http.NewRequest(http.MethodOptions, corsSrv.URL+"/_fw/rpc/"+proc, nil)
		preReq.Header.Set("Origin", "https://app.example.test")
		preResp, err := http.DefaultClient.Do(preReq)
		if err != nil {
			t.Fatal(err)
		}
		preResp.Body.Close()
		if preResp.StatusCode != http.StatusNoContent {
			t.Fatalf("%s preflight = %d, want 204", proc, preResp.StatusCode)
		}
		forResp := postRawRPC(t, corsSrv.URL+"/_fw/rpc/"+proc, `{}`, "https://evil.example.test", corsTok)
		forResp.Body.Close()
		if forResp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign origin = %d, want 403", proc, forResp.StatusCode)
		}
	}
	client := accountrpc.NewClient(srv.URL, func() string { return tok })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel() // a stream that does not end must not hold up the server of the test
	if _, err := client.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-shared-limit"}); err != nil {
		t.Fatal(err)
	}
	// Shared concurrent stream limit: 1 stream on /grpc blocks 2nd stream on Wire.
	conn, err := syncbridge.Dial(ctx, syncbridge.Config{ServerURL: srv.URL, Token: tok})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	sCtx, sCancel := context.WithCancel(ctx)
	gStream, err := conn.NewStream(sCtx, &grpc.StreamDesc{ServerStreams: true}, backendrpc.MethodAIChatStream, backendrpc.JSONCallOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	if err := gStream.SendMsg(&backendrpc.ChatRequest{
		Model: "gpt-5.4-mini", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "hold"}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = gStream.CloseSend()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("gRPC stream never reached upstream")
	}
	if err := client.ChatStream(ctx, backendrpc.ChatRequest{
		Model: "gpt-5.4-mini", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "second"}},
	}, nil); !errors.Is(err, accountrpc.ErrRateLimited) {
		t.Fatalf("second AI stream over Wire = %v, want ErrRateLimited", err)
	}
	sCancel()
	close(releaseUpstream)
	var drain backendrpc.CompletionChunk
	_ = gStream.RecvMsg(&drain)
}

func TestAIWireStreamStopsOnStopSignalAndExpiry(t *testing.T) {
	started := make(chan struct{}, 2)
	frame, srv, _, tok := setupAIWireEnv(t, Config{}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/responses" {
			started <- struct{}{}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: response.output_text.delta\ndata: {\"delta\":\"wait\"}\n\n"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.4-mini"}]}`))
	})
	client := accountrpc.NewClient(srv.URL, func() string { return tok })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel() // a stream that does not end must not hold up the server of the test
	if _, err := client.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-stop-test"}); err != nil {
		t.Fatal(err)
	}
	// 1. Wire ends an active stream when the session of the caller is over.
	// Use >1s TTL because JWT exp is whole epoch seconds.
	shortTok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "ai-paid", 2*time.Second)
	expClient := accountrpc.NewClient(srv.URL, func() string { return shortTok })
	expDone := make(chan error, 1)
	go func() {
		expDone <- expClient.ChatStream(ctx, backendrpc.ChatRequest{
			Model: "gpt-5.4-mini", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "expire"}},
		}, nil)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("expiry stream did not reach upstream")
	}
	select {
	case err := <-expDone:
		if err == nil {
			t.Fatal("expired ChatStream returned nil; want error")
		}
		if !errors.Is(err, accountrpc.ErrUnauthenticated) && !errors.Is(err, wireclient.ErrStreamLost) {
			t.Fatalf("expired ChatStream err = %v, want ErrUnauthenticated or ErrStreamLost", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("ChatStream did not stop on session expiry")
	}
	// 2. stopSignal terminates an active stream immediately with an error.
	done := make(chan error, 1)
	go func() {
		done <- client.ChatStream(ctx, backendrpc.ChatRequest{
			Model: "gpt-5.4-mini", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "hold"}},
		}, nil)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not reach upstream")
	}
	frame.news.send()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ChatStream returned nil when stopSignal fired; want error")
		}
		if !errors.Is(err, accountrpc.ErrUnavailable) && !errors.Is(err, wireclient.ErrStreamLost) {
			t.Fatalf("ChatStream stop err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ChatStream did not stop promptly on stopSignal")
	}
}

func TestAIWireSharedDailyLimitAndVisionBodyLimits(t *testing.T) {
	_, srv, _, tok := setupAIWireEnv(t, Config{AIRequestsPerDay: 2}, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	})
	client := accountrpc.NewClient(srv.URL, func() string { return tok })
	ctx := context.Background()
	if _, err := client.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-img-test"}); err != nil {
		t.Fatal(err)
	}
	// Picture near the old 4 MiB limit succeeds (counts 1 of 2 daily requests).
	bigImg := "data:image/png;base64," + strings.Repeat("A", (4<<20)-100)
	if _, err := client.Vision(ctx, backendrpc.VisionRequest{
		Model: "gpt-4o", SystemPrompt: "read", UserText: "img", ImageURL: bigImg,
	}); err != nil {
		t.Fatalf("near-limit Vision failed: %v", err)
	}
	// Second request over /grpc consumes slot 2 of 2.
	conn, err := syncbridge.Dial(ctx, syncbridge.Config{ServerURL: srv.URL, Token: tok})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var gResp backendrpc.Completion
	if err := conn.Invoke(ctx, backendrpc.MethodAIChat, backendrpc.ChatRequest{
		Model: "gpt-4o", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "two"}},
	}, &gResp, backendrpc.JSONCallOptions()...); err != nil {
		t.Fatalf("gRPC Chat 2/2 failed: %v", err)
	}
	// Third request over Wire hits the shared daily cap.
	if _, err := client.Chat(ctx, backendrpc.ChatRequest{
		Model: "gpt-4o", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "three"}},
	}); !errors.Is(err, accountrpc.ErrRateLimited) {
		t.Fatalf("Wire Chat 3/2 = %v, want ErrRateLimited", err)
	}
	// Oversized request is rejected with 413.
	tooBig := `{"provider":"openai","key":"sk-` + strings.Repeat("x", int(accountrpc.MaxAISetKeyBodyBytes)+1024) + `"}`
	resp := postRawRPC(t, srv.URL+"/_fw/rpc/"+accountrpc.ProcAISetKey, tooBig, "", tok)
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized SetKey status = %d, want 413", resp.StatusCode)
	}
}
