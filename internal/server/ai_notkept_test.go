// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
)

// OpenAI is told with every request not to keep it. Another service may refuse the word where it does
// not know it.
func TestRequestsAreNotKept(t *testing.T) {
	store := openTestStore(t)
	master := []byte("0123456789abcdef0123456789abcdef")
	if err := store.UpsertUser(User{ID: "u1", Provider: "token", Subject: "u1", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutAIKey("u1", "openai", "sk-server-secret", master); err != nil {
		t.Fatal(err)
	}
	ctx := ContextWithAuthUser(context.Background(), AuthUser{ID: "u1"})
	hello := []ai.Message{{Role: ai.RoleUser, Content: "hello"}}
	picture := AIVisionRequest{Model: "gpt-4o", SystemPrompt: "You read receipts.", UserText: "read it", ImageURL: "data:image/png;base64,AAAA"}
	receipt := picture
	receipt.SchemaName, receipt.Schema = "receipt", json.RawMessage(`{"type":"object"}`)
	for address, told := range map[string]any{"": false, "https://api.openai.com/v1": false, "https://ai.example/v1": nil} {
		var path string
		var sent map[string]any
		svc := NewAIService(store, AIServiceConfig{MasterKey: master, BaseURL: address, Client: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			path, sent = req.URL.Path, nil
			raw, err := io.ReadAll(req.Body)
			if err == nil {
				err = json.Unmarshal(raw, &sent)
			}
			if err != nil {
				t.Errorf("%q: %v", address, err)
			}
			reply := `{"choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"total_tokens":7}}`
			if strings.HasSuffix(path, "/responses") {
				reply = responsesTextReply("hi", 2, 3)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(reply))}, nil
		})})
		for name, c := range map[string]struct {
			path string
			told any
			send func() error
		}{
			"question":          {"/v1/chat/completions", told, func() error { _, err := svc.Chat(ctx, AIChatRequest{Model: "gpt-4o", Messages: hello}); return err }},
			"reasoning":         {"/v1/responses", false, func() error { _, err := svc.Chat(ctx, AIChatRequest{Model: "o4-mini", Messages: hello}); return err }},
			"picture":           {"/v1/chat/completions", told, func() error { _, err := svc.Vision(ctx, picture); return err }},
			"picture as a list": {"/v1/chat/completions", told, func() error { _, err := svc.Vision(ctx, receipt); return err }},
		} {
			if err := c.send(); err != nil {
				t.Fatalf("%s at %q: %v", name, address, err)
			}
			if got, there := sent["store"]; path != c.path || got != c.told || there != (c.told != nil) {
				t.Errorf("%s at %q: %s with store %v", name, address, path, got)
			}
		}
	}
}
