// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/store"
)

// bankLine is a line that the bank writes into its files, day days before today.
type bankLine struct {
	day     int
	text    string
	dollars int
}

func bankCSV(lines ...bankLine) string {
	out := "Date,Description,Amount\n"
	for _, l := range lines {
		out += fmt.Sprintf("%s,%s,%d.00\n", reviewDay(l.day).Format(time.DateOnly), l.text, l.dollars)
	}
	return out
}

func bankOFX(lines ...bankLine) string {
	out := "OFXHEADER:100\n\n<OFX><SIGNONMSGSRSV1></SIGNONMSGSRSV1><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>USD<BANKACCTFROM><ACCTID>9</BANKACCTFROM><BANKTRANLIST>"
	for i, l := range lines {
		out += fmt.Sprintf("<STMTTRN><TRNTYPE>OTHER<DTPOSTED>%s<TRNAMT>%d.00<FITID>n%d<NAME>%s</STMTTRN>", reviewDay(l.day).Format("20060102"), l.dollars, i, l.text)
	}
	return out + "</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>"
}

// addFile imports a file into an account. Every line is a payment of its own, but the texts in across are transfers
// with the other account.
func (d *reviewDevice) addFile(ctx context.Context, id, account, data string, across map[string]string) {
	d.t.Helper()
	_, err := d.host.Documents.Read(ctx, id, documents.File{Name: id, AccountID: account, Data: []byte(data)})
	d.must("read "+id, err)
	decided := map[string]bool{}
	for {
		r, err := d.host.Documents.Review(ctx, id)
		d.must("review "+id, err)
		if at := slices.IndexFunc(r.Lines.New, func(l documents.Line) bool { return across[l.Text] != "" && !decided[l.ID] }); at >= 0 {
			l := r.Lines.New[at]
			decided[l.ID] = true
			_, err = d.host.Documents.Decide(ctx, id, documents.Decision{Kind: documents.Transfer, AccountID: across[l.Text]}, l.ID)
			d.must("transfer", err)
			continue
		}
		if len(r.Lines.Need) == 0 {
			_, err = d.host.Documents.Add(ctx, id, r.Stamp)
			d.must("add "+id, err)
			return
		}
		l, answer := r.Lines.Need[0], documents.Decision{Kind: documents.Separate}
		if l.Doubt == documents.DoubtTransfer {
			answer = documents.Decision{Kind: documents.Transfer, TransactionID: l.Others[0].TransactionID}
		}
		d.t.Logf("%s asks %s about %s, and it is %s", id, l.Doubt, l.Text, answer.Kind)
		_, err = d.host.Documents.Decide(ctx, id, answer, l.ID)
		d.must("decide", err)
	}
}

// record is everything that is stored, without the history.
func (d *reviewDevice) record() string {
	d.t.Helper()
	ds := d.data()
	ds.AuditEntries = nil
	raw, err := store.Export(ds)
	d.must("export", err)
	return string(raw)
}

// copies returns the questions of Duplicates about payments that came with files.
func (d *reviewDevice) copies(ctx context.Context) []duplicates.Group {
	d.t.Helper()
	p, err := d.host.Duplicates.Page(ctx, duplicates.View{})
	d.must("duplicates", err)
	return append(slices.Clone(p.Likely), p.Unclear...)
}

func shown(groups []duplicates.Group) []string {
	var out []string
	for _, g := range groups {
		out = append(out, fmt.Sprintf("%s %s %d x%d", g.Why, g.Day.Format(time.DateOnly), g.Amount.Amount, len(g.Entries)))
	}
	return out
}

// join merges the entries that are suggested in a group, with the suggested answers.
func (d *reviewDevice) join(ctx context.Context, g duplicates.Group) kernel.Receipt {
	d.t.Helper()
	c, err := d.host.Duplicates.Compare(ctx, g.ID, nil)
	d.must("compare", err)
	right := map[duplicates.Field]string{}
	for _, q := range c.Questions {
		right[q.Field] = q.Chosen
	}
	receipt, err := d.host.Duplicates.Merge(ctx, duplicates.Merge{Group: c.Entries, TickedIDs: c.Ticked, Right: right})
	d.must("merge "+g.Name, err)
	return receipt
}

