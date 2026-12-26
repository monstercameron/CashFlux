// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func containsText(s *webuitest.Screen, want string) bool {
	return strings.Contains(s.Text(), want)
}

func TestPartialStatementBalanceSaysWhichIsMissing(t *testing.T) {
	amt := money.New(10000, "USD")
	cases := []struct {
		name  string
		check *documents.Check
		want  string
	}{
		{"start only", &documents.Check{Start: &amt}, "Enter the ending balance to compare with."},
		{"end only", &documents.Check{End: &amt}, "Enter the starting balance to compare with."},
		{"neither", &documents.Check{}, "This file states no balance to compare with."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{
				review: func(r documents.Review) documents.Review {
					r.Check = tc.check
					return r
				},
			}
			s := open(t, f, "/documents?open=june")
			s.WaitFor(tc.want, func() bool { return containsText(s, tc.want) })
		})
	}
}
