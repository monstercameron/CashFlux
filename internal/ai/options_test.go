// SPDX-License-Identifier: MIT

package ai

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// A request goes to its address and to no other, and takes nothing along that the settings do not name.
func TestOptions(t *testing.T) {
	stays := map[string]any{"redirect": "error", "credentials": "omit", "referrerPolicy": "no-referrer", "cache": "no-store"}
	with := func(more map[string]any) map[string]any {
		for name, value := range stays {
			more[name] = value
		}
		return more
	}
	for name, c := range map[string]struct{ got, want map[string]any }{
		"a list": {options("GET", " sk-own ", nil), with(map[string]any{"method": "GET", "headers": map[string]any{"Authorization": "Bearer sk-own"}})},
		"a question without a key": {options("POST", "", []byte("{}")), with(map[string]any{"method": "POST", "body": "{}",
			"headers": map[string]any{"Content-Type": "application/json"}})},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: %v, want %v", name, c.got, c.want)
		}
	}
}

// Messages name the service that was asked.
func TestMessagesNameTheService(t *testing.T) {
	const own = "https://ai.example/v1"
	quota := []byte(`{"error":{"message":"You exceeded your current quota"}}`)
	for address, name := range map[string]string{"": "OpenAI", "https://api.openai.com/v1": "OpenAI", own: own} {
		if got := ServiceName(address); got != name {
			t.Errorf("%q is called %q", address, got)
		}
		messages := []string{unreachable(address).Message, ErrorMessage(address, 429, quota)}
		for _, status := range []int{401, 403, 404, 418, 429, 500} {
			messages = append(messages, ErrorMessage(address, status, nil))
		}
		for _, message := range messages {
			if !strings.Contains(message, name) || name != "OpenAI" && strings.Contains(message, "OpenAI") {
				t.Errorf("%q: %s", address, message)
			}
		}
	}
}

// OpenAI is told with every question not to keep it.
func TestNoBodyIsKept(t *testing.T) {
	talk := []Message{{Role: RoleUser, Content: "Hello"}}
	schema := []byte(`{"type":"object"}`)
	const picture = "data:image/png;base64,AA=="
	type body struct {
		data []byte
		err  error
	}
	of := func(data []byte, err error) body { return body{data, err} }
	check := func(name string, b body, kept any) {
		t.Helper()
		var got map[string]any
		if b.err == nil {
			b.err = json.Unmarshal(b.data, &got)
		}
		if b.err != nil || got["store"] != kept {
			t.Errorf("%s: store is %v, %v", name, got["store"], b.err)
		}
	}
	for name, b := range map[string]body{
		"web search": of(BuildResponsesWebSearchRequest("m", "a")),
		"tools":      of(BuildResponsesToolRequest("m", talk, 0, "", nil)),
		"stream":     of(BuildStreamingResponsesToolRequest("m", talk, 0, "", nil, 100)),
	} {
		check("responses: "+name, b, false)
	}
	// For chat completions a setting of the account decides at OpenAI when the word is missing. Other
	// services may refuse it.
	for name, b := range map[string]body{
		"chat":               of(BuildRequest("m", talk, 0)),
		"structured":         of(BuildStructuredRequestWithOptions("m", talk, ChatOptions{}, "s", schema)),
		"tools":              of(BuildToolRequest("m", talk, 0, "", nil)),
		"picture":            of(BuildVisionRequest("m", "a", "b", picture, 0)),
		"structured picture": of(BuildStructuredVisionRequestWithOptions("m", "a", "b", picture, ChatOptions{}, "s", schema)),
		"file":               of(BuildStructuredFileRequestWithOptions("m", "a", "b", "f.pdf", "data:application/pdf;base64,AA==", ChatOptions{}, "s", schema)),
	} {
		for address, kept := range map[string]any{"https://api.openai.com/v1": false, "https://eu.api.openai.com/v1": false, "https://ai.example/v1": nil,
			"http://localhost:11434/v1": nil, "https://openai.com.example/v1": nil, "https://notopenai.com/v1": nil} {
			sent := body{NotKept(address, b.data), b.err}
			check("completions: "+name+" for "+address, sent, kept)
			var before, after map[string]any
			if json.Unmarshal(b.data, &before) != nil || json.Unmarshal(sent.data, &after) != nil {
				t.Fatalf("%s for %s cannot be read", name, address)
			}
			if delete(after, "store"); !reflect.DeepEqual(before, after) {
				t.Errorf("%s for %s became %v", name, address, after)
			}
		}
	}
}
