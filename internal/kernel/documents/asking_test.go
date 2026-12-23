// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// helper is a service that answers as it is told, and keeps what it got.
type helper struct {
	terms  Terms
	answer string
	err    error
	got    []Request
	before func()
	// What Answer says about the cost.
	reached      bool
	tokens, cost int64
}

func (s *helper) Terms(context.Context, Request) (Terms, error) { return s.terms, nil }

func (s *helper) Send(_ context.Context, r Request) (Reply, error) {
	s.got = append(s.got, r)
	if s.before != nil {
		s.before()
	}
	return Reply{Text: s.answer, Reached: s.reached, Tokens: s.tokens, Cost: s.cost}, s.err
}

var picture = []byte("\x89PNG and the rest")

const photo = `{"kind":"receipt","shop":"Corner Market","day":"2026-06-14","total":"4.50","currency":"USD","balance_at_start":"","balance_at_end":"",
	"rows":[{"day":"","text":"Bread","amount":"3.20","category":"Food","currency":""},{"day":"","text":"Milk","amount":"?","category":"","currency":""}]}`

func (h home) withService() (home, *helper) {
	cost := money.New(1, "USD")
	s := &helper{terms: Terms{To: "one", Service: "OpenAI", Through: OwnKey, Cost: &cost}, answer: photo}
	h.s = newService(h.Kernel, s)
	return h, s
}

func (h home) offer(id string, ask Ask) Offer {
	h.Helper()
	o, err := h.s.Offer(h.Context(), id, ask)
	if err != nil {
		h.Fatal(err)
	}
	return o
}

func TestAPictureIsSentOnlyAfterAgreeing(t *testing.T) {
	h, s := newHome(t).withService()
	out, err := h.s.Read(t.Context(), "photo", File{Name: "receipt.png", MIME: "image/png", Data: picture})
	if err != nil || !out.NeedsService {
		t.Fatalf("got %+v, %v", out, err)
	}
	if r := h.review("photo"); !r.Unread || r.Counts.Lines != 0 {
		t.Errorf("got %+v", r.Row)
	}
	o := h.offer("photo", AskRead)
	if o.File != "receipt.png" || o.Service != "OpenAI" || !o.Picture || o.Size != int64(len(picture)) || o.Cost.Amount != 1 || o.Agreed == "" || len(s.got) != 0 {
		t.Fatalf("got %+v", o)
	}
	_, err = h.s.ReadWithService(t.Context(), "photo", "something else")
	refused(t, err, ProblemAgreed)
	if _, err = h.s.ReadWithService(t.Context(), "photo", o.Agreed); err != nil || len(s.got) != 1 || string(s.got[0].Data) != string(picture) {
		t.Fatalf("got %v, %d requests", err, len(s.got))
	}
	_, err = h.s.ReadWithService(t.Context(), "photo", o.Agreed)
	refused(t, err, ProblemAgreed)
	if len(s.got) != 1 {
		t.Error("it was sent twice")
	}
	r := h.review("photo")
	if r.Unread || r.Receipt.Total.Amount != 4_50 || r.Receipt.Rest.Amount != 1_30 || r.Receipt.Lines[0].Category != "" || r.Receipt.Lines[0].ProposedCategory != "Food" || r.Receipt.Lines[1].Amount.Amount != 0 {
		t.Errorf("got %+v", r.Receipt)
	}
	_, err = h.s.Offer(t.Context(), "photo", AskRead) // It is read.
	refused(t, err, ProblemChoice)
}

