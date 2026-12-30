// SPDX-License-Identifier: MIT

package smartengine

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smart"
)

// mtxn builds an expense transaction with a payee and date.
func mtxn(id, payee string, when time.Time, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "a", Date: when, Amount: usd(amount), Payee: payee}
}

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestT19FlagsRecentFirstCharge(t *testing.T) {
	in := baseInput()
	in.Transactions = []domain.Transaction{
		mtxn("1", "Blue Bottle", day(2026, 6, 5), -650), // 10 days before ref
	}
	got := t19NewMerchant(in)
	if len(got) != 1 {
		t.Fatalf("want 1 new-merchant flag, got %d: %+v", len(got), got)
	}
	if got[0].Key != "SMART-T19:blue bottle" {
		t.Errorf("key = %q, want SMART-T19:blue bottle", got[0].Key)
	}
	if got[0].Amount.Amount != 650 {
		t.Errorf("amount = %d, want 650", got[0].Amount.Amount)
	}
}

func TestT19SkipsOldFirstCharge(t *testing.T) {
	in := baseInput()
	in.Transactions = []domain.Transaction{
		mtxn("1", "Blue Bottle", day(2026, 1, 5), -650), // months before ref
	}
	if got := t19NewMerchant(in); len(got) != 0 {
		t.Errorf("old first charge should not flag, got %d", len(got))
	}
}

func TestT19AliasResolutionCollapsesNoise(t *testing.T) {
	in := baseInput()
	// Two processor-noisy Amazon strings resolve to one merchant "Amazon" via the
	// built-in normalizer, so only the earliest counts as the first-ever charge.
	in.Transactions = []domain.Transaction{
		mtxn("1", "AMZN Mktp US*2K4RT0", day(2026, 6, 3), -1200),
		mtxn("2", "AMZN Mktp US*9ZZ11", day(2026, 6, 10), -800),
	}
	got := t19NewMerchant(in)
	if len(got) != 1 {
		t.Fatalf("want 1 flag for the resolved Amazon merchant, got %d: %+v", len(got), got)
	}
	if got[0].Key != "SMART-T19:amazon" {
		t.Errorf("key = %q, want SMART-T19:amazon", got[0].Key)
	}
}

func TestT20FlagsNewSubscription(t *testing.T) {
	in := baseInput()
	// Two similar charges ~30 days apart, the second recent.
	in.Transactions = []domain.Transaction{
		mtxn("1", "Streamly", day(2026, 5, 16), -1499),
		mtxn("2", "Streamly", day(2026, 6, 15), -1499),
	}
	got := t20NewSubscription(in)
	if len(got) != 1 {
		t.Fatalf("want 1 new-subscription nudge, got %d: %+v", len(got), got)
	}
	act := got[0].Action
	if act == nil || act.RecurringLabel != "Streamly" || act.RecurringAmount != -1499 {
		t.Errorf("action = %+v, want create-recurring Streamly -1499", act)
	}
	if act.RecurringCadence != string(domain.CadenceMonthly) {
		t.Errorf("cadence = %q, want monthly", act.RecurringCadence)
	}
}

func TestT20SkipsWrongGap(t *testing.T) {
	in := baseInput()
	in.Transactions = []domain.Transaction{
		mtxn("1", "Streamly", day(2026, 6, 5), -1499),
		mtxn("2", "Streamly", day(2026, 6, 12), -1499), // 7 days — too soon
	}
	if got := t20NewSubscription(in); len(got) != 0 {
		t.Errorf("7-day gap should not read as monthly sub, got %d", len(got))
	}
}

func TestT20SkipsDissimilarAmount(t *testing.T) {
	in := baseInput()
	in.Transactions = []domain.Transaction{
		mtxn("1", "Shop", day(2026, 5, 16), -500),
		mtxn("2", "Shop", day(2026, 6, 15), -5000), // 10x — not a subscription
	}
	if got := t20NewSubscription(in); len(got) != 0 {
		t.Errorf("dissimilar amounts should not flag, got %d", len(got))
	}
}

