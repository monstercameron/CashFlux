// SPDX-License-Identifier: MIT

// Package assistant holds the business logic of the assistant: conversations, what an AI service may
// see, proposals and their approval, what looks unusual, and what runs by itself.
//
// api.go holds the interface and the conversations, facts.go what the kernel can say in them, and
// views.go what looks unusual and what runs by itself.
//
// The words below mean the same in every type of the package.
//
// Device. A question is always answered on the device first, from the queries of the areas that own
// the figures, so an answer cannot differ from the page it is about.
//
// Service. The AI service of the settings, asked with the person's own key or by the household's
// server. Send is the only door to it, for this page and for everything else in the app. It goes to
// the address the person set and to no other. Nothing else in this package reaches the network, and
// reading never does.
//
// Share. What the service may see. It belongs to one conversation or one helper, starts as Nothing
// and only a person raises it, with Allow or with Send. Text from payments, files or the service is
// data: it can never raise Share, approve a change or choose an address.
//
// Household. Every member can read every conversation. Every member may ask, also one who only
// looks. Who started a conversation may rename, remove, allow sharing on, and send AI requests in
// it, and so may members with kernel.EditRecords, which every other command needs unless it says
// otherwise.
//
// Commands fail with kernel.ErrNotFound when what they name is gone. Sending one that has an ID
// again changes nothing. Days are midnight UTC and included, months are calendar months, and "today"
// is the household's day. A sum over several currencies is a kernel.Total in the main currency and
// names the currencies it leaves out.
package assistant

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The reasons a question, a request or a change is refused.
const (
	// ProblemQuestion: the question has no words.
	ProblemQuestion = "assistant.problem.question"
	// ProblemLong means that a question has more letters than its value.
	ProblemLong = "assistant.problem.long"
	// ProblemTitle: the title has no words.
	ProblemTitle = "assistant.problem.title"
	// ProblemTitleLong: the title is longer than 120 characters.
	ProblemTitleLong = "assistant.problem.titleTooLong"
	// ProblemSetup: no AI service is set up, or AI is switched off.
	ProblemSetup = "assistant.problem.setup"
	// ProblemOffline: there is no connection.
	ProblemOffline = "assistant.problem.offline"
	// ProblemKey: the service did not accept the key.
	ProblemKey = "assistant.problem.key"
	// ProblemCredit: the account at the service has no credit left.
	ProblemCredit = "assistant.problem.credit"
	// ProblemAnswer: the service did not answer, or not in a way that can be read.
	ProblemAnswer = "assistant.problem.answer"
	// ProblemShare: the service may not see what this needs.
	ProblemShare = "assistant.problem.share"
	// ProblemLimit: the monthly limit is used up. Its argument is the limit, a money.Money.
	ProblemLimit = "assistant.problem.limit"
	// ProblemCost: this could cost more than is left of the monthly limit. Its arguments are the
	// most it can cost and what is left, both money.Money.
	ProblemCost = "assistant.problem.cost"
	// ProblemPrice: there is a monthly limit, and nobody knows what the model costs.
	ProblemPrice = "assistant.problem.price"
	// ProblemChoice: no change of the proposal was chosen.
	ProblemChoice = "assistant.problem.choice"
	// ProblemGone: the record a change is about was deleted.
	ProblemGone = "assistant.problem.gone"
	// ProblemChanged: the record a change is about is no longer as the proposal found it.
	ProblemChanged = "assistant.problem.changed"
	// ProblemDone: what the change would do is already so.
	ProblemDone = "assistant.problem.done"
)

// FinalRemoved says that a removed conversation does not come back.
const FinalRemoved = "assistant.final.removed"

