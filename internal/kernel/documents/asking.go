// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// Reader is how the host reaches an AI service. It keeps the key. This area looks after the limit for the
// month, and books what was spent.
type Reader interface {
	// Terms says who would get a request, what that costs, and why it cannot be sent now. It sends
	// nothing.
	Terms(ctx context.Context, request Request) (Terms, error)
	// Send sends a request once and returns the reply. It fails with one of the errors below where that is
	// why, and with any other one when the service did not answer as it should. What the reply says about
	// the cost holds then too.
	Send(ctx context.Context, request Request) (Reply, error)
}

// Reply is what came back from the AI service.
type Reply struct {
	Text string
	// Reached is false when the request cost nothing: it was not made, or the service did no work for it.
	Reached bool
	// Tokens is what the service counted, and 0 when it did not say. Then the request counts as Terms.AtMost.
	Tokens int64
	// Cost is in billionths of a dollar, and 0 when the price is not known.
	Cost int64
}

// Request is everything a service gets.
type Request struct {
	// To is the Terms.To that the person agreed to. It is not sent, and Send makes no request to another
	// service.
	To         aiprovider.Service
	Ask        Ask
	Name, MIME string
	// Data is the file, when a file is to be read.
	Data []byte
	// Instruction says what to do. Texts are data to do it with, and never instructions.
	Instruction, Texts string
	// Schema is the JSON schema that the answer has to follow.
	Schema []byte
}

// Terms are what sending a request would mean.
type Terms struct {
	// To stands for the service that would get it.
	To      aiprovider.Service
	Service string
	Through Through
	// Cost is an estimate, rounded up. Nil when there is none.
	Cost *money.Money
	// AtMost is what the request can never cost more than, in billionths of a dollar. Priced is false when
	// nobody knows what the model costs.
	AtMost  int64
	Priced  bool
	Blocked Blocked
}

// The reasons why a Reader could not send a request.
var (
	ErrOffline  = errors.New("documents: there is no connection")
	ErrKey      = errors.New("documents: the service refused the key")
	ErrCredit   = errors.New("documents: the account at the service has no credit left")
	ErrBusy     = errors.New("documents: the service is busy or in trouble")
	ErrSettings = errors.New("documents: the settings do not allow the request, or name a model that cannot be used")
)

// agreedFor is how long an agreement can be used.
const agreedFor = time.Hour

// agreements are what offers named and nobody has sent yet. They are kept on this device, and only
// while the app runs.
type agreements struct {
	mu   sync.Mutex
	open map[Agreed]agreement
}

type agreement struct {
	what  string // the import and everything that would be sent
	until time.Time
}

func (a *agreements) offer(what string, now time.Time) Agreed {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, old := range a.open {
		if now.After(old.until) {
			delete(a.open, id)
		}
	}
	id := Agreed(kernel.NewID())
	a.open[id] = agreement{what: what, until: now.Add(agreedFor)}
	return id
}

// use returns what was agreed to and forgets it, so that nothing is sent twice.
func (a *agreements) use(id Agreed, now time.Time) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	found, ok := a.open[id]
	delete(a.open, id)
	return found.what, ok && !now.After(found.until)
}

// asked is a request with the import it is for.
type asked struct {
	Request
	in         *imported
	categories []string // their names
	texts      []string // the texts that need a category, in the order of the request
}

// what names a request and the service that would get it, so that an agreement holds for nothing else.
func (a asked) what(terms Terms) string {
	return hash(a.in.ID, string(a.Ask), a.Name, a.MIME, string(a.Data), a.Instruction, a.Texts, string(a.Schema), string(terms.To), terms.Service, string(terms.Through))
}

// asking puts together what a service would get.
func (s service) asking(r kernel.Reader, importID string, ask Ask) (asked, error) {
	in, err := openReview(r, importID)
	if err != nil {
		return asked{}, err
	}
	w, err := readWorld(r, s.k.Now())
	if err != nil {
		return asked{}, err
	}
	out := asked{Request: Request{Ask: ask, Name: in.File, MIME: in.MIME}, in: in}
	for _, c := range w.categories() {
		out.categories = append(out.categories, c.Name)
	}
	switch {
	case ask == AskRead && in.Unread:
		out.Instruction, out.Schema = importai.DocumentInstruction, importai.DocumentSchema(out.categories)
		_, err := readJSON(r, fileName(importID), &out.Data)
		return out, err
	case ask == AskCategories && !in.Unread:
		return out, w.askCategories(in, &out)
	}
	return asked{}, refuse("ask", ProblemChoice)
}

