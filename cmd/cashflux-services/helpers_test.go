// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/status"
)

func TestEndpointPoolKeyIgnoresTrailingSlashAndWhitespace(t *testing.T) {
	a := endpointPoolKey(" https://sync.example.com/ ")
	b := endpointPoolKey("https://sync.example.com")
	if a != b || a != "https://sync.example.com" {
		t.Fatalf("pool keys = %q vs %q", a, b)
	}
}

func TestConnReusableEvictsDeadAndTransientFailureStates(t *testing.T) {
	cases := []struct {
		state connectivity.State
		want  bool
	}{
		{connectivity.Idle, true},
		{connectivity.Connecting, true},
		{connectivity.Ready, true},
		{connectivity.TransientFailure, false},
		{connectivity.Shutdown, false},
	}
	for _, tc := range cases {
		if got := connReusable(tc.state); got != tc.want {
			t.Fatalf("connReusable(%v) = %v, want %v", tc.state, got, tc.want)
		}
	}
}

func TestRPCErrorPreservesStructuredErrorInfo(t *testing.T) {
	st, err := status.New(codes.PermissionDenied, "billing lapsed").WithDetails(&errdetails.ErrorInfo{
		Reason:   "BILLING_LAPSED",
		Domain:   "cashflux.app",
		Metadata: map[string]string{"plan": "pro"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rpcError(st.Err(), false)
	if got.Code != "PermissionDenied" || got.Reason != "BILLING_LAPSED" || got.Metadata["plan"] != "pro" {
		t.Fatalf("rpcError = %+v", got)
	}
	if !rpcprotocol.HasReason(got, "BILLING_LAPSED") {
		t.Fatal("HasReason did not match BILLING_LAPSED")
	}
}

// Every field of a piece reaches the app, by itself and together with others. A field that is added to a
// piece has to be added here and in joined.
func TestPiecesOfAnAnswerAreJoinedWhole(t *testing.T) {
	call := func(id string) backendrpc.ToolCall {
		return backendrpc.ToolCall{ID: id, Type: "function", Function: backendrpc.FunctionCall{Name: "find", Arguments: "{}"}}
	}
	full := backendrpc.CompletionChunk{Content: "food.", Usage: backendrpc.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5},
		ToolCalls: []backendrpc.ToolCall{call("b")}, FinishReason: "tool_calls", Reasoning: []json.RawMessage{json.RawMessage(`{"id":"2"}`)}, Done: true}
	fields := reflect.ValueOf(full)
	for i := range fields.NumField() {
		name := fields.Type().Field(i).Name
		if fields.Field(i).IsZero() {
			t.Fatalf("this test does not fill in %s", name)
		}
		var only backendrpc.CompletionChunk
		reflect.ValueOf(&only).Elem().Field(i).Set(fields.Field(i))
		if got := joined(backendrpc.CompletionChunk{}, only); !reflect.DeepEqual(got, only) || nothingIn(got) {
			t.Errorf("%s alone does not reach the app: %+v", name, got)
		}
		if got := joined(only, backendrpc.CompletionChunk{}); !reflect.DeepEqual(got, only) {
			t.Errorf("%s is lost when nothing follows: %+v", name, got)
		}
	}
	first := backendrpc.CompletionChunk{Content: "You spent $4 on ", ToolCalls: []backendrpc.ToolCall{call("a")}, Reasoning: []json.RawMessage{json.RawMessage(`{"id":"1"}`)}}
	want := full
	want.Content, want.ToolCalls = "You spent $4 on food.", []backendrpc.ToolCall{call("a"), call("b")}
	want.Reasoning = []json.RawMessage{json.RawMessage(`{"id":"1"}`), json.RawMessage(`{"id":"2"}`)}
	if got := joined(first, full); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, not %+v", got, want)
	}
	if !nothingIn(backendrpc.CompletionChunk{}) {
		t.Error("an empty piece is sent")
	}
}
