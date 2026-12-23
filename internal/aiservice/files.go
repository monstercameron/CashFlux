// SPDX-License-Identifier: MIT

package aiservice

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
)

var _ documents.Reader = (*Service)(nil)

// Asked is what package ai needs to know of a request about a file.
type Asked struct {
	Agreed     aiprovider.Service
	Key, Model string
	// Instruction says what to do. Text goes with it: the texts to sort, or what to answer about a file.
	Instruction, Text string
	// Picture and Name with File are data addresses. Both are empty for a request without a file.
	Picture, Name, File string
	Options             ai.ChatOptions
	SchemaName          string
	Schema              []byte
}

// AskedFor turns a request of the documents area into one of package ai. The answer is held to what the
// cost was worked out with, and the request is sent once.
func AskedFor(request documents.Request, key, model string) (Asked, error) {
	c, err := CostOf(request, model)
	if err != nil {
		return Asked{}, err
	}
	out := Asked{
		Agreed: request.To, Key: key, Model: model, Instruction: request.Instruction, Text: "Return the JSON object.",
		Options: importai.RequestOptions(model), SchemaName: "document", Schema: request.Schema,
	}
	out.Options.Within = 2 * AnswerWithin // whoever asks waits for AnswerWithin, and stops it then
	if c.Priced {
		out.Options.MaxCompletionTokens = int(c.longest) // a model that nobody knows can allow less
	}
	data := "data:" + request.MIME + ";base64," + base64.StdEncoding.EncodeToString(request.Data)
	switch {
	case request.Ask == documents.AskCategories:
		out.Text, out.SchemaName = request.Texts, "categories"
	case strings.HasPrefix(request.MIME, "image/"):
		out.Picture = data
	default:
		out.Name, out.File = request.Name, data
	}
	return out, nil
}

// FileCost is what a request about a file costs.
type FileCost struct {
	// About is rounded up to cents. Nil when the price or the length is not known.
	About *money.Money
	// AtMost is in billionths of a dollar.
	AtMost  int64
	Priced  bool
	longest int64
}

// CostOf works out what a request costs a model.
func CostOf(request documents.Request, model string) (FileCost, error) {
	mime := ""
	if request.Ask == documents.AskRead {
		mime = request.MIME
	}
	size := importai.SizeOf(model, mime, request.Data, len(request.Instruction)+len(request.Texts)+len(request.Schema))
	price, err := PriceOf(model)
	if err != nil || price == nil {
		return FileCost{}, err
	}
	out := FileCost{Priced: true, longest: size.MostOut}
	if out.AtMost, err = importai.Cost(price.In, price.Out, size.MostIn, size.MostOut); err != nil || size.In == 0 {
		return out, err
	}
	about, err := importai.Cost(price.In, price.Out, size.In, size.Out)
	cents := aicost.Cents(about)
	out.About = &cents
	return out, err
}

// AnswerOf is a reply with what it cost.
func AnswerOf(text string, used ai.Usage, model string) (documents.Reply, error) {
	out := documents.Reply{Text: text, Reached: true}
	in, answer := int64(max(used.PromptTokens, 0)), int64(max(used.CompletionTokens, 0))
	price, err := PriceOf(model)
	if err != nil {
		return out, err
	}
	if price != nil {
		if out.Cost, err = importai.Cost(price.In, price.Out, in, answer); err != nil {
			return out, err
		}
	}
	out.Tokens, err = money.Add(in, answer)
	return out, err
}

// WhyNotRead sorts the failures of a request about a file by what a person can do about them.
func WhyNotRead(why ai.Failure) error {
	switch why.Cause {
	case ai.CauseKey:
		return documents.ErrKey
	case ai.CauseNotReached:
		return documents.ErrOffline
	case ai.CauseBusy, ai.CauseGaveUp:
		return documents.ErrBusy
	case ai.CauseNoCredit:
		return documents.ErrCredit
	case ai.CauseOff, ai.CauseNotSent, ai.CauseStopped, ai.CauseModel:
		return documents.ErrSettings
	}
	return errors.New(why.Message)
}

// WaitFor makes a request about a file and waits for its answer, but no longer than AnswerWithin.
func WaitFor(ctx context.Context, model string, start func(done func(string, ai.Usage), failed func(ai.Failure)) (cancel func())) (documents.Reply, error) {
	type ending struct {
		answer documents.Reply
		err    error
	}
	ends := make(chan ending, 1)
	cancel := start(func(text string, used ai.Usage) {
		answer, err := AnswerOf(text, used, model)
		ends <- ending{answer, err}
	}, func(why ai.Failure) {
		ends <- ending{documents.Reply{Reached: !why.Free()}, WhyNotRead(why)}
	})
	late := time.NewTimer(AnswerWithin)
	defer late.Stop()
	select {
	case end := <-ends:
		return end.answer, end.err
	case <-ctx.Done():
		cancel()
		return documents.Reply{Reached: true}, ctx.Err()
	case <-late.C:
		cancel()
		return documents.Reply{Reached: true}, documents.ErrBusy
	}
}

// Terms is that of documents.Reader.
func (s *Service) Terms(ctx context.Context, request documents.Request) (documents.Terms, error) {
	c, err := s.Connection(ctx)
	if err != nil {
		return documents.Terms{}, err
	}
	out := documents.Terms{Through: documents.OwnKey}
	switch c.State {
	case assistant.Off:
		out.Blocked = documents.BlockedOff
		return out, nil
	case assistant.NoService:
		out.Blocked = documents.BlockedKey
		return out, nil
	case assistant.KeyRefused:
		out.Blocked = documents.BlockedRefused
	case assistant.Offline:
		out.Blocked = documents.BlockedOffline
	}
	out.To, out.Service = aiprovider.ServiceAt(c.Address, c.ByServer), strings.TrimSpace(c.Name+" "+c.Model)
	cost, err := CostOf(request, c.Model)
	out.Cost, out.AtMost, out.Priced = cost.About, cost.AtMost, cost.Priced
	return out, err
}

// Send is that of documents.Reader. The address and the key are read now, and nothing is sent when the
// address is not that of the service that was agreed to.
func (s *Service) Send(ctx context.Context, request documents.Request) (documents.Reply, error) {
	if err := ctx.Err(); err != nil {
		return documents.Reply{}, err
	}
	if s.access == nil {
		return documents.Reply{}, documents.ErrSettings
	}
	now, err := s.access(ctx)
	if err != nil {
		return documents.Reply{}, err
	}
	asked, err := AskedFor(request, now.Key, now.Model)
	if err != nil {
		return documents.Reply{}, err
	}
	answer, err := WaitFor(ctx, now.Model, func(done func(string, ai.Usage), failed func(ai.Failure)) func() {
		return s.send.file(asked, done, failed)
	})
	if err == nil || errors.Is(err, documents.ErrKey) {
		s.heard(now.Address, now.Key, err == nil)
	}
	return answer, err
}
