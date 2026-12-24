// SPDX-License-Identifier: MIT

package notify

import (
	"reflect"
	"testing"
)

func TestRoutes(t *testing.T) {
	own, err := ParseRoutes(`[{"prefix":"same","route":"/first"},{"prefix":"same","route":"/second"},{"prefix":"none"}]`)
	if err != nil || len(own) != 3 || RouteFor(own, "same@x") != "/first" || RouteFor(own, "none@x") != "" || RouteFor(own, "other") != "" {
		t.Errorf("got %v, %v", own, err)
	}
	for _, raw := range []string{"", "[]"} {
		if routes, err := ParseRoutes(raw); err != nil || !reflect.DeepEqual(routes, DefaultRoutes()) {
			t.Errorf("%q: got %v, %v", raw, routes, err)
		}
	}
	for _, raw := range []string{"{broken", " ", "null", "{}", "true", "[1]"} {
		if _, err := ParseRoutes(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, rule := range append(DefaultRules(), Rule{ID: RuleMissingRate}) {
		if rule.ID != RuleBackup && RouteFor(DefaultRoutes(), DedupeKey(rule.ID, "x")) == "" {
			t.Errorf("alerts of %s link nowhere", rule.ID)
		}
	}
	if got := RouteFor(DefaultRoutes(), DedupeKey(RuleMissingRate, "EUR")); got != "/settings/household" {
		t.Errorf("missing rate route = %q, want /settings/household", got)
	}
}