func TestT20SkipsWhenMoreThanTwoCharges(t *testing.T) {
	in := baseInput()
	in.Transactions = []domain.Transaction{
		mtxn("1", "Streamly", day(2026, 4, 16), -1499),
		mtxn("2", "Streamly", day(2026, 5, 16), -1499),
		mtxn("3", "Streamly", day(2026, 6, 15), -1499),
	}
	if got := t20NewSubscription(in); len(got) != 0 {
		t.Errorf("established (3+ charge) merchant should not flag as new, got %d", len(got))
	}
}

func TestT20SkipsAlreadyTracked(t *testing.T) {
	in := baseInput()
	in.Transactions = []domain.Transaction{
		mtxn("1", "Streamly", day(2026, 5, 16), -1499),
		mtxn("2", "Streamly", day(2026, 6, 15), -1499),
	}
	in.Recurring = []domain.Recurring{{ID: "r1", Label: "Streamly", Amount: usd(-1499), Cadence: domain.CadenceMonthly}}
	if got := t20NewSubscription(in); len(got) != 0 {
		t.Errorf("already-tracked merchant should not re-flag, got %d", len(got))
	}
}

func TestT20LearnedAliasUnifies(t *testing.T) {
	in := baseInput()
	in.Aliases = []domain.PayeeAlias{{ID: "al1", RawPayee: "STREAMLY INC", Display: "Streamly"}}
	in.Transactions = []domain.Transaction{
		mtxn("1", "Streamly", day(2026, 5, 16), -1499),
		mtxn("2", "STREAMLY INC", day(2026, 6, 15), -1499),
	}
	got := t20NewSubscription(in)
	if len(got) != 1 {
		t.Fatalf("learned alias should unify the two charges, got %d", len(got))
	}
}

func TestNewSubscriptionsLargeHouseholdLowAllocs(t *testing.T) {
	in := baseInput()
	txns := make([]domain.Transaction, 0, 3004)
	for i := range 3000 {
		txns = append(txns, mtxn(fmt.Sprintf("tx-%04d", i), fmt.Sprintf("Shop %d", i%40), in.Now.AddDate(0, 0, -(i+1)), int64(-1500-(i*17)%4000)))
	}
	// Out-of-order new subscription in mixed currency plus an established merchant.
	txns = append(txns,
		domain.Transaction{ID: "sub-2", AccountID: "a", Date: day(2026, 6, 12), Amount: money.New(-1500, "USD"), Payee: "CloudBox"},
		domain.Transaction{ID: "sub-1", AccountID: "a", Date: day(2026, 5, 13), Amount: money.New(-1499, "USD"), Payee: "CloudBox"},
		mtxn("t19-1", "BrandNewCafe", day(2026, 6, 10), -825),
		mtxn("t19-2", "BrandNewCafe", day(2026, 6, 14), -900),
	)
	in.Transactions = txns
	subs := NewSubscriptions(in)
	if len(subs) != 1 || subs[0].Key != "cloudbox" || subs[0].LastTxnID != "sub-2" || !subs[0].First.Equal(day(2026, 5, 13)) {
		t.Fatalf("unexpected NewSubscriptions: %+v", subs)
	}
	t19 := t19NewMerchant(in)
	if len(t19) != 1 || t19[0].Key != "SMART-T19:brandnewcafe" || t19[0].Amount.Amount != 825 {
		t.Fatalf("unexpected t19NewMerchant: %+v", t19)
	}
	allocs := testing.AllocsPerRun(5, func() {
		_ = NewSubscriptions(in)
	})
	if allocs > 250 {
		t.Fatalf("NewSubscriptions allocated %.0f objects on 3,000 txns, want <= 250", allocs)
	}
}

type refCharge struct {
	id    string
	date  time.Time
	paid  money.Money
	shown money.Money
}