// joinAll joins what two files booked until nothing of it is left, and returns the entries of the history.
func (d *reviewDevice) joinAll(ctx context.Context) []string {
	d.t.Helper()
	var out []string
	for {
		groups := slices.DeleteFunc(d.copies(ctx), func(g duplicates.Group) bool { return g.Why == duplicates.WhySameFile })
		if len(groups) == 0 {
			return out
		}
		out = append(out, d.join(ctx, groups[0]).EntryID)
	}
}

// undo takes a change back from the history, as on the page Activity.
func (d *reviewDevice) undo(ctx context.Context, entryID string) {
	d.t.Helper()
	plan, err := d.host.Activity.Plan(ctx, entryID)
	d.must("plan of the undo", err)
	_, err = d.host.Activity.Undo(ctx, entryID, plan.Stamp)
	d.must("undo", err)
}

// find returns the transaction of an account with that amount that a file brought.
func (d *reviewDevice) find(account string, dollars int64) domain.Transaction {
	d.t.Helper()
	all := d.data().Transactions
	i := slices.IndexFunc(all, func(t domain.Transaction) bool { return t.AccountID == account && t.Amount.Amount == dollars*100 })
	if i < 0 {
		d.t.Fatalf("%s has no payment of %d", d.devID, dollars)
	}
	return all[i]
}

func (d *reviewDevice) link(ctx context.Context, kind transactions.LinkKind, dollars int64, record string, due time.Time) {
	d.t.Helper()
	refs, err := d.host.Transactions.Refs(ctx, []string{d.find("chk", dollars).ID})
	d.must("refs", err)
	_, err = d.host.Transactions.Link(ctx, transactions.Link{Transaction: refs[0], Kind: kind, RecordID: record, Due: due})
	d.must("link", err)
}

func (d *reviewDevice) change(ctx context.Context, dollars int64, to func(*transactions.Edit)) {
	d.t.Helper()
	f, err := d.host.Transactions.Form(ctx, d.find("chk", dollars).ID, transactions.Seed{})
	d.must("form", err)
	to(&f.Edit)
	_, err = d.host.Transactions.Edit(ctx, f.Edit)
	d.must("edit", err)
}

func (d *reviewDevice) takeBack(ctx context.Context, id string) {
	d.t.Helper()
	_, err := d.host.Documents.TakeBack(ctx, id, documents.ChangedAsk)
	d.must("take back "+id, err)
}

// meet syncs until both have the same. Nothing about files is a question.
func meet(ctx context.Context, t *testing.T, devs []*reviewDevice) {
	t.Helper()
	for range 3 {
		for _, d := range devs {
			if st := d.sync(ctx); st != settings.SyncDone {
				c, _ := d.syncer.Conflict(ctx)
				t.Fatalf("%s: %s, %+v", d.devID, st, c.Differences)
			}
		}
	}
	assertReviewSame(t, devs...)
}

var (
	statement = []bankLine{{20, "Rent Market St", -900}, {15, "Tea", -4}, {15, "Tea", -4}, {13, "Shop", -80}, {12, "Shop", -25}, {10, "Shop", 30}, {8, "To savings", -300}}
	otherWay  = []bankLine{{20, "RENT MARKET ST 42", -900}, {15, "TEA", -4}, {15, "TEA", -4}, {13, "SHOP", -80}, {12, "SHOP", -25}, {10, "SHOP", 30}, {8, "TO SAVINGS", -300}}
	ofSavings = []bankLine{{6, "FROM CHECKING", 300}}
)

