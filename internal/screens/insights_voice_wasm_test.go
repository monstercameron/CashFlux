// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"syscall/js"
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The mic is offered on the first render wherever the browser can transcribe, and
// not at all where it cannot.
func TestAssistantVoiceButtonFollowsBrowserSupport(t *testing.T) {
	names := []string{"SpeechRecognition", "webkitSpeechRecognition"}
	for _, tc := range []struct {
		name   string
		global string
		want   bool
	}{
		{"standard name", "SpeechRecognition", true},
		{"webkit name", "webkitSpeechRecognition", true},
		{"unsupported browser", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := js.Global()
			previous := map[string]js.Value{}
			for _, name := range names {
				previous[name] = g.Get(name)
				g.Set(name, js.Undefined())
			}
			t.Cleanup(func() {
				for name, value := range previous {
					g.Set(name, value)
				}
			})
			if tc.global != "" {
				g.Set(tc.global, g.Get("Object"))
			}
			f := render.New(t)
			defer f.Cleanup()
			f.Render(ui.CreateElement(asstVoiceButton, asstVoiceButtonProps{}))
			if got := byTestID(f, "button", "asst-voice-btn") != nil; got != tc.want {
				t.Fatalf("mic offered = %v, want %v", got, tc.want)
			}
		})
	}
}
