// SPDX-License-Identifier: MIT

package apphost

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/store"
)

// listening is an AI service that keeps what it is sent.
type listening struct {
	aiService
	sent []aidesk.Talk
}

func (l *listening) Ask(ctx context.Context, request aidesk.Talk, words func(string)) (aidesk.Answer, error) {
	l.sent = append(l.sent, request)
	return l.aiService.Ask(ctx, request, words)
}

const skyQuestion = "why is the sky blue"

// sentByTheExample asks a question in the example household, and returns the request and what the person
// was told that goes along.
func sentByTheExample(t *testing.T, share assistant.Share) (aidesk.Talk, map[assistant.ItemKind]int, store.Dataset) {
	t.Helper()
	service := &listening{aiService: aiService{state: assistant.Ready}}
	app, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(app, Options{AI: service})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Assistant.Ask(t.Context(), assistant.Question{ID: "q", AnswerID: "a", ConversationID: "c", Text: skyQuestion}); err != nil {
		t.Fatal(err)
	}
	seen, err := h.Assistant.Preview(t.Context(), "a", share)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Assistant.Send(t.Context(), assistant.Sending{MessageID: "a", Share: share, Stamp: seen.Stamp}, nil); err != nil {
		t.Fatal(err)
	}
	if len(service.sent) != 1 {
		t.Fatalf("%d requests", len(service.sent))
	}
	named := map[assistant.ItemKind]int{}
	for _, item := range seen.Sends {
		named[item.Kind] = item.Count
	}
	return service.sent[0], named, recordsOf(t, app)
}

// line is an entry of a list in the data. What is not in it is not known here, and fails the test.
type line struct {
	Ref      string   `json:"ref"`
	Name     string   `json:"name"`
	Day      string   `json:"day"`
	Amount   string   `json:"amount"`
	Currency string   `json:"currency"`
	Category string   `json:"category"`
	Account  string   `json:"account"`
	Limit    string   `json:"limit"`
	Spent    string   `json:"spent"`
	Left     string   `json:"left"`
	Until    string   `json:"until"`
	Target   string   `json:"target"`
	Has      string   `json:"has"`
	Month    string   `json:"needs_this_month"`
	By       string   `json:"by"`
	Without  []string `json:"left_out_currencies"`
	Unknown  []string `json:"has_is_unknown_without_a_rate_for"`
}

type sentData struct {
	Today    string `json:"today"`
	Currency string `json:"currency"`
	Totals   []line `json:"totals"`
	Months   []struct {
		From   string `json:"from"`
		To     string `json:"to"`
		Income line   `json:"income"`
		Spent  line   `json:"spent"`
		OnWhat []line `json:"spent_by_category"`
		Part   bool   `json:"not_over_yet"`
	} `json:"months"`
	Categories []string `json:"categories"`
	Budgets    []line   `json:"budgets"`
	Goals      []line   `json:"goals"`
	Accounts   []line   `json:"accounts"`
	Bills      []line   `json:"bills"`
	Payments   []line   `json:"payments"`
}

func dataOf(t *testing.T, request aidesk.Talk) sentData {
	t.Helper()
	read := json.NewDecoder(strings.NewReader(request.Data))
	read.DisallowUnknownFields()
	var data sentData
	if err := read.Decode(&data); err != nil {
		t.Fatalf("something is sent that nobody named: %v", err)
	}
	return data
}

var manyDigits = regexp.MustCompile(`[0-9](?:[ -]*[0-9]){5,}`)

// known is a set of names as they may be sent, without long numbers.
type known map[string]bool

func (k known) add(names ...string) {
	for _, name := range names {
		if name != "" {
			k[manyDigits.ReplaceAllString(name, "…")] = true
		}
	}
}

// categoriesAndPlans are the names that always go along.
func categoriesAndPlans(all store.Dataset) known {
	out := known{}
	for _, c := range all.Categories {
		out.add(c.Name)
	}
	for _, b := range all.Budgets {
		out.add(b.Name)
	}
	for _, g := range all.Goals {
		out.add(g.Name)
	}
	return out
}