// homeWithRent has a bill that one payment of the statement pays, which the app finds by itself.
func homeWithRent(t *testing.T) []byte {
	t.Helper()
	ds, err := store.Import(seedReviewHousehold(t, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	ds.Recurring = append(ds.Recurring, domain.Recurring{ID: "rent", Label: "Rent", AccountID: "chk", CategoryID: "c1", Amount: usd(-900_00), Cadence: domain.CadenceMonthly, NextDue: reviewDay(19)})
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Two devices add the same days from two files of the bank before either hears of the other. Every
// payment is there twice then. Duplicates offers each pair on both devices, joining them on one reaches
// the other with what belongs to them, and undoing it brings all of it back.
func TestTwoDevicesWithTwoFiles(t *testing.T) {
	raw, due := homeWithRent(t), reviewDay(19)
	toSavings, fromChecking := map[string]string{"To savings": "sav"}, map[string]string{"FROM CHECKING": "chk"}
	csv := func(across map[string]string) func(context.Context, *reviewDevice) {
		return func(ctx context.Context, d *reviewDevice) {
			d.addFile(ctx, "csv", "chk", bankCSV(statement...), across)
		}
	}
	ofx := func(ctx context.Context, d *reviewDevice) { d.addFile(ctx, "ofx", "chk", bankOFX(otherWay...), nil) }
	savings := func(across map[string]string) func(context.Context, *reviewDevice) {
		return func(ctx context.Context, d *reviewDevice) {
			d.addFile(ctx, "ofx", "sav", bankOFX(ofSavings...), across)
		}
	}
	links := func(ctx context.Context, d *reviewDevice) {
		d.link(ctx, transactions.LinkBill, -900, "rent", due)
		d.link(ctx, transactions.LinkRefund, -80, d.find("chk", 30).ID, time.Time{})
		d.plan(ctx, "test.order", func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "order-" + d.devID, Kind: domain.TxnLinkOrderGroup, CreatedAt: reviewDay(1),
				TxnIDs: []string{d.find("chk", -80).ID, d.find("chk", -25).ID}})
		})
	}
	type step = func(context.Context, *reviewDevice)
	const chk, sav = -900 - 4 - 4 - 80 - 25 + 30 - 300, 300
	for _, c := range []struct {
		name     string
		a, b     []step
		joins    int   // how often something is joined
		links    int   // after that; the app finds the due date of the rent by itself
		chk, sav int64 // what the files change on the accounts, after that
	}{
		{name: "nothing else", a: []step{csv(nil)}, b: []step{ofx}, joins: 7, links: 1, chk: chk},
		{name: "one device linked", a: []step{csv(nil)}, b: []step{ofx, links}, joins: 7, links: 3, chk: chk},
		{name: "both linked", a: []step{csv(nil), links}, b: []step{ofx, links}, joins: 7, links: 3, chk: chk},
		{name: "one moved and renamed", a: []step{csv(nil), func(ctx context.Context, d *reviewDevice) {
			d.change(ctx, -80, func(e *transactions.Edit) { e.Day, e.CategoryID = reviewDay(3), "c1" })
			d.change(ctx, -900, func(e *transactions.Edit) { e.Payee, e.CategoryID = "Our flat", "c1" })
		}, links}, b: []step{ofx}, joins: 7, links: 3, chk: chk},
		{name: "transfer on both", a: []step{csv(toSavings)}, b: []step{savings(fromChecking)}, joins: 1, links: 1, chk: chk, sav: sav},
		{name: "transfer on one", a: []step{csv(toSavings)}, b: []step{savings(nil)}, joins: 1, links: 1, chk: chk, sav: sav},
		{name: "transfer on the other", a: []step{csv(nil)}, b: []step{savings(fromChecking)}, joins: 1, links: 1, chk: chk, sav: sav},
		{name: "transfer in both files of one account", a: []step{csv(toSavings)}, b: []step{ofx}, joins: 7, links: 1, chk: chk, sav: sav},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			devs := reviewCluster(t, ctx, "files", raw)
			a, b := devs[0], devs[1]
			balance := func(d *reviewDevice, account string) int64 {
				var sum int64
				for _, x := range d.data().Transactions {
					if x.AccountID == account {
						sum += x.Amount.Amount
					}
				}
				return sum / 100
			}
			chk0, sav0 := balance(a, "chk"), balance(a, "sav")
			for _, s := range c.a {
				s(ctx, a)
			}
			for _, s := range c.b {
				s(ctx, b)
			}
			meet(ctx, t, devs)
			if x, y := shown(a.copies(ctx)), shown(b.copies(ctx)); !slices.Equal(x, y) {
				t.Fatalf("one device asks %v, the other %v", x, y)
			}
			before := a.record()
			joined := a.joinAll(ctx)
			if len(joined) != c.joins {
				t.Errorf("joined %d times, want %d", len(joined), c.joins)
			}
			after := a.record()
			meet(ctx, t, devs)
			for _, d := range devs {
				if got := d.record(); got != after {
					t.Errorf("%s does not have what the first device joined: %s", d.devID, apartAt(after, got))
				}
				if x, y := balance(d, "chk")-chk0, balance(d, "sav")-sav0; x != c.chk || y != c.sav {
					t.Errorf("%s: the files changed checking by %d and savings by %d, want %d and %d", d.devID, x, y, c.chk, c.sav)
				}
				if l := d.data().TxnLinks; len(l) != c.links {
					t.Errorf("%s has %d links, want %d: %+v", d.devID, len(l), c.links, l)
				}
			}
			for _, id := range slices.Backward(joined) {
				b.undo(ctx, id)
			}
			if got := b.record(); got != before {
				t.Errorf("the undo on the other device is not exact: %s", apartAt(before, got))
			}
			meet(ctx, t, devs)
			if got := a.record(); got != before {
				t.Errorf("the undo did not reach the first device: %s", apartAt(before, got))
			}
		})
	}
}

