// SPDX-License-Identifier: MIT

package apphost_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// bankPayment is something that the bank booked, count times on one day with one amount and text. No two
// of them have both the same day and the same amount.
type bankPayment struct {
	account string
	day     time.Time
	text    string
	minor   int64
	count   int
	number  int
	pair    int // the other side of a transfer, or -1
	early   int // how many days before the bank booked it, it was made
}

// filesHome is a household whose bank writes its files in every format. The test keeps its own books: what
// the bank knows, what was typed in, and which files are added. The sums it wants come from these alone.
type filesHome struct {
	*c52Env
	seed   uint64
	rnd    *rand.Rand
	code   string
	places int
	bank   []bankPayment
	is     map[string]int    // transaction -> payment
	base   map[string][]byte // what was typed in, as it has to be when no file is left
	links  map[string][]byte
	ever   map[int]bool // payments of which a person deleted an entry, or left a line out
	other  map[int]bool // payments that a file booked as the other side of a transfer
	files  map[string]loadedFile
	busy   bool // the same fare every day, so that no format may write another day
	read   int
	steps  []string
	asked  map[documents.Doubt]int
}

type loadedFile struct {
	account  string
	payments []int
}

func (h *filesHome) did(format string, args ...any) {
	h.steps = append(h.steps, fmt.Sprintf(format, args...))
}

func (h *filesHome) fail(format string, args ...any) {
	h.t.Helper()
	h.t.Fatalf("seed %d: %s\nafter\n  %s", h.seed, fmt.Sprintf(format, args...), strings.Join(h.steps, "\n  "))
}

func (h *filesHome) must(_ kernel.Receipt, err error) {
	h.t.Helper()
	if err != nil {
		h.fail("%v", err)
	}
}

// records are all that is stored, without the journal.
func (h *filesHome) records() []byte {
	h.t.Helper()
	all, err := h.app.Store().Snapshot()
	if err != nil {
		h.fail("%v", err)
	}
	all.AuditEntries = nil
	raw, err := json.Marshal(all)
	if err != nil {
		h.fail("%v", err)
	}
	return raw
}

// exact gives a command, undoes it and puts it back, and compares everything that is stored each time.
func (h *filesHome) exact(what string, command func() (kernel.Receipt, error)) {
	h.t.Helper()
	before := h.records()
	done, err := command()
	h.must(done, err)
	after := h.records()
	undone, err := h.host.Kernel.Undo(h.ctx, done)
	h.must(undone, err)
	if !bytes.Equal(before, h.records()) {
		h.fail("%s: the Undo is not exact", what)
	}
	h.must(h.host.Kernel.Undo(h.ctx, undone))
	if !bytes.Equal(after, h.records()) {
		h.fail("%s: putting it back is not exact", what)
	}
}

func (h *filesHome) all() map[string]domain.Transaction {
	out := map[string]domain.Transaction{}
	for _, t := range h.app.Transactions() {
		out[t.ID] = t
	}
	return out
}

// booked is how many entries there are of a payment.
func (h *filesHome) booked(payment int) (n int) {
	for id := range h.all() {
		if h.is[id] == payment {
			n++
		}
	}
	return n
}

func (h *filesHome) ref(id string) transactions.Ref {
	refs, err := h.host.Transactions.Refs(h.ctx, []string{id})
	if err != nil || len(refs) != 1 {
		h.fail("%s has no stamp: %v", id, err)
	}
	return refs[0]
}

