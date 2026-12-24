// SPDX-License-Identifier: MIT

package assistant

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	autorules "github.com/monstercameron/CashFlux/internal/rules"
)

func TestPageWithoutFindingsAndSummaryMatchPage(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain())
	kerneltest.Seed(t, h.Fixture, kernel.Rules, autorules.Rule{ID: "r", Match: "fish", SetCategoryID: "food"})
	svc := service{k: h.Kernel, outside: Outside{Talker: h.service}}
	full, err := svc.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	base, err := svc.PageWithoutFindings(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	sum, err := svc.FindingsSummary(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if base.Findings != 0 || base.First != nil || len(base.Unchecked) != 0 {
		t.Fatalf("PageWithoutFindings unexpectedly included findings: %+v", base)
	}
	base.Findings, base.First, base.Unchecked = sum.Findings, sum.First, sum.Unchecked
	if !reflect.DeepEqual(base, full) {
		t.Fatalf("merged Page differs:\ngot:  %+v\nwant: %+v", base, full)
	}
}