// A file that is taken back takes only its own payments along. What the other file has as well stays, also when
// the two were joined before, and the rent stays paid by the payment that is left.
func TestTakingAFileBackAfterTwoDevices(t *testing.T) {
	raw := homeWithRent(t)
	across := map[string]string{"To savings": "sav", "FROM CHECKING": "chk"}
	savings := []bankLine{{20, "RENT MARKET ST 42", -900}, {8, "TO SAVINGS", -300}}
	for _, c := range []struct {
		name        string
		account     string
		data        string
		across      map[string]string
		first, last string
		left        []int // what is there after the first one is taken back
	}{
		{"the other one first", "chk", bankOFX(otherWay...), nil, "ofx", "csv", []int{-900, -300, -80, -25, -4, -4, 30, 300}},
		{"the first one first", "chk", bankOFX(otherWay...), nil, "csv", "ofx", []int{-900, -300, -80, -25, -4, -4, 30}},
		{"both know the transfer", "chk", bankOFX(savings...), map[string]string{"TO SAVINGS": "sav"}, "csv", "ofx", []int{-900, -300, 300}},
		{"each has a side of the transfer", "sav", bankOFX(ofSavings...), across, "csv", "ofx", []int{-300, 300}},
		{"the other side goes first", "sav", bankOFX(ofSavings...), across, "ofx", "csv", []int{-900, -300, -80, -25, -4, -4, 30, 300}},
	} {
		for _, join := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, joined %v", c.name, join), func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				devs := reviewCluster(t, ctx, "files", raw)
				a, b := devs[0], devs[1]
				before := len(a.data().Transactions)
				a.addFile(ctx, "csv", "chk", bankCSV(statement...), across)
				b.addFile(ctx, "ofx", c.account, c.data, c.across)
				meet(ctx, t, devs)
				if join {
					a.joinAll(ctx)
					meet(ctx, t, devs)
				}
				b.takeBack(ctx, c.first)
				meet(ctx, t, devs)
				for _, d := range devs {
					var left []int
					for _, x := range d.data().Transactions {
						if x.SourceDocID != "" {
							left = append(left, int(x.Amount.Amount/100))
						}
						if x.SourceDocID == c.first {
							t.Errorf("%s: %s still belongs to the file that was taken back", d.devID, x.Desc)
						}
					}
					want := c.left
					if join && c.name == "the first one first" {
						want = append(slices.Clone(want), 300) // joined with a transfer it is one, with both sides
					}
					if slices.Sort(left); !slices.Equal(left, want) {
						t.Errorf("%s has %v, want %v", d.devID, left, want)
					}
					links := d.data().TxnLinks
					if rent := slices.Contains(left, -900); rent != (len(links) == 1) || rent && links[0].Primary() != d.find("chk", -900).ID {
						t.Errorf("%s: the rent is there: %v, its links %+v", d.devID, rent, links)
					}
				}
				a.takeBack(ctx, c.last)
				meet(ctx, t, devs)
				if left := b.data(); len(left.Transactions) != before || len(left.TxnLinks) != 0 {
					t.Errorf("%d payments and %d links are left, want %d and none", len(left.Transactions), len(left.TxnLinks), before)
				}
			})
		}
	}
}