// secrets are the names of the household that belong to no list a consent names, by what they are.
func secrets(all store.Dataset) map[string][]string {
	out := map[string][]string{}
	add := func(what string, texts ...string) { out[what] = append(out[what], texts...) }
	for _, m := range all.Members {
		add("a person", m.Name)
		add("an id", m.ID)
	}
	for _, a := range all.Accounts {
		add("a note", a.Notes, a.BeneficiaryNote)
		add("a bank", a.Institution)
		add("the number of an account", a.Mask)
		add("an id", a.ID)
	}
	for _, x := range all.Transactions {
		add("a note", x.Note)
		add("a tag", x.Tags...)
		add("an id", x.ID, x.TransferGroupID, x.SourceDocID)
	}
	for _, b := range all.Budgets {
		add("a note", b.Notes)
		for _, text := range b.PeriodNotes {
			add("a note", text)
		}
		add("an id", b.ID)
	}
	for _, g := range all.Goals {
		add("a note", g.Notes)
		add("an id", g.ID)
	}
	for _, c := range all.Categories {
		add("an id", c.ID)
	}
	for _, r := range all.Recurring {
		add("a provider", r.Provider)
		add("an id", r.ID)
	}
	for _, x := range all.Tasks {
		add("a to-do", x.Title)
		add("a note", x.Notes)
	}
	for _, x := range all.Holdings {
		add("an investment", x.Name, x.Ticker)
	}
	for _, x := range all.Documents {
		add("a file", x.Filename)
	}
	for _, x := range all.Artifacts {
		add("a file", x.Name)
	}
	for _, x := range all.Events {
		add("an event", x.Name)
		add("a note", x.Note)
	}
	for _, x := range all.Workflows {
		add("a workflow", x.Name)
	}
	for _, x := range all.Institutions {
		add("a bank", x.Name)
	}
	return out
}

// payments are the names that go along only when the person allows payments and shops too.
func paymentNames(all store.Dataset) map[string][]string {
	out := map[string][]string{}
	for _, a := range all.Accounts {
		out["an account"] = append(out["an account"], a.Name)
	}
	for _, x := range all.Transactions {
		out["a shop"] = append(out["a shop"], x.Payee, x.Desc)
	}
	for _, r := range all.Recurring {
		out["a bill"] = append(out["a bill"], r.Label)
	}
	return out
}

// has reports whether a text holds a name as a word of its own, whatever its capitals.
func has(text, name string) bool {
	text, name = strings.ToLower(text), strings.ToLower(strings.TrimSpace(name))
	letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; name != ""; {
		at := strings.Index(text[from:], name)
		if at < 0 {
			return false
		}
		start := from + at
		before, after := []rune(text[max(0, start-4):start]), []rune(text[start+len(name):min(len(text), start+len(name)+4)])
		if (len(before) == 0 || !letter(before[len(before)-1])) && (len(after) == 0 || !letter(after[0])) {
			return true
		}
		from = start + 1
	}
	return false
}

// ownWords is what the request says about the household, without the names that may be in it and without
// the words that are the same for everybody.
func ownWords(request aidesk.Talk, allowed known) string {
	names := make([]string, 0, len(allowed))
	for name := range allowed {
		quoted, _ := json.Marshal(name)
		names = append(names, string(quoted))
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(len(b)-len(a), cmp.Compare(a, b)) })
	text := request.Data
	for _, name := range append(names, sentWords...) {
		text = strings.ReplaceAll(text, name, `""`)
	}
	return text
}

// sentWords are the words of the data that no household chose.
var sentWords = []string{`"cash and savings"`, `"bills open until the end of the month"`, `"late bills"`, `"set aside for goals"`,
	`"goals still need this month"`, `"left to spend until the end of the month"`, `"net worth"`, `"without a category"`, `"income"`, `"spent"`,
	`"today":`, `"currency":`, `"totals":`, `"name":`, `"amount":`, `"left_out_currencies":`, `"months":`, `"from":`, `"to":`, `"income":`, `"spent":`,
	`"spent_by_category":`, `"not_over_yet":true`, `"categories":`, `"budgets":`, `"ref":`, `"limit":`, `"left":`, `"until":`, `"goals":`, `"target":`,
	`"has":`, `"has_is_unknown_without_a_rate_for":`, `"needs_this_month":`, `"by":`, `"accounts":`, `"bills":`, `"payments":`, `"day":`, `"category":`, `"account":`}

// holdsNone checks every name of the household against what is sent.
func holdsNone(t *testing.T, text string, names map[string][]string) {
	t.Helper()
	for what, list := range names {
		slices.Sort(list)
		checked := 0
		for _, name := range slices.Compact(list) {
			if strings.TrimSpace(name) == "" {
				continue
			}
			checked++
			if has(text, name) {
				t.Errorf("%s was sent: %q", what, name)
			}
		}
		t.Logf("%s: %d names", what, checked)
	}
}

// fits checks that the other parts of a request are the same for everybody.
func fits(t *testing.T, request aidesk.Talk, all store.Dataset) {
	t.Helper()
	if len(request.Turns) != 1 || request.Turns[0] != (aidesk.Turn{By: assistant.ByPerson, Text: skyQuestion}) {
		t.Errorf("the conversation was sent as %+v", request.Turns)
	}
	tools, err := json.Marshal(request.Tools)
	if err != nil {
		t.Fatal(err)
	}
	people := map[string][]string{"a person": secrets(all)["a person"], "an account": paymentNames(all)["an account"]}
	holdsNone(t, request.Rules+string(tools), people)
}