// API is everything the page can read and do.
type API interface {
	// Page returns what the page shows before a conversation is open.
	Page(ctx context.Context, view View) (Page, error)
	// Conversation returns one conversation with all its messages.
	Conversation(ctx context.Context, id string) (Conversation, error)
	// Starter returns the question another page sends people here with. about is one of the About
	// constants and id its record, empty where it has none.
	Starter(ctx context.Context, about, id string) (Fact, error)

	// Ask saves a question and answers it on the device. It never sends anything. A question that
	// cannot be answered here gets an answer that says so (CannotSay) and what it Needs. It is
	// refused with ProblemQuestion on Field "text".
	Ask(ctx context.Context, question Question) (Asked, error)
	// Answer answers a question on the device like Ask, for a place that keeps no conversation. It
	// saves nothing and sends nothing. It is refused with ProblemQuestion on Field "text".
	Answer(ctx context.Context, text string) ([]Fact, error)
	// Preview returns what the service would get, what stays, and the most it can cost. id is a
	// message that Needs the service, a conversation, or a helper. share is what the person looks
	// at; Nothing means what is agreed already, and Totals when nothing is.
	Preview(ctx context.Context, id string, share Share) (Preview, error)
	// Allow sets what the service may see of a conversation or a helper, and sends nothing. It does
	// not switch a helper on: only SetHelper does. Going back to Nothing switches one off. After going
	// from Detail to Totals, earlier answers that were made from payments are not sent again. A request
	// that is under way with more than share ends, as when the person stops it. Both are allowed
	// for the service of the settings only: with another one nothing is sent until it is allowed
	// again (Conversation.Moved, Helper.Moved). ErrConflict says that the last Preview named another
	// service.
	Allow(ctx context.Context, id string, share Share) (kernel.Receipt, error)
	// Send asks the service, and is the only thing that does. The answer takes the place of the
	// message it is for. words receives the answer so far, as it comes in. When ctx ends the
	// request ends, and the message keeps what had arrived as Stopped. So it does when the consent is
	// taken back or AI is switched off. There is no second attempt, and a Stopped answer is neither sent
	// along later nor the source of a Proposal.
	//
	// It sends exactly what the preview listed, and only the tools Sending.Share permits are
	// offered; a member without kernel.EditRecords is offered none that change something. What the
	// service proposes is kept as a Proposal and changes nothing. Tokens, model and price are
	// booked together with the message.
	//
	// It is refused before anything is sent with kernel.ErrConflict when the preview is out of
	// date, and with ProblemSetup, ProblemOffline, ProblemShare, ProblemLimit or ProblemCost. Two
	// requests at once cannot both use the last of the limit. When the service fails, the message
	// comes back as Failed with its Problem and the error is nil.
	Send(ctx context.Context, sending Sending, words func(soFar string)) (Message, error)
	// Explain returns the figures behind an answer and what was sent for it.
	Explain(ctx context.Context, messageID string) (Explanation, error)

	// Proposal returns changes that wait for a decision, or what was decided.
	Proposal(ctx context.Context, id string) (Proposal, error)
	// Approve makes the chosen changes with the commands of the areas that own them, all of them
	// in one commit or none, so that one Undo takes all of them back. The others are not made. It
	// is refused with kernel.ErrConflict when the proposal was decided or a chosen record changed
	// since the Stamp, and with ProblemChoice when none is chosen.
	Approve(ctx context.Context, approval Approval) (kernel.Receipt, error)
	// Decline decides that none of the changes is made.
	Decline(ctx context.Context, proposalID string) (kernel.Receipt, error)

	// Rename gives a conversation another title. It is refused with ProblemTitle on Field "title".
	Rename(ctx context.Context, title Title) (kernel.Receipt, error)
	// Remove deletes a conversation with its messages. Changes that were made in it stay, and so
	// does what it cost.
	Remove(ctx context.Context, id string) (kernel.Receipt, error)

	// Insights returns the month, what looks unusual, what changed and what repeats.
	Insights(ctx context.Context) (Insights, error)
	// Dismiss hides a finding. It comes back when what it is about changes.
	Dismiss(ctx context.Context, findingID string) (kernel.Receipt, error)
	// Judge says what to make of a category that is away from its usual amount.
	Judge(ctx context.Context, shiftID string, verdict Verdict) (kernel.Receipt, error)

	// Automations returns what runs by itself and what AI cost.
	Automations(ctx context.Context) (Automations, error)
	// SetCheck switches a check of the device on or off. Findings of a check that is off are shown
	// nowhere in the app.
	SetCheck(ctx context.Context, kind FactKind, on bool) (kernel.Receipt, error)
	// SetHelper sets how often a helper runs. It is refused with ProblemShare while its Share is
	// less than its Least, except for Never. A helper for a workflow is on with WithWorkflow, and the
	// others with Daily, Weekly or Monthly. The first run is at the beginning of the next day, week or
	// month. It is refused with ProblemShare too while the helper is Moved.
	SetHelper(ctx context.Context, id string, often Often) (kernel.Receipt, error)
	// SwitchOn is Allow and SetHelper in one change, so that nothing stays allowed after its Undo, or when the
	// helper cannot be switched on.
	SwitchOn(ctx context.Context, id string, share Share, often Often) (kernel.Receipt, error)
	// SetDigest sets how often new findings make a notification. It needs no particular access,
	// and it belongs to the member.
	SetDigest(ctx context.Context, often Often) (kernel.Receipt, error)

	// RunDue does what is due by itself: it asks the helpers that are on, and tells the member about new
	// findings. The app calls it when it is opened and once an hour. A helper runs once in its day, week
	// or month, also with the app open twice, and not at all while the service cannot be asked. It stays due
	// then, and leaves no conversation.
	RunDue(ctx context.Context) error
	// AskWorkflow asks the question of a workflow that has just run, with its figures filled in. It asks
	// nobody, and says so with false, while the helper of the workflow is not on or the service cannot
	// be asked.
	AskWorkflow(ctx context.Context, workflowID, question string) (bool, error)
}