// The app finds a payment for one due date on each device. One of them has it afterwards: the one that a person
// said, or the first. Nobody is asked, unless two people said different things, no payment is lost and
// both changes can still be undone.
func TestTwoPaymentsForOneDueDate(t *testing.T) {
	raw := homeWithRent(t)
	byApp := func(ctx context.Context, d *reviewDevice) {
		d.addFile(ctx, d.devID, "chk", bankCSV(bankLine{20, "Rent " + d.devID, -900}, bankLine{4, "Shop " + d.devID, -7}), nil)
	}
	byHand := func(ctx context.Context, d *reviewDevice) {
		d.addFile(ctx, d.devID, "chk", bankCSV(bankLine{20, "Cheque " + d.devID, -500}, bankLine{4, "Shop " + d.devID, -7}), nil)
		d.link(ctx, transactions.LinkBill, -500, "rent", reviewDay(19))
	}
	both := func(ctx context.Context, d *reviewDevice) {
		byApp(ctx, d)
		d.editNote(ctx, "x00000", d.devID)
	}
	for _, c := range []struct {
		name string
		do   [2]func(context.Context, *reviewDevice)
		asks bool
		pays string
	}{
		{"both by the app", [2]func(context.Context, *reviewDevice){byApp, byApp}, false, "Rent files-a"},
		{"the first by a person", [2]func(context.Context, *reviewDevice){byHand, byApp}, false, "Cheque files-a"},
		{"the second by a person", [2]func(context.Context, *reviewDevice){byApp, byHand}, false, "Cheque files-b"},
		{"both by a person", [2]func(context.Context, *reviewDevice){byHand, byHand}, true, "Cheque files-b"},
		{"with a question about something else", [2]func(context.Context, *reviewDevice){both, both}, true, "Rent files-a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			ds, err := store.Import(raw)
			if err != nil {
				t.Fatal(err)
			}
			ds.Transactions = append(ds.Transactions, domain.Transaction{ID: "x00000", AccountID: "chk", Date: reviewDay(40), Desc: "Lunch", Amount: usd(-12_00), CategoryID: "c1", Source: domain.TxnSourceManual})
			home, err := store.Export(ds)
			if err != nil {
				t.Fatal(err)
			}
			devs := reviewCluster(t, ctx, "files", home)
			a, b := devs[0], devs[1]
			before := len(a.data().Transactions)
			var added [2]kernel.Receipt
			for i, d := range devs {
				c.do[i](ctx, d)
				at := slices.IndexFunc(d.rec.list, func(r kernel.Receipt) bool { return r.Command == "documents.add" })
				added[i] = d.rec.list[at]
			}
			a.sync(ctx)
			if st := b.sync(ctx); (st == settings.SyncConflict) != c.asks {
				t.Fatalf("the sync ends as %s", st)
			} else if c.asks {
				b.must("combine", b.combine(ctx))
			}
			meet(ctx, t, devs)
			for _, d := range devs {
				ds := d.data()
				if len(ds.Transactions) != before+4 {
					t.Errorf("%s has %d new payments, want 4", d.devID, len(ds.Transactions)-before)
				}
				if len(ds.TxnLinks) != 1 {
					t.Fatalf("%s: links %+v", d.devID, ds.TxnLinks)
				}
				for _, x := range ds.Transactions {
					if x.ID == ds.TxnLinks[0].Primary() && x.Desc != c.pays {
						t.Errorf("%s: %s paid the rent, want %s", d.devID, x.Desc, c.pays)
					}
				}
			}
			if c.name != "both by the app" && c.name != "with a question about something else" {
				return
			}
			// The one that gave way first, from its message or from the history, then the other one.
			if c.asks {
				a.undo(ctx, added[1].EntryID)
			} else {
				_, err := b.host.Kernel.Undo(ctx, added[1])
				b.must("undo", err)
			}
			meet(ctx, t, devs)
			if ds := a.data(); len(ds.TxnLinks) != 1 || len(ds.Transactions) != before+2 {
				t.Errorf("%d links and %d new payments are left, want 1 and 2", len(ds.TxnLinks), len(ds.Transactions)-before)
			}
			b.undo(ctx, added[0].EntryID)
			meet(ctx, t, devs)
			if ds := a.data(); len(ds.TxnLinks) != 0 || len(ds.Transactions) != before {
				t.Errorf("%d links and %d new payments are left, want none", len(ds.TxnLinks), len(ds.Transactions)-before)
			}
		})
	}
}

