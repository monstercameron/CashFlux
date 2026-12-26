// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// asked is a job for a service with the import it is for.
type asked struct {
	aidesk.Job
	in *imported
}

// what names a job and the service that would get it, so that an agreement holds for nothing else.
func (a asked) what(terms aidesk.Terms) string {
	said := ""
	if a.Kind == aidesk.KindFile {
		said = a.in.touched()
	}
	return hash(a.in.ID, strconv.Itoa(a.in.Readings), said, string(a.Kind), a.Name, a.MIME, string(a.Data), a.Instruction, a.Texts, string(a.Schema), string(terms.To), terms.Service, string(terms.Through))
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
	case ask == AskRead && (in.Unread || in.Held):
		var data []byte
		_, err = readJSON(r, fileName(importID), &data)
		out.Job = aidesk.ReadFile(in.File, in.MIME, data, names, s.k.Now())
		out.Careful = in.Readings > 0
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

// canAsk reports whether a service is set up that could read the file of an import. What else is in the way
// is for the Offer to say.
func (s service) canAsk(ctx context.Context, importID string) bool {
	a, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (asked, error) { return s.asking(r, importID, AskRead) })
	if err != nil {
		return false
	}
	terms, err := s.desk.Terms(ctx, a.Job)
	return err == nil && terms.Blocked != BlockedOff && terms.Blocked != BlockedKey
}

// answered is how many lines a person said something about.
func (in *imported) answered() int {
	n := 0
	for _, l := range in.lines {
		if l.Edit != nil || l.CategoryID != nil || l.Decided != nil || l.Number == 0 {
			n++
		}
	}
	return n
}

// touched stands for everything that people said about the lines and the file. It changes with each answer.
func (in *imported) touched() string {
	said := []any{in.Answers, in.Columns, in.Start, in.End}
	for _, l := range in.lines {
		if l.Edit != nil || l.CategoryID != nil || l.Decided != nil {
			said = append(said, l.ID, l.Edit, l.CategoryID, l.Decided)
		}
	}
	raw, err := json.Marshal(said)
	if err != nil {
		return "" // nothing here can fail to be written
	}
	return hash(string(raw))
}

func (s service) Offer(ctx context.Context, importID string, ask Ask) (Offer, error) {
	a, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (asked, error) { return s.asking(r, importID, ask) })
	if err != nil {
		return Offer{}, err
	}
	out := Offer{Ask: ask, File: a.in.File, Picture: strings.HasPrefix(a.MIME, "image/"), Size: int64(len(a.Data)), Lines: len(a.Lines), Locked: a.in.Locked}
	if ask == AskRead && !a.in.Unread {
		out.Read, out.Lines, out.Answered, out.ReadBy = true, len(a.in.lines), a.in.answered(), a.in.ReadBy
	}
	if ask == AskCategories && len(a.Lines) == 0 {
		return out, nil // There is nothing to ask.
	}
	terms, err := s.desk.Terms(ctx, a.Job)
	if err != nil {
		return Offer{}, err
	}
	out.Service, out.Through, out.Cost, out.Blocked = terms.Service, terms.Through, terms.Cost, terms.Blocked
	if out.Blocked == "" && s.k.Allows(kernel.EditRecords) {
		out.Agreed = Agreed(s.agreed.Offer(a.what(terms), s.k.Now()))
	}
	return out, nil
}

func (s service) ReadWithService(ctx context.Context, importID string, agreed Agreed) (Outcome, error) {
	if !s.k.Allows(kernel.EditRecords) {
		return Outcome{}, s.k.Actor().Refusal()
	}
	if err := ctx.Err(); err != nil {
		return Outcome{}, err
	}
	what, ok := s.agreed.Use(string(agreed), s.k.Now())
	if !ok {
		return Outcome{}, refuse("", ProblemAgreed)
	}
	var a asked
	var terms aidesk.Terms
	for _, ask := range []Ask{AskRead, AskCategories} {
		found, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (asked, error) { return s.asking(r, importID, ask) })
		if err != nil {
			if ctx.Err() != nil {
				return Outcome{}, ctx.Err()
			}
			continue
		}
		// The service can have been changed in Settings since.
		if now, err := s.desk.Terms(ctx, found.Job); err == nil && found.what(now) == what {
			a, terms = found, now
		} else if ctx.Err() != nil {
			return Outcome{}, ctx.Err()
		}
	}
	if a.in == nil {
		return Outcome{}, refuse("", ProblemAgreed)
	}
	answer, err := s.desk.Do(ctx, a.Job, terms)
	if err != nil {
		return Outcome{}, notRead(ctx, err, a.in)
	}
	out := Outcome{ImportID: importID}
	out.Receipt, err = s.change(ctx, "documents.read-with-service", importID, func(tx *kernel.Tx, in *imported) error {
		if a.Kind == aidesk.KindCategories {
			return a.categorize(tx, in, answer.Picks)
		}
		if in.Readings != a.in.Readings || in.touched() != a.in.touched() || !in.Unread && !in.Held {
			return refuse("", ProblemMeanwhile, in.File) // Another answer was first, or somebody answered questions.
		}
		out.Others, err = understand(tx, in, answer.Document, terms.Service)
		return err
	})
	if err != nil {
		return Outcome{}, err
	}
	return out, nil
}

// notRead returns why a service gave no answer.
func notRead(ctx context.Context, err error, in *imported) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	file := in.File
	var refused *aidesk.Refused
	if errors.As(err, &refused) { // since it was offered
		return refuse("file", whyBlocked(refused.Blocked), file)
	}
	for kind, code := range map[error]string{
		aidesk.ErrOffline: ProblemOffline, aidesk.ErrKey: ProblemKey, aidesk.ErrCredit: ProblemCredit, aidesk.ErrBusy: ProblemBusy,
		aidesk.ErrNotSent: ProblemSettings, aidesk.ErrStopped: ProblemSettings, aidesk.ErrModel: ProblemSettings, aidesk.ErrAnswer: ProblemAnswer,
		aidesk.ErrLong: ProblemLong,
	} {
		if errors.Is(err, kind) {
			return refuse("file", code, file)
		}
	}
	if in.Locked && errors.Is(err, aidesk.ErrDeclined) {
		return refuse("file", ProblemLocked, file)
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
