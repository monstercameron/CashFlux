// SPDX-License-Identifier: MIT

package investments_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// yearHome has a checking account and the categories of income and costs. A euro is two dollars.
func yearHome(t *testing.T) (*kerneltest.Fixture, investments.API) {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.June, 20, 22, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60)))
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-invest-inc", Name: "Investment Income", Kind: domain.KindIncome, InvestmentReturn: true},
		domain.Category{ID: "cat-fee", Name: "Advisory Fee", Kind: domain.KindExpense},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
	return f, investments.New(f.Kernel)
}

func yearAccount(id, code string, opening int64) domain.Account {
	return domain.Account{ID: id, Name: id, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: code,
		OpeningBalance: money.New(opening, code), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
}

// TestTheYearAndTheMixMatchTheProvedModel compares what accounts without holdings earned in a year, the
// comparison with an index and the parts of the mix with formal/lean/CashFlux/InvestmentYear.lean.
func TestTheYearAndTheMixMatchTheProvedModel(t *testing.T) {
	kinds := map[string]int{}
	for i, line := range leanvectors.Lines(t, "investment-year.tsv") {
		cells := strings.Split(line, "\t")
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) {
			switch {
			case cells[0] == "0" && len(cells) == 11:
				if checkYear(t, cells[1:]) {
					kinds["compared"]++
				}
			case cells[0] == "1" && len(cells) == 5:
				checkMix(t, cells[1:])
				kinds["mix"]++
			default:
				t.Fatalf("a line of kind %s with %d columns", cells[0], len(cells))
			}
		})
	}
	if kinds["compared"] < 20 || kinds["mix"] < 50 {
		t.Errorf("too few lines: %v", kinds)
	}
}

