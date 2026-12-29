// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"fmt"
	"iter"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// change is what happens in the other window.
type change struct {
	name string
	plan func(*kernel.Tx) error
}

func eachOf[T any](tx *kernel.Tx, all kernel.Collection[T], change func(*T) bool) error {
	records, err := kernel.List(tx, all)
	for _, record := range records {
		if err == nil && change(&record) {
			err = kernel.Put(tx, all, record)
		}
	}
	return err
}

func more(m money.Money, minor int64) money.Money {
	if m.Amount < 0 {
		minor = -minor
	}
	return money.New(m.Amount+minor, m.Currency)
}

func together(steps ...func() error) error {
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// amountsChange makes every payment, bill, budget, goal and price another one.
func amountsChange(tx *kernel.Tx) error {
	return together(
		func() error {
			return eachOf(tx, kernel.Transactions, func(t *domain.Transaction) bool {
				if t.TransferAccountID != "" {
					return false
				}
				t.Amount = more(t.Amount, 111)
				if n := len(t.Splits); n > 0 {
					t.Splits = slices.Clone(t.Splits)
					t.Splits[0].Amount = more(t.Splits[0].Amount, 111)
				}
				return true
			})
		},
		func() error {
			return eachOf(tx, kernel.Recurring, func(r *domain.Recurring) bool { r.Amount = more(r.Amount, 222); return true })
		},
		func() error {
			return eachOf(tx, kernel.Budgets, func(b *domain.Budget) bool { b.Limit = more(b.Limit, 100); return true })
		},
		func() error {
			return eachOf(tx, kernel.Goals, func(g *domain.Goal) bool {
				g.TargetAmount = more(g.TargetAmount, 3300)
				if len(g.Allocations) > 0 {
					g.Allocations = slices.Clone(g.Allocations)
					g.Allocations[0].Amount = more(g.Allocations[0].Amount, -700)
				} else {
					g.CurrentAmount = more(g.CurrentAmount, 700)
				}
				return true
			})
		},
		func() error {
			return eachOf(tx, kernel.Holdings, func(v *domain.Holding) bool { v.CurrentPriceMinorPerShare += 77; return true })
		},
		func() error {
			return eachOf(tx, kernel.SharedExpenses, func(e *domain.SharedExpense) bool {
				e.Shares = slices.Clone(e.Shares)
				e.Shares[1].Amount = more(e.Shares[1].Amount, 200)
				return true
			})
		},
		func() error {
			return eachOf(tx, kernel.Accounts, func(a *domain.Account) bool {
				a.OpeningBalance = more(a.OpeningBalance, 5500)
				return a.Currency == "USD"
			})
		},
		func() error {
			return eachOf(tx, kernel.Plans, func(p *domain.Plan) bool { p.StartBalance += 1000; return true })
		},
		func() error {
			return eachOf(tx, kernel.Events, func(e *domain.Event) bool { e.Planned = ptr(more(*e.Planned, 900)); return true })
		})
}

// namesChange gives everything that has a name another one.
func namesChange(tx *kernel.Tx) error {
	const other = " Two"
	return together(
		func() error {
			return eachOf(tx, kernel.Accounts, func(v *domain.Account) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Categories, func(v *domain.Category) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Members, func(v *domain.Member) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Budgets, func(v *domain.Budget) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Goals, func(v *domain.Goal) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Recurring, func(v *domain.Recurring) bool { v.Label += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Holdings, func(v *domain.Holding) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Events, func(v *domain.Event) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Tasks, func(v *domain.Task) bool { v.Title += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Plans, func(v *domain.Plan) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Institutions, func(v *domain.Institution) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.AccountGroups, func(v *domain.AccountGroup) bool { v.Name += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Molecules, func(v *domain.Molecule) bool { v.Title += other; return true }) // its name never changes
		},
		func() error {
			return eachOf(tx, kernel.SharedExpenses, func(v *domain.SharedExpense) bool { v.Desc += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.PayeeAliases, func(v *domain.PayeeAlias) bool { v.Display += other; return true })
		},
		func() error {
			return eachOf(tx, kernel.Transactions, func(t *domain.Transaction) bool {
				if t.TransferAccountID != "" {
					return false
				}
				t.Payee += other
				t.Desc = t.Payee
				return true
			})
		})
}

// moreAndLess adds a record of many kinds and takes others away.
func moreAndLess(tx *kernel.Tx) error {
	day := dayOf(2026, 3, 18)
	gone := func(ids ...string) func() error {
		return func() error {
			for _, id := range ids {
				if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return together(gone("dine1-2603", "groc2-2603", "ben-debit", "eu-2603"),
		func() error {
			return kernel.Put(tx, kernel.Accounts, domain.Account{ID: "late", Name: "Late Account", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(77700), BalanceAsOf: day})
		},
		func() error {
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "late", Name: "Late Category", Kind: domain.KindExpense})
		},
		func() error {
			return kernel.Put(tx, kernel.Members, domain.Member{ID: "cem", Name: "Cem", Role: domain.RoleAdmin})
		},
		func() error {
			for i, account := range []string{"chk", "joint", "visa"} {
				t := domain.Transaction{ID: fmt.Sprintf("late%d", i), AccountID: account, CategoryID: "groc", Payee: "Late Market", Desc: "Late Market", Date: day.AddDate(0, 0, -i), Amount: usd(-3000 - int64(i)*1717), Source: domain.TxnSourceManual}
				if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
					return err
				}
			}
			return nil
		},
		func() error {
			return kernel.Put(tx, kernel.Goals, domain.Goal{ID: "late", Name: "Late Goal", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, TargetAmount: usd(50000), CurrentAmount: usd(0), CreatedAt: day, FundingOrder: 9})
		},
		func() error {
			return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "late", Label: "Late Bill", Amount: usd(-4100), Cadence: domain.CadenceMonthly, NextDue: day.AddDate(0, 0, 4), AccountID: "joint", CategoryID: "util", CreatedAt: day})
		},
		func() error {
			return kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "late", Name: "Late Budget", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "med", CategoryIDs: []string{"med"}, Period: domain.PeriodMonthly, Limit: usd(9000), EffectiveFrom: dayOf(2026, 3, 1)})
		})
}

// ratesChange gives the francs a rate and the euros another one.
func ratesChange(tx *kernel.Tx) error {
	s, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	s.FXRates = map[string]money.Rate{"EUR": livedRate("1.21"), "JPY": livedRate("0.00671"), "CHF": livedRate("1.13")}
	return kernel.PutSettings(tx, s)
}

var changesElsewhere = []change{{"amounts", amountsChange}, {"names", namesChange}, {"more and less", moreAndLess}, {"rates", ratesChange}}

// goneFrom deletes everything that the layers are about.
func goneFrom(all []layer) change {
	return change{"everything open was deleted", func(tx *kernel.Tx) error {
		for _, id := range idsIn(all) {
			if err := takeAway(tx, id); err != nil {
				return err
			}
		}
		return nil
	}}
}

// idsIn are the ids in the addresses of layers.
func idsIn(all []layer) []string {
	var out []string
	for _, one := range all {
		_, query, _ := strings.Cut(one.address, "?")
		words, _ := url.ParseQuery(query)
		for key, values := range words {
			id := values[0][strings.LastIndex(values[0], ":")+1:] // "goal:g-trip" is a place in Allocate
			if key != "view" && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

func takeAway(tx *kernel.Tx, id string) error {
	return together(
		func() error { _, err := kernel.Delete(tx, kernel.Transactions, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Budgets, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Goals, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Recurring, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Holdings, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.RealizedSales, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.SharedExpenses, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Settlements, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Events, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Tasks, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Rules, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.PayeeAliases, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Institutions, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.AccountGroups, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Plans, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Molecules, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Documents, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Artifacts, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Conversations, id); return err },
		func() error { _, err := kernel.Delete(tx, kernel.Workflows, id); return err })
}

// onlyLooks takes the right to change something away from the person who has the page open.
func onlyLooks(tx *kernel.Tx) error {
	return eachOf(tx, kernel.Members, func(m *domain.Member) bool { m.Role = domain.RoleViewer; return m.IsDefault })
}

// elsewhere makes a change in another window.
func (c *lived) elsewhere(tb testing.TB, what change) {
	tb.Helper()
	if _, err := c.host.Kernel.Do(context.Background(), kernel.Command{Name: "test.elsewhere", Needs: kernel.EditRecords, Plan: what.plan}); err != nil {
		tb.Fatalf("%s: %v", what.name, err)
	}
}

func (l layer) open(tb testing.TB, c *lived) *livedScreen {
	s := c.open(tb, l.address, "en")
	for _, step := range l.steps {
		step(s)
	}
	return s
}

func (l layer) String() string {
	if len(l.steps) == 0 {
		return l.address
	}
	return fmt.Sprintf("%s after %d steps", l.address, len(l.steps))
}

// holding is what stands in every control of the page by the end of its id: text, choices and ticks.
func (s *livedScreen) holding() iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for _, el := range s.QueryAll("input, select, textarea") {
			id, _ := el.Attr("id")
			name := strings.TrimLeft(id[strings.LastIndex(id, "-")+1:], "0123456789") // a number is only a count
			text := el.Value()
			if kind, _ := el.Attr("type"); kind == "checkbox" || kind == "radio" {
				text = fmt.Sprint(kind, el.Checked())
			}
			if !yield(name, text) {
				return
			}
		}
	}
}

func (s *livedScreen) holds() string {
	var out strings.Builder
	for name, text := range s.holding() {
		fmt.Fprintf(&out, "%s: %q\n", name, text)
	}
	return out.String()
}

// window is a layer that is open, in the household it belongs to.
type window struct {
	layer
	books  *lived
	screen *livedScreen
}

// followed is the household that the layers are about, with an import that waits for its review.
func followed(tb testing.TB, with func(*store.Dataset)) *lived {
	tb.Helper()
	ds := followedBooks()
	if with != nil {
		with(&ds)
	}
	c := newLivedWith(tb, ds, dayOf(2026, 3, 18).Add(12*time.Hour), noAnswer{})
	file := documents.File{Name: "april.csv", MIME: "text/csv", AccountID: "chk", Data: []byte("Date,Description,Amount\n2026-03-12,Noodle House,-31.17\n2026-03-14,Corner Shop,-9.80\n")}
	if _, err := c.host.Documents.Read(tb.Context(), "imp", file); err != nil {
		tb.Fatal(err)
	}
	return c
}

// windows opens layers, all in one household but for those that need their own. Each has to show something: two
// drawers that both say that nothing is there are always alike.
func windows(tb testing.TB, all []layer) (open []*window, households []*lived) {
	tb.Helper()
	common := followed(tb, nil)
	households = []*lived{common}
	for _, one := range all {
		c := common
		if one.alone || one.with != nil {
			c = followed(tb, one.with)
			households = append(households, c)
		}
		w := &window{one, c, one.open(tb, c)}
		if over := len(w.screen.QueryAll(`[role="dialog"]`)) > 0; over == one.page || strings.Contains(w.screen.said(), "This no longer exists") {
			tb.Errorf("%s does not open what the test is about:\n%s", one, oneLine(drawerOf(w.screen.said())))
		}
		open = append(open, w)
	}
	return open, households
}

// Whatever is open shows what the books say now: after a change in another window it says what one says that is
// opened then.
func TestEveryDrawerSaysWhatTheBooksSayNow(t *testing.T) {
	for part, all := range layers {
		for name, changes := range map[string][]change{
			"changed": changesElsewhere, "deleted": {goneFrom(all)}, "only looks": {{"the person's role", onlyLooks}},
		} {
			t.Run(part+"/"+name, func(t *testing.T) {
				open, households := windows(t, all)
				for _, what := range changes {
					for _, c := range households {
						c.elsewhere(t, what)
					}
					for _, one := range open {
						one.screen.settle()
						var want string
						briefly(t, func(tb testing.TB) {
							fresh := one.open(tb, one.books)
							want = fresh.said() + fresh.holds()
						})
						if was := one.screen.said() + one.screen.holds(); was != want && !(one.steady && sameSet(was, want)) {
							t.Errorf("%s, open while %s changed:\n%s", one, what.name, differs(was, want))
							one.screen = one.open(t, one.books)
						}
					}
				}
			})
		}
	}
}

// sameSet reports that two screens say the same lines, each as often, in whatever order.
func sameSet(a, b string) bool {
	return slices.Equal(slices.Sorted(strings.SplitSeq(a, "\n")), slices.Sorted(strings.SplitSeq(b, "\n")))
}

// typed is what a person enters in the test.
const typed = "Typed by hand"

// afterTyping is longer than any form waits before it goes by what somebody typed.
const afterTyping = 700 * time.Millisecond

// write puts it into the first field for words of what lies over the page that keeps it, leaves the field and
// returns the end of its id.
func (s *livedScreen) write() string {
	for i := range s.QueryAll(typing) {
		el := s.QueryAll(typing)[i]
		kind, _ := el.Attr("type")
		mode, _ := el.Attr("inputmode")
		_, closed := el.Attr("readonly")
		_, off := el.Attr("disabled")
		if kind != "" && kind != "text" || mode != "" || closed || off {
			continue
		}
		s.user.Clear(el)
		s.user.Type(el, typed)
		s.user.Tab()
		s.settle()
		for name, text := range s.holding() {
			if text == typed {
				return name
			}
		}
	}
	return ""
}

const typing = `[role="dialog"] input, [role="dialog"] textarea`

// besides is what a page says without the note about what changed in the books meanwhile.
func besides(said string) string {
	before, note, found := strings.Cut(said, "\ni\nThis changed while the form was open")
	if !found {
		return said
	}
	lines := strings.SplitN(note, "\n", 4) // the text of the note, the name of the field and what it has now
	return before + "\n" + lines[len(lines)-1]
}

// What somebody typed stays, and all around it is as in a form that is opened now and gets the same words.
func TestWhatIsTypedStaysWhileTheRestFollows(t *testing.T) {
	for part, all := range layers {
		t.Run(part, func(t *testing.T) {
			open, households := windows(t, all)
			fields := make([]string, len(open))
			for i, one := range open {
				fields[i] = one.screen.write()
			}
			time.Sleep(afterTyping)
			for _, what := range changesElsewhere {
				for _, c := range households {
					c.elsewhere(t, what)
				}
				for _, one := range open {
					one.screen.settle()
				}
			}
			fresh := make([]*livedScreen, len(open))
			for i, one := range open {
				if fields[i] != "" {
					fresh[i] = one.open(t, one.books)
					fresh[i].write()
				}
			}
			time.Sleep(afterTyping)
			for i, one := range open {
				if fields[i] == "" {
					continue
				}
				one.screen.settle()
				fresh[i].settle()
				was, want := besides(one.screen.said())+"\n"+one.screen.holds(), fresh[i].said()+"\n"+fresh[i].holds()
				if !strings.Contains(was, typed) || was != want {
					t.Errorf("%s with something typed into %s, open while the books changed:\n%s", one, fields[i], differs(was, want))
				}
			}
		})
	}
}
