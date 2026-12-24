// SPDX-License-Identifier: MIT

package ai

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestOnlyOpenAIIsToldNotToKeepARequest(t *testing.T) {
	body, err := BuildRequest("gpt-4o", []Message{{Role: RoleUser, Content: "hello"}}, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	for address, want := range map[string]any{
		"https://api.openai.com/v1": false, "https://eu.api.openai.com/v1": false, "https://ai.example/v1": nil,
		"http://localhost:11434/v1": nil, "https://openai.com.example/v1": nil, "https://notopenai.com/v1": nil,
	} {
		var before, after map[string]any
		if json.Unmarshal(body, &before) != nil || json.Unmarshal(NotKept(address, body), &after) != nil {
			t.Fatalf("the body for %s cannot be read", address)
		}
		if got, there := after["store"]; got != want || there != (want != nil) {
			t.Errorf("%s: store is %v", address, got)
		}
		if delete(after, "store"); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: the rest became %v", address, after)
		}
	}
	if got := NotKept("https://api.openai.com/v1", []byte("text")); string(got) != "text" {
		t.Errorf("a body that is not an object became %s", got)
	}
}
