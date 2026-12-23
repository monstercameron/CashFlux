// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/aiservice"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
)

const defaultFileModel = "gpt-5.4-mini"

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
	cost, err := aiservice.CostOf(request, f.model())
	if err != nil {
		return out, err
	}
	out.Cost, out.AtMost, out.Priced = cost.About, cost.AtMost, cost.Priced
	switch {
	case AIDisabled(pr):
		out.Blocked = documents.BlockedOff
	case out.Through == documents.OwnKey && !f.keyWorks(),
		out.Through == documents.Server && request.Ask == documents.AskRead && !picture(request): // the server takes no files with pages
		out.Blocked = documents.BlockedKey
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

func (f fileReader) Send(ctx context.Context, request documents.Request) (documents.Reply, error) {
	pr, model := CurrentPrefs(), f.model()
	asked, err := aiservice.AskedFor(request, f.app.Settings().OpenAIKey, model)
	if err != nil {
		return documents.Reply{}, err
	}
	return aiservice.WaitFor(ctx, model, func(done func(string, ai.Usage), failed func(ai.Failure)) func() {
		if !BackendAIActive(pr) {
			return aiservice.AskFile(asked, done, failed)
		}
		token, warm := EffectiveServerToken(pr.ServerURL, pr.ServerToken), asked.Options.Temperature
		if asked.Picture != "" {
			return ai.AskProxyAboutPicture(request.To, pr.ServerURL, token, model, asked.Instruction, asked.Text, asked.Picture, warm, asked.SchemaName, asked.Schema, done, failed)
		}
		messages := []ai.Message{{Role: ai.RoleSystem, Content: asked.Instruction}, {Role: ai.RoleUser, Content: asked.Text}}
		return ai.AskProxy(request.To, pr.ServerURL, token, model, messages, warm, done, failed)
	})
}
