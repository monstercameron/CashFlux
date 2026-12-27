// SPDX-License-Identifier: MIT

package moneyback_test

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
)

var kinds = moneyback.KindsOf([]domain.Category{
	{ID: "shop", Kind: domain.KindExpense}, {ID: "food", Kind: domain.KindExpense},
	{ID: "salary", Kind: domain.KindIncome}, {ID: "bonus", Kind: domain.KindIncome},
})

func payment(back bool, category string, lines ...string) domain.Transaction {
	t := domain.Transaction{ID: "p", MoneyBack: back, CategoryID: category, Amount: money.New(100, "USD")}
	for _, id := range lines {
		t.Splits = append(t.Splits, domain.CategorySplit{CategoryID: id, Amount: money.New(int64(100/len(lines)), "USD")})
	}
	return t
}

func TestMend(t *testing.T) {
	for name, c := range map[string]struct {
		in        domain.Transaction
		was       moneyback.Aside
		want      domain.Transaction
		wantAside moneyback.Aside
	}{
		"income is taken off":              {payment(true, "salary"), moneyback.Aside{}, payment(true, ""), moneyback.Aside{Category: "salary"}},
		"spending stays":                   {payment(true, "shop"), moneyback.Aside{}, payment(true, "shop"), moneyback.Aside{}},
		"income without the mark stays":    {payment(false, "salary"), moneyback.Aside{}, payment(false, "salary"), moneyback.Aside{}},
		"the latest one is remembered":     {payment(true, "bonus"), moneyback.Aside{Category: "salary"}, payment(true, ""), moneyback.Aside{Category: "bonus"}},
		"nothing new keeps what there was": {payment(true, ""), moneyback.Aside{Category: "salary"}, payment(true, ""), moneyback.Aside{Category: "salary"}},
		"a choice made since counts":       {payment(true, "food"), moneyback.Aside{Category: "salary"}, payment(true, "food"), moneyback.Aside{}},
		"spending again comes back":        {payment(true, ""), moneyback.Aside{Category: "shop"}, payment(true, "shop"), moneyback.Aside{}},
		"a category that is gone does not": {payment(true, ""), moneyback.Aside{Category: "gone"}, payment(true, ""), moneyback.Aside{Category: "gone"}},
		"parts":                            {payment(true, "", "salary", "shop"), moneyback.Aside{}, payment(true, "", "", "shop"), moneyback.Aside{Lines: []string{"salary", ""}}},
		"a part more": {payment(true, "", "", "bonus"), moneyback.Aside{Lines: []string{"salary", ""}},
			payment(true, "", "", ""), moneyback.Aside{Lines: []string{"salary", "bonus"}}},
		"parts split anew": {payment(true, "", "bonus", "shop", ""), moneyback.Aside{Lines: []string{"salary", ""}},
			payment(true, "", "", "shop", ""), moneyback.Aside{Lines: []string{"bonus", "", ""}}},
		"the whole of a split": {payment(true, "salary", "shop", "food"), moneyback.Aside{}, payment(true, "", "shop", "food"), moneyback.Aside{Category: "salary"}},
	} {
		t.Run(name, func(t *testing.T) {
			before := payment(c.in.MoneyBack, c.in.CategoryID)
			before.Splits = append(before.Splits, c.in.Splits...)
			got, aside := moneyback.Mend(c.in, c.was, kinds)
			if !reflect.DeepEqual(got, c.want) || !reflect.DeepEqual(aside, c.wantAside) {
				t.Errorf("got %+v and %+v\nwant %+v and %+v", got, aside, c.want, c.wantAside)
			}
			if !reflect.DeepEqual(c.in, before) {
				t.Errorf("the payment that was handed over changed: %+v", c.in)
			}
			if again, twice := moneyback.Mend(got, aside, kinds); !reflect.DeepEqual(again, got) || !reflect.DeepEqual(twice, aside) {
				t.Errorf("a second time gives %+v and %+v", again, twice)
			}
		})
	}
}

// Whatever a payment looks like, it has no income category afterwards, loses nothing but that, and is as it
// was once the mark goes.
func TestMendAndRestoreRandom(t *testing.T) {
	random := rand.New(rand.NewPCG(8, 27))
	ids := []string{"", "shop", "food", "salary", "bonus", "gone"}
	pick := func() string { return ids[random.IntN(len(ids))] }
	for range 5000 {
		var lines []string
		for range random.IntN(4) {
			lines = append(lines, pick())
		}
		p := payment(true, pick(), lines...)
		if len(lines) > 0 {
			p.CategoryID = "" // as every command leaves a split
		}
		got, aside := moneyback.Mend(p, moneyback.Aside{}, kinds)
		if moneyback.Wrong(got, kinds) {
			t.Fatalf("%+v is still money back under income", got)
		}
		if moneyback.Wrong(p, kinds) == moneyback.Same(p, got) {
			t.Fatalf("%+v became %+v", p, got)
		}
		read, err := moneyback.Read(aside.String())
		if err != nil || !reflect.DeepEqual(read, aside) {
			t.Fatalf("stored %+v and read %+v, %v", aside, read, err)
		}
		got.MoneyBack, p.MoneyBack = false, false
		if back := moneyback.Restore(got, read, kinds); !moneyback.Same(back, p) {
			t.Fatalf("without the mark %+v is %+v", p, back)
		}
	}
}

func TestMove(t *testing.T) {
	was := moneyback.Aside{Category: "salary", Lines: []string{"salary", "bonus"}}
	if got := was.Move("salary", "pay"); !reflect.DeepEqual(got, moneyback.Aside{Category: "pay", Lines: []string{"pay", "bonus"}}) || was.Lines[0] != "salary" {
		t.Errorf("moved: %+v, and before %+v", got, was)
	}
	if got := was.Move("salary", "").Move("bonus", ""); !got.Empty() || got.String() != "" {
		t.Errorf("taken away: %+v", got)
	}
	if _, err := moneyback.Read("{"); err == nil {
		t.Error("a broken value was read")
	}
}
