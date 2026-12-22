// SPDX-License-Identifier: MIT

package help

import "slices"

// The topics that are more than a list of questions.
const (
	topicStart = "start"
	topicKeys  = "keys"
)

// topic is a part of the page. Its id is in the address.
type topic struct {
	id        string
	questions []question
}

// question is one the page answers. Its id is in the address, so other pages can link to it, and it
// names the messages: web.help.<id>.q, .a for the answer and .words for what people may type.
type question struct {
	id    string
	links []link
}

// link is a way from an answer to the place it is about.
type link struct{ label, href string }

const github = "https://github.com/monstercameron/CashFlux"

func (t topic) title() string    { return "web.help." + t.id }
func (t topic) about() string    { return "web.help." + t.id + ".in" }
func (q question) title() string { return "web.help." + q.id + ".q" }
func (q question) text() string  { return "web.help." + q.id + ".a" }
func (q question) words() string { return "web.help." + q.id + ".words" }

var topics = []topic{
	{topicStart, []question{
		{"begin", []link{{"setup", "/setup"}, {"import", "/documents?open=new"}}},
		{"spend", []link{{"sum", "/?open=sum"}}},
		{"pages", []link{{"home", "/"}, {"budgets", "/budgets"}, {"reports", "/reports"}, {"networth", "/networth"}, {"planning", "/planning"}}},
		{"sample", []link{{"setup", "/setup"}}},
	}},
	{"money", []question{
		{"import", []link{{"import", "/documents?open=new"}}},
		{"balance", []link{{"balances", "/accounts?open=confirm"}}},
		{"move", []link{{"move", "/accounts?open=transfer"}}},
		{"twice", []link{{"duplicates", "/duplicates"}}},
		{"currency", []link{{"rates", "/settings?view=currencies"}}},
	}},
	{"plan", []question{
		{"budget", []link{{"addBudget", "/budgets?open=new"}}},
		{"over", []link{{"budgets", "/budgets"}}},
		{"bill", []link{{"bills", "/recurring"}}},
		{"goal", []link{{"addGoal", "/goals?open=new"}}},
	}},
	{"household", []question{
		{"someone", []link{{"addPerson", "/household?open=new"}}},
		{"whose", []link{{"accounts", "/accounts"}, {"household", "/household"}}},
		{"role", []link{{"household", "/household"}}},
		{"device", []link{{"sync", "/settings?view=cloud"}, {"plans", "/plans"}}},
	}},
	{"data", []question{
		{"where", []link{{"about", "/about"}}},
		{"backup", []link{{"backup", "/settings?view=data"}}},
		{"undo", []link{{"activity", "/activity"}}},
		{"passcode", []link{{"files", "/settings?view=data"}}},
		{"assistant", []link{{"assistant", "/assistant"}, {"automations", "/assistant?view=automations"}}},
		{"changes", []link{{"assistant", "/assistant"}}},
		{"offline", nil},
		{"erase", []link{{"erase", "/settings?view=erase"}}},
	}},
	{topicKeys, nil},
	{"report", []question{
		{"bug", []link{{"report", github + "/issues/new/choose"}, {"reported", github + "/issues"}}},
		{"security", []link{{"private", github + "/security/advisories/new"}}},
	}},
}

// common are the questions that stand open above the topics: the first three subjects of the list
// that earlier versions of the app had.
var common = []string{"where", "import", "budget"}

// keysFound is what a search for the keys finds. The topic itself has a list instead.
var keysFound = question{topicKeys, []link{{"keys", "/help?view=keys"}}}

// topicByID returns nil for an id there is no topic of.
func topicByID(id string) *topic {
	if i := slices.IndexFunc(topics, func(t topic) bool { return t.id == id }); i >= 0 {
		return &topics[i]
	}
	return nil
}

// topicOf returns the topic a question belongs to, or nil.
func topicOf(questionID string) *topic {
	for i := range topics {
		if topics[i].place(questionID) >= 0 {
			return &topics[i]
		}
	}
	return nil
}

// questionByID returns a question that is there.
func questionByID(id string) question {
	topic := topicOf(id)
	return topic.questions[topic.place(id)]
}

// place is where a question stands in its topic, or -1.
func (t topic) place(questionID string) int {
	return slices.IndexFunc(t.questions, func(q question) bool { return q.id == questionID })
}
