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
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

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

// AskedFor turns a job into one of package ai. The answer is held to what the
// cost was worked out with, and the request is sent once.
func AskedFor(job aidesk.Job, key, model string) (Asked, error) {
	c, err := CostOf(job, model)
	if err != nil {
		return Asked{}, err
	}
	out := Asked{
		Agreed: job.To, Key: key, Model: model, Instruction: job.Instruction, Text: strings.TrimSpace(job.Texts + " Return the JSON object."),
		Options: importai.RequestOptions(model), SchemaName: "document", Schema: job.Schema,
	}
	if job.Careful && out.Options.ReasoningEffort != "" {
		out.Options.ReasoningEffort = "medium"
	}
	out.Options.Within = 2 * Within(job) // whoever asks waits half as long, and stops it then
	if c.Priced {
		out.Options.MaxCompletionTokens = int(c.longest) // a model that nobody knows can allow less
	}
	data := "data:" + job.MIME + ";base64," + base64.StdEncoding.EncodeToString(job.Data)
	switch {
	case job.Kind == aidesk.KindCategories:
		out.Text, out.SchemaName = job.Texts, "categories"
	case strings.HasPrefix(job.MIME, "image/"):
		out.Picture = data
	default:
		out.Name, out.File = job.Name, data
	}
	return out, nil
}

// fileWithin is how long the service has for a file with pages. A year of a busy account is some thousand
// lines to write.
const fileWithin = 10 * time.Minute

// Within is how long the service has for the answer to a job.
func Within(job aidesk.Job) time.Duration {
	if job.Kind == aidesk.KindFile && !strings.HasPrefix(job.MIME, "image/") {
		return fileWithin
	}
	return AnswerWithin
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
func CostOf(job aidesk.Job, model string) (FileCost, error) {
	if job.Kind == aidesk.KindSearch {
		// Web search calls and output length are not bounded ahead of time, so its cost cannot be promised.
		return FileCost{}, nil
	}
	mime := ""
	if job.Kind == aidesk.KindFile {
		mime = job.MIME
	}
	size := importai.SizeOf(model, mime, job.Data, len(job.Instruction)+len(job.Texts)+len(job.Schema))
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
func AnswerOf(text string, used ai.Usage, model string) (aidesk.Reply, error) {
	out := aidesk.Reply{Text: text, Reached: true}
	in, answer := int64(max(used.PromptTokens, 0)), int64(max(used.CompletionTokens, 0))
	price, err := PriceOf(model)
	if err != nil {
		return out, err
	}
	if price == nil {
		out.PriceUnknown = true
	} else {
		if out.Cost, err = importai.Cost(price.In, price.Out, in, answer); err != nil {
			return out, err
		}
	}
	out.Tokens, err = money.Add(in, answer)
	if err == nil && out.Tokens == 0 && used.TotalTokens > 0 {
		out.Tokens = int64(used.TotalTokens)
		out.Cost = 0
		out.PriceUnknown = true
	}
	return out, err
}

// WaitFor makes a request about a file and waits for its answer, but no longer than within.
func WaitFor(ctx context.Context, model string, within time.Duration, start func(done func(string, ai.Usage), failed func(ai.Failure)) (cancel func())) (aidesk.Reply, error) {
	type ending struct {
		answer aidesk.Reply
		err    error
	}
	ends := make(chan ending, 1)
	cancel := start(func(text string, used ai.Usage) {
		answer, err := AnswerOf(text, used, model)
		ends <- ending{answer, err}
	}, func(why ai.Failure) {
		ends <- ending{aidesk.Reply{Reached: !why.Free()}, WhyFailed(why)}
	})
	late := time.NewTimer(within)
	defer late.Stop()
	select {
	case end := <-ends:
		return end.answer, end.err
	case <-ctx.Done():
		cancel()
		return aidesk.Reply{Reached: true}, ctx.Err()
	case <-late.C:
		cancel()
		return aidesk.Reply{Reached: true}, aidesk.ErrBusy
	}
}

// Terms is that of aidesk.Worker.
func (s *Service) Terms(ctx context.Context, job aidesk.Job) (aidesk.Terms, error) {
	if jevs, err := s.jevDoes(ctx, job); err != nil {
		return aidesk.Terms{}, err
	} else if jevs {
		return s.jevTerms(job)
	}
	c, err := s.Connection(ctx)
	if err != nil {
		return aidesk.Terms{}, err
	}
	out := aidesk.Terms{Through: aidesk.OwnKey}
	if c.ByServer {
		out.Through = aidesk.Server
	}
	switch c.State {
	case aidesk.Off:
		out.Blocked = aidesk.BlockedOff
		return out, nil
	case aidesk.NoService:
		out.Blocked = aidesk.BlockedKey
		return out, nil
	case aidesk.KeyRefused:
		out.Blocked = aidesk.BlockedRefused
	case aidesk.Offline:
		out.Blocked = aidesk.BlockedOffline
	}
	out.To, out.Service = aiprovider.ServiceAt(c.Address, c.ByServer), strings.TrimSpace(c.Name+" "+c.Model)
	cost, err := CostOf(job, c.Model)
	out.Cost, out.AtMost, out.Priced = cost.About, cost.AtMost, cost.Priced
	return out, err
}

// Send is that of aidesk.Worker. The address and the key are read now, and nothing is sent when the
// address is not that of the service that was agreed to.
func (s *Service) Send(ctx context.Context, job aidesk.Job) (aidesk.Reply, error) {
	if err := ctx.Err(); err != nil {
		return aidesk.Reply{}, err
	}
	if s.access == nil {
		return aidesk.Reply{}, aidesk.ErrNotSent
	}
	now, err := s.access(ctx)
	if err != nil {
		return aidesk.Reply{}, err
	}
	if job.To == jevService {
		return s.askJev(ctx, job, now.JevKey)
	}
	if job.Kind == aidesk.KindSearch {
		answer, err := WaitFor(ctx, now.Model, Within(job), func(done func(string, ai.Usage), failed func(ai.Failure)) func() {
			return s.send.search(job.To, now.Key, now.Model, job.Texts, done, failed)
		})
		if err == nil || errors.Is(err, aidesk.ErrKey) {
			s.heard(now.Address, now.Key, err == nil)
		}
		return answer, err
	}
	asked, err := AskedFor(job, now.Key, now.Model)
	if err != nil {
		return aidesk.Reply{}, err
	}
	answer, err := WaitFor(ctx, now.Model, Within(job), func(done func(string, ai.Usage), failed func(ai.Failure)) func() {
		return s.send.file(asked, done, failed)
	})
	if err == nil || errors.Is(err, aidesk.ErrKey) {
		s.heard(now.Address, now.Key, err == nil)
	}
	return answer, err
}