func newFilesHome(t *testing.T, seed uint64) *filesHome {
	h := &filesHome{
		c52Env: newC52Env(t, filesDay(59)), seed: seed, rnd: rand.New(rand.NewPCG(seed, 7)), is: map[string]int{}, base: map[string][]byte{},
		ever: map[int]bool{}, other: map[int]bool{}, files: map[string]loadedFile{}, asked: map[documents.Doubt]int{},
	}
	h.code = []string{"USD", "USD", "JPY", "KWD"}[h.rnd.IntN(4)]
	h.places = map[string]int{"USD": 2, "JPY": 0, "KWD": 3}[h.code]
	h.busy = h.rnd.IntN(2) == 0
	for _, id := range []string{"A", "B"} {
		h.must(h.host.Accounts.Add(h.ctx, accounts.Draft{
			ID: id, Details: accountedit.Details{Name: "Account " + id, Type: domain.TypeChecking, Currency: h.code, OwnerID: domain.GroupOwnerID},
			Start: &accounts.Start{Amount: money.New(filesOpening, h.code)},
		}))
	}
	h.must(h.host.Categories.Add(h.ctx, categories.Draft{ID: "out", Name: "Shopping", Kind: categories.Spending}))
	h.must(h.host.Categories.Add(h.ctx, categories.Draft{ID: "in", Name: "Pay", Kind: categories.Income}))
	h.fill()
	return h
}

const filesOpening = 1_000_000

func filesDay(n int) time.Time { return time.Date(2026, 11, 1+n, 0, 0, 0, 0, time.UTC) }

// fill makes up what the bank knows. Each amount is there once, but for payments that look the same and
// for the fare of the bus.
func (h *filesHome) fill() {
	add := func(p bankPayment) int {
		p.number, p.early = len(h.bank), h.rnd.IntN(3)
		h.bank = append(h.bank, p)
		return p.number
	}
	for i := range 14 {
		account, day, minor := []string{"A", "B"}[h.rnd.IntN(2)], filesDay(3+h.rnd.IntN(50)), int64(1001+37*i+1000*h.rnd.IntN(60))
		switch h.rnd.IntN(5) {
		case 0:
			from := add(bankPayment{"A", day, fmt.Sprintf("TO SAVINGS NR %d", i), -minor, 1, 0, -1, 0})
			to := add(bankPayment{"B", day.AddDate(0, 0, h.rnd.IntN(3)), fmt.Sprintf("FROM CHECKING NR %d", i), minor, 1, 0, from, 0})
			h.bank[from].pair = to
		case 1:
			add(bankPayment{account, day, fmt.Sprintf("SQ *COFFEE %d", i), -minor, 2 + h.rnd.IntN(2), 0, -1, 0})
		case 2:
			add(bankPayment{account, day, fmt.Sprintf("PAY %d", i), minor, 1, 0, -1, 0})
		default:
			add(bankPayment{account, day, fmt.Sprintf("SHOP %d ON THE CORNER OF MARKET STREET", i), -minor, 1, 0, -1, 0})
		}
	}
	if h.busy {
		first := 3 + h.rnd.IntN(30)
		for i := range 8 {
			add(bankPayment{"A", filesDay(first + i), "BUS FARE", -999, 1, 0, -1, 0})
		}
	}
}

func (h *filesHome) amount(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	if h.places == 0 {
		return sign + strconv.FormatInt(minor, 10)
	}
	unit := int64(1)
	for range h.places {
		unit *= 10
	}
	return fmt.Sprintf("%s%d.%0*d", sign, minor/unit, h.places, minor%unit)
}

// The formats of the bank. In filesMade it writes the day on which a payment was made.
const (
	filesCSV = iota
	filesColumns
	filesOFX
	filesBook
	filesPDF
	filesPasted
	filesMade
)

// said is the day that a format writes for a payment.
func (p bankPayment) said(format int) time.Time {
	if format == filesMade {
		return p.day.AddDate(0, 0, -p.early)
	}
	return p.day
}

