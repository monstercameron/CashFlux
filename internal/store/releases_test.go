// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// The files of testdata/releases were written by released versions of the app: each time a program built
// from the tag saved the same small household with that version's own code. Never write them again with
// the code of today. A new form of the data gets a file of its own (#440).
var releases = []string{"v1.2.0.json", "v1.19.10.json", "v1.19.10.sqlite.gz"}

// household is what a person has in the app after opening any of them.
const household = `member alex Alex
member sam Sam
account card Card alex liability credit_card -300.00 USD limit 2000.00 due 12 negative_owed
account checking Everyday sam asset checking 1000.00 USD limit 0.00 due 0
account euros Trip money group asset savings 250.00 EUR limit 0.00 due 0
category cafe Cafés expense in food
category food Food expense in
category pay Salary income in
transaction coffee checking 2026-03-05 Café Zoë/Coffee cafe -4.50 USD reviewed "with Alex" []
transaction in card 2026-03-12 /Card payment  100.00 USD from checking "" []
transaction out checking 2026-03-12 /Card payment  -100.00 USD from card "" []
transaction salary checking 2026-03-01 Employer/Salary pay 2500.00 USD cleared "" []
transaction shop card 2026-03-04 Market/Groceries  -84.20 USD food -60.00 cafe -24.20 "" [weekly]
budget food Food food monthly 400.00 USD rollover true
goal trip Trip 300.00 of 1200.00 USD by 2026-09-01
task call Call the bank 2026-03-20
recurring rent Rent -900.00 USD monthly 2026-04-01 checking
rule large "" food [] amount > 5000 flow equals outflow
rule market "market" food [weekly]
settings USD EUR 1.08 old after map[checking:60]
`

func openRelease(t *testing.T, name string) Dataset {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "releases", name))
	if err != nil {
		t.Fatal(err)
	}
	read := Import
	if strings.HasSuffix(name, ".gz") {
		packed, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if raw, err = io.ReadAll(packed); err != nil {
			t.Fatal(err)
		}
		read = ImportSQLiteFile
	}
	ds, err := read(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func TestFilesOfReleasedVersionsOpen(t *testing.T) {
	for _, name := range releases {
		t.Run(name, func(t *testing.T) {
			db, err := NewMemory()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := db.Load(openRelease(t, name)); err != nil {
				t.Fatal(err)
			}
			saved, err := db.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if got := tell(saved); got != household {
				t.Errorf("got\n%s\nwant\n%s", got, household)
			}
			// Both sides of a payment to the card belong together.
			group := ""
			for _, txn := range saved.Transactions {
				if txn.TransferAccountID == "" {
					continue
				}
				if txn.TransferGroupID == "" || group != "" && txn.TransferGroupID != group {
					t.Errorf("%s is in the group %q, the other side in %q", txn.ID, txn.TransferGroupID, group)
				}
				group = txn.TransferGroupID
			}

			// Saved in the form of today and opened again, it is the same.
			raw, err := Export(saved)
			if err != nil {
				t.Fatal(err)
			}
			again, err := Import(raw)
			if err != nil {
				t.Fatal(err)
			}
			if got := tell(again); got != household || !reflect.DeepEqual(again.Transactions, saved.Transactions) {
				t.Errorf("saved and opened again:\n%s", got)
			}
		})
	}
}

// tell writes down what a person entered.
func tell(ds Dataset) string {
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	cents := func(n int64) string {
		sign := ""
		if n < 0 {
			sign, n = "-", -n
		}
		return fmt.Sprintf("%s%d.%02d", sign, n/100, n%100)
	}
	for _, m := range ds.Members {
		line("member %s %s", m.ID, m.Name)
	}
	for _, a := range ds.Accounts {
		text := fmt.Sprintf("account %s %s %s %s %s %s %s limit %s due %d %s", a.ID, a.Name, a.OwnerID, a.Class, a.Type,
			cents(a.OpeningBalance.Amount), a.Currency, cents(a.CreditLimit.Amount), a.DueDayOfMonth, a.LiabilitySign)
		line("%s", strings.TrimSpace(text))
	}
	for _, c := range ds.Categories {
		line("%s", strings.TrimSpace(fmt.Sprintf("category %s %s %s in %s", c.ID, c.Name, c.Kind, c.ParentID)))
	}
	for _, txn := range ds.Transactions {
		line("transaction %s %s %s %s/%s %s %s %s%s %q %v", txn.ID, txn.AccountID, txn.Date.Format("2006-01-02"), txn.Payee, txn.Desc,
			txn.CategoryID, cents(txn.Amount.Amount), txn.Amount.Currency, marks(txn, cents), txn.Note, txn.Tags)
	}
	for _, b := range ds.Budgets {
		line("budget %s %s %s %s %s %s rollover %t", b.ID, b.Name, b.CategoryID, b.Period, cents(b.Limit.Amount), b.Limit.Currency, b.Rollover)
	}
	for _, g := range ds.Goals {
		line("goal %s %s %s of %s %s by %s", g.ID, g.Name, cents(g.CurrentAmount.Amount), cents(g.TargetAmount.Amount), g.TargetAmount.Currency, g.TargetDate.Format("2006-01-02"))
	}
	for _, task := range ds.Tasks {
		line("task %s %s %s", task.ID, task.Title, task.Due.Format("2006-01-02"))
	}
	for _, r := range ds.Recurring {
		line("recurring %s %s %s %s %s %s %s", r.ID, r.Label, cents(r.Amount.Amount), r.Amount.Currency, r.Cadence, r.NextDue.Format("2006-01-02"), r.AccountID)
	}
	for _, r := range ds.Rules {
		text := fmt.Sprintf("rule %s %q %s %v", r.ID, r.Match, r.SetCategoryID, r.SetTags)
		for _, c := range r.Conditions {
			text += fmt.Sprintf(" %s %s %s", c.Field, c.Op, c.Value)
		}
		line("%s", text)
	}
	line("settings %s EUR %v old after %v", ds.Settings.BaseCurrency, ds.Settings.FXRates["EUR"], ds.Settings.FreshnessOverrides)
	return out.String()
}

func marks(txn domain.Transaction, cents func(int64) string) string {
	var out []string
	for _, split := range txn.Splits {
		out = append(out, split.CategoryID+" "+cents(split.Amount.Amount))
	}
	if txn.TransferAccountID != "" {
		out = append(out, "from "+txn.TransferAccountID)
	}
	if txn.Cleared {
		out = append(out, "cleared")
	}
	if txn.Reviewed {
		out = append(out, "reviewed")
	}
	if len(out) == 0 {
		return ""
	}
	return " " + strings.Join(out, " ")
}
