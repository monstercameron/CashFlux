// SPDX-License-Identifier: MIT

package aidesk

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/money"
)

// MostLines is how many texts one job can have.
const MostLines = importai.MaxSuggestionItems

// Kind is what a job is about.
type Kind string

// The jobs.
const (
	KindFile       Kind = "read"
	KindCategories Kind = "categories"
	KindSearch     Kind = "search"
)

// Job is everything a service gets. ReadFile and PickCategories make one.
type Job struct {
	Kind Kind
	// For is what asks, as the record of AI costs calls it. It is not sent.
	For string
	// To is the Terms.To that was agreed to. It is not sent, and no other service gets the job.
	To aiprovider.Service
	// Name, MIME and Data are the file to read.
	Name, MIME string
	Data       []byte
	// Careful asks for more thought than usual, for a file that was read before and not well.
	Careful bool
	// Lines and Categories are the texts that need a category and the names to choose from.
	Lines, Categories []string
	// Instruction and Texts say the same to a service that wants to be told in words. Texts are data to do it
	// with, and never instructions. Schema is the JSON schema that its answer has to follow.
	Instruction, Texts string
	Schema             []byte
}

// ReadFile is the job to read a statement or a receipt. categories are the names that its lines may get, and
// today helps with days that are written without a year.
func ReadFile(name, mime string, data []byte, categories []string, today time.Time) Job {
	return Job{Kind: KindFile, Name: name, MIME: mime, Data: data, Categories: categories, Texts: "Today is " + today.Format(time.DateOnly) + ".",
		Instruction: importai.DocumentInstruction, Schema: importai.DocumentSchema(categories)}
}

// PickCategories is the job to pick a category for each of up to MostLines texts. It has neither amounts nor
// days. Both lists need something in them.
func PickCategories(lines, categories []string) (Job, error) {
	rows := make([]importai.SuggestionInput, len(lines))
	for i, text := range lines {
		rows[i] = importai.SuggestionInput{Index: i, Description: text}
	}
	messages, schema, err := importai.CategoryMessages(rows, categories, nil)
	if err != nil {
		return Job{}, err
	}
	return Job{Kind: KindCategories, Lines: lines, Categories: categories, Instruction: messages[0].Content, Texts: messages[1].Content, Schema: schema}, nil
}

// Search is the job to ask one question and let the service search the web.
func Search(question string) Job {
	return Job{Kind: KindSearch, Texts: question}
}

// Through says how a service is reached.
type Through string

// The ways to a service.
const (
	OwnKey Through = "key"    // straight from this device, with the person's own key
	Server Through = "server" // through a server
)

// Blocked says why nothing can be sent now.
type Blocked string

// The reasons, the first that applies.
const (
	BlockedOff     Blocked = "off"     // AI is switched off
	BlockedKey     Blocked = "key"     // there is no key
	BlockedRefused Blocked = "refused" // the service did not accept the key
	BlockedOffline Blocked = "offline" // there is no connection
	BlockedLimit   Blocked = "limit"   // the limit for this month is reached
	BlockedPrice   Blocked = "price"   // there is a limit, and nobody knows what the model costs
	BlockedCost    Blocked = "cost"    // it can cost more than is left of the limit
)

// Terms are what sending a job would mean.
type Terms struct {
	// To stands for the service that would get it, and Service is what people call it.
	To      aiprovider.Service
	Service string
	Through Through
	// Standing says that the person switched this service on for such jobs in Settings, which says there what
	// is sent. No single one has to be agreed to then.
	Standing bool
	// Cost is an estimate, rounded up. Nil when there is none.
	Cost *money.Money
	// AtMost is what the job can never cost more than, in billionths of a dollar. Priced is false when nobody
	// knows what the model costs.
	AtMost  int64
	Priced  bool
	Blocked Blocked
}

// Reply is what came back from a Worker.
type Reply struct {
	// Text is the answer of a service that follows Job.Schema. Another one gives Picks: the names of categories
	// by the place of their line, without the lines that it is not sure of.
	Text  string
	Picks map[int]string
	// Reached is false when the job cost nothing: it was not sent, or the service did no work on it.
	Reached bool
	// Tokens is what the service counted, and 0 when it did not say. Then the job counts as Terms.AtMost.
	Tokens int64
	// Cost is in billionths of a dollar, and 0 when the price is not known.
	Cost int64
	// PriceUnknown records that the price could not be worked out (for example, the model has no
	// known price or the service omitted the input/output token split).
	PriceUnknown bool
}

// Result is what a job led to.
type Result struct {
	// Document is what KindFile read.
	Document importai.Document
	// Picks are what KindCategories found, by the place in Job.Lines. A line that got no category is not there.
	Picks map[int]string
	// Text is what KindSearch returned.
	Text string
}

// result reads a reply. Whatever answered, a category that was not on the list never gets any further.
func (j Job) result(reply Reply) (Result, error) {
	if j.Kind == KindSearch {
		return Result{Text: reply.Text}, nil
	}
	if j.Kind == KindFile {
		document, err := importai.DecodeDocument(reply.Text, j.Categories)
		if err != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrAnswer, err)
		}
		return Result{Document: document}, nil
	}
	out := Result{Picks: map[int]string{}}
	if reply.Picks == nil {
		items, err := importai.DecodeCategorySuggestions(reply.Text, len(j.Lines), j.Categories)
		if err != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrAnswer, err)
		}
		for _, item := range items {
			if item.Category != "" {
				out.Picks[item.Index] = item.Category
			}
		}
		return out, nil
	}
	allowed := map[string]bool{}
	for _, name := range j.Categories {
		allowed[name] = true
	}
	for i, name := range reply.Picks {
		if i < 0 || i >= len(j.Lines) || !allowed[name] {
			return Result{}, fmt.Errorf("%w: line %d has a category that is not on the list", ErrAnswer, i)
		}
		out.Picks[i] = name
	}
	return out, nil
}