// With "Totals only" the service gets sums and the names of categories, budgets and goals. No shop, person,
// note or account of the example household is in it.
func TestTotalsOnlyInTheExample(t *testing.T) {
	request, named, all := sentByTheExample(t, assistant.Totals)
	data, allowed := dataOf(t, request), categoriesAndPlans(all)
	if len(data.Accounts)+len(data.Bills)+len(data.Payments) != 0 || named[assistant.ItemAccounts]+named[assistant.ItemBills]+named[assistant.ItemPayments] != 0 {
		t.Errorf("%d accounts, %d bills and %d payments were sent, and %+v announced", len(data.Accounts), len(data.Bills), len(data.Payments), named)
	}
	announced(t, data, named)
	for _, list := range [][]line{data.Budgets, data.Goals} {
		for _, entry := range list {
			if !allowed[entry.Name] {
				t.Errorf("%q was sent as a budget or goal", entry.Name)
			}
		}
	}
	text := ownWords(request, allowed)
	holdsNone(t, text, secrets(all))
	holdsNone(t, text, paymentNames(all))
	fits(t, request, all)
}

// announced checks that the person was told of all lists, with their lengths.
func announced(t *testing.T, data sentData, named map[assistant.ItemKind]int) {
	t.Helper()
	for kind, n := range map[assistant.ItemKind]int{assistant.ItemTotals: len(data.Months), assistant.ItemCategories: len(data.Categories), assistant.ItemBudgets: len(data.Budgets),
		assistant.ItemGoals: len(data.Goals), assistant.ItemAccounts: len(data.Accounts), assistant.ItemBills: len(data.Bills), assistant.ItemPayments: len(data.Payments)} {
		if named[kind] != n {
			t.Errorf("%s: %d were sent, and %d announced", kind, n, named[kind])
		}
	}
}

// With "Payments and shops too" the lists of accounts, bills and payments come on top, with the fields the
// consent names and nothing else of them.
func TestPaymentsAndShopsInTheExample(t *testing.T) {
	request, named, all := sentByTheExample(t, assistant.Detail)
	data, allowed := dataOf(t, request), categoriesAndPlans(all)
	if len(data.Accounts) == 0 || len(data.Bills) == 0 || len(data.Payments) == 0 {
		t.Fatalf("%d accounts, %d bills and %d payments", len(data.Accounts), len(data.Bills), len(data.Payments))
	}
	announced(t, data, named)
	accounts, bills, stored := known{}, known{}, map[string]int{}
	for _, a := range all.Accounts {
		accounts.add(a.Name)
		bills.add(a.Name) // the minimum payment of a card is called like the card
	}
	for _, r := range all.Recurring {
		bills.add(r.Label)
	}
	byID := map[string]domain.Account{}
	for _, a := range all.Accounts {
		byID[a.ID] = a
	}
	shops := known{}
	for _, x := range all.Transactions {
		name := manyDigits.ReplaceAllString(cmp.Or(strings.TrimSpace(x.Payee), strings.TrimSpace(x.Desc)), "…")
		shops.add(name)
		stored[name+" "+x.Date.Format("2006-01-02")+" "+byID[x.AccountID].Name]++
	}
	for _, x := range data.Accounts {
		if !accounts[x.Name] || !reflect.DeepEqual(x, line{Ref: x.Ref, Name: x.Name, Amount: x.Amount, Currency: x.Currency}) {
			t.Errorf("an account was sent as %+v", x)
		}
	}
	for _, x := range data.Bills {
		if !bills[x.Name] || x.Account != "" && !accounts[x.Account] || !reflect.DeepEqual(x, line{Name: x.Name, Day: x.Day, Amount: x.Amount, Currency: x.Currency, Account: x.Account}) {
			t.Errorf("a bill was sent as %+v", x)
		}
	}
	for i, x := range data.Payments {
		if x.Ref != "p"+strconv.Itoa(i+1) || stored[x.Name+" "+x.Day+" "+x.Account] == 0 || x.Category != "" && !allowed[x.Category] ||
			!reflect.DeepEqual(x, line{Ref: x.Ref, Name: x.Name, Day: x.Day, Amount: x.Amount, Currency: x.Currency, Category: x.Category, Account: x.Account}) {
			t.Errorf("a payment was sent as %+v", x)
		}
	}
	for _, more := range []known{accounts, bills, shops} {
		for name := range more {
			allowed[name] = true
		}
	}
	holdsNone(t, ownWords(request, allowed), secrets(all))
	fits(t, request, all)
}