// write is a file of the bank in one of its formats, with the lines of these payments.
func (h *filesHome) write(format int, payments []int) documents.File {
	var rows [][]string
	text := "Date,Description,Amount\n"
	switch format {
	case filesColumns:
		text = "Booking date;Description;Money out;Money in\n"
	case filesMade:
		text = "Transaction date,Description,Amount\n"
	case filesPasted:
		text = ""
	}
	for _, at := range payments {
		p := h.bank[at]
		for nth := range p.count {
			day, amount := p.said(format).Format(time.DateOnly), h.amount(p.minor)
			switch format {
			case filesColumns:
				out, in := h.amount(max(-p.minor, 0)), h.amount(max(p.minor, 0))
				if p.minor < 0 {
					in = ""
				} else {
					out = ""
				}
				text += p.day.Format("02.01.2006") + ";" + p.text + " CARD 4411;" + out + ";" + in + "\n"
			case filesOFX:
				rows = append(rows, []string{fmt.Sprintf("<STMTTRN><TRNTYPE>OTHER<DTPOSTED>%s<TRNAMT>%s<FITID>N%d-%d<NAME>%s</STMTTRN>",
					p.day.Format("20060102"), amount, at, nth, p.text[:min(len(p.text), 32)])})
			case filesBook:
				rows = append(rows, []string{fmt.Sprintf("=%d", int(p.day.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours()/24)), p.text, "=" + amount})
			case filesPDF:
				rows = append(rows, []string{p.day.Format("01/02/2006") + " " + p.text + " " + amount})
			case filesPasted:
				text += day + "\t" + p.text + "\t" + amount + "\n"
			default:
				text += day + "," + p.text + "," + amount + "\n"
			}
		}
	}
	switch format {
	case filesOFX:
		return documents.File{Name: "bank.ofx", Data: []byte(filesOFXOf(h.code, rows))}
	case filesBook:
		return documents.File{Name: "bank.xlsx", Data: filesWorkbook(h.t, append([][]string{{"Date", "Description", "Amount"}}, rows...))}
	case filesPDF:
		return documents.File{Name: "bank.pdf", MIME: "application/pdf", Data: filesPDFOf(rows)}
	case filesPasted:
		return documents.File{Data: []byte(text)}
	}
	return documents.File{Name: "bank.csv", Data: []byte(text)}
}

func filesOFXOf(code string, rows [][]string) string {
	out := "OFXHEADER:100\n\n<OFX><SIGNONMSGSRSV1></SIGNONMSGSRSV1><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>" + code +
		"<BANKACCTFROM><BANKID>1<ACCTID>9<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST>"
	for _, row := range rows {
		out += row[0]
	}
	return out + "</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>"
}

func filesPDFOf(rows [][]string) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	for i, row := range rows {
		body := "BT\n(" + row[0] + ") Tj\nET"
		fmt.Fprintf(&out, "%d 0 obj\n<<\n/Length %d\n>>\nstream\n%s\nendstream\nendobj\n", i+1, len(body), body)
	}
	out.WriteString("%%EOF\n")
	return out.Bytes()
}

