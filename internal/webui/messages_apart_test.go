// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// On a slow computer the answer for a drawer can be there before the page is drawn, and then the drawer comes
// before the messages in the document. The tests that compare two windows read the same from both.
func TestAWindowSaysTheSameWhereverItsMessagesStand(t *testing.T) {
	c := followed(t, nil)
	s := c.open(t, "/settings?view=ai&open=jevKey", "en")
	for _, message := range []string{"", "The key is saved"} {
		if message != "" {
			s.rest.running.Toasts.Show(widgets.Toast{Title: kit.Lit(message)})
			s.settle()
		}
		source := s.HTML()
		rest, _ := apart(source)
		at := messageRegion.FindStringIndex(source)
		if at == nil || len(rest) == len(source) {
			t.Fatal("the page has no place for messages")
		}
		region := source[at[0] : at[0]+len(source)-len(rest)]
		over := strings.LastIndex(rest[:strings.Index(rest, `role="dialog"`)], "<")
		before, behind := saidBy(rest[:over]+region+rest[over:]), saidBy(rest+region)
		if before != behind {
			t.Errorf("with the message %q:\n%s", message, differs(before, behind))
		}
		if !strings.Contains(drawerOf(before), "Save key") || !strings.Contains(before, message) {
			t.Errorf("the drawer or the message %q is not read:\n%s", message, before)
		}
	}
}
