// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/debt"
)

type detailOverride struct {
	*books
	edit func(*debt.Detail)
}

func (d detailOverride) Detail(ctx context.Context, id string, view debt.View) (debt.Detail, error) {
	out, err := d.books.Detail(ctx, id, view)
	if err == nil && d.edit != nil {
		d.edit(&out)
	}
	return out, err
}

func TestInvalidExtraMarksFieldAndDisablesKeep(t *testing.T) {
	b := household(t)
	s := b.open(t, "/debt?extra=300")
	says(t, s, triedResult)

	field := s.Field("Another amount a month ($)")
	field.Input("51,6,7")
	s.WaitFor("invalid state and disabled keep button", func() bool {
		invalid, _ := s.Field("Another amount a month ($)").Attr("aria-invalid")
		keep := s.Find("button", "Keep this plan")
		if keep == nil {
			return false
		}
		_, disabled := keep.Attr("disabled")
		return invalid == "true" && disabled
	})
	says(t, s, "Enter an amount of zero or more")

	// Clearing invalid text back to a valid value re-enables Keep.
	s.Field("Another amount a month ($)").Input("75")
	s.WaitFor("valid re-enables keep", func() bool {
		invalid, _ := s.Field("Another amount a month ($)").Attr("aria-invalid")
		keep := s.Find("button", "Keep this plan")
		if keep == nil {
			return false
		}
		_, disabled := keep.Attr("disabled")
		return invalid != "true" && !disabled
	})
}

func TestDebtDrawerConcernsAreNamedAndPrefixedAndEmptyDescriptionsSkipped(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) {
		p.Concerns = []debt.Concern{
			{Kind: debt.Grows, AccountID: "sapphire", Debt: "Sapphire Card", Minimum: usd(50_00), Interest: usd(60_00)},
		}
	}
	wrapped := detailOverride{
		books: b,
		edit: func(d *debt.Detail) {
			d.Owed, d.Minimum, d.Rate, d.Reason = nil, nil, nil, ""
			d.Next = debt.Next{}
			d.Own = time.Time{}
			d.Concerns = []debt.Concern{
				{Kind: debt.Grows, AccountID: "sapphire", Debt: "Sapphire Card", Minimum: usd(50_00), Interest: usd(60_00)},
				{Kind: debt.NoRate, AccountID: "sapphire", Debt: "Sapphire Card"},
				{Kind: debt.NoMinimum, AccountID: "sapphire", Debt: "Sapphire Card"},
				{Kind: debt.NoExchange, AccountID: "sapphire", Debt: "Sapphire Card", Currency: "EUR"},
			}
		},
	}
	s := b.app.Open(t, "/debt", "/debt?open=sapphire", page.Page(wrapped), page.Copy)
	says(t, s,
		"Sapphire Card is outside your plan because its interest rate is missing.",
		"Sapphire Card is outside your plan because its minimum payment is missing.",
		"Sapphire Card is outside your plan because there is no exchange rate for EUR.",
		"Add rate", "Add minimum", "Add exchange rate",
	)
	if len(s.QueryAll("#grows-sapphire")) != 1 || len(s.QueryAll("#drawer-grows-sapphire")) != 1 {
		t.Errorf("expected distinct page (#grows-sapphire=%d) and drawer (#drawer-grows-sapphire=%d) concern IDs",
			len(s.QueryAll("#grows-sapphire")), len(s.QueryAll("#drawer-grows-sapphire")))
	}
	if dls := s.QueryAll(`[role="dialog"] dl`); len(dls) != 0 {
		t.Errorf("empty figures rendered %d <dl> elements", len(dls))
	}
}

func TestSliderRefreshesValueTextWhenStopsChange(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) {
		if p.Plan != nil && p.Plan.Edit.Extra == usd(300_00) {
			p.Plan.Chosen.Extra = usd(p.Plan.Chosen.Extra.Amount + 1000_00)
			for i := range p.Plan.Stops {
				p.Plan.Stops[i].Extra = usd(p.Plan.Stops[i].Extra.Amount + 1000_00)
			}
		}
	}
	s := b.open(t, "/debt")
	says(t, s, savedResult)
	sliders := s.QueryAll(`input[type="range"]`)
	if len(sliders) == 0 {
		t.Fatal("slider not found")
	}
	before, _ := sliders[0].Attr("aria-valuetext")
	s.Field("Another amount a month ($)").Input("300")
	s.WaitFor("slider aria-valuetext updates", func() bool {
		sls := s.QueryAll(`input[type="range"]`)
		if len(sls) == 0 {
			return false
		}
		after, _ := sls[0].Attr("aria-valuetext")
		return after != "" && after != before && strings.Contains(after, "1,300.00")
	})
}

// The page named a mortgage payment without the taxes and insurance in it.
func TestTheNextPaymentHasItsTaxes(t *testing.T) {
	b := household(t)
	taxed := detailOverride{books: b, edit: func(d *debt.Detail) { d.Next.Includes = usd(200_00) }}
	says(t, b.app.Open(t, "/debt", "/debt?open=sapphire", page.Page(taxed), page.Copy), "$490 by Jan 5", "Taxes and insurance in it", "$200.00")
}

func TestAnOverpaidDebtSaysInYourFavor(t *testing.T) {
	b := household(t)
	over := detailOverride{books: b, edit: func(d *debt.Detail) {
		d.State, d.Favor = debt.InFavor, usd(1_308_65)
	}}
	says(t, b.app.Open(t, "/debt", "/debt?open=sapphire", page.Page(over), page.Copy), "Sapphire Card is paid off, with $1,308.65 in your favor.")
}