func refResolvedCharges(in Input) (map[string][]refCharge, map[string]string) {
	r := in.payeeResolver()
	by, lbl := map[string][]refCharge{}, map[string]string{}
	for _, tx := range in.Transactions {
		if tx.IsTransfer() || !tx.Amount.IsNegative() {
			continue
		}
		disp := strings.TrimSpace(r.Resolve(txnLabel(tx)))
		if disp == "" {
			continue
		}
		key := strings.ToLower(disp)
		ch := refCharge{id: tx.ID, date: tx.Date, paid: mny(abs64(tx.Amount.Amount), tx.Amount.Currency)}
		ch.shown = ch.paid
		if base, ok := in.inBase(ch.paid.Amount, ch.paid.Currency); ok {
			ch.shown = in.baseMoney(base)
		}
		by[key] = append(by[key], ch)
		lbl[key] = disp
	}
	for k := range by {
		sort.SliceStable(by[k], func(i, j int) bool { return by[k][i].date.Before(by[k][j].date) })
	}
	return by, lbl
}

func TestNewMerchantAndSubscriptionsFixedSeedParity(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261227, 42))
	payees := []string{"", " ", "Streamly", "STREAMLY", "AMZN Mktp US*111", "Blue Bottle", "Cafe", "Gym"}
	for h := range 100 {
		in := baseInput()
		in.Aliases = []domain.PayeeAlias{{ID: "a1", RawPayee: "STREAMLY", Display: "Streamly"}}
		if rng.IntN(2) == 0 {
			in.Recurring = []domain.Recurring{{ID: "r1", Label: "Gym", Amount: usd(-4000), Cadence: domain.CadenceMonthly}}
		}
		for i := range rng.IntN(30) {
			p := payees[rng.IntN(len(payees))]
			amt := -int64(500 + rng.IntN(10)*500)
			if rng.IntN(5) == 0 {
				amt = -amt
			}
			tx := mtxn(fmt.Sprintf("h%d-%d", h, i), p, in.Now.AddDate(0, 0, -rng.IntN(90)), amt)
			if rng.IntN(8) == 0 {
				tx.TransferAccountID = "b"
			}
			in.Transactions = append(in.Transactions, tx)
		}
		charges, labels := refResolvedCharges(in)
		tracked := trackedRecurringLabels(in.Recurring)
		subCut := in.Now.AddDate(0, 0, -newSubRecentDays)
		var wantSubs []NewSubscription
		for k, cs := range charges {
			if len(cs) == 2 && !tracked[k] && !cs[1].date.Before(subCut) && !cs[1].date.After(in.Now) {
				gap := int(cs[1].date.Sub(cs[0].date).Hours() / 24)
				if gap >= newSubMinGap && gap <= newSubMaxGap && cs[0].shown.Currency == cs[1].shown.Currency && similarAmount(cs[0].shown.Amount, cs[1].shown.Amount) {
					wantSubs = append(wantSubs, NewSubscription{Key: k, Name: labels[k], First: cs[0].date, Second: cs[1].date, Paid: cs[1].paid, Shown: cs[1].shown, LastTxnID: cs[1].id})
				}
			}
		}
		sort.Slice(wantSubs, func(i, j int) bool { return wantSubs[i].Key < wantSubs[j].Key })
		if gotSubs := NewSubscriptions(in); !reflect.DeepEqual(gotSubs, wantSubs) {
			t.Fatalf("seed %d NewSubscriptions mismatch:\n got=%+v\nwant=%+v", h, gotSubs, wantSubs)
		}
		t19Cut := in.Now.AddDate(0, 0, -newMerchantRecentDays)
		var wantKeys []string
		for k, cs := range charges {
			if !cs[0].date.Before(t19Cut) && !cs[0].date.After(in.Now) {
				wantKeys = append(wantKeys, "SMART-T19:"+k)
			}
		}
		sort.Strings(wantKeys)
		var gotT19 []smart.Insight = t19NewMerchant(in)
		gotKeys := make([]string, len(gotT19))
		for i, ins := range gotT19 {
			gotKeys[i] = ins.Key
		}
		sort.Strings(gotKeys)
		if !slices.Equal(gotKeys, wantKeys) {
			t.Fatalf("seed %d t19NewMerchant keys mismatch: got=%v want=%v", h, gotKeys, wantKeys)
		}
	}
}
