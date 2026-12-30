// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// compared is an import compared with everything there is.
type compared struct {
	world     *world
	said      said
	account   domain.Account
	known     bool // the account
	verdicts  []verdict
	questions []Question
}

func (s service) compare(r kernel.Reader, in *imported, now time.Time) (compared, error) {
	w, err := readWorld(r, now)
	if err != nil {
		return compared{}, err
	}
	return w.compare(in)
}

func (w *world) compare(in *imported) (compared, error) {
	c := compared{world: w}
	c.account, c.known = w.account[in.AccountID]
	c.known = c.known && !c.account.Archived
	if in.Unread {
		return c, nil
	}
	c.said = in.say(c.account, c.known, w.base, w.units)
	c.questions = in.questions(c.said, w.usable())
	var err error
	if c.verdicts, err = w.judge(in, c.said); err != nil {
		return c, err
	}
	w.plan(in, c.verdicts)
	if q := c.sumsQuestion(in); q != nil {
		c.questions = append(c.questions, *q)
	}
	if in.Kind == Receipt && len(c.verdicts) == 1 && c.verdicts[0].payer != nil {
		c.account, c.known = *c.verdicts[0].payer, true
	}
	return c, nil
}

func (c compared) counts() Counts {
	out := Counts{Lines: len(c.verdicts)}
	for _, v := range c.verdicts {
		switch v.state {
		case StateNew:
			out.New++
		case StateHere:
			out.Here++
		case StateLeft:
			out.Left++
		default:
			out.Need++
		}
	}
	return out
}

// open is how many lines and questions wait for an answer.
func (c compared) open() int { return c.counts().Need + c.asks() }

// asks is how many questions about the whole file wait for an answer.
func (c compared) asks() int {
	n := 0
	for _, q := range c.questions {
		if q.Open {
			n++
		}
	}
	if c.columnsOpen() {
		n++
	}
	return n
}

func (c compared) columnsOpen() bool {
	return len(c.said.source.Lines) > 0 && !c.said.reading.Layout.Usable()
}

func (s service) Review(ctx context.Context, importID string) (Review, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Review, error) {
		in, err := open(r, importID)
		if err != nil {
			return Review{}, err
		}
		if in.finished() {
			return Review{}, notFound(importID)
		}
		c, err := s.compare(r, in, s.k.Now())
		if err != nil {
			return Review{}, err
		}
		return c.review(in, s.k.Allows(kernel.EditRecords)), nil
	})
}

func (c compared) review(in *imported, canEdit bool) Review {
	out := Review{
		Row: c.row(in), Today: c.world.today, Stamp: kernel.Stamp(stamp(in, c.verdicts)), CanEdit: canEdit,
		Questions: c.questions, ColumnsOpen: c.columnsOpen(), Accounts: c.world.usable(), Categories: c.world.categories(), MoneyBackIn: c.world.moneyBackIn(c.account),
		Check: c.check(in), Columns: c.columns(),
		NotCompared: in.unchecked(c.account), LeftOut: in.leftOut(), ReadsAgain: in.readsAgain(),
	}
	if in.ReadBy != "" {
		out.Columns = nil // It was told what to put where.
	}
	if c.known {
		out.AccountID, out.Currency = c.account.ID, c.account.Currency
		out.OtherAccounts = c.world.accountsThat((&court{account: c.account}).otherAccount)
	}
	out.Sums, out.Receipt, out.TookBack = c.sums(), c.sheet(in), c.tookBack()
	for _, t := range c.world.unsettled {
		out.Unsettled = append(out.Unsettled, c.world.other(t))
	}
	for _, v := range c.verdicts {
		l := c.line(v)
		switch v.state {
		case StateNew:
			out.Lines.New = append(out.Lines.New, l)
			if v.plan.CategoryID == "" && !v.plan.HasSplits() && !v.plan.IsTransfer() {
				out.NoCategory++
			}
		case StateHere:
			out.Lines.Here = append(out.Lines.Here, l)
			if l.Was != nil {
				out.Settled++
			}
		case StateLeft:
			out.Lines.Left = append(out.Lines.Left, l)
		default:
			out.Lines.Need = append(out.Lines.Need, l)
			if v.doubt == DoubtSame || v.doubt == DoubtReceipt || v.doubt == DoubtPayment && len(v.others) > 0 {
				out.SameIDs = append(out.SameIDs, l.ID)
			}
		}
	}
	order := []Doubt{DoubtUnreadable, DoubtSame, DoubtSettled, DoubtDeleted, DoubtCalledOff, DoubtTransfer, DoubtReceipt, DoubtPayment}
	slices.SortStableFunc(out.Lines.Need, func(a, b Line) int { return slices.Index(order, a.Doubt) - slices.Index(order, b.Doubt) })
	return out
}

