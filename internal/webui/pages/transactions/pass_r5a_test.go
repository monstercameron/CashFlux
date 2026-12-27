// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNextDueAfterStrictlyAfterToday(t *testing.T) {
	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		day  time.Time
		want string
	}{
		{"past charge advances to next month", time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), "2027-01-11"},
		{"recent charge advances to next month", time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), "2027-01-24"},
		{"today advances to next month", today, "2027-01-26"},
		{"older month advances repeatedly", time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), "2027-01-15"},
		{"future date stays unchanged", time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), "2027-01-05"},
		{"jan 31 keeps 31st in december", time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), "2026-12-31"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := nextDueAfter(tc.day, today)
			if !got.After(today) {
				t.Fatalf("nextDueAfter(%v, %v) = %v, not strictly after today", tc.day, today, got)
			}
			if got.Format(time.DateOnly) != tc.want {
				t.Errorf("nextDueAfter(%v, %v) = %s, want %s", tc.day, today, got.Format(time.DateOnly), tc.want)
			}
		})
	}
	// Clamping in February without losing the 31st day-of-month.
	febToday := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	if got := nextDueAfter(time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), febToday).Format(time.DateOnly); got != "2026-02-28" {
		t.Errorf("jan 31 from feb 1 = %s, want 2026-02-28", got)
	}
	marToday := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if got := nextDueAfter(time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), marToday).Format(time.DateOnly); got != "2026-03-31" {
		t.Errorf("jan 31 from mar 1 = %s, want 2026-03-31", got)
	}
}

func TestMakeBillHrefUsesStartParamsAndCurrency(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	d := transactions.Details{
		Today: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC),
		Row: transactions.Row{
			ID: "t1", Payee: "Gym EU", Flow: transactions.Out,
			AccountID: "eur-card", CategoryID: "cat-health",
			Day:    time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			Amount: money.New(-8500, "EUR"),
		},
	}
	href := makeBillHref(ctx, d)
	u, err := url.Parse(href)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("startCurrency") != "EUR" || q.Get("startAmount") != "85.00" || q.Get("startDay") != "2027-01-11" {
		t.Errorf("unexpected makeBillHref query: %s", href)
	}
	if q.Get("startAccount") != "eur-card" || q.Get("startCategory") != "cat-health" || q.Get("startWay") != "out" || q.Get("startPaidWith") != "t1" {
		t.Errorf("missing start* fields in makeBillHref: %s", href)
	}
	if q.Get("account") != "" || q.Get("category") != "" || q.Get("day") != "" || q.Get("amount") != "" {
		t.Errorf("makeBillHref must not set filter params: %s", href)
	}
}

func TestHasBillLink(t *testing.T) {
	d := transactions.Details{Belongs: []transactions.Belongs{{Kind: transactions.LinkBill, RecordID: "rent"}}}
	if !hasBillLink(d) {
		t.Error("expected hasBillLink true for LinkBill")
	}
	if hasBillLink(transactions.Details{}) {
		t.Error("expected hasBillLink false when unlinked")
	}
}

func TestSplitHouseholdHrefUsesAccountOwnerAndTransactionID(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)

	// Joint account payment attributed to Marcus ("For: Marcus") must NOT prefill Marcus as payer.
	joint := transactions.Details{
		MemberIDs:      []string{"m-marcus"},
		AccountOwnerID: "",
		Row: transactions.Row{
			Ref: transactions.Ref{ID: "tx-barbers"}, Payee: "Main Street Barbers", Flow: transactions.Out,
			Day: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-4471, "USD"),
		},
	}
	u, err := url.Parse(splitHouseholdHref(ctx, joint))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("transaction") != "tx-barbers" {
		t.Errorf("joint splitHouseholdHref missing transaction id: %s", u)
	}
	if q.Get("payer") != "" {
		t.Errorf("joint account split must not prefill payer, got %q", q.Get("payer"))
	}

	// Personal account owned by Priya (even if "For" is Marcus) prefills Priya as payer.
	personal := joint
	personal.AccountOwnerID = "m-priya"
	u2, err := url.Parse(splitHouseholdHref(ctx, personal))
	if err != nil {
		t.Fatal(err)
	}
	if got := u2.Query().Get("payer"); got != "m-priya" {
		t.Errorf("personal account split payer = %q, want m-priya", got)
	}
	if got := u2.Query().Get("transaction"); got != "tx-barbers" {
		t.Errorf("personal account split transaction = %q, want tx-barbers", got)
	}
}

func TestAnswerEmptyCaseDoesNotRenderRawPrefix(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	s := sheet{Page: transactions.Page{Answer: transactions.Answer{Case: "", Count: 2}}}
	said := answer(ctx, s)
	for _, sent := range said {
		if sent.Key == "web.transactions." || strings.HasSuffix(sent.Key, ".") {
			t.Errorf("answer emitted raw truncated key %q", sent.Key)
		}
	}
}

func TestDetailsMemberAndTagLinksIncludeAllMonths(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	d := transactions.Details{
		MemberIDs: []string{"m1"},
		Row: transactions.Row{
			ID: "t1", Flow: transactions.Out,
			AccountID: "chk", Account: "Checking",
			Members: []string{"Ana"},
		},
		Tags: []string{"vacation"},
	}
	items := details(ctx, d)
	var foundMember, foundTag bool
	for _, item := range items {
		for _, v := range item.Values {
			if strings.Contains(v.Href, "member=m1") && strings.Contains(v.Href, "months=all") {
				foundMember = true
			}
			if strings.Contains(v.Href, "tag=vacation") && strings.Contains(v.Href, "months=all") {
				foundTag = true
			}
		}
	}
	if !foundMember || !foundTag {
		t.Errorf("expected member and tag links with months=all, got %+v", items)
	}
	_ = kernel.Receipt{}
}
