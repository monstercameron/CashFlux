// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// chunkStream is the server's end of a stream of an answer. It keeps what is sent.
type chunkStream struct {
	ctx    context.Context
	chunks []backendrpc.CompletionChunk
}

func (s *chunkStream) SetHeader(metadata.MD) error  { return nil }
func (s *chunkStream) SendHeader(metadata.MD) error { return nil }
func (s *chunkStream) SetTrailer(metadata.MD)       {}
func (s *chunkStream) Context() context.Context     { return s.ctx }
func (s *chunkStream) RecvMsg(any) error            { return nil }
func (s *chunkStream) SendMsg(m any) error {
	s.chunks = append(s.chunks, *m.(*backendrpc.CompletionChunk))
	return nil
}

// An account has the provider it was made with: a user name, a sign-in service or an approved device.
// Each of them can keep a key, and stays the account it was.
func TestSetKeyWorksForEveryKindOfAccount(t *testing.T) {
	for _, u := range []User{
		{ID: "local:priya", Provider: "local", Subject: "priya"},
		{ID: "google:117", Provider: "google", Subject: "117", Email: "priya@example.test"},
		{ID: "device:abc", Provider: "device", Subject: "abc"},
		{ID: "dev", Provider: "token", Subject: "dev"},
	} {
		t.Run(u.Provider, func(t *testing.T) {
			store := openTestStore(t)
			u.CreatedAt = time.Now().UTC().Truncate(time.Second)
			if err := store.UpsertUser(u); err != nil {
				t.Fatal(err)
			}
			before, _, err := store.GetUserByID(u.ID)
			if err != nil {
				t.Fatal(err)
			}
			svc := newAIService(store, Config{MasterKey: "0123456789abcdef0123456789abcdef"})
			resp, err := svc.SetKey(ContextWithAuthUser(context.Background(), AuthUser{ID: u.ID}), backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-made-up"})
			if err != nil || !resp.Stored {
				t.Fatalf("SetKey = %+v, %v", resp, err)
			}
			if after, ok, err := store.GetUserByID(u.ID); err != nil || !ok || after != before {
				t.Errorf("the account is %+v (%v, %v), it was %+v", after, ok, err, before)
			}
		})
	}
}

// A token outlives its account by some minutes. Keeping a key must not bring the account back.
func TestSetKeyDoesNotBringADeletedAccountBack(t *testing.T) {
	store := openTestStore(t)
	if err := store.UpsertUser(User{ID: "dev", Provider: "token", Subject: "dev", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeleteAccount("dev"); err != nil {
		t.Fatal(err)
	}
	svc := newAIService(store, Config{MasterKey: "0123456789abcdef0123456789abcdef"})
	_, err := svc.SetKey(ContextWithAuthUser(context.Background(), AuthUser{ID: "dev"}), backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-made-up"})
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("SetKey err = %v, want Unauthenticated", err)
	}
	if _, ok, err := store.GetUserByID("dev"); err != nil || ok {
		t.Errorf("the deleted account is there again (%v, %v)", ok, err)
	}
}

// Ordinary models answer in one piece, also when a stream was asked for. The piece has to arrive, and a
// picture that was only read in part has to say so.
func TestAnswersInOnePieceArrive(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"one piece"},"finish_reason":"length"}],"usage":{"total_tokens":7}}`))
	}))
	defer upstream.Close()
	store := openTestStore(t)
	svc := newAIService(store, Config{MasterKey: "0123456789abcdef0123456789abcdef", OpenAIBaseURL: upstream.URL})
	ctx := ContextWithAuthUser(context.Background(), AuthUser{ID: "dev"})
	if _, err := svc.SetKey(ctx, backendrpc.SetKeyRequest{Provider: "openai", Key: "sk-made-up"}); err != nil {
		t.Fatal(err)
	}
	check := func(what string, s *chunkStream, err error) {
		t.Helper()
		if err != nil || len(s.chunks) != 1 {
			t.Fatalf("%s: %d chunks, %v", what, len(s.chunks), err)
		}
		if c := s.chunks[0]; c.Content != "one piece" || !c.Done || c.FinishReason != "length" {
			t.Errorf("%s sent %+v", what, c)
		}
	}
	chat := &chunkStream{ctx: ctx}
	check("ChatStream", chat, svc.ChatStreamRPC(backendrpc.ChatRequest{Model: "gpt-4o", Messages: []backendrpc.Message{{Role: ai.RoleUser, Content: "hello"}}}, chat))
	picture := backendrpc.VisionRequest{Model: "gpt-4o", SystemPrompt: "read receipts", UserText: "read", ImageURL: "data:image/png;base64,iVBORw0KGgo="}
	vision := &chunkStream{ctx: ctx}
	check("VisionStream", vision, svc.VisionStreamRPC(picture, vision))
	if out, err := svc.VisionRPC(ctx, picture); err != nil || out.FinishReason != "length" {
		t.Errorf("Vision = %+v, %v", out, err)
	}
}
