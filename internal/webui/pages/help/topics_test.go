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
		need(topic.title(), topic.about())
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
	for _, group := range shortcuts {
		need("web.help.keys." + group.where)
		for _, shortcut := range group.keys {
			need("web.help.key." + shortcut.does)
			for _, key := range shortcut.keys {
				if key.name != "" {
					need("web.help.name." + key.name)
				}
			}
		}
	}
	for key := range copyAnswers {
		if !used[key] {
			t.Errorf("nothing shows %s", key)
		}
	}
	for key := range Copy.Messages {
		if strings.HasPrefix(key, "web.help.to.") && !used[key] {
			t.Errorf("no answer links with %s", key)
		}
	}
}

func TestCommonQuestionsAreThere(t *testing.T) {
	for _, id := range common {
		if topicOf(id) == nil {
			t.Errorf("no topic has the question %q", id)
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
