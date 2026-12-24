// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// Today is Wednesday, March 18, 2026.
func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func account(id, name string, kind domain.AccountType, opening money.Money) domain.Account {
	class := domain.ClassAsset
	if kind == domain.TypeCreditCard {
		class = domain.ClassLiability
	}
	return domain.Account{ID: id, Name: name, Currency: opening.Currency, Class: class, Type: kind, OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, OpeningBalance: opening, BalanceAsOf: day(3, 17)}
}

func pay(id string, on time.Time, shop, category string, minor int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "chk", Date: on, Payee: shop, Desc: shop, CategoryID: category, Amount: usd(minor), Reviewed: true}
}

// feastAgain is the payment "feast" once more, from a statement of the bank.
func feastAgain() domain.Transaction {
	again := pay("feast-2", day(3, 14), "Fishmonger", "food", -20000)
	again.SourceDocID = "statement"
	return again
}

// fakeService is the AI service of a test.
type fakeService struct {
	connection aidesk.Connection
	// unknown is why nobody can say how it stands.
	unknown error
	asked   []aidesk.Talk
	// answer is what it says, once for each request; the last one stays.
	answer func(ctx context.Context, request aidesk.Talk, words func(string)) (aidesk.Answer, error)
}

func (s *fakeService) Connection(context.Context) (aidesk.Connection, error) {
	return s.connection, s.unknown
}

func (s *fakeService) Ask(ctx context.Context, request aidesk.Talk, words func(string)) (aidesk.Answer, error) {
	s.asked = append(s.asked, request)
	return s.answer(ctx, request, words)
}

func says(text string, calls ...aidesk.Call) func(context.Context, aidesk.Talk, func(string)) (aidesk.Answer, error) {
	return func(_ context.Context, _ aidesk.Talk, words func(string)) (aidesk.Answer, error) {
		words(text)
		return aidesk.Answer{Text: text, Calls: calls, Counted: true, In: 1000, Out: 100}, nil
	}
}

func call(tool, input string) aidesk.Call {
	return aidesk.Call{Tool: tool, Input: json.RawMessage(input)}
}

// home is a household with four months behind it.
type home struct {
	*kerneltest.Fixture
	API
	service *fakeService
	made    []Planned
	refuse  error
	told    []string
	// keep happens when a helper wants everything on the device.
	keep   func() error
	afford func(money.Money, time.Time) Afforded
	health Health
}

func household(t *testing.T, options ...func(*kernel.Config)) *home {
	t.Helper()
	h := &home{Fixture: kerneltest.New(t, options...), service: &fakeService{answer: says("You spent $400.")}}
	h.service.connection = aidesk.Connection{State: Ready, Name: "OpenAI", Address: "https://api.openai.com/v1", Model: "small", Price: &aidesk.Price{In: 100, Out: 1000}}
	h.afford = func(price money.Money, _ time.Time) Afforded {
		return Afforded{State: AffordFits, Left: usd(100000 - price.Amount), Until: day(3, 31)}
	}
	h.API = NewWith(h.Kernel, Outside{
		Talker: h.service,
		Afford: func(_ context.Context, price money.Money, month time.Time) (Afforded, error) {
			return h.afford(price, month), nil
		},
		Health: func(context.Context) (Health, error) { return h.health, nil },
		Make: func(ctx context.Context, c Planned) error {
			if h.refuse != nil {
				return h.refuse
			}
			h.made = append(h.made, c)
			_, err := h.Do(ctx, kernel.Command{Name: "test.make", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Tasks, domain.Task{ID: c.ID, Title: c.Name, Status: domain.StatusOpen})
			}})
			return err
		},
		Tell: func(_ context.Context, id string, count int, first Fact) error {
			h.told = append(h.told, id)
			return nil
		},
		Keep: func(context.Context) error {
			if h.keep == nil {
				return nil
			}
			return h.keep()
		},
	})
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("chk", "Everyday", domain.TypeChecking, usd(500000)),
		account("sav", "Rainy day 12345678", domain.TypeSavings, usd(200000)), account("visa", "Blue card", domain.TypeCreditCard, usd(30000)))
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense}, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
	for month := time.Month(0); month <= 3; month++ {
		id := day(month, 1).Format("0601")
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("in-"+id, day(month, 1), "Work", "pay", 300000), pay("rent-"+id, day(month, 2), "Landlord", "rent", -100000),
			pay("food-"+id, day(month, 5), "Corner shop", "food", -20000))
	}
	feast := pay("feast", day(3, 14), "Fishmonger", "food", -20000)
	feast.Source = domain.TxnSourceManual
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feast)
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "b-food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(50000), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID})
	kerneltest.Seed(t, h.Fixture, kernel.Goals, domain.Goal{ID: "g-trip", Name: "Trip", TargetAmount: usd(120000), CurrentAmount: usd(0), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: "power", Label: "Power", Amount: usd(-8000), Cadence: domain.CadenceMonthly, NextDue: day(3, 25), AccountID: "chk"})
	h.set(t, func(s *settings.Settings) {
		s.BaseCurrency, s.FXRates = "USD", currency.Quotes(map[string]float64{"EUR": 1.25})
	})
	return h
}

func (h *home) do(t *testing.T, plan func(tx *kernel.Tx) error) {
	t.Helper()
	if _, err := h.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: plan}); err != nil {
		t.Fatal(err)
	}
}

func (h *home) set(t *testing.T, change func(*settings.Settings)) {
	t.Helper()
	h.do(t, func(tx *kernel.Tx) error {
		now, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		change(&now)
		return kernel.PutSettings(tx, now)
	})
}

func (h *home) value(t *testing.T, space kernel.Keyspace, name, text string) {
	t.Helper()
	h.do(t, func(tx *kernel.Tx) error { return kernel.SetValue(tx, space, name, text) })
}

// put asks a question in a conversation, and returns the answer of the device.
func (h *home) put(t *testing.T, conversation, id, text string) (Message, Asked) {
	t.Helper()
	asked := must(h.Ask(t.Context(), Question{ID: id, AnswerID: id + "-a", ConversationID: conversation, Text: text}))(t)
	return h.message(t, conversation, id+"-a"), asked
}

func (h *home) message(t *testing.T, conversation, id string) Message {
	t.Helper()
	all := must(h.Conversation(t.Context(), conversation))(t).Messages
	at := slices.IndexFunc(all, func(m Message) bool { return m.ID == id })
	if at < 0 {
		t.Fatalf("no message %q in %+v", id, all)
	}
	return all[at]
}

// send looks at what is sent and sends it.
func (h *home) send(t *testing.T, id string, share Share) Message {
	t.Helper()
	p := must(h.Preview(t.Context(), id, share))(t)
	return must(h.Send(t.Context(), Sending{MessageID: id, Share: share, Stamp: p.Stamp}, nil))(t)
}

func refused(t *testing.T, err error, code string) kernel.Problem {
	t.Helper()
	p := codeOf(err)
	if p == nil || p.Code != code {
		t.Fatalf("%v instead of %s", err, code)
	}
	return *p
}

func kinds(facts []Fact) []FactKind { return mapped(facts, func(f Fact) FactKind { return f.Kind }) }

func isError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%v instead of %v", err, want)
	}
}