func TestAnAgreementHoldsForOneFileAndOneHour(t *testing.T) {
	h, s := newHome(t).withService()
	for _, id := range []string{"one", "two"} {
		if _, err := h.s.Read(t.Context(), id, File{Name: id, MIME: "image/png", Data: append(slices.Clone(picture), id...)}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := h.s.ReadWithService(t.Context(), "two", h.offer("one", AskRead).Agreed)
	refused(t, err, ProblemAgreed)
	late := h.offer("one", AskRead)
	h.Clock.Set(h.Kernel.Now().Add(time.Hour + time.Second))
	h.offer("two", AskRead)
	_, err = h.s.ReadWithService(t.Context(), "one", late.Agreed)
	refused(t, err, ProblemAgreed)
	agreed := h.offer("one", AskRead).Agreed
	h.Identity.Become(domain.RoleViewer)
	if _, err = h.s.ReadWithService(t.Context(), "one", agreed); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	if len(s.got) != 0 {
		t.Errorf("%d requests were sent", len(s.got))
	}
}

func TestAnAgreementHoldsForOneService(t *testing.T) {
	h, s := newHome(t).withService()
	if _, err := h.s.Read(t.Context(), "photo", File{Name: "receipt.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	for _, other := range []Terms{
		{To: "one", Service: "https://elsewhere.example", Through: OwnKey}, {To: "one", Service: "OpenAI", Through: Server}, {To: "another", Service: "OpenAI", Through: OwnKey},
	} {
		before := s.terms
		agreed := h.offer("photo", AskRead).Agreed
		s.terms = other // somebody changes the settings
		_, err := h.s.ReadWithService(t.Context(), "photo", agreed)
		refused(t, err, ProblemAgreed)
		s.terms = before
	}
	if len(s.got) != 0 {
		t.Errorf("%d requests went to a service nobody agreed to", len(s.got))
	}
	if _, err := h.s.ReadWithService(t.Context(), "photo", h.offer("photo", AskRead).Agreed); err != nil || len(s.got) != 1 || s.got[0].To != "one" {
		t.Errorf("%v, %+v", err, s.got)
	}
}

// The limit was reached, the connection lost or AI switched off after somebody agreed.
func TestNothingIsSentThatIsBlockedMeanwhile(t *testing.T) {
	h, s := newHome(t).withService()
	if _, err := h.s.Read(t.Context(), "photo", File{Name: "receipt.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	for blocked, code := range map[Blocked]string{
		BlockedLimit: ProblemLimit, BlockedCost: ProblemCost, BlockedPrice: ProblemPrice, BlockedOffline: ProblemOffline, BlockedKey: ProblemSettings,
		BlockedOff: ProblemSettings, BlockedRefused: ProblemKey,
	} {
		s.terms.Blocked = ""
		agreed := h.offer("photo", AskRead).Agreed
		s.terms.Blocked = blocked
		_, err := h.s.ReadWithService(t.Context(), "photo", agreed)
		refused(t, err, code)
	}
	if len(s.got) != 0 || !h.review("photo").Unread {
		t.Errorf("%d requests were sent", len(s.got))
	}
}

func TestAFailedServiceLeavesTheImport(t *testing.T) {
	h, s := newHome(t).withService()
	if _, err := h.s.Read(t.Context(), "photo", File{Name: "receipt.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	for code, err := range map[string]error{
		ProblemOffline: ErrOffline, ProblemKey: ErrKey, ProblemCredit: ErrCredit, ProblemBusy: ErrBusy, ProblemSettings: ErrSettings,
		ProblemService: errors.New("broken"),
	} {
		s.err = err
		_, got := h.s.ReadWithService(t.Context(), "photo", h.offer("photo", AskRead).Agreed)
		refused(t, got, code)
	}
	s.err, s.answer = nil, "I cannot read this."
	_, err := h.s.ReadWithService(t.Context(), "photo", h.offer("photo", AskRead).Agreed)
	refused(t, err, ProblemAnswer)
	s.answer = photo
	stopped, stop := context.WithCancel(t.Context())
	s.before, s.err = stop, errors.New("stopped")
	if _, err = h.s.ReadWithService(stopped, "photo", h.offer("photo", AskRead).Agreed); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	s.before, s.err = func() { h.ok(h.s.Discard(t.Context(), "photo")) }, nil
	if _, err = h.s.ReadWithService(t.Context(), "photo", h.offer("photo", AskRead).Agreed); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("thrown away meanwhile: %v", err)
	}
}

func TestWhyNothingCanBeSent(t *testing.T) {
	h := newHome(t)
	if _, err := h.s.Read(t.Context(), "photo", File{Name: "receipt.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	if o := h.offer("photo", AskRead); o.Blocked != BlockedKey || o.Agreed != "" {
		t.Errorf("got %+v", o)
	}
	h, s := h.withService()
	s.terms.Blocked = BlockedLimit
	if o := h.offer("photo", AskRead); o.Blocked != BlockedLimit || o.Agreed != "" {
		t.Errorf("got %+v", o)
	}
}

func TestAStatementThatAServiceRead(t *testing.T) {
	h, s := newHome(t).withService()
	s.answer = `{"kind":"statement","shop":"","day":"","total":"","currency":"","balance_at_start":"100.00","balance_at_end":"140.00",
		"rows":[{"day":"2026-06-03","text":"SHOP \"A\"","amount":"-50.00","category":"Food","currency":""},{"day":"2026-06-04","text":"PAYMENT THANK YOU","amount":"10.00","category":"","currency":""}]}`
	if _, err := h.s.Read(t.Context(), "scan", File{Name: "card.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ReadWithService(t.Context(), "scan", h.offer("scan", AskRead).Agreed); err != nil {
		t.Fatal(err)
	}
	h.ok(h.s.Answer(t.Context(), "scan", QuestionAccount, "card"))
	r := h.review("scan")
	if r.Kind != Statement || r.Counts != (Counts{Lines: 2, New: 2}) || r.Check == nil || r.Check.Off == nil || !r.Check.Off.IsZero() ||
		r.Check.Start.Amount != 100_00 || r.Check.End.Amount != 140_00 {
		t.Fatalf("got %+v, %+v", r.Counts, r.Check)
	}
	if r.Lines.New[0].Category != "" || r.Lines.New[0].ProposedCategory != "Food" || r.Sums.Before.Amount != 0 || r.Sums.After.Amount != 40_00 || !r.Sums.Owed {
		t.Errorf("got %+v, %+v", r.Lines.New[0], r.Sums)
	}
	h.add("scan")
	h.want(`card 06-03 SHOP 'A' -50.00`, "card 06-04 PAYMENT THANK YOU 10.00")
}

// A picture is read before anybody says which account it is for. Its balances have the decimals of that account,
// and say nothing about an account in another currency.
func TestBalancesOfAStatementThatAServiceRead(t *testing.T) {
	for name, c := range map[string]struct {
		currency, account, start, end string
		want                          []money.Money // none when there is nothing to compare
	}{
		"yen, not said by the statement":      {"", "yen", "50000", "45000", []money.Money{money.New(50000, "JPY"), money.New(45000, "JPY")}},
		"yen, said by the statement":          {"JPY", "yen", "50000", "45000", []money.Money{money.New(50000, "JPY"), money.New(45000, "JPY")}},
		"dollars, not said by the statement":  {"", "checking", "500.00", "450", []money.Money{money.New(500_00, "USD"), money.New(450_00, "USD")}},
		"yen, for an account in dollars":      {"JPY", "checking", "50000", "45000", nil},
		"dollars, for an account in yen":      {"USD", "yen", "500.00", "450.00", nil},
		"cents, for an account that has none": {"", "yen", "500.25", "450.25", nil},
	} {
		t.Run(name, func(t *testing.T) {
			h, s := newHome(t).withService()
			yen := account("yen", "Yen", domain.TypeChecking, 0)
			yen.Currency, yen.OpeningBalance.Currency = "JPY", "JPY"
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, yen)
			s.answer = `{"kind":"statement","shop":"","day":"","total":"","currency":"` + c.currency + `","balance_at_start":"` + c.start + `","balance_at_end":"` + c.end + `",
				"rows":[{"day":"2026-06-03","text":"RAMEN","amount":"-5000","category":"","currency":""}]}`
			if _, err := h.s.Read(t.Context(), "scan", File{Name: "page.png", MIME: "image/png", Data: picture}); err != nil {
				t.Fatal(err)
			}
			if _, err := h.s.ReadWithService(t.Context(), "scan", h.offer("scan", AskRead).Agreed); err != nil {
				t.Fatal(err)
			}
			if r := h.review("scan"); r.Check != nil {
				t.Errorf("before the account is known: %+v", r.Check)
			}
			h.ok(h.s.Answer(t.Context(), "scan", QuestionAccount, c.account))
			r := h.review("scan")
			if c.want == nil {
				if r.Check != nil {
					t.Errorf("got %+v", r.Check)
				}
			} else if r.Check == nil || *r.Check.Start != c.want[0] || *r.Check.End != c.want[1] {
				t.Errorf("got %+v, want %v", r.Check, c.want)
			}
			// A comparison that did not take place is not one that found nothing.
			apart := c.currency != "" && c.currency != r.Currency
			if n := r.NotCompared; (n != nil) != apart || apart && (n.Code != NoticeNotCompared || n.Args[0] != c.currency || n.Args[1] != r.Currency) {
				t.Errorf("not compared: %+v", n)
			}
			// Nobody books yen as dollars.
			if other := c.currency != "" && (c.currency == "JPY") != (c.account == "yen"); other != (r.Counts.Need == 1) || other && r.Lines.Need[0].Problem != UnreadableCurrency {
				t.Errorf("got %+v, %+v", r.Counts, r.Lines.Need)
			}
			// What the person says counts, whatever the statement says.
			typed := money.New(42, r.Currency)
			h.ok(h.s.SetStatement(t.Context(), "scan", nil, &typed))
			if r = h.review("scan"); r.Check == nil || r.Check.End == nil || *r.Check.End != typed || r.Check.Start != nil || r.NotCompared != nil {
				t.Errorf("typed in: %+v, %+v", r.Check, r.NotCompared)
			}
		})
	}
}

// The import keeps saying so after it was added.
func TestAFinishedStatementSaysWhatWasNotCompared(t *testing.T) {
	h, s := newHome(t).withService()
	s.answer = `{"kind":"statement","shop":"","day":"","total":"","currency":"JPY","balance_at_start":"50000","balance_at_end":"45000",
		"rows":[{"day":"2026-06-03","text":"RAMEN","amount":"-5000","category":"","currency":""}]}`
	if _, err := h.s.Read(t.Context(), "scan", File{Name: "page.png", MIME: "image/png", Data: picture}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ReadWithService(t.Context(), "scan", h.offer("scan", AskRead).Agreed); err != nil {
		t.Fatal(err)
	}
	h.ok(h.s.Answer(t.Context(), "scan", QuestionAccount, "checking"))
	h.decide("scan", Decision{Kind: Leave}, h.review("scan").Lines.Need[0].ID)
	h.add("scan")
	if d := h.details("scan"); d.Check != nil || d.NotCompared == nil || d.NotCompared.Code != NoticeNotCompared {
		t.Errorf("got %+v, %+v", d.Check, d.NotCompared)
	}
}

// A photographed statement for a KWD account reads balances in 3 decimals for a new household and
// 2 decimals when the household carries KWD in twoDecimals.
func TestBalancesOfAStatementInKWDRespectHouseholdUnits(t *testing.T) {
	for name, tc := range map[string]struct {
		twoDecimals        []string
		start, end, amount string
		wantStart, wantEnd int64
	}{
		"new household uses three decimals": {nil, "500.000", "450.250", "-49.750", 500_000, 450_250},
		"legacy twoDecimals keeps two":      {[]string{"KWD"}, "500.00", "450.25", "-49.75", 500_00, 450_25},
	} {
		t.Run(name, func(t *testing.T) {
			h, s := newHome(t).withService()
			if len(tc.twoDecimals) > 0 {
				h.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", TwoDecimals: tc.twoDecimals})
			}
			dinar := account("dinar", "Dinar", domain.TypeChecking, 0)
			dinar.Currency, dinar.OpeningBalance.Currency = "KWD", "KWD"
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, dinar)
			s.answer = `{"kind":"statement","shop":"","day":"","total":"","currency":"KWD","balance_at_start":"` + tc.start + `","balance_at_end":"` + tc.end + `",
				"rows":[{"day":"2026-06-03","text":"GROCERY","amount":"` + tc.amount + `","category":"","currency":""}]}`
			if _, err := h.s.Read(t.Context(), "scan", File{Name: "page.png", MIME: "image/png", Data: picture}); err != nil {
				t.Fatal(err)
			}
			if _, err := h.s.ReadWithService(t.Context(), "scan", h.offer("scan", AskRead).Agreed); err != nil {
				t.Fatal(err)
			}
			h.ok(h.s.Answer(t.Context(), "scan", QuestionAccount, "dinar"))
			r := h.review("scan")
			if r.Check == nil || r.Check.Start == nil || r.Check.End == nil ||
				r.Check.Start.Amount != tc.wantStart || r.Check.End.Amount != tc.wantEnd ||
				r.Check.Start.Currency != "KWD" || r.Check.End.Currency != "KWD" ||
				r.Check.Off == nil || !r.Check.Off.IsZero() {
				t.Fatalf("got %+v, want start=%d end=%d KWD off=0", r.Check, tc.wantStart, tc.wantEnd)
			}
		})
	}
}

func TestCategoriesAreAskedForWithoutAmounts(t *testing.T) {
	h, s := newHome(t).withService()
	h.read("june", "checking", "06/15/2026,ZORP,-912.34\n06/16/2026,ZORP,-5.50\n06/17/2026,QUUX,-7.00\n")
	o := h.offer("june", AskCategories)
	if o.Lines != 2 || o.Agreed == "" {
		t.Fatalf("got %+v", o)
	}
	s.answer = `{"items":[{"i":0,"category":"Food"},{"i":1,"category":""}]}`
	if _, err := h.s.ReadWithService(t.Context(), "june", o.Agreed); err != nil {
		t.Fatal(err)
	}
	if sent := s.got[0].Instruction + s.got[0].Texts; strings.Contains(sent, "912") || strings.Contains(sent, "2026") || !strings.Contains(sent, "zorp") {
		t.Errorf("sent %s", sent)
	}
	r := h.review("june")
	if r.NoCategory != 3 || r.Lines.New[0].Category != "" || r.Lines.New[0].ProposedCategory != "Food" || r.Lines.New[1].Category != "" || r.Lines.New[1].ProposedCategory != "Food" {
		t.Errorf("got %+v", r.Lines.New)
	}
	s.answer = "no"
	_, err := h.s.ReadWithService(t.Context(), "june", h.offer("june", AskCategories).Agreed)
	refused(t, err, ProblemAnswer)
	h.ok(h.s.Categorize(t.Context(), "june", "food", "4"))
	if o = h.offer("june", AskCategories); o.Lines != 0 || o.Agreed != "" {
		t.Errorf("got %+v", o)
	}
	_, err = h.s.Offer(t.Context(), "june", "sing")
	refused(t, err, ProblemChoice)
}
