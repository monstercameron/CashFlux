// SPDX-License-Identifier: MIT

package aidesk

import (
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

// State says whether the service can be asked in a conversation. When several hold, the first of the list
// counts.
type State string

// The states of the service.
const (
	NoService    State = "none"    // no key and no server
	Off          State = "off"     // the person switched AI off
	Offline      State = "offline" // no connection
	LimitReached State = "limit"   // the cost of this month is at the limit or above; a Talker never says so
	KeyRefused   State = "key"     // it did not accept the key at the last attempt
	Ready        State = "ready"
)

// Connection is the AI service for conversations as this device reaches it.
type Connection struct {
	State    State
	Name     string
	ByServer bool
	// Address is where a request would go. A preview is out of date when it changes.
	Address, Model string
	// Price is nil when nobody knows what the model costs.
	Price *Price
}

// Price is what a model costs for one token, in billionths of a dollar.
type Price struct{ In, Out int64 }

// Talk is everything that is sent for an answer in a conversation.
type Talk struct {
	// To is the service that it was agreed for. It is not sent, and no other one gets it.
	To aiprovider.Service `json:"-"`

	Model string `json:"model"`
	// Rules are the instructions, and Data the household's figures. Data is never an instruction.
	Rules string `json:"rules"`
	Data  string `json:"data"`
	Turns []Turn `json:"turns"`
	Tools []Tool `json:"tools,omitempty"`
	// Longest is how many tokens the answer may have.
	Longest int `json:"longest"`
}

// Author says who wrote a message.
type Author string

// The authors.
const (
	ByPerson  Author = "person"
	ByDevice  Author = "device" // worked out by CashFlux itself
	ByService Author = "service"
)

// Turn is a message of the conversation.
type Turn struct {
	By   Author `json:"by"`
	Text string `json:"text"`
}

// Tool is something the service may ask for. Input is a JSON schema.
type Tool struct {
	Name  string          `json:"name"`
	Says  string          `json:"says"`
	Input json.RawMessage `json:"input"`
}

// Call is a tool the service asks for.
type Call struct {
	Tool  string
	Input json.RawMessage
}

// Answer is what the service said.
type Answer struct {
	Text  string
	Calls []Call
	// Counted says that the service reported In and Out, the tokens of the request and the answer.
	Counted bool
	In, Out int64
}

// To stands for the service that gets what is sent: for its address, and whether a server is in between. It is
// empty while there is none, and the address cannot be read from it.
func (c Connection) To() aiprovider.Service {
	if c.Address == "" || c.State == Off || c.State == NoService {
		return ""
	}
	return aiprovider.ServiceAt(c.Address, c.ByServer)
}
