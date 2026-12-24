// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/aiservice"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// aiService reaches the AI service that is set up on this device. The kernel sends it only what a person agreed
// to. The key stays here.
type aiService struct {
	app *appstate.App
	// refused is the key that the service did not accept at the last attempt.
	refused string
}

var _ aidesk.Service = (*aiService)(nil)

func (a *aiService) model() string { return cmp.Or(a.app.Settings().OpenAIModel, ai.DefaultModelID) }

func (a *aiService) Connection(context.Context) (aidesk.Connection, error) {
	pr, saved := CurrentPrefs().Normalize(), a.app.Settings()
	out := aidesk.Connection{State: aidesk.Ready, Model: a.model()}
	price, err := aiservice.PriceOf(out.Model)
	if err != nil {
		return out, err
	}
	out.Price = price
	if BackendAIActive(pr) {
		out.Name, out.Address, out.ByServer = pr.ServerURL, pr.ServerURL, true
	} else if address, err := aiprovider.Address(saved.OpenAIBaseURL); err == nil && saved.OpenAIKey != "" {
		out.Name, out.Address = AIServiceName(), address
	}
	switch {
	case AIDisabled(pr):
		out.State = aidesk.Off
	case out.Name == "":
		out.State = aidesk.NoService
	case !reachable(!onlineReady || onlineAtom.Get(), out.Address):
		out.State = aidesk.Offline
	case !out.ByServer && (AIKeyWaits(saved.OpenAIKey) || a.refused == saved.OpenAIKey):
		out.State = aidesk.KeyRefused
	}
	return out, nil
}

func (a *aiService) Ask(ctx context.Context, talk aidesk.Talk, words func(soFar string)) (aidesk.Answer, error) {
	key := a.app.Settings().OpenAIKey
	answer, err := aiservice.Talk(ctx, talk, a.sender(talk, key), words)
	switch {
	case err == nil:
		a.refused = ""
	case errors.Is(err, aidesk.ErrKey):
		a.refused = key
	}
	return answer, err
}

// sender sends through the household's server when that is how AI is set up, and else to the address in
// Settings.
func (a *aiService) sender(talk aidesk.Talk, key string) aiservice.Sender {
	return func(messages []ai.Message, tools []ai.Tool, piece func(string), done func(ai.Message, ai.Usage), failed func(ai.Failure)) func() {
		pr, effort := CurrentPrefs().Normalize(), a.app.Settings().OpenAIReasoningEffort
		if BackendAIActive(pr) {
			return ai.SendProxyAnswerStreaming(talk.To, pr.ServerURL, EffectiveServerToken(pr.ServerURL, pr.ServerToken), talk.Model, messages, 0, effort, tools, piece, done, failed)
		}
		return ai.SendAnswerStreaming(talk.To, key, talk.Model, messages, 0, effort, tools, talk.Longest, piece, done, failed)
	}
}

// picture reports whether a job has one. Another file has pages.
func picture(job aidesk.Job) bool { return strings.HasPrefix(job.MIME, "image/") }

func (a *aiService) Terms(_ context.Context, job aidesk.Job) (aidesk.Terms, error) {
	pr := CurrentPrefs()
	address, _ := aiprovider.Address(a.app.Settings().OpenAIBaseURL) // keyWorks says when it cannot be used
	out := aidesk.Terms{Service: AIServiceName() + " " + a.model(), Through: aidesk.OwnKey}
	if BackendAIActive(pr) {
		address = pr.ServerURL
		out.Service, out.Through = address, aidesk.Server
	}
	out.To = aiprovider.ServiceAt(address, out.Through == aidesk.Server)
	cost, err := aiservice.CostOf(job, a.model())
	if err != nil {
		return out, err
	}
	out.Cost, out.AtMost, out.Priced = cost.About, cost.AtMost, cost.Priced
	switch {
	case AIDisabled(pr):
		out.Blocked = aidesk.BlockedOff
	case out.Through == aidesk.OwnKey && !a.keyWorks(),
		out.Through == aidesk.Server && job.Kind == aidesk.KindFile && !picture(job): // the server takes no files with pages
		out.Blocked = aidesk.BlockedKey
	case !reachable(!onlineReady || onlineAtom.Get(), address):
		out.Blocked = aidesk.BlockedOffline
	}
	return out, nil
}

// keyWorks reports whether there is a key that was entered for the address in Settings.
func (a *aiService) keyWorks() bool {
	settings := a.app.Settings()
	_, err := aiprovider.Address(settings.OpenAIBaseURL)
	return err == nil && settings.OpenAIKey != "" && !AIKeyWaits(settings.OpenAIKey)
}

func (a *aiService) Send(ctx context.Context, job aidesk.Job) (aidesk.Reply, error) {
	pr, model := CurrentPrefs(), a.model()
	asked, err := aiservice.AskedFor(job, a.app.Settings().OpenAIKey, model)
	if err != nil {
		return aidesk.Reply{}, err
	}
	return aiservice.WaitFor(ctx, model, aiservice.Within(job), func(done func(string, ai.Usage), failed func(ai.Failure)) func() {
		if !BackendAIActive(pr) {
			return aiservice.AskFile(asked, done, failed)
		}
		token, warm := EffectiveServerToken(pr.ServerURL, pr.ServerToken), asked.Options.Temperature
		if asked.Picture != "" {
			return ai.AskProxyAboutPicture(job.To, pr.ServerURL, token, model, asked.Instruction, asked.Text, asked.Picture, warm, asked.SchemaName, asked.Schema, done, failed)
		}
		messages := []ai.Message{{Role: ai.RoleSystem, Content: asked.Instruction}, {Role: ai.RoleUser, Content: asked.Text}}
		return ai.AskProxy(job.To, pr.ServerURL, token, model, messages, warm, done, failed)
	})
}