// row is an unfinished import as the list shows it.
func (c compared) row(in *imported) Row {
	out := in.row(c.account)
	out.Counts, out.Asks = c.counts(), c.asks() > 0
	out.From, out.To = c.period(in)
	if check := c.check(in); check != nil && check.Off != nil && !check.Off.IsZero() {
		out.Off = check.Off
	}
	return out
}

// row is an import as the list shows it.
func (in *imported) row(account domain.Account) Row {
	out := in.head.row(account.Name)
	out.tell(in.brought(), account.Currency)
	return out
}

func (h head) row(account string) Row {
	out := Row{
		ID: h.ID, File: h.File, Account: account, Part: cmp.Or(h.Part, h.Sheet), Kind: h.Kind, From: h.From, To: h.To, At: h.Begun, Counts: h.Counts,
		Unread: h.Unread, ReadBy: h.ReadBy, Waits: h.live() && h.Waiting > 0, TakenBack: !h.Taken.IsZero(),
	}
	if h.finished() {
		out.At = h.Added
	}
	return out
}

func (w *world) categories() []Choice {
	var out []Choice
	for _, c := range w.category {
		out = append(out, Choice{ID: c.ID, Name: c.Name})
	}
	slices.SortFunc(out, func(a, b Choice) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// moneyBackIn returns the categories in which money that comes into an account is money back.
func (w *world) moneyBackIn(account domain.Account) []string {
	var out []string
	for _, c := range w.categories() {
		t := domain.Transaction{AccountID: account.ID, Amount: money.New(1, account.Currency)}
		if w.under(&t, c.ID); t.IsMoneyBack() {
			out = append(out, c.ID)
		}
	}
	return out
}

// columns lists the columns of a table with what they are read as.
func (c compared) columns() []FileColumn {
	if c.said.source.Separator == 0 || len(c.said.source.Lines) == 0 {
		return nil
	}
	width := len(c.said.source.Header)
	for _, l := range c.said.source.Lines {
		width = max(width, len(l.Cells))
	}
	out := make([]FileColumn, width)
	for i := range out {
		if i < len(c.said.source.Header) {
			out[i].Name = c.said.source.Header[i]
		} else if cells := c.said.source.Lines[0].Cells; i < len(cells) {
			out[i].Name = cells[i]
		}
	}
	l := c.said.reading.Layout
	for column, at := range map[Column]int{ColumnDay: l.Day, ColumnText: l.Text, ColumnAmount: l.Amount, ColumnOut: l.Out, ColumnIn: l.In} {
		if at >= 0 && at < width {
			out[at].Is = column
		}
	}
	return out
}

// line is a line as a page shows it.
func (c compared) line(v verdict) Line {
	out := Line{
		ID: v.line.ID, Number: v.line.Number, Raw: v.line.Raw, Day: v.said.Day, Text: v.said.Text, State: v.state, Doubt: v.doubt,
		Problem: v.problem, Deleted: v.deleted, FromAccountID: v.line.FromID, CalledOff: v.said.CalledOff,
		TookBack: v.back.show(c.world), KeepsAmount: v.keeps && v.state == StateNeed,
	}
	if v.said.HasAmount {
		amount := money.New(v.said.Amount, v.said.Currency)
		out.Amount = &amount
	}
	switch v.said.Flaw {
	case badCurrency:
		out.Currency = v.said.Currency
	case statement.Undirected:
		if likely := money.New(v.said.Amount, v.said.Currency); !likely.IsZero() && !likely.ExceedsMax() {
			out.Likely = &likely
		}
	}
	if v.amends != nil {
		was := c.world.other(*v.amends).Amount
		out.Was = &was
	}
	if v.denied != nil {
		out.CalledOff, out.CalledOffIn = v.denied.word, v.denied.file
	}
	switch v.state {
	case StateNew:
		out.CategoryID, out.MoneyBack = v.plan.CategoryID, v.plan.IsMoneyBack()
		if out.CategoryID == "" && v.line.ProposedID != "" {
			if cat, ok := c.world.category[v.line.ProposedID]; ok {
				out.ProposedCategoryID, out.ProposedCategory = cat.ID, cat.Name
			}
		}
	case StateHere:
		out.TransactionID, out.CategoryID = v.id, c.world.byID[v.id].CategoryID
	}
	out.Category = c.world.category[out.CategoryID].Name
	if v.doubt == DoubtPayment {
		out.PaidFrom = c.world.accountsThat(v.canPay)
	}
	for _, t := range v.others {
		out.Others = append(out.Others, c.world.other(t))
	}
	for _, r := range v.receipts {
		total, err := money.Neg(r.bought.Total)
		if err != nil {
			continue
		}
		out.Others = append(out.Others, Other{
			Name: r.bought.name(), Day: r.bought.Day, Amount: money.New(total, r.bought.Currency), Source: domain.TxnSourceScanned,
			ImportID: r.importID, File: r.file, Shop: r.bought.name(), WaitingFrom: r.importID,
		})
	}
	return out
}

func (w *world) other(t domain.Transaction) Other {
	name := t.Payee
	if strings.TrimSpace(name) == "" {
		name = t.Desc
	}
	account := w.account[t.AccountID]
	amount := t.Amount
	if account.InflowSign() < 0 {
		if neg, err := amount.NegChecked(); err == nil {
			amount = neg
		}
	}
	return Other{
		TransactionID: t.ID, Name: name, Account: account.Name, AccountID: t.AccountID, Category: w.category[t.CategoryID].Name,
		Day: t.Date, Amount: amount, Source: t.Source, ImportID: t.SourceDocID, File: w.files[t.SourceDocID],
	}
}

func (s service) Details(ctx context.Context, importID string) (Details, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Details, error) {
		canEdit := s.k.Allows(kernel.EditRecords)
		_, ok, err := readHead(r, importID)
		if err != nil {
			return Details{}, err
		}
		if !ok {
			return oldDetails(r, importID, canEdit)
		}
		in, err := open(r, importID)
		if err != nil {
			return Details{}, err
		}
		if !in.finished() {
			return Details{}, notFound(importID)
		}
		return in.details(r, canEdit)
	})
}

