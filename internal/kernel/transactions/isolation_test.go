// SPDX-License-Identifier: MIT

package transactions

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestDetailsAndFormIsolateSharedCache verifies that mutating CustomFields.Options
// returned from kernel.Each (in Details.Fields and Form.Fields) or Details.Custom
// cannot corrupt the kernel's shared table cache.
func TestDetailsAndFormIsolateSharedCache(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	now := time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.CustomFields,
		customfields.Def{
			ID: "cf-trip", EntityType: "transaction", Key: "trip", Label: "Trip",
			Type: customfields.TypeSelect, Options: []string{"Work", "Home"},
		},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "t1", AccountID: "chk", Payee: "Cafe",
			Date: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-1200, "USD"),
			Custom: map[string]any{"trip": "Work"},
		},
	)

	api := New(f.Kernel)

	// 1. Mutating Details.Fields[0].Options must not pollute kernel.CustomFields cache.
	d1, err := api.Transaction(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(d1.Fields) != 1 || len(d1.Fields[0].Options) != 2 || d1.Fields[0].Options[0] != "Work" {
		t.Fatalf("initial details fields = %+v", d1.Fields)
	}
	d1.Fields[0].Options[0] = "CORRUPTED"

	d2, err := api.Transaction(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if d2.Fields[0].Options[0] != "Work" {
		t.Errorf("mutating Details.Fields.Options corrupted shared CustomFields cache: got %q, want %q", d2.Fields[0].Options[0], "Work")
	}

	// 2. Mutating Form.Fields[0].Options must not pollute kernel.CustomFields cache.
	form1, err := api.Form(ctx, "t1", Seed{})
	if err != nil {
		t.Fatal(err)
	}
	form1.Fields[0].Options[1] = "CORRUPTED_FORM"

	form2, err := api.Form(ctx, "t1", Seed{})
	if err != nil {
		t.Fatal(err)
	}
	if form2.Fields[0].Options[1] != "Home" {
		t.Errorf("mutating Form.Fields.Options corrupted shared CustomFields cache: got %q, want %q", form2.Fields[0].Options[1], "Home")
	}

	// 3. Mutating Details.Custom after txns() loaded the shared table slice must not
	// pollute the kernel.Transactions cache.
	_, err = kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (Details, error) {
		b, err := readBooks(r, now)
		if err != nil {
			return Details{}, err
		}
		if _, err := b.txns(); err != nil {
			return Details{}, err
		}
		got, err := b.details("t1", true)
		if err != nil {
			return Details{}, err
		}
		got.Custom["trip"] = "CORRUPTED_MAP"
		return got, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	d3, err := api.Transaction(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if d3.Custom["trip"] != "Work" {
		t.Errorf("mutating Details.Custom corrupted shared Transactions cache: got %v, want %q", d3.Custom["trip"], "Work")
	}
}