// filesWorkbook is an Excel file with these sheets. A cell that starts with "=" is a number.
func filesWorkbook(t *testing.T, sheets ...[][]string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	put := func(name, content string) {
		part, err := w.Create(name)
		if err == nil {
			_, err = part.Write([]byte(content))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	put("[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`)
	for n, rows := range sheets {
		var sheet strings.Builder
		sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
		for i, row := range rows {
			fmt.Fprintf(&sheet, `<row r="%d">`, i+1)
			for j, cell := range row {
				if number, ok := strings.CutPrefix(cell, "="); ok {
					fmt.Fprintf(&sheet, `<c r="%c%d"><v>%s</v></c>`, 'A'+j, i+1, number)
				} else {
					fmt.Fprintf(&sheet, `<c r="%c%d" t="inlineStr"><is><t>%s</t></is></c>`, 'A'+j, i+1, cell)
				}
			}
			sheet.WriteString(`</row>`)
		}
		put(fmt.Sprintf("xl/worksheets/sheet%d.xml", n+1), sheet.String()+`</sheetData></worksheet>`)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// load reads a file with some days of one account, answers what is asked, and adds it.
func (h *filesHome) load(account string, from, to time.Time, format int) {
	var payments []int
	for i, p := range h.bank {
		if p.account == account && !p.day.Before(from) && !p.day.After(to) {
			payments = append(payments, i)
		}
	}
	if len(payments) == 0 {
		return
	}
	slices.SortStableFunc(payments, func(a, b int) int { return h.bank[a].said(format).Compare(h.bank[b].said(format)) })
	if h.places == 0 && (format == filesPasted || format == filesPDF) {
		format = filesCSV // Without names for the columns, a whole number in a text could be anything.
	}
	h.read++
	id := fmt.Sprintf("file%02d", h.read)
	file := h.write(format, payments)
	file.AccountID = account
	out, err := h.host.Documents.Read(h.ctx, id, file)
	if err != nil {
		h.fail("format %d: %v", format, err)
	}
	h.did("read %s: format %d of %s, %s to %s", id, format, account, from.Format("01-02"), to.Format("01-02"))
	if out.ImportID != id {
		h.did("it is %s", out.ImportID)
		return
	}
	left := h.answer(id, format)
	r := h.review(id)
	h.compare(id, r, format, left)
	h.exact("add "+id, func() (kernel.Receipt, error) { return h.host.Documents.Add(h.ctx, id, r.Stamp) })
	h.files[id] = loadedFile{account, payments}
	d, err := h.host.Documents.Details(h.ctx, id)
	if err != nil {
		h.fail("%v", err)
	}
	for _, l := range d.Lines.New {
		at := h.of(l, account, format)
		h.is[l.TransactionID] = at
		if h.bank[at].pair >= 0 {
			if _, there := h.all()[l.TransactionID+"-other"]; there {
				h.is[l.TransactionID+"-other"], h.other[h.bank[at].pair] = h.bank[at].pair, true
			}
		}
	}
}

// of is the payment that a line is.
func (h *filesHome) of(l documents.Line, account string, format int) int {
	at := slices.IndexFunc(h.bank, func(p bankPayment) bool {
		return p.account == account && l.Amount != nil && p.minor == l.Amount.Amount && p.said(format).Equal(l.Day)
	})
	if at < 0 {
		h.fail("the bank never said %+v", l)
	}
	return at
}

func (h *filesHome) review(id string) documents.Review {
	r, err := h.host.Documents.Review(h.ctx, id)
	if err != nil {
		h.fail("%v", err)
	}
	return r
}

// answer says what is true, and leaves out or books again what somebody deleted.
func (h *filesHome) answer(id string, format int) (left map[int]bool) {
	left = map[int]bool{}
	for tries := 0; ; tries++ {
		r := h.review(id)
		if tries > 200 {
			h.fail("%s asks without an end: %+v", id, r.Lines.Need)
		}
		if at := slices.IndexFunc(r.Questions, func(q documents.Question) bool { return q.Open }); at >= 0 {
			q := r.Questions[at]
			choice := map[documents.QuestionKind]string{documents.QuestionSign: documents.SignMinus, documents.QuestionReceipt: documents.No}[q.Kind]
			for _, o := range q.Options { // No amount here is as large as one with the decimals misread.
				if q.Kind == documents.QuestionDecimal && (choice == "" || len(o.ID) < len(choice)) {
					choice = o.ID
				}
			}
			if q.Kind == documents.QuestionOrder {
				day, err := time.Parse("01/02/2006", q.Example)
				if err != nil {
					h.fail("%v", err)
				}
				choice = day.Format(time.DateOnly)
			}
			h.must(h.host.Documents.Answer(h.ctx, id, q.Kind, choice))
			continue
		}
		if len(r.Lines.Need) == 0 {
			h.moveAcross(id, format, r)
			return left
		}
		l := r.Lines.Need[0]
		at := h.of(l, r.AccountID, format)
		d := documents.Decision{Kind: documents.Separate}
		switch l.Doubt {
		case documents.DoubtSame:
			for _, o := range l.Others {
				if h.is[o.TransactionID] == at {
					d = documents.Decision{Kind: documents.Same, TransactionID: o.TransactionID}
				}
			}
		case documents.DoubtTransfer:
			for _, o := range l.Others {
				if h.bank[at].pair >= 0 && h.is[o.TransactionID] == h.bank[at].pair {
					d = documents.Decision{Kind: documents.Transfer, TransactionID: o.TransactionID}
				}
			}
		case documents.DoubtDeleted:
			if !h.ever[at] {
				h.fail("nobody deleted %q", l.Text)
			}
			if h.rnd.IntN(2) == 0 {
				d.Kind, left[at] = documents.Leave, true
			}
		default:
			h.fail("%s asks %s (%s) about %q", id, l.Doubt, l.Problem, l.Raw)
		}
		h.asked[l.Doubt]++
		h.did("%s: %q on %s is %s %s", id, l.Text, l.Day.Format("01-02"), d.Kind, d.TransactionID)
		h.must(h.host.Documents.Decide(h.ctx, id, d, l.ID))
	}
}

// moveAcross says of some new lines that they are a transfer whose other side nobody knows yet.
func (h *filesHome) moveAcross(id string, format int, r documents.Review) {
	for _, l := range r.Lines.New {
		p := h.bank[h.of(l, r.AccountID, format)]
		if p.pair < 0 || h.booked(p.pair) > 0 || h.ever[p.pair] || h.rnd.IntN(3) > 0 {
			continue
		}
		h.did("%s: %q goes to %s", id, l.Text, h.bank[p.pair].account)
		h.must(h.host.Documents.Decide(h.ctx, id, documents.Decision{Kind: documents.Transfer, AccountID: h.bank[p.pair].account}, l.ID))
	}
}

// compare checks what a review would do before it is added.
func (h *filesHome) compare(id string, r documents.Review, format int, left map[int]bool) {
	fresh := map[int]int{}
	for _, l := range r.Lines.New {
		fresh[h.of(l, r.AccountID, format)]++
	}
	for at, n := range fresh {
		if had := h.booked(at); had+n > h.bank[at].count {
			h.fail("%s books %q %d times. The bank has it %d times, and %d are there", id, h.bank[at].text, n, h.bank[at].count, had)
		}
	}
	for _, l := range r.Lines.Here {
		if at := h.of(l, r.AccountID, format); h.is[l.TransactionID] != at {
			h.fail("%s takes %q for %q", id, l.Text, h.bank[h.is[l.TransactionID]].text)
		}
	}
	for _, l := range r.Lines.Left {
		if at := h.of(l, r.AccountID, format); !left[at] && !h.ever[at] {
			h.fail("%s leaves out %q, and nobody said so", id, l.Text)
		}
	}
	for at := range left {
		h.ever[at] = true
	}
}

// covered reports whether a file that is added has a payment.
func (h *filesHome) covered(payment int) bool {
	for _, f := range h.files {
		if slices.Contains(f.payments, payment) {
			return true
		}
	}
	return false
}

// check compares the entries and the balances with the test's own books.
func (h *filesHome) check() {
	h.t.Helper()
	there, sums, typed := map[int]int{}, map[string]int64{"A": filesOpening, "B": filesOpening}, map[int]int{}
	sides := map[string]int64{}
	for id, t := range h.all() {
		if t.IsTransfer() {
			sides[t.TransferGroupID] += t.Amount.Amount
		}
		there[h.is[id]]++
		if h.base[id] != nil {
			typed[h.is[id]]++
		}
	}
	for group, sum := range sides {
		if sum != 0 {
			h.fail("the transfer %s has one side, %d", group, sum)
		}
	}
	for at, p := range h.bank {
		want := typed[at]
		switch {
		case h.covered(at):
			want = p.count
		case p.pair >= 0 && h.other[at] && h.covered(p.pair) && there[at] == 1:
			want = 1 // Its own file never came, and the one that booked both sides may be gone.
		}
		if h.ever[at] || p.pair >= 0 && h.ever[p.pair] { // How many there are is up to the answers, but never too many.
			want = there[at]
		}
		if there[at] != want || want > p.count {
			h.fail("%q of %s is there %d times, want %d of %d", p.text, p.day.Format("01-02"), there[at], want, p.count)
		}
		sums[p.account] += int64(want) * p.minor
	}
	for account, want := range sums {
		got, err := h.host.Accounts.Balance(h.ctx, account)
		if err != nil || got.Now.Amount != want {
			h.fail("%s holds %v, want %d (%v)", account, got.Now, want, err)
		}
	}
}

// typeIn enters a payment that is not there, on another day and under another name than the bank has.
func (h *filesHome) typeIn() {
	at := h.rnd.IntN(len(h.bank))
	p := h.bank[at]
	if h.booked(at) > 0 || h.covered(at) || h.ever[at] {
		return
	}
	id := fmt.Sprintf("typed%02d-%d", at, len(h.steps))
	draft := transactions.Draft{ID: id, AccountID: p.account, Day: p.day.AddDate(0, 0, h.rnd.IntN(4)-2), Payee: fmt.Sprintf("My payment %d", at), CategoryID: "out"}
	amount := money.New(max(p.minor, -p.minor), h.code)
	if draft.Amount = &amount; p.minor > 0 {
		draft.ComesIn, draft.CategoryID = true, "in"
	}
	h.did("type in %s, which is %q", id, p.text)
	h.must(h.host.Transactions.Add(h.ctx, draft))
	h.is[id] = at
	h.keepTyped(id)
	if p.minor > 0 || h.rnd.IntN(2) > 0 {
		return
	}
	// Some belong to one order with another purchase that was typed in.
	for _, other := range h.app.Transactions() {
		if other.ID != id && h.base[other.ID] != nil && other.Amount.IsNegative() && !other.IsTransfer() && !h.linked(other.ID) {
			h.did("%s and %s are one order", id, other.ID)
			h.must(h.host.Transactions.Group(h.ctx, "order-"+id, []transactions.Ref{h.ref(id), h.ref(other.ID)}))
			h.keepLinks()
			return
		}
	}
}

func (h *filesHome) linked(id string) bool {
	all, err := h.app.Store().ListTxnLinks()
	if err != nil {
		h.fail("%v", err)
	}
	return slices.ContainsFunc(all, func(l domain.TxnLink) bool { return slices.Contains(l.TxnIDs, id) })
}

func (h *filesHome) keepTyped(id string) {
	raw, err := json.Marshal(h.all()[id])
	if err != nil {
		h.fail("%v", err)
	}
	h.base[id] = raw
}

func (h *filesHome) keepLinks() {
	all, err := h.app.Store().ListTxnLinks()
	if err != nil {
		h.fail("%v", err)
	}
	if h.links == nil {
		h.links = map[string][]byte{}
	}
	for _, l := range all {
		h.links[l.ID], _ = json.Marshal(l)
	}
}

// change moves an entry that a file has to any other day and gives it another name.
func (h *filesHome) change() {
	known := map[string]bool{}
	for id := range h.files {
		d, err := h.host.Documents.Details(h.ctx, id)
		if err != nil {
			h.fail("%v", err)
		}
		for _, l := range slices.Concat(d.Lines.New, d.Lines.Here) {
			known[l.TransactionID] = true
		}
	}
	ids := make([]string, 0, len(known))
	for id, t := range h.all() {
		if known[id] && !t.IsTransfer() && h.base[id] == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	id := ids[h.rnd.IntN(len(ids))]
	form, err := h.host.Transactions.Form(h.ctx, id, transactions.Seed{})
	if err != nil {
		h.fail("%v", err)
	}
	form.Edit.CategoryID = map[bool]string{true: "in", false: "out"}[h.bank[h.is[id]].minor > 0]
	form.Edit.Day, form.Edit.Payee = filesDay(h.rnd.IntN(59)), fmt.Sprintf("Named %d", len(h.steps))
	h.did("move %s, which is %q, to %s", id, h.bank[h.is[id]].text, form.Edit.Day.Format("01-02"))
	h.must(h.host.Transactions.Edit(h.ctx, form.Edit))
}

func (h *filesHome) remove() {
	var ids []string
	for id, t := range h.all() {
		if !t.IsTransfer() && h.bank[h.is[id]].count == 1 && !h.linked(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	id := ids[h.rnd.IntN(len(ids))]
	h.did("delete %s, which is %q", id, h.bank[h.is[id]].text)
	h.must(h.host.Transactions.Remove(h.ctx, []transactions.Ref{h.ref(id)}))
	h.ever[h.is[id]] = true
	delete(h.base, id)
}

func (h *filesHome) takeBack() {
	ids := make([]string, 0, len(h.files))
	for id := range h.files {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	id := ids[h.rnd.IntN(len(ids))]
	h.did("take back %s", id)
	before := h.all()
	h.exact("take back "+id, func() (kernel.Receipt, error) { return h.host.Documents.TakeBack(h.ctx, id, documents.ChangedRemove) })
	now := h.all()
	for was := range before {
		if _, there := now[was]; !there {
			h.did("%s, which is %q, is gone", was, h.bank[h.is[was]].text)
		}
	}
	delete(h.files, id)
	for at := range h.other {
		if !h.covered(h.bank[at].pair) {
			delete(h.other, at)
		}
	}
}

// onlyTyped checks that everything is as if no file had ever been added.
func (h *filesHome) onlyTyped() {
	for id, t := range h.all() {
		raw, _ := json.Marshal(t)
		if !bytes.Equal(raw, h.base[id]) {
			h.fail("no file is left, and there is\n%s\nwhere was\n%s", raw, h.base[id])
		}
	}
	all, err := h.app.Store().ListTxnLinks()
	if err != nil {
		h.fail("%v", err)
	}
	got := map[string]bool{}
	for _, l := range all {
		raw, _ := json.Marshal(l)
		if got[l.ID] = true; !bytes.Equal(raw, h.links[l.ID]) {
			h.fail("no file is left, and the link is\n%s\nwhere was\n%s", raw, h.links[l.ID])
		}
	}
	for id, was := range h.links {
		if !got[id] {
			h.fail("no file is left, and the link %s is gone", was)
		}
	}
}

// The bank writes its files in six formats, and in a seventh with the days on which the payments were made.
// They overlap, come in any order and are taken back in any order, while a person types payments in, moves
// and renames them, and deletes some. At every moment each payment is there as often as the bank has it.
// A seed can be repeated with FILES_SEED, and FILES_COUNT tries more of them.
func TestFilesOfEveryFormatBookAPaymentOnce(t *testing.T) {
	first, count := uint64(1), uint64(40)
	if v, err := strconv.ParseUint(os.Getenv("FILES_SEED"), 10, 64); err == nil {
		first, count = v, 1
	}
	if v, err := strconv.ParseUint(os.Getenv("FILES_COUNT"), 10, 64); err == nil {
		count = v
	}
	for part := range uint64(4) {
		t.Run(fmt.Sprint("part ", part+1), func(t *testing.T) {
			t.Parallel()
			asked := map[documents.Doubt]int{}
			for seed := first + part; seed < first+count; seed += 4 {
				h := newFilesHome(t, seed)
				h.asked = asked
				h.walk()
			}
			if count >= 40 && (asked[documents.DoubtSame] == 0 || asked[documents.DoubtTransfer] == 0 || asked[documents.DoubtDeleted] == 0) {
				t.Errorf("these households never asked some of the questions: %v", asked)
			}
		})
	}
}

func (h *filesHome) walk() {
	for range 24 {
		switch h.rnd.IntN(10) {
		case 0, 1, 2:
			h.typeIn()
		case 3, 4, 5, 6:
			formats := filesMade + 1
			if h.busy {
				formats = filesMade
			}
			from := h.rnd.IntN(50)
			h.load([]string{"A", "B"}[h.rnd.IntN(2)], filesDay(from), filesDay(from+3+h.rnd.IntN(30)), h.rnd.IntN(formats))
		case 7:
			h.change()
		case 8:
			h.takeBack()
		case 9:
			if h.rnd.IntN(3) == 0 {
				h.remove()
			}
		}
		h.check()
	}
	page, err := h.host.Duplicates.Page(h.ctx, duplicates.View{})
	if err != nil || len(page.Likely) > 0 {
		h.fail("nothing is there twice, and Duplicates says %+v (%v)", page.Likely, err)
	}
	for len(h.files) > 0 {
		h.takeBack()
		h.check()
	}
	if len(h.ever) == 0 {
		h.onlyTyped()
	}
}