func (in *imported) details(r kernel.Reader, canEdit bool) (Details, error) {
	accounts, err := kernel.ByID(r, kernel.Accounts)
	if err != nil {
		return Details{}, err
	}
	account := accounts[in.AccountID]
	categories, err := kernel.ByID(r, kernel.Categories)
	if err != nil {
		return Details{}, err
	}
	units, err := kernelread.Units(r)
	if err != nil {
		return Details{}, err
	}
	since, err := in.since(r)
	if err != nil {
		return Details{}, err
	}
	out := Details{
		Row: in.row(account), CanEdit: canEdit, AccountID: in.AccountID, FileID: in.FileID, Check: in.Check.check(account),
		NotCompared: in.unchecked(account), LeftOut: in.leftOut(),
		Changed: len(since.changed) + since.deleted, Ticked: since.ticked, CanTakeBack: canEdit && in.live(), TakenBackAt: in.Taken,
	}
	if !in.live() {
		out.Changed, out.Ticked = 0, 0
	}
	if out.Check != nil && out.Check.Off != nil && !out.Check.Off.IsZero() {
		out.Off = out.Check.Off
	}
	for _, l := range in.lines {
		done := l.Done
		if done == nil {
			continue
		}
		shown := Line{ID: l.ID, Number: l.Number, Raw: l.Raw, Day: done.Day, Text: done.Text, State: done.State, FromAccountID: l.FromID, CalledOff: done.CalledOff}
		shown.TookBack = done.TakenOut.show(&world{account: accounts, category: categories})
		shown.Amount = in.amount(l, account, units)
		if done.Settled != nil && done.Settled.Was != done.Settled.Became {
			was := money.New(done.Settled.Was*account.InflowSign(), account.Currency)
			shown.Was = &was
		}
		if done.TransactionID != "" {
			t, there, err := kernel.Get(r, kernel.Transactions, done.TransactionID)
			if err != nil {
				return Details{}, err
			}
			if there {
				shown.TransactionID, shown.CategoryID, shown.MoneyBack = t.ID, t.CategoryID, t.IsMoneyBack()
				shown.Category = categories[t.CategoryID].Name
			}
		}
		switch done.State {
		case StateNew:
			out.Lines.New = append(out.Lines.New, shown)
		case StateHere:
			out.Lines.Here = append(out.Lines.Here, shown)
		default:
			out.Lines.Left = append(out.Lines.Left, shown)
		}
	}
	return out, nil
}