// Two files of one format share some days. Both devices book the same payments for these, which is no question:
// nobody loses the days that only one file has, and what somebody changed after the import stays. An Undo in Activity
// leaves the shared days as well, like "Take back": the other file has them.
func TestTwoDevicesWithFilesThatShareDays(t *testing.T) {
	raw := homeWithRent(t)
	early, late := bankLine{50, "Early", -11}, bankLine{2, "Late", -12}
	note := func(text string, dollars int64) func(context.Context, *reviewDevice) {
		return func(ctx context.Context, d *reviewDevice) {
			d.change(ctx, dollars, func(e *transactions.Edit) { e.Note, e.CategoryID = text, "c1" })
		}
	}
	nothing := func(context.Context, *reviewDevice) {}
	for _, c := range []struct {
		name  string
		then  [2]func(context.Context, *reviewDevice)
		asks  bool
		notes [2]string // of the shop and of the rent
	}{
		{"nothing else", [2]func(context.Context, *reviewDevice){nothing, nothing}, false, [2]string{}},
		{"the first one changed a payment", [2]func(context.Context, *reviewDevice){note("a", -80), nothing}, false, [2]string{"a"}},
		{"the second one did", [2]func(context.Context, *reviewDevice){nothing, note("b", -80)}, false, [2]string{"b"}},
		{"each another one", [2]func(context.Context, *reviewDevice){note("a", -80), note("b", -900)}, false, [2]string{"a", "b"}},
		{"both the same one", [2]func(context.Context, *reviewDevice){note("a", -80), note("b", -80)}, true, [2]string{"b"}},
	} {
		backs := []string{"long first", "short first", "undo long first", "undo short first"}
		if c.name != "nothing else" {
			backs = backs[:1]
		}
		for _, back := range backs {
			t.Run(c.name+", "+back, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				var others []string
				if strings.HasPrefix(back, "undo") {
					others = []string{"c"} // a third device sees it all, and has to end up the same
				}
				devs := reviewCluster(t, ctx, "files", raw, others...)
				a, b := devs[0], devs[1]
				before := len(a.data().Transactions)
				a.addFile(ctx, "long", "chk", bankCSV(append([]bankLine{early}, statement...)...), nil)
				b.addFile(ctx, "short", "chk", bankCSV(append([]bankLine{late}, statement...)...), nil)
				entries := map[string]string{}
				for i, id := range []string{"long", "short"} {
					entries[id] = devs[i].rec.list[len(devs[i].rec.list)-1].EntryID
					c.then[i](ctx, devs[i])
				}
				a.sync(ctx)
				if st := b.sync(ctx); (st == settings.SyncConflict) != c.asks {
					t.Fatalf("the sync ends as %s", st)
				} else if c.asks {
					b.must("combine", b.combine(ctx))
				}
				meet(ctx, t, devs)
				if n := len(a.data().Transactions) - before; n != len(statement)+2 {
					t.Fatalf("%d payments were added, want %d", n, len(statement)+2)
				}
				if got := [2]string{b.find("chk", -80).Note, b.find("chk", -900).Note}; got != c.notes {
					t.Errorf("the notes are %q, want %q", got, c.notes)
				}
				if c.name != "nothing else" {
					return
				}
				for _, id := range []string{"long", "short"} {
					if x, err := b.host.Documents.Details(ctx, id); err != nil || x.Changed != 0 {
						t.Errorf("%s: %d payments changed since, %v", id, x.Changed, err)
					}
				}
				order := []string{"long", "short"}
				if back == "short first" || back == "undo short first" {
					slices.Reverse(order)
				}
				want := []int{len(statement) + 1, 0}
				for i, id := range order {
					if back[0] == 'u' {
						b.undo(ctx, entries[id])
					} else {
						b.takeBack(ctx, id)
					}
					meet(ctx, t, devs)
					ds := a.data()
					if n := len(ds.Transactions) - before; n != want[i] {
						t.Errorf("%d payments are left without %s, want %d", n, id, want[i])
					}
				}
			})
		}
	}
}

