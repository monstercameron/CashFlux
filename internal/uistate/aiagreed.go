// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/browserstore"
)

// aiAgreedKey holds, for each thing that the app asks an AI service for by itself, which service somebody
// agreed to. It stays on this device and outside the household, so that no file and no other device brings
// an agreement along.
const aiAgreedKey = "cashflux:ai-agreed"

// AIQuestions are the questions of workflows, as a feature for AgreeToAI. The others go by their code.
const AIQuestions = "questions"

func aiAgreed() map[string]aiprovider.Service {
	out := map[string]aiprovider.Service{}
	if json.Unmarshal([]byte(browserstore.GetString(aiAgreedKey)), &out) != nil || out == nil {
		return map[string]aiprovider.Service{} // nobody agreed to anything yet
	}
	return out
}

// AgreeToAI notes that a person has just pressed something that lets the app ask the AI service for a feature,
// now and later by itself. It holds for the service that is set now.
func AgreeToAI(feature string, byServer bool) {
	all := aiAgreed()
	service := PressedAI(byServer)
	if service == "" || all[feature] == service {
		return
	}
	all[feature] = service
	if data, err := json.Marshal(all); err == nil {
		browserstore.Set(aiAgreedKey, string(data))
	}
}

// AgreedAI returns the service that somebody agreed to for a feature, and whether it is the one that is set
// now. While it is not, the app asks nobody by itself and waits for the next press.
func AgreedAI(feature string, byServer bool) (service aiprovider.Service, now bool) {
	service = aiAgreed()[feature]
	return service, service != "" && service == PressedAI(byServer)
}

// AIServiceOf is what the page calls the service that gets a request.
func AIServiceOf(byServer bool) string {
	if byServer {
		return CurrentPrefs().Normalize().ServerURL
	}
	return AIServiceName()
}
