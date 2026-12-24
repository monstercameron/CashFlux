// SPDX-License-Identifier: MIT

package help

import (
	"net/url"
	"strings"
	"testing"
)

func TestEveryTextIsThereAndUsed(t *testing.T) {
	used := map[string]bool{}
	need := func(keys ...string) {
		for _, key := range keys {
			used[key] = true
			if Copy.Messages[key] == "" {
				t.Errorf("%s has no text", key)
			}
		}
	}
	seen := map[string]bool{}
	for _, topic := range topics {
		need(topic.title())
		for _, question := range append([]question{keysFound}, topic.questions...) {
			need(question.title(), question.text(), question.words())
			for _, link := range question.links {
				need("web.help.to." + link.label)
				if _, err := url.Parse(link.href); err != nil || !strings.HasPrefix(link.href, "/") && !strings.HasPrefix(link.href, github) {
					t.Errorf("%s leads to %q", question.id, link.href)
				}
			}
		}
		for _, question := range topic.questions {
			if seen[question.id] {
				t.Errorf("two questions are called %s", question.id)
			}
			seen[question.id] = true
		}
	}
	need("web.help.keys.page")
	for _, group := range shortcuts {
		need("web.help.keys." + group.where)
		for _, shortcut := range group.keys {
			need("web.help.key." + shortcut.does)
		}
	}
	for _, name := range spoken {
		need("web.help.name." + name)
	}
	for key := range copyAnswers {
		if !used[key] {
			t.Errorf("nothing shows %s", key)
		}
	}
	for key := range Copy.Messages {
		if !used[key] && (strings.HasPrefix(key, "web.help.to.") || strings.HasPrefix(key, "web.help.key") || strings.HasPrefix(key, "web.help.name.")) {
			t.Errorf("nothing shows %s", key)
		}
	}
}

func TestAnswersAreShort(t *testing.T) {
	for key, text := range copyAnswers {
		if strings.HasSuffix(key, ".a") && strings.Count(text+" ", ". ") > 3 {
			t.Errorf("%s has more than three sentences", key)
		}
	}
}
