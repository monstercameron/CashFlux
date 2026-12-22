// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"encoding/base64"
	"errors"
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
	out := documents.Terms{Service: AIServiceName() + " " + f.model(), Through: documents.OwnKey}
	if BackendAIActive(pr) {
		out.Service, out.Through = pr.ServerURL, documents.Server
	}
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
	case onlineReady && !onlineAtom.Get():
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
	failed := func(message string) { answers <- answer{err: sendingError(message)} }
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
		return "", documents.ErrOffline
	}
}

func (f fileReader) send(request documents.Request, model string, done func(string, ai.Usage), failed func(string)) func() {
	const answer = "Return the JSON object."
	pr, key, options := CurrentPrefs(), f.app.Settings().OpenAIKey, importai.RequestOptions(model)
	server, token := BackendAIActive(pr), EffectiveServerToken(pr.ServerToken)
	data := "data:" + request.MIME + ";base64," + base64.StdEncoding.EncodeToString(request.Data)
	switch {
	case request.Ask == documents.AskCategories:
		messages := []ai.Message{{Role: "system", Content: request.Instruction}, {Role: "user", Content: request.Texts}}
		if server {
			return ai.SendProxyChat(pr.ServerURL, token, model, messages, options.Temperature, done, failed)
		}
		return ai.SendStructuredChat(key, model, messages, options, "categories", request.Schema, done, failed)
	case picture(request) && server:
		return ai.SendProxyStructuredVisionChat(pr.ServerURL, token, model, request.Instruction, answer, data, options.Temperature, "document", request.Schema, done, failed)
	case picture(request):
		return ai.SendStructuredVisionChatWithOptions(key, model, request.Instruction, answer, data, options, "document", request.Schema, done, failed)
	}
	return ai.SendStructuredFileChatWithOptions(key, model, request.Instruction, answer, request.Name, data, options, "document", request.Schema, done, failed)
}

// sendingError sorts the messages of the service by what a person can do about them.
func sendingError(message string) error {
	low := strings.ToLower(message)
	switch {
	case strings.Contains(low, "api key"), strings.Contains(low, "your key"), strings.Contains(low, "token are required"):
		return documents.ErrKey
	case strings.Contains(low, "couldn't reach"), strings.Contains(low, "couldn't start"):
		return documents.ErrOffline
	case strings.Contains(low, "quota"), strings.Contains(low, "rate-limiting"):
		return documents.ErrLimit
	}
	return errors.New(message)
}