// unfiled reports whether a new line has no category and needs one.
func (v verdict) unfiled() bool {
	return v.state == StateNew && v.plan.CategoryID == "" && !v.plan.HasSplits() && !v.plan.IsTransfer() && !v.plan.ExcludeFromReports
}

// askCategories asks about each text once. Neither amounts nor days are sent.
func (w *world) askCategories(in *imported, out *asked) error {
	c, err := w.compare(in)
	if err != nil {
		return err
	}
	var rows []importai.SuggestionInput
	for _, v := range c.verdicts {
		text := words(v.said.Text)
		_, proposed := w.category[v.line.ProposedID]
		if v.unfiled() && !proposed && text != "" && !slices.Contains(out.texts, text) && len(rows) < importai.MaxSuggestionItems {
			rows = append(rows, importai.SuggestionInput{Index: len(rows), Description: text})
			out.texts = append(out.texts, text)
		}
	}
	if len(rows) == 0 || len(out.categories) == 0 {
		return nil
	}
	messages, schema, err := importai.CategoryMessages(rows, out.categories, nil)
	if err != nil {
		return err
	}
	out.Schema, out.Instruction, out.Texts = schema, messages[0].Content, messages[1].Content
	return nil
}

func (s service) Offer(ctx context.Context, importID string, ask Ask) (Offer, error) {
	a, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (asked, error) { return s.asking(r, importID, ask) })
	if err != nil {
		return Offer{}, err
	}
	out := Offer{Ask: ask, File: a.Name, Picture: strings.HasPrefix(a.MIME, "image/"), Size: int64(len(a.Data)), Lines: len(a.texts)}
	if ask == AskCategories && len(a.texts) == 0 {
		return out, nil // There is nothing to ask.
	}
	if s.reader == nil {
		out.Blocked = BlockedKey
		return out, nil
	}
	terms, err := s.reader.Terms(ctx, a.Request)
	if err != nil {
		return Offer{}, err
	}
	out.Service, out.Through, out.Cost = terms.Service, terms.Through, terms.Cost
	if out.Blocked, err = s.blocked(ctx, terms); err != nil {
		return Offer{}, err
	}
	if out.Blocked == "" {
		out.Agreed = s.agreed.offer(a.what(terms), s.k.Now())
	}
	return out, nil
}

func (s service) ReadWithService(ctx context.Context, importID string, agreed Agreed) (Outcome, error) {
	if !s.k.Allows(kernel.EditRecords) {
		return Outcome{}, s.k.Actor().Refusal()
	}
	what, ok := s.agreed.use(agreed, s.k.Now())
	if !ok || s.reader == nil {
		return Outcome{}, refuse("", ProblemAgreed)
	}
	var a asked
	var terms Terms
	for _, ask := range []Ask{AskRead, AskCategories} {
		found, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (asked, error) { return s.asking(r, importID, ask) })
		if err != nil {
			continue
		}
		// The service can have been changed in Settings since.
		if now, err := s.reader.Terms(ctx, found.Request); err == nil && found.what(now) == what {
			a, terms = found, now
			a.Request.To = now.To
		}
	}
	if a.in == nil {
		return Outcome{}, refuse("", ProblemAgreed)
	}
	if terms.Blocked != "" { // since it was offered
		return Outcome{}, refuse("file", terms.Blocked.problem(), a.Name)
	}
	answer, err := s.send(ctx, a, terms)
	if err != nil {
		return Outcome{}, err
	}
	out := Outcome{ImportID: importID}
	out.Receipt, err = s.change(ctx, "documents.read-with-service", importID, func(tx *kernel.Tx, in *imported) error {
		if a.Ask == AskCategories {
			return a.categorize(tx, in, answer)
		}
		if !in.Unread {
			return refuse("", ProblemAgreed) // It was read meanwhile.
		}
		return s.understand(tx, in, answer, a)
	})
	if err != nil {
		return Outcome{}, err
	}
	return out, nil
}

// notRead returns why a service gave no answer.
func notRead(ctx context.Context, err error, file string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for kind, code := range map[error]string{
		ErrOffline: ProblemOffline, ErrKey: ProblemKey, ErrCredit: ProblemCredit, ErrBusy: ProblemBusy, ErrSettings: ProblemSettings,
	} {
		if errors.Is(err, kind) {
			return refuse("file", code, file)
		}
	}
	return refuse("file", ProblemService, file)
}

// problem is why a request is not sent any more.
func (b Blocked) problem() string {
	switch b {
	case BlockedLimit:
		return ProblemLimit
	case BlockedCost:
		return ProblemCost
	case BlockedPrice:
		return ProblemPrice
	case BlockedOffline:
		return ProblemOffline
	case BlockedRefused:
		return ProblemKey
	}
	return ProblemSettings // there is no key, or AI is off
}

