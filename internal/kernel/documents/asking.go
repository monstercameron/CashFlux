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

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/statement"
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

// asked is a job for a service with the import it is for.
type asked struct {
	aidesk.Job
	in *imported
}

// what names a job and the service that would get it, so that an agreement holds for nothing else.
func (a asked) what(terms aidesk.Terms) string {
	return hash(a.in.ID, string(a.Kind), a.Name, a.MIME, string(a.Data), a.Instruction, a.Texts, string(a.Schema), string(terms.To), terms.Service, string(terms.Through))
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
	out := asked{in: in}
	var names []string
	for _, c := range w.categories() {
		names = append(names, c.Name)
	}
	switch {
	case ask == AskRead && in.Unread:
		var data []byte
		_, err = readJSON(r, fileName(importID), &data)
		out.Job = aidesk.ReadFile(in.File, in.MIME, data, names)
	case ask == AskCategories && !in.Unread:
		out.Job, err = w.askCategories(in, names)
	default:
		err = refuse("ask", ProblemChoice)
	}
	out.For = spentOn
	return out, err
}

// unfiled reports whether a new line has no category and needs one.
func (v verdict) unfiled() bool {
	return v.state == StateNew && v.plan.CategoryID == "" && !v.plan.HasSplits() && !v.plan.IsTransfer() && !v.plan.ExcludeFromReports
}

// askCategories asks about each text once. Neither amounts nor days are sent. The job has no lines when there
// is nothing to ask.
func (w *world) askCategories(in *imported, names []string) (aidesk.Job, error) {
	c, err := w.compare(in)
	if err != nil {
		return aidesk.Job{}, err
	}
	var lines []string
	for _, v := range c.verdicts {
		text := words(v.said.Text)
		_, proposed := w.category[v.line.ProposedID]
		if v.unfiled() && !proposed && text != "" && !slices.Contains(lines, text) && len(lines) < aidesk.MostLines {
			lines = append(lines, text)
		}
	}
	if len(lines) == 0 || len(names) == 0 {
		return aidesk.Job{Kind: aidesk.KindCategories}, nil
	}
	return aidesk.PickCategories(lines, names)
}

func (s service) Offer(ctx context.Context, importID string, ask Ask) (Offer, error) {
	a, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (asked, error) { return s.asking(r, importID, ask) })
	if err != nil {
		return Offer{}, err
	}
	out := Offer{Ask: ask, File: a.in.File, Picture: strings.HasPrefix(a.MIME, "image/"), Size: int64(len(a.Data)), Lines: len(a.Lines)}
	if ask == AskCategories && len(a.Lines) == 0 {
		return out, nil // There is nothing to ask.
	}
	terms, err := s.desk.Terms(ctx, a.Job)
	if err != nil {
		return Offer{}, err
	}
	out.Service, out.Through, out.Cost, out.Blocked = terms.Service, terms.Through, terms.Cost, terms.Blocked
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
	if !ok {
		return Outcome{}, refuse("", ProblemAgreed)
	}
	var a asked
	var terms aidesk.Terms
	for _, ask := range []Ask{AskRead, AskCategories} {
		found, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (asked, error) { return s.asking(r, importID, ask) })
		if err != nil {
			continue
		}
		// The service can have been changed in Settings since.
		if now, err := s.desk.Terms(ctx, found.Job); err == nil && found.what(now) == what {
			a, terms = found, now
		}
	}
	if a.in == nil {
		return Outcome{}, refuse("", ProblemAgreed)
	}
	answer, err := s.desk.Do(ctx, a.Job, terms)
	if err != nil {
		return Outcome{}, notRead(ctx, err, a.in.File)
	}
	out := Outcome{ImportID: importID}
	out.Receipt, err = s.change(ctx, "documents.read-with-service", importID, func(tx *kernel.Tx, in *imported) error {
		if a.Kind == aidesk.KindCategories {
			return a.categorize(tx, in, answer.Picks)
		}
		if !in.Unread {
			return refuse("", ProblemAgreed) // It was read meanwhile.
		}
		return s.understand(tx, in, answer.Document)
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
	var refused *aidesk.Refused
	if errors.As(err, &refused) { // since it was offered
		return refuse("file", whyBlocked(refused.Blocked), file)
	}
	for kind, code := range map[error]string{
		aidesk.ErrOffline: ProblemOffline, aidesk.ErrKey: ProblemKey, aidesk.ErrCredit: ProblemCredit, aidesk.ErrBusy: ProblemBusy,
		aidesk.ErrNotSent: ProblemSettings, aidesk.ErrStopped: ProblemSettings, aidesk.ErrModel: ProblemSettings, aidesk.ErrAnswer: ProblemAnswer,
	} {
		if errors.Is(err, kind) {
			return refuse("file", code, file)
		}
	}
	if errors.Is(err, aidesk.ErrService) {
		return refuse("file", ProblemService, file)
	}
	return err
}

// whyBlocked says why a request is not sent any more.
func whyBlocked(b Blocked) string {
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
func (a asked) categorize(tx *kernel.Tx, in *imported, picks map[int]string) error {
	w, err := readWorld(tx, tx.Now())
	if err != nil {
		return err
	}
	c, err := w.compare(in)
	if err != nil {
		return err
	}
	named := map[string]string{}
	for i, category := range picks {
		named[a.Lines[i]] = category
	}
	for _, v := range c.verdicts {
		if id := w.categoryNamed(named[words(v.said.Text)], v.said.Amount); id != "" && v.unfiled() {
			v.line.ProposedID = id
		}
	}
	return nil
}

// understand takes what a service read in a file as the lines of the import.
func (s service) understand(tx *kernel.Tx, in *imported, document importai.Document) error {
	if len(document.Rows) > limits.Lines {
		return refuse("file", ProblemAnswer, in.File)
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