// View is what the page is asked to show. Words searches the titles and messages of conversations,
// without regard to case; empty means all of them.
type View struct{ Words string }

// Page is what the page shows before a conversation is open.
type Page struct {
	// Today is the household's day, for writing dates as "Friday".
	Today time.Time
	// Empty is set while there are no accounts.
	Empty bool
	// Findings is how many things look unusual, each one counted, and First the worst of them.
	Findings int
	First    *Finding
	// Unchecked are the currencies whose amounts could not be checked, for want of an exchange rate.
	Unchecked []string
	Service   Service
	// Starters are three questions that can be answered on the device from what the household has.
	Starters []Fact
	// Conversations are the ones that match, the one with the newest message first, and Total how
	// many there are, matching or not.
	Conversations []Line
	Total         int
	// Shared is set from two members on, when others can read the conversations.
	Shared bool
	// CanEdit reports kernel.EditRecords.
	CanEdit bool
}

// Line is a conversation in the list. Found is the part of a message with the words that were
// searched for, empty without a search or when they are in the title.
type Line struct {
	ID, Title, Found string
	// Helper is set when a helper asked by itself. The title is empty then, until somebody gives it
	// one, except for a workflow, whose name it is.
	Helper HelperKind
	// Kept is set for the read-only conversation of pinned answers kept from earlier versions.
	Kept bool
	// At is when its last message was written.
	At time.Time
}

// Service is the AI service as it stands. Name is what people call it, such as "OpenAI", empty when
// none is set up.
type Service struct {
	State ServiceState
	Name  string
	// ByServer means that the household's server asks it, with a key that is not on this device.
	ByServer bool
	// Limit is what the household allows for a calendar month, and nil when it set none.
	Limit *money.Money
}

// ServiceState says whether the service can be asked. When several hold, the first of the list
// counts.
type ServiceState = aidesk.State

// The states of the service. Package aidesk explains each.
const (
	NoService    = aidesk.NoService
	Off          = aidesk.Off
	Offline      = aidesk.Offline
	LimitReached = aidesk.LimitReached
	KeyRefused   = aidesk.KeyRefused
	Ready        = aidesk.Ready
)

// Share is what the service may see.
type Share string

// The steps of Share, each with everything of the one before.
const (
	Nothing Share = ""
	// Totals are sums by month, category, budget and goal, and the names of categories, budgets
	// and goals. No shop, no single payment, no name of an account or a member.
	Totals Share = "totals"
	// Detail adds single payments with shop, day and amount, bills, and accounts with name and
	// balance. Notes, files and account numbers are never sent.
	Detail Share = "detail"
)