// Both devices add a file with some of the same days, and a payment of these is a transfer on one of them only. Nobody
// can have both, so "Combine both" drops one of the files. Every payment that only this file had is named before the
// choice and after it. The days that the other file has too are still there and are not named.
func TestAFileThatCombiningDropsNamesItsPayments(t *testing.T) {
	ctx := context.Background()
	devs := reviewCluster(t, ctx, "files", homeWithRent(t))
	a, b := devs[0], devs[1]
	a.addFile(ctx, "long", "chk", bankCSV(append([]bankLine{{50, "Early", -11}, {49, "Wages", 70}}, statement...)...), nil)
	b.addFile(ctx, "short", "chk", bankCSV(append([]bankLine{{2, "Late", -12}, {1, "Later", 13}}, statement...)...), map[string]string{"To savings": "sav"})
	a.sync(ctx)
	if st := b.sync(ctx); st != settings.SyncConflict {
		t.Fatalf("the sync ends as %s", st)
	}
	c, err := b.syncer.Conflict(ctx)
	b.must("conflict", err)
	b.must("combine", b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine))
	st, err := b.syncer.SyncStatus(ctx)
	b.must("status", err)
	meet(ctx, t, devs)
	want := []settings.DroppedChange{{Kind: "imported", Name: "long"},
		{Kind: "payment", Name: "Early", Amount: usd(-11_00), Day: reviewDay(50)}, {Kind: "payment", Name: "Wages", Amount: usd(70_00), Day: reviewDay(49)},
		{Kind: "added", Name: "long"}}
	for when, got := range map[string][]settings.DroppedChange{"before": c.CombineDrops, "after": st.Settled.Dropped} {
		if !slices.EqualFunc(got, want, func(a, b settings.DroppedChange) bool {
			return a.Kind == b.Kind && a.Name == b.Name && a.Amount == b.Amount && a.Day.Equal(b.Day)
		}) {
			t.Errorf("%s the choice the list is %+v, want %+v", when, got, want)
		}
	}
	for _, d := range devs {
		var sum int64
		for _, x := range d.data().Transactions {
			if x.SourceDocID != "" {
				sum += x.Amount.Amount / 100
			}
		}
		if want := int64(-12 + 13 - 900 - 4 - 4 - 80 - 25 + 30); sum != want { // the transfer has both of its sides
			t.Errorf("%s: the files are worth %d, want %d", d.devID, sum, want)
		}
	}
}

// apartAt shows where two texts begin to differ.
func apartAt(want, got string) string {
	i := 0
	for i < len(want) && i < len(got) && want[i] == got[i] {
		i++
	}
	cut := func(s string) string { return s[max(0, i-150):min(len(s), i+150)] }
	return fmt.Sprintf("\nwant …%s…\ngot  …%s…", cut(want), cut(got))
}