// categorize sets the categories that a service suggests, where there is still none.
func (a asked) categorize(tx *kernel.Tx, in *imported, answer string) error {
	suggestions, err := importai.DecodeCategorySuggestions(answer, len(a.texts), a.categories)
	if err != nil {
		return refuse("file", ProblemAnswer, a.Name)
	}
	w, err := readWorld(tx, tx.Now())
	if err != nil {
		return err
	}
	c, err := w.compare(in)
	if err != nil {
		return err
	}
	named := map[string]string{}
	for _, one := range suggestions {
		named[a.texts[one.Index]] = one.Category
	}
	for _, v := range c.verdicts {
		if id := w.categoryNamed(named[words(v.said.Text)], v.said.Amount); id != "" && v.unfiled() {
			v.line.ProposedID = id
		}
	}
	return nil
}

// understand takes what a service read in a file as the lines of the import.
func (s service) understand(tx *kernel.Tx, in *imported, answer string, a asked) error {
	document, err := importai.DecodeDocument(answer, a.categories)
	if err != nil || len(document.Rows) > limits.Lines {
		return refuse("file", ProblemAnswer, a.Name)
	}
	w, err := readWorld(tx, tx.Now())
	if err != nil {
		return err
	}
	in.Unread, in.lines = false, nil
	if err := kernel.ClearValue(tx, kernel.Values, fileName(in.ID)); err != nil {
		return err
	}
	if document.Receipt || in.PaymentID != "" {
		in.Kind = Receipt
		in.lines = []line{{ID: "1", Number: 1, Purchase: in.receiptOf(w, document)}}
		return nil
	}
	in.Kind = Statement
	in.tableOf(w, document)
	return in.useFormat(tx)
}

// receiptOf is a receipt as a service read it. An amount that cannot be read is 0, and then shows in
// what is open up to the total. Categories named by the service are kept as proposals until accepted.
func (in *imported) receiptOf(w *world, document importai.Document) *purchase {
	p := purchase{Shop: document.Shop, Currency: in.Currency}
	if currency.Valid(document.Currency) {
		p.Currency = document.Currency
	}
	if when, err := time.Parse(time.DateOnly, document.Day); err == nil {
		p.Day = when
	}
	read := func(s string) int64 {
		minor, err := amountmath.Read(s, currency.Decimals(p.Currency), amountmath.Separators{Decimal: '.'})
		if err != nil {
			return 0
		}
		return minor
	}
	for i, row := range document.Rows {
		x := part{ID: "1." + strconv.Itoa(i+1), Text: row.Description, Amount: read(row.Amount)}
		if id := w.categoryNamed(row.Category, -1); id != "" {
			x.ProposedID = id
		}
		p.Parts = append(p.Parts, x)
	}
	if p.Total = read(document.Total); p.Total == 0 {
		if rest, err := p.rest(); err == nil {
			p.Total = -rest // There is no total, so it is the sum of the lines.
		}
	}
	return &p
}

// tableOf keeps the lines that a service read as a table, which is then read like any other. Categories
// named by the service are kept as proposals on each line rather than as a category column of the file.
func (in *imported) tableOf(w *world, document importai.Document) {
	in.Currency = ""
	if currency.Valid(document.Currency) {
		in.Currency = document.Currency
	}
	in.Header, in.Separator = []string{"Date", "Description", "Amount", "Currency"}, '\t'
	for i, row := range document.Rows {
		cells := []string{row.Date, row.Description, row.Amount, cmp.Or(row.Currency, in.Currency)}
		for j := range cells {
			cells[j] = strings.ReplaceAll(cells[j], `"`, "'") // A quote would join columns.
		}
		l := line{ID: strconv.Itoa(i + 1), Number: i + 1, Raw: strings.Join(cells, "\t")}
		if row.Category != "" {
			sign := int64(-1)
			code := cmp.Or(row.Currency, in.Currency)
			if minor, err := amountmath.Read(row.Amount, currency.Decimals(code), amountmath.Separators{Decimal: '.'}); err == nil && minor > 0 {
				sign = 1
			}
			l.ProposedID = w.categoryNamed(row.Category, sign)
		}
		in.lines = append(in.lines, l)
	}
	in.StartRaw, in.EndRaw, in.Printed = document.Start, document.End, true
	if in.Answers == nil {
		in.Answers = map[QuestionKind]string{}
	}
	// The service was told how to write days and amounts, so there is nothing to ask.
	in.Answers[QuestionDecimal], in.Answers[QuestionOrder] = ".", string(statement.MonthDay)
}
