// SPDX-License-Identifier: MIT

package loans_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func parseBookingInts(t *testing.T, line string, want int) []int64 {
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

func curByID(id int64) string {
	switch id {
	case 1:
		return "JPY"
	case 2:
		return "KWD"
	default:
		return "USD"
	}
}

func TestBookingMissingAndRestateMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "loan-pages-booking.tsv")
	epoch2026 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	var kind0 int
	for idx, line := range lines {
		if !strings.HasPrefix(line, "0\t") {
			continue
		}
		kind0++
		f := parseBookingInts(t, line, 36)
		cur := curByID(f[1])
		opening, apr1Bps := f[2], f[3]
		rateChangeOff, apr2Bps := int(f[4]), f[5]
		previewKind, previewFromOff, previewAprBps := int(f[6]), int(f[7]), f[8]
		minPay, includes := f[9], f[10]
		confirmedOff, todayOff := int(f[11]), int(f[12])
		wantMissing, wantAfterMissing := f[29], f[30]
		wantPartMonths := int(f[31])
		wantPreviewMonths, wantPreviewDelta := int(f[32]), f[33]
		wantSavedDelta, wantFinalOwed := f[34], f[35]

		// Test both LiabilityNegativeOwed and LiabilityPositiveOwed on all fixed rows (first 22).
		signs := []domain.LiabilitySign{domain.LiabilityNegativeOwed}
		if kind0 <= 22 {
			signs = append(signs, domain.LiabilityPositiveOwed)
		}

		for _, sign := range signs {
			apr1 := float64(apr1Bps) / 100
			acct := domain.Account{
				ID:              "loan",
				Name:            "Loan",
				OwnerID:         "sam",
				Class:           domain.ClassLiability,
				Type:            domain.TypeLoan,
				Currency:        cur,
				LiabilitySign:   sign,
				InterestRateAPR: &apr1,
				MinPayment:      money.New(minPay, cur),
				DueDayOfMonth:   0, // Section 3 of LoanPages.lean models calendar-month booking (no due day)
			}
			conv := reconcile.ConventionFor(acct)
			acct.OpeningBalance = money.New(reconcile.Stored(-opening, conv), cur)
			if includes > 0 {
				inc := money.New(includes, cur)
				acct.PaymentIncludes = &inc
			}
			if rateChangeOff > 0 {
				acct = acct.WithRateChange(float64(apr2Bps)/100, epoch2026.AddDate(0, 0, rateChangeOff))
			}
			if confirmedOff > 0 {
				acct.BalanceAsOf = epoch2026.AddDate(0, 0, confirmedOff)
			}
			today := epoch2026.AddDate(0, 0, todayOff)

			var rows []domain.Transaction
			for slot := range 4 {
				base := 13 + slot*4
				dayOff, kindCode, amt, flags := int(f[base]), int(f[base+1]), f[base+2], int(f[base+3])
				if kindCode == 0 {
					continue
				}
				day := epoch2026.AddDate(0, 0, dayOff)
				cleared := flags%2 == 1
				byPerson := (flags/2)%2 == 1
				switch kindCode {
				case 1:
					rows = append(rows, domain.Transaction{
						ID:                fmt.Sprintf("p%d", slot+1),
						AccountID:         "loan",
						Date:              day,
						Amount:            money.New(reconcile.Stored(amt, conv), cur),
						TransferAccountID: "checking",
						TransferGroupID:   fmt.Sprintf("g%d", slot+1),
						Cleared:           cleared,
					})
				case 2:
					rows = append(rows, domain.Transaction{
						ID:        fmt.Sprintf("chg%d", slot+1),
						AccountID: "loan",
						Date:      day,
						Amount:    money.New(reconcile.Stored(-amt, conv), cur),
						Desc:      "Lender interest charge",
						Cleared:   cleared,
					})
				case 3:
					src := domain.ShareByApp
					if byPerson {
						src = domain.ShareByPerson
					}
					rows = append(rows, domain.Transaction{
						ID:          repay.ShareID(repay.InterestPrefix, "loan", day),
						AccountID:   "loan",
						Date:        day,
						Amount:      money.New(reconcile.Stored(-amt, conv), cur),
						Desc:        "Interest, estimated",
						Cleared:     cleared,
						ShareSource: src,
					})
				case 4:
					src := domain.ShareByApp
					if byPerson {
						src = domain.ShareByPerson
					}
					rows = append(rows, domain.Transaction{
						ID:          repay.ShareID(repay.IncludedPrefix, "loan", day),
						AccountID:   "loan",
						Date:        day,
						Amount:      money.New(reconcile.Stored(-amt, conv), cur),
						Desc:        "Taxes and insurance, estimated",
						Cleared:     cleared,
						ShareSource: src,
					})
				}
			}

			// 1. Book.Missing matches the proved model.
			b := repay.NewBook(acct, rows, today)
			gotMissing, err := b.Missing(today)
			if err != nil {
				t.Fatalf("line %d (%v): Missing: %v", idx+1, sign, err)
			}
			if gotMissing != wantMissing {
				t.Fatalf("line %d (%v): Missing=%d, want %d", idx+1, sign, gotMissing, wantMissing)
			}

			// 2. Idempotency: booking missing interest once leaves Missing == 0.
			if gotMissing > 0 {
				bookedRows := append([]domain.Transaction(nil), rows...)
				full := repay.NewBook(acct, bookedRows, today)
				confirmedMonth := map[string]bool{}
				var pays []domain.Transaction
				for _, r := range full.Rows {
					if !full.IsPayment(&r) {
						continue
					}
					if !r.Date.After(full.Confirmed) {
						confirmedMonth[repay.MonthOf(r.Date)] = true
						continue
					}
					if !r.Date.After(today) {
						pays = append(pays, r)
					}
				}
				for i, p := range pays {
					m := repay.MonthOf(p.Date)
					if confirmedMonth[m] || (i > 0 && repay.MonthOf(pays[i-1].Date) == m) || full.Find(repay.ShareID(repay.InterestPrefix, acct.ID, p.Date)) >= 0 {
						continue
					}
					amt, err := full.Interest(p)
					if err != nil {
						t.Fatalf("line %d: Interest: %v", idx+1, err)
					}
					if amt <= 0 || full.Charged(p.Date, -amt) {
						continue
					}
					entry := domain.Transaction{
						ID:        repay.ShareID(repay.InterestPrefix, acct.ID, p.Date),
						AccountID: acct.ID,
						Date:      p.Date,
						Amount:    full.Stored(-amt),
						Desc:      "Interest, estimated",
					}
					full.Rows = append(full.Rows, entry)
					bookedRows = append(bookedRows, entry)
				}
				afterMiss, err := repay.NewBook(acct, bookedRows, today).Missing(today)
				if err != nil {
					t.Fatalf("line %d: Missing after booking: %v", idx+1, err)
				}
				if afterMiss != wantAfterMissing || afterMiss != 0 {
					t.Fatalf("line %d (%v): Missing after booking=%d, want %d", idx+1, sign, afterMiss, wantAfterMissing)
				}
			}

			// 3. PreviewTermsChange and real kernel PreviewTerms == saved SetTerms + ledger conservation.
			if previewKind == 0 {
				continue
			}
			previewApr := float64(previewAprBps) / 100
			var afterAcct domain.Account
			var rateKind loans.RateKind
			var rateFrom time.Time
			if previewKind == 1 {
				afterAcct = acct.WithCorrectedRate(&previewApr)
				rateKind = loans.RateWasWrong
			} else {
				rateFrom = epoch2026.AddDate(0, 0, previewFromOff)
				afterAcct = acct.WithRateChange(previewApr, rateFrom)
				rateKind = loans.RateChanged
			}

			recalcAll, recalcFrom, _ := repay.TermsScope(&acct, afterAcct)
			if gotPM := len(repay.NewBook(afterAcct, rows, today).PartMonths(repay.InterestPart, recalcFrom, recalcAll)); gotPM != wantPartMonths {
				t.Fatalf("line %d (%v): PartMonths=%d, want %d", idx+1, sign, gotPM, wantPartMonths)
			}
			pm, pd, err := repay.PreviewTermsChange(acct, afterAcct, rows, today)
			if err != nil {
				t.Fatalf("line %d (%v): PreviewTermsChange: %v", idx+1, sign, err)
			}
			if pm != wantPreviewMonths || pd != wantPreviewDelta {
				t.Fatalf("line %d (%v): PreviewTermsChange=(%d, %d), want (%d, %d)",
					idx+1, sign, pm, pd, wantPreviewMonths, wantPreviewDelta)
			}

			// Run the real kernel PreviewTerms and SetTerms with loans.Reactions()!
			fix := kerneltest.New(t, func(cfg *kernel.Config) {
				cfg.Reactions, cfg.Invariants = loans.Reactions(), loans.Invariants()
			})
			fix.Clock.Set(today.Add(12 * time.Hour))
			kerneltest.Seed(t, fix, kernel.Members, domain.Member{ID: "sam", Name: "Sam"})
			kerneltest.Seed(t, fix, kernel.Accounts,
				domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cur, OpeningBalance: money.New(90_000_000, cur)},
				acct)
			// Seed mirrored checking leg for transfers so ledger/invariants are completely valid.
			var seedRows []domain.Transaction
			for _, r := range rows {
				seedRows = append(seedRows, r)
				if r.IsTransfer() {
					seedRows = append(seedRows, domain.Transaction{
						ID: r.ID + "-chk", AccountID: "checking", Date: r.Date,
						Amount:            money.New(-reconcile.Stated(r.Amount.Amount, conv), cur),
						TransferAccountID: "loan", TransferGroupID: r.TransferGroupID,
					})
				}
			}
			kerneltest.Seed(t, fix, kernel.Transactions, seedRows...)

			api := loans.New(fix.Kernel)
			form, err := api.Form(t.Context(), "loan")
			if err != nil {
				t.Fatalf("line %d: Form: %v", idx+1, err)
			}
			newRate, err := money.Percent(previewApr)
			if err != nil {
				t.Fatalf("line %d: Percent: %v", idx+1, err)
			}
			newTerms := loans.Terms{
				AccountID: "loan",
				Rate:      &newRate,
				RateKind:  rateKind,
				RateFrom:  rateFrom,
				Payment:   form.Payment,
				Includes:  form.Includes,
				DueDay:    form.DueDay,
				Count:     form.Count,
				First:     form.First,
			}
			kPrev, err := api.PreviewTerms(t.Context(), newTerms)
			if err != nil {
				t.Fatalf("line %d (%v): api.PreviewTerms: %v", idx+1, sign, err)
			}
			if kPrev.NeedsRateChoice {
				t.Fatalf("line %d (%v): unexpected NeedsRateChoice", idx+1, sign)
			}
			if kPrev.Months != wantPreviewMonths || kPrev.OwedChange.Amount != wantPreviewDelta {
				t.Fatalf("line %d (%v): api.PreviewTerms=(%d, %d), want (%d, %d)",
					idx+1, sign, kPrev.Months, kPrev.OwedChange.Amount, wantPreviewMonths, wantPreviewDelta)
			}

			// Measure owed before SetTerms.
			owedOf := func() (int64, []domain.Transaction) {
				var out int64
				var txns []domain.Transaction
				if _, err := kernel.Query(t.Context(), fix.Kernel, func(r kernel.Reader) (struct{}, error) {
					a, ok, err := kernel.Get(r, kernel.Accounts, "loan")
					if err != nil || !ok {
						return struct{}{}, err
					}
					all, err := kernel.List(r, kernel.Transactions)
					if err != nil {
						return struct{}{}, err
					}
					txns = all
					bal, err := ledger.BalanceThrough(a, all, time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC))
					if err != nil {
						return struct{}{}, err
					}
					out = -reconcile.Stated(bal.Amount, reconcile.ConventionFor(a))
					return struct{}{}, nil
				}); err != nil {
					t.Fatalf("query owed: %v", err)
				}
				return out, txns
			}

			owedBefore, _ := owedOf()
			if _, err := api.SetTerms(t.Context(), loans.Edit{Terms: newTerms, Stamp: form.Stamp}); err != nil {
				t.Fatalf("line %d (%v): api.SetTerms: %v", idx+1, sign, err)
			}
			owedAfter, afterTxns := owedOf()
			actualDelta := owedAfter - owedBefore
			if actualDelta != wantSavedDelta || actualDelta != kPrev.OwedChange.Amount {
				t.Fatalf("line %d (%v): saved delta=%d != preview=%d (want %d)",
					idx+1, sign, actualDelta, kPrev.OwedChange.Amount, wantSavedDelta)
			}
			if owedAfter != wantFinalOwed {
				t.Fatalf("line %d (%v): final owed=%d, want %d", idx+1, sign, owedAfter, wantFinalOwed)
			}

			// 4. Ledger conservation: paid + owed == borrowed + interest + charges + escrow.
			var totalPaid, totalCosts int64
			for _, tx := range afterTxns {
				if tx.AccountID != "loan" {
					continue
				}
				st := reconcile.Stated(tx.Amount.Amount, conv)
				if st > 0 {
					totalPaid += st
				} else {
					totalCosts += -st
				}
			}
			if totalPaid+owedAfter != opening+totalCosts {
				t.Fatalf("line %d (%v): conservation failed: paid(%d) + owed(%d) != borrowed(%d) + costs(%d)",
					idx+1, sign, totalPaid, owedAfter, opening, totalCosts)
			}
		}
	}
	if kind0 < 70 {
		t.Fatalf("unexpectedly few booking vectors: %d", kind0)
	}
}

func TestLoanPageYearsMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "loan-pages-terms.tsv")
	var checked int
	for idx, line := range lines {
		if !strings.HasPrefix(line, "0\t") {
			continue
		}
		f := parseBookingInts(t, line, 19)
		cur := curByID(f[1])
		owed, aprBps, payment, extra := f[2], f[3], f[4], f[5]
		workedOut, leftTerm, regular, dueDay := f[6] == 1, int(f[7]), f[8] == 0 && f[9] == 0 && f[11] == 0, int(f[10])
		wantInt, wantPaid, wantClears, wantYears := f[13], f[14], f[16] == 1, int(f[18])
		// Check clearing, regular, no-extra schedules through the real loans.API.Page!
		if !wantClears || !regular || extra != 0 || checked >= 15 {
			continue
		}
		checked++
		apr := float64(aprBps) / 100
		first := bills.NextDue(dueDay, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
		acct := domain.Account{
			ID:              "car",
			Name:            "Car",
			OwnerID:         "sam",
			Class:           domain.ClassLiability,
			Type:            domain.TypeLoan,
			Currency:        cur,
			OpeningBalance:  money.New(-owed, cur),
			LiabilitySign:   domain.LiabilityNegativeOwed,
			InterestRateAPR: &apr,
			DueDayOfMonth:   dueDay,
			OriginationDate: first,
			TermMonths:      leftTerm,
		}
		if !workedOut {
			acct.MinPayment = money.New(payment, cur)
		}
		fix := kerneltest.New(t, func(cfg *kernel.Config) {
			cfg.Reactions, cfg.Invariants = loans.Reactions(), loans.Invariants()
		})
		fix.Clock.Set(time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC))
		kerneltest.Seed(t, fix, kernel.Members, domain.Member{ID: "sam", Name: "Sam"})
		kerneltest.Seed(t, fix, kernel.Accounts, acct)

		p, err := loans.New(fix.Kernel).Page(t.Context(), loans.View{AccountID: "car"})
		if err != nil {
			t.Fatalf("line %d: Page: %v", idx+1, err)
		}
		if p.Loan == nil || len(p.Loan.Years) != wantYears {
			t.Fatalf("line %d: Loan.Years len=%d, want %d", idx+1, len(p.Loan.Years), wantYears)
		}
		var yrPaid, yrInt, yrPrin int64
		for _, y := range p.Loan.Years {
			var thisYearInt int64
			for _, m := range y.Months {
				yrPaid += m.Payment.Amount
				yrInt += m.Interest.Amount
				thisYearInt += m.Interest.Amount
				yrPrin += m.Principal.Amount
				if m.Principal.Amount+m.Interest.Amount != m.Payment.Amount {
					t.Fatalf("line %d year %d: principal+interest != paid", idx+1, y.Year)
				}
			}
			if thisYearInt != y.Interest.Amount {
				t.Fatalf("line %d year %d: Year.Interest=%d != sum(Months.Interest)=%d", idx+1, y.Year, y.Interest.Amount, thisYearInt)
			}
			if lastLeft := y.Months[len(y.Months)-1].Left.Amount; lastLeft != y.Left.Amount {
				t.Fatalf("line %d year %d: Year.Left=%d != last month Left=%d", idx+1, y.Year, y.Left.Amount, lastLeft)
			}
		}
		if yrPaid != wantPaid || yrInt != wantInt || yrPrin != owed {
			t.Fatalf("line %d: years sums=(paid=%d int=%d prin=%d), want=(%d %d %d)",
				idx+1, yrPaid, yrInt, yrPrin, wantPaid, wantInt, owed)
		}
	}
	if checked < 10 {
		t.Fatalf("expected at least 10 Page.Years checks, got %d", checked)
	}
}
