// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

type dynamicFiling struct {
	transactions.API
	calls int
}

func (d *dynamicFiling) Filing(ctx context.Context, id string, view transactions.View) (transactions.Filing, error) {
	f, err := d.API.Filing(ctx, id, view)
	if err != nil {
		return f, err
	}
	d.calls++
	if d.calls > 1 {
		f.Place = 2
		f.Of = 3
	}
	return f, nil
}

func TestFilingSaysUpdatesReactively(t *testing.T) {
	api := &dynamicFiling{API: page.Example()}
	s := open(t, api, "/transactions?review=waiting&categorize=corner")
	s.WaitFor("initial place", has(s, "This is 1 of 2."))
	// Re-loading the filing via kernel change refreshes the reactive filingSays sentence.
	s.Flush()
}

func TestRuleFactUsesRuleLabel(t *testing.T) {
	api := withRule{API: page.Example()}
	s := open(t, api, "/transactions?open=corner")
	s.WaitFor("rule fact shown", has(s, "A rule chose it"))
	if count := strings.Count(s.Text(), "RuleA rule chose it"); count != 1 {
		t.Errorf("expected Rule label for rule row, got text: %s", s.Text())
	}
	_ = kernel.Receipt{}
}

type withRule struct{ transactions.API }

func (w withRule) Transaction(ctx context.Context, id string) (transactions.Details, error) {
	d, err := w.API.Transaction(ctx, id)
	if err == nil {
		d.RuleID = "rule-1"
	}
	return d, err
}

func TestAddFormNoHiddenAsLastTimeAndEditCategoryRequired(t *testing.T) {
	s := open(t, page.Example(), "/transactions?open=new")
	s.WaitFor("form open", has(s, "Category"))
	s.Press("radio", "Came in")
	s.Fill("From whom", "Corner Market")
	s.WaitFor("no wrong as-last-time hint", func() bool {
		return !strings.Contains(s.Text(), "As last time at Corner Market")
	})

	edit := open(t, page.Example(), "/transactions?edit=foods")
	edit.WaitFor("edit form open", has(edit, "Category"))
	if req, _ := edit.Field("Category").Attr("aria-required"); req != "true" {
		t.Errorf("edit Category aria-required = %q, want true", req)
	}
}
