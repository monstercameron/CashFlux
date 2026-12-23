// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	defaultFileModel = "gpt-5.4-mini"
	// answerWithin is how long the service has. A long scanned statement takes a while.
	answerWithin = 3 * time.Minute
)

// fileReader sends a file to the AI service that is set up on this device. The kernel calls it only with
// what a person agreed to for that file. The key stays here.
type fileReader struct{ app *appstate.App }

var _ documents.Reader = fileReader{}

func (f fileReader) model() string {
	if model := f.app.Settings().OpenAIModel; model != "" {
		return model
	}
	return defaultFileModel
}

// picture reports whether a request has one. Another file has pages.
func picture(request documents.Request) bool { return strings.HasPrefix(request.MIME, "image/") }

func (f fileReader) Terms(_ context.Context, request documents.Request) (documents.Terms, error) {
	pr := CurrentPrefs()
	address, _ := aiprovider.Address(f.app.Settings().OpenAIBaseURL) // keyWorks says when it cannot be used
	out := documents.Terms{Service: AIServiceName() + " " + f.model(), Through: documents.OwnKey}
	if BackendAIActive(pr) {
		address = pr.ServerURL
		out.Service, out.Through = address, documents.Server
	}
	out.To = aiprovider.ServiceAt(address, out.Through == documents.Server)
	mime := ""
	if request.Ask == documents.AskRead {
		mime = request.MIME
	}
	if cents, known := importai.EstimateCents(f.model(), mime, len(request.Instruction)+len(request.Texts)+len(request.Schema)); known {
		cost := money.New(cents, "USD")
		out.Cost = &cost
	}
	limit := f.app.AISpendCap()
	switch {
	case AIDisabled(pr),
		out.Through == documents.OwnKey && !f.keyWorks(),
		out.Through == documents.Server && request.Ask == documents.AskRead && !picture(request): // the server takes no files with pages
		out.Blocked = documents.BlockedKey
	case limit > 0 && f.app.AISpendThisMonth().CostUSD >= limit:
		out.Blocked = documents.BlockedLimit
	case !reachable(!onlineReady || onlineAtom.Get(), address):
		out.Blocked = documents.BlockedOffline
	}
	return out, nil
}

// keyWorks reports whether there is a key that was entered for the address in Settings.
func (f fileReader) keyWorks() bool {
	settings := f.app.Settings()
	_, err := aiprovider.Address(settings.OpenAIBaseURL)
	return err == nil && settings.OpenAIKey != "" && !AIKeyWaits(settings.OpenAIKey)
}

func (f fileReader) Send(ctx context.Context, request documents.Request) (string, error) {
	type answer struct {
		text string
		err  error
	}
	answers := make(chan answer, 1)
	model := f.model()
	done := func(text string, usage ai.Usage) {
		f.app.RecordAISpend("import", model, usage)
		answers <- answer{text: text}
	}
	failed := func(why ai.Failure) { answers <- answer{err: sendingError(why)} }
	cancel := f.send(request, model, done, failed)
	late := time.NewTimer(answerWithin)
	defer late.Stop()
	select {
	case got := <-answers:
		return got.text, got.err
	case <-ctx.Done():
		cancel()
		return "", ctx.Err()
	case <-late.C:
		cancel()
		return "", documents.ErrBusy
	}
}

func (f fileReader) send(request documents.Request, model string, done func(string, ai.Usage), failed func(ai.Failure)) func() {
	const answer = "Return the JSON object."
	pr, key, options := CurrentPrefs(), f.app.Settings().OpenAIKey, importai.RequestOptions(model)
	server, token := BackendAIActive(pr), EffectiveServerToken(pr.ServerURL, pr.ServerToken)
	data := "data:" + request.MIME + ";base64," + base64.StdEncoding.EncodeToString(request.Data)
	switch {
	case request.Ask == documents.AskCategories:
		messages := []ai.Message{{Role: "system", Content: request.Instruction}, {Role: "user", Content: request.Texts}}
		if server {
			return ai.AskProxy(request.To, pr.ServerURL, token, model, messages, options.Temperature, done, failed)
		}
		return ai.AskStructured(request.To, key, model, messages, options, "categories", request.Schema, done, failed)
	case picture(request) && server:
		return ai.AskProxyAboutPicture(request.To, pr.ServerURL, token, model, request.Instruction, answer, data, options.Temperature, "document", request.Schema, done, failed)
	case picture(request):
		return ai.AskAboutPicture(request.To, key, model, request.Instruction, answer, data, options, "document", request.Schema, done, failed)
	}
	return ai.AskAboutFile(request.To, key, model, request.Instruction, answer, request.Name, data, options, "document", request.Schema, done, failed)
}