func checkYear(t *testing.T, cells []string) (compared bool) {
	f, api := yearHome(t)
	day := func(offset string) time.Time { return f.Today().AddDate(0, 0, int(invInt64(t, offset))) }
	accounts := strings.Split(cells[0], "|")
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(0, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
	for i, text := range accounts {
		parts := strings.Split(text, ":")
		id, code := fmt.Sprint("inv", i), []string{"USD", "EUR"}[invInt64(t, parts[1])-1]
		kerneltest.Seed(t, f, kernel.Accounts, yearAccount(id, code, invInt64(t, parts[0])))
		if parts[2] == "-" {
			continue
		}
		for n, entry := range strings.Split(parts[2], ";") {
			e := strings.Split(entry, "/")
			row := domain.Transaction{ID: fmt.Sprintf("%s-%d", id, n), AccountID: id, Date: day(e[0]), Amount: money.New(invInt64(t, e[1]), code), Desc: "Row"}
			switch e[2] {
			case "0": // money that leaves without a category counts as a cost
				row.CategoryID = "home"
			case "1":
				row.CategoryID, row.HoldingID = "cat-invest-inc", "sold"
			case "2":
				row.CategoryID, row.Desc = "cat-fee", "Management fee"
			case "3":
				row.Desc, row.Source = "Balance adjustment", domain.TxnSourceManual
			case "4":
				row.TransferAccountID = fmt.Sprint("inv", 1-i)
			case "5":
				other := row
				row.TransferAccountID, other.ID, other.AccountID, other.TransferAccountID = "chk", row.ID+"-other", "chk", id
				other.Amount.Amount, other.Amount.Currency = -row.Amount.Amount*(invInt64(t, parts[1])), "USD"
				kerneltest.Seed(t, f, kernel.Transactions, other)
			}
			kerneltest.Seed(t, f, kernel.Transactions, row)
		}
	}
	if cells[1] != "-" {
		var table []string
		for _, point := range strings.Split(cells[1], ",") {
			at, value, _ := strings.Cut(point, ":")
			table = append(table, day(at).Format("2006-01-02")+","+value)
		}
		if _, err := api.SetIndex(t.Context(), investments.Index{Name: "World", Table: strings.Join(table, "\n")}); err != nil {
			t.Fatalf("the index: %v", err)
		}
	}
	page, err := api.Page(t.Context(), investments.View{Months: 12, Adjustment: "Balance adjustment"})
	if err != nil {
		t.Fatal(err)
	}
	if want := day(cells[2]); !page.From.Equal(want) {
		t.Errorf("the window opens on %v, want %v", page.From, want)
	}
	if known := cells[3] == "1"; (page.Opening.LastYear != nil) != known {
		t.Fatalf("a year of returns is %v, want one %t", page.Opening.LastYear, known)
	} else if !known {
		return false
	}
	if want := invInt64(t, cells[4]); page.Opening.LastYear.Amount != want || page.Result.Earned.Amount != want {
		t.Errorf("it earned %v, and the result says %v, want %d", page.Opening.LastYear, page.Result.Earned, want)
	}
	if want := invInt64(t, cells[5]); int64(page.Opening.Months) != want {
		t.Errorf("over %d months, want %d", page.Opening.Months, want)
	}
	if known := cells[6] == "1"; (page.Index != nil) != known {
		t.Fatalf("the comparison is %+v, want one %t", page.Index, known)
	} else if !known {
		return false
	}
	if got := page.Index; !got.Until.Equal(day(cells[7])) || got.Worth.Amount != invInt64(t, cells[8]) || got.Gap.Amount != invInt64(t, cells[9]) {
		t.Errorf("until %v the index gives %v, %v more; want %s, %s and %s", got.Until, got.Worth, got.Gap, cells[7], cells[8], cells[9])
	}
	return true
}

func checkMix(t *testing.T, cells []string) {
	f, api := yearHome(t)
	words := [][]string{{"", "", ""}, {"Technology", " technology ", "TECHNOLOGY"}, {"Health care", "health care", "HEALTH CARE "}, {"Energy", "energy", " ENERGY"}}
	classes := investments.Classes()
	balance := invInt64(t, cells[1])
	byClass := cells[2] != "-"
	for i, text := range strings.Split(cells[0], ",") {
		v := strings.Split(text, ":")
		word, written, worth := invInt64(t, v[0]), invInt64(t, v[1]), invInt64(t, v[2])
		h := domain.Holding{ID: fmt.Sprint("h", i), AccountID: "inv0", Ticker: fmt.Sprint("T", i), Name: fmt.Sprint("Fund ", i), Shares: 1, CurrentPriceMinorPerShare: worth, Currency: "USD"}
		if byClass {
			h.AssetClass = string(classes[word-1])
		} else {
			h.AssetClass, h.Sector = "stocks", words[word][written]
		}
		kerneltest.Seed(t, f, kernel.Holdings, h)
		balance += worth
	}
	kerneltest.Seed(t, f, kernel.Accounts, yearAccount("inv0", "USD", balance))
	kind := investments.SplitIndustry
	if byClass {
		kind = investments.SplitClass
		targets := map[investments.Class]int{}
		for _, text := range strings.Split(cells[2], ",") {
			class, percent, _ := strings.Cut(text, ":")
			targets[classes[invInt64(t, class)-1]] = int(invInt64(t, percent))
		}
		var list []investments.Target
		for _, class := range classes {
			target := investments.Target{Class: class}
			if percent, wanted := targets[class]; wanted {
				target.Percent = &percent
			}
			list = append(list, target)
		}
		if _, err := api.SetTargets(t.Context(), list); err != nil {
			t.Fatal(err)
		}
	}
	page, err := api.Page(t.Context(), investments.View{Months: 12})
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(page.Mix.By, func(s investments.Split) bool { return s.Kind == kind })
	if at < 0 {
		t.Fatalf("there is no split by %s", kind)
	}
	var got, want []string
	for _, p := range page.Mix.By[at].Parts {
		got = append(got, fmt.Sprintf("%s %q %d %d%%", p.Kind, p.ID, p.Value.Amount.Amount, p.Percent))
	}
	for _, text := range strings.Split(cells[3], ",") {
		v := strings.Split(text, ":")
		partKind, id := investments.Named, ""
		switch word := invInt64(t, v[0]); {
		case word < 0:
			partKind = investments.Uninvested
		case byClass:
			id = string(classes[word-1])
		case word == 0:
			partKind = investments.Unnamed
		default:
			id = strings.TrimSpace(words[word][invInt64(t, v[1])])
		}
		want = append(want, fmt.Sprintf("%s %q %s %s%%", partKind, id, v[2], v[3]))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the parts are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