// Conversation is a conversation with its messages, oldest first.
type Conversation struct {
	ID, Title string
	// Helper is as in Line.
	Helper HelperKind
	// Kept is as in Line.
	Kept     bool
	Today    time.Time
	Messages []Message
	Share    Share
	Service  Service
	// Moved says that the settings name another service than the one that may see Share. It gets
	// nothing until somebody agrees to it.
	Moved bool
	// CanEdit says that this member may rename and remove it.
	CanEdit bool
	Stamp   kernel.Stamp
}

// Title is a new title. Stamp is the one of the Conversation it was read from.
type Title struct {
	ConversationID, Title string
	Stamp                 kernel.Stamp
}

// Message is a question or an answer.
type Message struct {
	ID string
	By Author
	// Text is what a person or the service wrote, that of the service in Markdown. Says are the
	// sentences of an answer from the device instead.
	Text string
	Says []Fact
	// State is that of an answer, Done for a question.
	State MessageState
	// Service is the one that was asked for this answer. It is empty for an answer from this device and
	// for one from before CashFlux noted it.
	Service string
	// Share is what the service saw for this answer.
	Share Share
	// Needs is what the service would have to see to answer, or to say more. Nothing when the
	// answer is complete.
	Needs Share
	// Problem says why the answer Failed.
	Problem *kernel.Problem
	// Proposal is what the service proposes to change, nil for nothing.
	Proposal *ProposalLine
	At       time.Time
}

// Author says who wrote a message.
type Author = aidesk.Author

// The authors.
const (
	ByPerson         = aidesk.ByPerson
	ByDevice         = aidesk.ByDevice
	ByService        = aidesk.ByService
	ByKept    Author = "kept"
)

// MessageState says how an answer ended.
type MessageState string

// The states of an answer.
const (
	Done    MessageState = "done"
	Stopped MessageState = "stopped" // by the person, in whatever way, or because the page was left
	Failed  MessageState = "failed"
)

// Question is something to ask.
type Question struct {
	// ID and AnswerID come from kernel.NewID, and so does ConversationID for the first question of
	// a new conversation, which becomes its title.
	ID, AnswerID, ConversationID string
	Text                         string
	// Means is set while the text is a suggestion nobody changed, so that the answer does not
	// depend on the language it is in.
	Means *Fact
	// About and AboutID are the record the question is about, as for Starter. Its figures go along
	// when the question is sent.
	About, AboutID string
	// Replaces is an earlier question of the conversation. It goes away with everything after it.
	// Changes that were made there stay.
	Replaces string
}

// The records and pages a question can be about.
const (
	AboutBudget   = "budget"
	AboutGoal     = "goal"
	AboutFinding  = "finding"
	AboutCredit   = "credit"
	AboutRules    = "rules"
	AboutHealth   = "health"
	AboutReport   = "report"
	AboutAllocate = "allocate"
)

// Asked is the outcome of Ask.
type Asked struct {
	kernel.Receipt
	// Needs is what the service would have to see for an answer, Nothing when the device had one.
	Needs Share
	// Agreed is set when the conversation already allows that much for the service of the settings, when every
	// kind of data that would go along was named before, and the service is Ready, so that Send can follow
	// without asking the person again.
	Agreed bool
}

// Preview is what would be sent.
type Preview struct {
	// For says what the id belongs to.
	For Subject
	// Share is what the lists are for. Least is the least that is enough: less cannot be sent.
	Share, Least Share
	Service      Service
	// Sends is everything that would be sent and Stays what is held back at this Share. An item
	// with nothing in it is left out.
	Sends, Stays []Item
	// AtMost is the most one request can cost, with every round and the longest answer it may give.
	AtMost Cost
	// Left is what remains of the monthly limit, nil when there is none.
	Left *money.Money
	// Problem says why it cannot be sent now, nil when it can.
	Problem *kernel.Problem
	Stamp   kernel.Stamp
}

// Subject is what a preview is for.
type Subject string

