// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// written calls write where the wording is at hand.
func written(t *testing.T, write func(context.Context)) {
	t.Helper()
	draw(t, webuitest.New(t), func(ctx context.Context) h.Node { write(ctx); return h.Div() })
}

func rate(t *testing.T, num, den int64) money.Rate {
	t.Helper()
	r, err := money.NewRate(num, den)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func expect[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func TestDecimal(t *testing.T) {
	expect(t, design.Decimal(1_960_000_000, 8), "19.6")
	expect(t, design.Decimal(12_000, 8), "0.00012")
	expect(t, design.Decimal(-123_456_700, 2), "\u22121,234,567")
	expect(t, design.Decimal(1_200, 0), "1,200")
	expect(t, design.Decimal(0, 4), "0")
	expect(t, design.Decimal(math.MaxInt64, 2), "92,233,720,368,547,758.07")
	expect(t, design.Percent(1200), "12%")
	expect(t, design.Percent(310), "3.1%")
	expect(t, design.Percent(-1), "\u22120.01%")
}

func TestCounts(t *testing.T) {
	expect(t, design.CountText(999), "999")
	expect(t, design.CountText(2000), "2,000")
	written(t, func(ctx context.Context) {
		expect(t, design.SayCount("web.filter.on", 2000).String(ctx), i18n.Plural(ctx, "web.filter.on", 2000, i18n.Str("count", "2,000")))
		expect(t, i18n.T(ctx, "web.pager.size", design.Count("count", 1500)), i18n.T(ctx, "web.pager.size", i18n.Str("count", "1,500")))
	})
}

func TestRates(t *testing.T) {
	expect(t, design.RateText(rate(t, 74, 1000)), "7.4%")
	expect(t, design.RateText(rate(t, 6875, 100_000)), "6.875%")
	expect(t, design.RateText(rate(t, 1, 3)), "33.3333%")
	expect(t, design.RateText(rate(t, -2, 3)), "\u221266.6667%")
	expect(t, design.RateText(money.Rate{}), "0%")
	expect(t, design.RateText(rate(t, math.MaxInt64/100, 1)), "9,223,372,036,854,775,800%")
	expect(t, design.RateText(rate(t, math.MaxInt64, 1)), "> 9,223,372,036,854,775,807%")
	expect(t, design.ExchangeText(rate(t, 108, 100)), "1.08")
	expect(t, design.ExchangeText(rate(t, 100, 108)), "0.9259")
	expect(t, design.ExchangeText(rate(t, 6711, 1_000_000)), "0.006711")
	expect(t, design.ExchangeText(rate(t, 149, 1)), "149")
	expect(t, design.ExchangeText(money.Rate{}), "0")
}

func TestMonths(t *testing.T) {
	written(t, func(ctx context.Context) {
		for tenths, want := range map[int64]string{
			-4: "less than a month", 9: "less than a month", 10: "1 month", 11: "1.1 months", 20: "2 months", 23: "2.3 months", 99: "9.9 months", 149: "14 months",
		} {
			expect(t, design.Months(ctx, tenths), want)
		}
	})
}

func TestBytes(t *testing.T) {
	written(t, func(ctx context.Context) {
		for size, want := range map[int64]string{
			0: "0 bytes", 1: "1 byte", 999: "999 bytes", 1000: "1 kB", 9_949: "9.9 kB", 9_950: "10 kB", 412_300: "412 kB", 999_499: "999 kB", 999_500: "1 MB",
			1_240_000: "1.2 MB", 41_000_000: "41 MB", 3_200_000_000: "3.2 GB", math.MaxInt64: "9,223,372 TB",
		} {
			expect(t, design.Bytes(ctx, size), want)
		}
	})
}

func TestMoments(t *testing.T) {
	home, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, time.March, 9, 23, 30, 0, 0, home)
	written(t, func(ctx context.Context) {
		expect(t, design.Clock(ctx, now), "11:30 PM")
		expect(t, design.Moment(ctx, now.Add(-time.Hour), now), "10:30 PM")
		// The clocks changed on the day before, which therefore had 23 hours.
		expect(t, design.Moment(ctx, time.Date(2026, time.March, 8, 0, 5, 0, 0, home), now), "yesterday, 12:05 AM")
		expect(t, design.Moment(ctx, time.Date(2025, time.December, 3, 14, 24, 0, 0, home), now), "Dec\u00a03,\u00a02025, 2:24 PM")
	})
	expect(t, design.ShortMonth(now), "Mar")
}

func TestValueText(t *testing.T) {
	written(t, func(ctx context.Context) {
		for _, c := range []struct {
			value any
			want  string
		}{
			{nil, "empty"}, {"", "empty"}, {"Rent", "Rent"}, {true, "Yes"}, {false, "No"}, {1204, "1,204"}, {int64(-3), "\u22123"},
			{money.New(-120400, "USD"), "\u2212\u2060$1,204.00"}, {rate(t, 74, 1000), "7.4%"},
			{kernel.Total{Amount: money.New(500, "USD")}, "$5.00"},
			{kernel.Total{Amount: money.New(500, "USD"), Missing: []string{"CHF"}}, "$5.00 without CHF, because there is no exchange rate"},
			{time.Date(2026, time.April, 3, 0, 0, 0, 0, time.UTC), "Apr\u00a03,\u00a02026"}, {[]string{"home", "tax"}, "home, tax"}, {[]string{}, "empty"}, {uint8(7), "7"},
		} {
			expect(t, design.ValueText(ctx, c.value), c.want)
		}
	})
}
