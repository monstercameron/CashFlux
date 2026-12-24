// SPDX-License-Identifier: MIT

package accountrpc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/wireclient"
)

func TestChatStreamEarlyEOFIsErrStreamLost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_fw/rpc/"+ProcAIChatStream {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("event: data\ndata: {\"content\":\"partial\"}\n\n"))
		_, _ = w.Write([]byte("event: end\n\n"))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, func() string { return "tok" })
	var got string
	err := client.ChatStream(context.Background(), backendrpc.ChatRequest{
		Model:    "gpt-5.4-mini",
		Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "hi"}},
	}, func(ch backendrpc.CompletionChunk) {
		got += ch.Content
	})
	if !errors.Is(err, wireclient.ErrStreamLost) {
		t.Fatalf("ChatStream without Done err = %v, want ErrStreamLost", err)
	}
	if got != "partial" {
		t.Fatalf("received partial = %q, want partial", got)
	}
}

func TestVisionStreamTruncatedIsErrStreamLost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_fw/rpc/"+ProcAIVisionStream {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("event: data\ndata: {\"content\":\"cut\"}\n\n"))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, func() string { return "tok" })
	err := client.VisionStream(context.Background(), backendrpc.VisionRequest{
		Model:        "gpt-4o",
		SystemPrompt: "read",
		UserText:     "text",
		ImageURL:     "data:image/png;base64,AAAA",
	}, nil)
	if !errors.Is(err, wireclient.ErrStreamLost) {
		t.Fatalf("VisionStream truncated err = %v, want ErrStreamLost", err)
	}
}

func TestClientSendsIdempotencyKeyHeader(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get(IdempotencyKeyHeader)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"checkoutUrl":"https://pay.example.test/c"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, func() string { return "tok" }, WithIdempotencyKey(func() string { return "idem-123" }))
	resp, err := client.CreateCheckoutSession(context.Background(), backendrpc.CreateCheckoutSessionRequest{Plan: "annual"})
	if err != nil {
		t.Fatalf("CreateCheckoutSession: %v", err)
	}
	if resp.CheckoutURL != "https://pay.example.test/c" || gotKey != "idem-123" {
		t.Fatalf("resp=%+v key=%q", resp, gotKey)
	}
}

func TestClientClassifiesAuthErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":401,"code":"unauthenticated","message":"authentication required"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, nil)
	if _, err := client.GetBillingStatus(context.Background(), backendrpc.GetBillingStatusRequest{}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("GetBillingStatus err = %v, want ErrUnauthenticated", err)
	}
}