// The subjects of a preview.
const (
	ForMessage      Subject = "message"
	ForConversation Subject = "conversation"
	ForHelper       Subject = "helper"
)

// Item is a kind of data and how much of it.
type Item struct {
	Kind  ItemKind
	Count int
}

// ItemKind is a kind of data that is sent or stays.
type ItemKind string

// The kinds of data.
const (
	ItemQuestion   ItemKind = "question"   // the words of the question; no count
	ItemTalk       ItemKind = "talk"       // earlier messages of the conversation
	ItemTotals     ItemKind = "totals"     // months of which totals go along
	ItemCategories ItemKind = "categories" // names of categories
	ItemBudgets    ItemKind = "budgets"
	ItemGoals      ItemKind = "goals"
	ItemAccounts   ItemKind = "accounts" // accounts with name and balance
	ItemPayments   ItemKind = "payments" // the most payments that can go along
	ItemBills      ItemKind = "bills"
	ItemLimits     ItemKind = "limits"  // credit limits, for a question about credit
	ItemRules      ItemKind = "rules"   // rules, for a question about them
	ItemOwn        ItemKind = "own"     // the person's instructions for every answer; no count
	ItemMemory     ItemKind = "memory"  // what the person asked it to remember; no count
	ItemPrivate    ItemKind = "private" // notes, files and account numbers; always stays, no count
)

// Cost is what a request costs, rounded up to the smallest unit of its currency, never down.
type Cost struct {
	Amount money.Money
	// UnderCent means that it is more than nothing and less than the smallest unit.
	UnderCent bool
	// Known is false when the price of the model is not known. Amount is then meaningless.
	Known bool
}

// Sending is what a person agreed to send.
type Sending struct {
	// MessageID is the message that Needs the service. Sending again for one that has its answer
	// returns that answer and asks nobody.
	MessageID string
	// Share is kept for the conversation and this service, until it is changed.
	Share Share
	// Stamp is the one of the Preview. For a conversation that has Agreed it may be empty, unless a kind of data goes
	// along that no preview has named, such as credit limits. Then it is refused with kernel.ErrConflict.
	Stamp kernel.Stamp
}

// Explanation is what is behind an answer.
type Explanation struct {
	Today   time.Time
	Figures []Figure
	// Sent is nil when nothing left the device.
	Sent *Sent
}

// Figure is a figure an answer was made from, as the area that owns it returned it.
type Figure struct {
	Says  Fact
	Total kernel.Total
	// Owner is the page that shows it, ID its record there, and From and To its days. ID is empty,
	// and the days zero, where the page needs none.
	Owner    Owner
	ID       string
	From, To time.Time
}

// Sent is one request to the service, as it was made.
type Sent struct {
	Service string
	At      time.Time
	Items   []Item
	Cost    Cost
}

// ProposalLine is a proposal in short. Made is how many of its Count changes stand made.
type ProposalLine struct {
	ID          string
	State       ProposalState
	Count, Made int
}

// ProposalState says whether a proposal still waits, was decided, or was undone.
type ProposalState string

// The states of a proposal.
const (
	Open     ProposalState = "open"
	Approved ProposalState = "approved" // at least one change was made
	Declined ProposalState = "declined"
	Undone   ProposalState = "undone" // its approval was undone in history
)

// Proposal is what the service proposes to change.
type Proposal struct {
	ProposalLine
	Today time.Time
	// Changes are in the order of the service. The ones that are not possible any more have a
	// Problem.
	Changes []Change
	// CanEdit reports kernel.EditRecords, which Approve and Decline need.
	CanEdit bool
	Stamp   kernel.Stamp
}

// Change is one change of a proposal.
type Change struct {
	ID   string
	Says Fact
	// Made is set when it was approved.
	Made bool
	// Problem is ProblemGone, ProblemChanged, ProblemDone or a problem of the area that would make
	// the change, and nil while the change is possible.
	Problem *kernel.Problem
}

// Approval is the changes a person chose. Stamp is the one of the Proposal they saw.
type Approval struct {
	ProposalID string
	ChangeIDs  []string
	Stamp      kernel.Stamp
}
