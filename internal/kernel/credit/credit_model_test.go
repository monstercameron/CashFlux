// SPDX-License-Identifier: MIT

package credit_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func parseCreditInts(t *testing.T, line string, want int) []int64 {
	t.Helper()
	parts := strings.Split(line, "\t")
	if len(parts) != want {
		t.Fatalf("expected %d fields, got %d in %q", want, len(parts), line)
	}
	out := make([]int64, want)
	for i, s := range parts {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("field %d (%q) in %q: %v", i, s, line, err)
		}
		out[i] = v
	}
	return out
}

func TestCreditSummaryMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "loan-pages-booking.tsv")
	caseOf := func(code int64) credit.Case {
		switch code {
		case 0:
			return credit.Nothing
		case 1:
			return credit.Low
		case 2:
			return credit.High
		default:
			return credit.Unknown
		}
	}

	var kind1 int
	for idx, line := range lines {
		if !strings.HasPrefix(line, "1\t") {
			continue
		}
		kind1++
		f := parseCreditInts(t, line, 19)
		c1Owed, c1Lim, c2Owed, c2Lim := f[1], f[2], f[3], f[4]
		m1 := [4]int64{f[5], f[6], f[7], f[8]}    // Apr, May, Jun, Jul 2026
		m2 := [4]int64{f[9], f[10], f[11], f[12]} // Apr, May, Jun, Jul 2026
		wantCase := caseOf(f[13])
		wantPct, wantPay := int(f[14]), f[15]
		wantPaid, wantJudged, wantUnsure := int(f[16]), int(f[17]), int(f[18])

		buildCard := func(id string, owed, lim int64, codes [4]int64) (domain.Account, []domain.Transaction) {
			a := card(id, 0, lim)
			a.DueDayOfMonth = 10
			a.MinPayment = usd(50_00)
			// Compute net credits from the 4 months so we size the opening purchase on Mar 15
			// to land at exact final balance -owed on 2026-07-12!
			var rows []domain.Transaction
			var credits int64
			months := [4]time.Month{time.April, time.May, time.June, time.July}
			for i, code := range codes {
				due := on(2026, months[i], 10)
				switch code {
				case 1: // paid on time
					amt := int64(50_00)
					credits += amt
					pid := fmt.Sprintf("%s-p-%d", id, i)
					rows = append(rows,
						domain.Transaction{ID: pid + "-out", AccountID: "checking", Date: due, Amount: usd(-amt), TransferAccountID: id, TransferGroupID: pid},
						domain.Transaction{ID: pid, AccountID: id, Date: due, Amount: usd(amt), TransferAccountID: "checking", TransferGroupID: pid})
				case 2: // paid in grace (+2d so Jul 10 + 2d = Jul 12 <= today!)
					amt := int64(50_00)
					credits += amt
					pid := fmt.Sprintf("%s-g-%d", id, i)
					rows = append(rows,
						domain.Transaction{ID: pid + "-out", AccountID: "checking", Date: due.AddDate(0, 0, 2), Amount: usd(-amt), TransferAccountID: id, TransferGroupID: pid},
						domain.Transaction{ID: pid, AccountID: id, Date: due.AddDate(0, 0, 2), Amount: usd(amt), TransferAccountID: "checking", TransferGroupID: pid})
				case 3: // unsure non-transfer credit
					amt := int64(50_00)
					credits += amt
					rows = append(rows, domain.Transaction{
						ID: fmt.Sprintf("%s-u-%d", id, i), AccountID: id, Date: due, Amount: usd(amt), Desc: "Credit",
					})
				}
			}
			// Opening purchase on Mar 15 ensures records start before Apr 10's opens (Mar 16)
			// and AFTER Mar 10's opens (Feb 16), so exactly Apr/May/Jun/Jul are covered!
			// When owed == 0 and credits == 0, add a pair that nets to 0 so first = Mar 15.
			if owed+credits > 0 {
				rows = append(rows, domain.Transaction{
					ID: id + "-open", AccountID: id, Date: on(2026, 3, 15),
					Amount: usd(-(owed + credits)), Desc: "Purchase",
				})
			} else {
				rows = append(rows,
					domain.Transaction{ID: id + "-open", AccountID: id, Date: on(2026, 3, 15), Amount: usd(-10_00), Desc: "Purchase"},
					domain.Transaction{ID: id + "-open-p", AccountID: id, Date: on(2026, 3, 15), Amount: usd(10_00), TransferAccountID: "checking", TransferGroupID: id + "-op"},
					domain.Transaction{ID: id + "-open-p-out", AccountID: "checking", Date: on(2026, 3, 15), Amount: usd(-10_00), TransferAccountID: id, TransferGroupID: id + "-op"})
			}
			return a, rows
		}

		c1, r1 := buildCard("c1", c1Owed, c1Lim, m1)
		c2, r2 := buildCard("c2", c2Owed, c2Lim, m2)
		fix, api := household(t, c1, c2)
		fix.Clock.Set(time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC))
		kerneltest.Seed(t, fix, kernel.Transactions, append(r1, r2...)...)

		got := page(t, api, "")
		if got.Answer.Case != wantCase || got.Answer.Percent != wantPct || got.Answer.Pay.Amount.Amount != wantPay {
			t.Fatalf("line %d: Answer=(case=%s pct=%d pay=%d), want=(%s %d %d)",
				idx+1, got.Answer.Case, got.Answer.Percent, got.Answer.Pay.Amount.Amount, wantCase, wantPct, wantPay)
		}
		if got.Payments.Paid != wantPaid || got.Payments.Judged != wantJudged || got.Payments.Unsure != wantUnsure {
			t.Fatalf("line %d: Payments=(paid=%d judged=%d unsure=%d), want=(%d %d %d)",
				idx+1, got.Payments.Paid, got.Payments.Judged, got.Payments.Unsure, wantPaid, wantJudged, wantUnsure)
		}
		if got.Payments.Paid > got.Payments.Judged {
			t.Fatalf("line %d: paid %d > judged %d", idx+1, got.Payments.Paid, got.Payments.Judged)
		}
	}
	if kind1 < 25 {
		t.Fatalf("unexpectedly few credit vectors: %d", kind1)
	}
}

func TestCreditLowCappedOnFXRounding(t *testing.T) {
	// Two EUR cards each at <= 30% in EUR (30/100) converted at a rate whose rounding pushes
	// combined base owed/limit over 30% must still report Case=Low and Percent<=30.
	c1 := in("EUR", card("e1", 30, 100))
	c2 := in("EUR", card("e2", 30, 100))
	fix := kerneltest.New(t, func(cfg *kernel.Config) {
		cfg.Reactions, cfg.Invariants = credit.Reactions(), credit.Invariants()
	})
	fix.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, fix, kernel.Members, domain.Member{ID: "sam", Name: "Sam"})
	kerneltest.Seed(t, fix, kernel.Accounts, c1, c2)
	if _, err := fix.Do(t.Context(), kernel.Command{Name: "test.fx", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.13})})
	}}); err != nil {
		t.Fatal(err)
	}
	got := page(t, credit.New(fix.Kernel), "")
	if got.Answer.Case != credit.Low || got.Answer.Percent > 30 || got.Answer.Pay.Amount.Amount != 0 {
		t.Fatalf("Answer=(case=%s pct=%d pay=%d), want Low <=30%% pay=0",
			got.Answer.Case, got.Answer.Percent, got.Answer.Pay.Amount.Amount)
	}
}
