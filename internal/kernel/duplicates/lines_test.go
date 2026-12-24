// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// lined writes the lines as "field match: value | value".
func lined(c duplicates.Comparison) []string {
	var out []string
	for _, line := range c.Lines {
		var said []string
		for _, v := range line.Values {
			switch {
			case !v.Day.IsZero():
				said = append(said, v.Day.Format("2.1."))
			case v.On != nil:
				said = append(said, fmt.Sprint(*v.On))
			case v.Count > 0:
				said = append(said, fmt.Sprint(v.Count))
			case v.Names != nil:
				said = append(said, strings.Join(v.Names, "+"))
			default:
				said = append(said, v.Text)
			}
		}
		out = append(out, fmt.Sprintf("%s %s: %s", line.Field, line.Match, strings.Join(said, " | ")))
	}
	return out
}

func TestLinesShowTheCopiesSideBySide(t *testing.T) {
	files := func(ids ...string) (out []domain.AttachmentRef) {
		for _, id := range ids {
			out = append(out, domain.AttachmentRef{ArtifactID: id})
		}
		return out
	}
	f, api := household(t,
		with(typed("typed", 10), func(t *domain.Transaction) {
			t.CategoryID, t.Tags, t.Note, t.Attachments = "food", []string{"work"}, "with Ben", files("a")
		}),
		with(filed("filed", 12), func(t *domain.Transaction) {
			t.Desc, t.CategoryID, t.Tags, t.Attachments, t.ExcludeFromReports = "Card 1234", "food", []string{"Work"}, files("b"), true
		}))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(-500_00)})
	c := compare(t, api, "typed")
	want := []string{
		"day differs: 10.3. | 12.3.", "description same: Shop | Shop, Card 1234", "category same: Food | Food", "reports differs: true | false",
		"note some: with Ben | ", "tags same: work | Work", "receipts differs: 1 | 1",
	}
	if got := lined(c); !slices.Equal(got, want) {
		t.Errorf("got\n %s\nwant\n %s", strings.Join(got, "\n "), strings.Join(want, "\n "))
	}
	// They are about all copies, whichever are ticked.
	if got := lined(compare(t, api, "typed", "typed")); !slices.Equal(got, want) {
		t.Errorf("with one tick: %v", got)
	}
	if got := shared(c); got != "tag:work:typed:filed" {
		t.Errorf("both have %s", got)
	}
}

// shared writes what every ticked entry has as "kind:text:entries".
func shared(c duplicates.Comparison) string {
	var out []string
	for _, k := range c.Shared {
		out = append(out, strings.Join(append([]string{string(k.Kind), k.Value.Text}, k.TransactionIDs...), ":"))
	}
	return strings.Join(out, " ")
}

func TestLinesOfWhatWasPaid(t *testing.T) {
	pays := func(t *domain.Transaction) { t.BillAccountID = "loan" }
	f, api := household(t, with(typed("typed", 10), pays), with(filed("filed", 10), pays))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(-500_00)})
	c := compare(t, api, "typed")
	if got := lined(c)[2]; got != "bill same: Car loan | Car loan" || shared(c) != "debt:Car loan:typed:filed" {
		t.Errorf("got %s, both have %s", got, shared(c))
	}
	// One of them also says which due date it paid.
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "car", Label: "Car", Amount: usd(-12_00), Cadence: domain.CadenceMonthly, NextDue: day(11)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("car", day(11), "filed", day(12)))
	c = compare(t, api, "typed")
	if got := lined(c)[2]; got != "bill some: Car loan | Car+Car loan" || kinds(c) != "billPaid:filed" {
		t.Errorf("got %s, carries %s", got, kinds(c))
	}
}

func TestAMatchThatStaysIsNamed(t *testing.T) {
	matched := func(statement int64) domain.Account {
		return domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_00),
			Reconciliations: []domain.Reconciliation{{At: day(14), StatementDate: day(11), StatementBalance: usd(statement)}}}
	}
	at := func(c duplicates.Comparison, list []duplicates.Carried) (time.Time, []string) {
		for _, k := range list {
			if k.Kind == duplicates.CarriedStatement {
				return k.Value.Day, k.TransactionIDs
			}
		}
		return time.Time{}, nil
	}
	// Only the line of the bank was in the statement. The one that was typed in takes its place.
	f, api := household(t, typed("typed", 10), with(filed("filed", 10), cleared))
	kerneltest.Seed(t, f, kernel.Accounts, matched(88_00))
	c := compare(t, api, "typed")
	if d, ids := at(c, c.Carried); !d.Equal(day(11)) || !slices.Equal(ids, []string{"filed"}) || !c.Effects[0].Reopens.IsZero() {
		t.Errorf("got %v from %v, effects %+v", d, ids, c.Effects)
	}
	// Both were in it, so the match is opened, and is not said to stay.
	f, api = household(t, with(typed("typed", 10), cleared), with(filed("filed", 10), cleared))
	kerneltest.Seed(t, f, kernel.Accounts, matched(76_00))
	c = compare(t, api, "typed")
	if d, _ := at(c, slices.Concat(c.Carried, c.Shared)); !d.IsZero() || !c.Effects[0].Reopens.Equal(day(11)) {
		t.Errorf("a match that is opened is said to stay on %v", d)
	}
}
