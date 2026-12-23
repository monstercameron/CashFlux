// SPDX-License-Identifier: MIT

package ai

import (
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// at sets the switch and the address of Settings for one test and returns how to turn the switch.
func at(t *testing.T, address string) (switchOff func(bool)) {
	t.Helper()
	var off atomic.Bool
	oldRoute, oldEvery := route, lookEvery
	SetRoute(func() Route { return Route{Off: off.Load(), Address: address} })
	lookEvery = 5 * time.Millisecond
	t.Cleanup(func() { route, lookEvery = oldRoute, oldEvery })
	return off.Store
}

func TestNothingIsSentBeforeTheRouteIsKnown(t *testing.T) {
	if !route().Off {
		t.Error("AI is on although nobody said so")
	}
}

func TestNothingIsSentWhileAIIsOff(t *testing.T) {
	at(t, "")(true)
	var told []string
	whileOn(func(message string) { told = append(told, message) }, func(func() bool, func(string)) func() {
		t.Error("a request was made")
		return func() {}
	})()
	if !reflect.DeepEqual(told, []string{notSent}) {
		t.Errorf("told %q", told)
	}
}

func TestSwitchingAIOffStopsWhatRuns(t *testing.T) {
	switchOff := at(t, "")
	told, quits := make(chan string, 4), make(chan struct{}, 4)
	var end func() bool
	var fail func(string)
	cancel := whileOn(func(message string) { told <- message }, func(finish func() bool, onError func(string)) func() {
		end, fail = finish, onError
		return func() { quits <- struct{}{} }
	})
	switchOff(true)
	select {
	case message := <-told:
		if message != stopped {
			t.Errorf("told %q", message)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the request goes on")
	}
	fail("late")
	cancel()
	if end() {
		t.Error("a late answer counts")
	}
	if len(told) != 0 || len(quits) != 1 {
		t.Errorf("%d more messages, ended %d times", len(told), len(quits))
	}
}

func TestARequestEndsOnce(t *testing.T) {
	for name, over := range map[string]func(finish func() bool, onError func(string), cancel func()){
		"answer":  func(finish func() bool, _ func(string), _ func()) { finish() },
		"failure": func(_ func() bool, onError func(string), _ func()) { onError("no") },
		"cancel":  func(_ func() bool, _ func(string), cancel func()) { cancel() },
	} {
		t.Run(name, func(t *testing.T) {
			switchOff := at(t, "")
			var told, quits atomic.Int32
			var end func() bool
			var fail func(string)
			cancel := whileOn(func(string) { told.Add(1) }, func(finish func() bool, onError func(string)) func() {
				end, fail = finish, onError
				return func() { quits.Add(1) }
			})
			over(end, fail, cancel)
			before := [2]int32{told.Load(), quits.Load()}
			want := map[string][2]int32{"answer": {0, 0}, "failure": {1, 0}, "cancel": {0, 1}}[name]
			switchOff(true)
			time.Sleep(50 * time.Millisecond)
			fail("late")
			cancel()
			if after := [2]int32{told.Load(), quits.Load()}; before != want || after != want || end() {
				t.Errorf("messages and cancels: %v, then %v, want %v", before, after, want)
			}
		})
	}
}

func TestRequestsGoToTheAddressInSettings(t *testing.T) {
	at(t, " http://localhost:11434/v1/ ")
	if got := addressOf(""); got != "http://localhost:11434/v1" {
		t.Errorf("without an address: %q", got)
	}
	if got := addressOf("https://ai.example/v1/"); got != "https://ai.example/v1" {
		t.Errorf("with an address: %q", got)
	}
	at(t, " ")
	if got := addressOf(""); got != DefaultBaseURL {
		t.Errorf("without one in Settings: %q", got)
	}
}

func TestARequestStaysAtItsAddress(t *testing.T) {
	stay := map[string]any{"redirect": "error", "credentials": "omit", "referrerPolicy": "no-referrer", "cache": "no-store"}
	get, post := options("GET", " ", nil), options("POST", " sk-1 ", []byte("{}"))
	for name, want := range stay {
		if get[name] != want || post[name] != want {
			t.Errorf("%s is %v and %v", name, get[name], post[name])
		}
	}
	if _, there := get["body"]; there || len(get["headers"].(map[string]any)) != 0 {
		t.Errorf("a request without key and body is %v", get)
	}
	if want := (map[string]any{"Authorization": "Bearer sk-1", "Content-Type": "application/json"}); post["body"] != "{}" || !reflect.DeepEqual(post["headers"], want) {
		t.Errorf("a request with key and body is %v", post)
	}
}
