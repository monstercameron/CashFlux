// SPDX-License-Identifier: MIT

package settings_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	stored "github.com/monstercameron/CashFlux/internal/settings"
)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

// today is the household's day at kerneltest.Now.
var today = day(time.March, 18)

// host is a device that answers what a test tells it to. What a test does not expect panics.
type host struct {
	settings.Host
	mode     settings.AIMode
	sync     settings.SyncState
	calm     []settings.Finding // found besides
	fails    string             // the name of the query that fails
	answer   string
	question string
	refusal  error
	lacks    error // what the status of sync and of the lock is refused with
}

var errDevice = errors.New("the device does not answer")

func (h *host) err(query string) error {
	if h.fails == query {
		return errDevice
	}
	return nil
}

func (h *host) Service(context.Context) (settings.Service, error) {
	return settings.Service{Mode: h.mode, KeyEnd: "abcd"}, h.err("service")
}

func (h *host) SyncStatus(context.Context) (settings.SyncStatus, error) {
	if h.lacks != nil {
		return settings.SyncStatus{}, h.lacks
	}
	return settings.SyncStatus{State: h.sync}, h.err("sync")
}

func (h *host) LockStatus(context.Context) (settings.LockStatus, error) {
	if h.lacks != nil {
		return settings.LockStatus{}, h.lacks
	}
	return settings.LockStatus{On: true}, h.err("lock")
}

func (h *host) Books(context.Context) (settings.Books, error) {
	return settings.Books{List: make([]settings.Book, 2)}, h.err("books")
}

func (h *host) Outside(context.Context) (settings.Permission, error) {
	return settings.PermissionRefused, h.err("outside")
}

func (h *host) Ask(_ context.Context, question string) (string, error) {
	h.question = question
	return h.answer, h.refusal
}

// household counts in dollars. It has a euro account with 1,000.00 and a card on which it owes
// 200.00, a yen account without a rate, an old pound rate that no account uses, and an archived
// account in francs.
func household(t *testing.T) (*kerneltest.Fixture, settings.API, *host) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Invariants = settings.Invariants() })
	account := func(id, currency string, opening int64) domain.Account {
		return domain.Account{ID: id, Name: id, Currency: currency, Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(opening, currency)}
	}
	card := account("card", "EUR", -20000)
	card.Class, card.Type = domain.ClassLiability, domain.TypeCreditCard
	gone := account("francs", "CHF", 100)
	gone.Archived = true
	home := account("dollars", "USD", 5000)
	home.Custom = map[string]any{"branch": "North"}
	kerneltest.Seed(t, f, kernel.Accounts, home, account("euros", "EUR", 100000), card, account("yen", "JPY", 7000), gone)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "sam", Name: "Sam"}, domain.Member{ID: "alex", Name: "Alex"})
	kerneltest.Seed(t, f, kernel.CustomFields,
		customfields.Def{ID: "f1", EntityType: "account", Key: "branch", Label: "Branch", Type: customfields.TypeSelect, Options: []string{"North", "South", "West"}},
		customfields.Def{ID: "f2", EntityType: "goal", Key: "weight", Label: "Weight", Type: customfields.TypeNumber})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
		ID: "food", Name: "Food", Period: domain.PeriodWeekly, Limit: money.New(30000, "USD"), CategoryID: "food",
		LimitHistory: map[string]int64{"2026-03-15": 30000}, PeriodBoosts: map[string]int64{"2026-03-15": 500},
	})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	f.Store.Write(t, "settings", "app", stored.Settings{
		BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.08, "GBP": 1.27, "CAD": 0}),
		FXUpdatedAt: map[string]time.Time{"EUR": day(time.March, 10), "GBP": day(time.January, 2)}, FlexBudget: 90000,
	})
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"weekStart":"sunday","monthlyIncomeMinor":400000,"serverToken":"secret","later":{"a":1}}`)
	h := &host{mode: settings.AIKey}
	return f, settings.NewWithHost(f.Kernel, h), h
}

func must[T any](t *testing.T, query func(context.Context) (T, error)) T {
	t.Helper()
	value, err := query(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func rateOf(t *testing.T, api settings.API, code string) settings.Rate {
	t.Helper()
	for _, rate := range must(t, api.Currencies).Rates {
		if rate.Code == code {
			return rate
		}
	}
	t.Fatalf("%s is not listed", code)
	return settings.Rate{}
}

func alertOf(t *testing.T, api settings.API, kind settings.AlertKind) settings.AlertRule {
	t.Helper()
	for _, rule := range must(t, api.Alerts).Rules {
		if rule.Kind == kind {
			return rule
		}
	}
	t.Fatalf("%s is not listed", kind)
	return settings.AlertRule{}
}

func fieldOf(t *testing.T, api settings.API, id string) settings.Field {
	t.Helper()
	for _, group := range must(t, api.Fields).Groups {
		for _, field := range group.Fields {
			if field.ID == id {
				return field
			}
		}
	}
	t.Fatalf("field %s is not listed", id)
	return settings.Field{}
}

func editOf(rule settings.AlertRule) settings.AlertEdit {
	return settings.AlertEdit{Kind: rule.Kind, On: rule.On, Limit: rule.Limit, Days: rule.Days, Rhythm: rule.Rhythm, MemberID: rule.MemberID, Stamp: rule.Stamp}
}

// step prepares a command: it reads what a form reads when it opens, and returns the submit.
type step func(t *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error)

// commands are all commands on the household's settings, each with an input that changes something.
var commands = map[string]step{
	"SetRate": func(t *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		edit := settings.RateEdit{RateDraft: settings.RateDraft{Code: "jpy", Worth: "0.0066", Day: today}, Stamp: rateOf(t, api, "JPY").Stamp}
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetRate(ctx, edit) }
	},
	"RemoveRate": func(t *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		stamp := rateOf(t, api, "GBP").Stamp
		return func(ctx context.Context) (kernel.Receipt, error) { return api.RemoveRate(ctx, "GBP", stamp) }
	},
	"SaveProposals": func(t *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		worth, err := money.ParseRate("1.09")
		if err != nil {
			t.Fatal(err)
		}
		all := []settings.Proposal{{Code: "EUR", Worth: worth, Base: "USD", Day: today, Stamp: rateOf(t, api, "EUR").Stamp}}
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SaveProposals(ctx, all) }
	},
	"SetBase": func(t *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		draft := settings.BaseDraft{Code: "EUR"}
		change, err := api.PreviewBase(t.Context(), draft)
		if err != nil && !errors.Is(err, kernel.ErrInvalid) {
			t.Fatal(err)
		}
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetBase(ctx, draft, change.Stamp) }
	},
	"SetWeekStart": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetWeekStart(ctx, settings.WeekMonday) }
	},
	"SetPayday": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetPayday(ctx, day(time.March, 13)) }
	},
	"SetDateStyle": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetDateStyle(ctx, "iso") }
	},
	"AddField": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		draft := settings.FieldDraft{ID: "a0", For: "account", Name: " Opened by ", Kind: settings.FieldText}
		return func(ctx context.Context) (kernel.Receipt, error) { return api.AddField(ctx, draft) }
	},
	"EditField": func(t *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		field := fieldOf(t, api, "f1")
		edit := settings.FieldEdit{FieldDraft: field.FieldDraft, Stamp: field.Stamp}
		edit.Name, edit.Key, edit.Choices = "Office", "office", []string{"North", " South ", "", "South"}
		return func(ctx context.Context) (kernel.Receipt, error) { return api.EditField(ctx, edit) }
	},
	"RemoveField": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		return func(ctx context.Context) (kernel.Receipt, error) { return api.RemoveField(ctx, "f1") }
	},
	"SetLook": func(t *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		look := must(t, api.Appearance).Look
		look.Accent, look.Corners, look.Still, look.Scale = "#3F7FC4", settings.CornersRound, true, 120
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetLook(ctx, look) }
	},
	"SetPageHidden": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetPageHidden(ctx, "debt", true) }
	},
	"SwitchAlert": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		return func(ctx context.Context) (kernel.Receipt, error) {
			return api.SwitchAlert(ctx, settings.AlertBudgets, false)
		}
	},
	"SetAlert": func(t *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		edit := editOf(alertOf(t, api, settings.AlertLow))
		limit := money.New(25000, "USD")
		edit.Limit, edit.MemberID = &limit, "sam"
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetAlert(ctx, edit) }
	},
	"SetQuiet": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		return func(ctx context.Context) (kernel.Receipt, error) {
			return api.SetQuiet(ctx, settings.Quiet{On: true, From: 1320, Until: 420})
		}
	},
	"SetAge": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetAge(ctx, "checking", 90) }
	},
	"SetAILimit": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		limit := money.New(1050, "USD")
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetAILimit(ctx, &limit) }
	},
	"SetAIText": func(_ *testing.T, api settings.API) func(context.Context) (kernel.Receipt, error) {
		text := settings.AIText{Instructions: "Be short.", Facts: []string{"Rent is due on the 1st", "", "rent is due on the 1ST"}}
		return func(ctx context.Context) (kernel.Receipt, error) { return api.SetAIText(ctx, text) }
	},
}

// records is the dataset without the history of commands.
func records(f *kerneltest.Fixture) map[string]map[string]string {
	all := f.Store.Dump()
	delete(all, kernel.History.Table())
	maps.DeleteFunc(all, func(_ string, rows map[string]string) bool { return len(rows) == 0 })
	return all
}

func TestEveryCommand(t *testing.T) {
	for _, name := range slices.Sorted(maps.Keys(commands)) {
		t.Run(name, func(t *testing.T) {
			f, api, _ := household(t)
			before := records(f)
			submit := commands[name](t, api)

			f.Identity.Become(domain.RoleViewer)
			if _, err := submit(t.Context()); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("a viewer got %v", err)
			}
			f.Identity.Become(domain.RoleOwner)
			f.Store.FailCommits(errors.New("disk full"))
			if _, err := submit(t.Context()); err == nil {
				t.Error("the failure was hidden")
			}
			if !reflect.DeepEqual(before, records(f)) {
				t.Fatal("a command that failed changed something")
			}
			f.Store.FailCommits(nil)

			receipt, err := submit(t.Context())
			if err != nil || !receipt.Changed() {
				t.Fatalf("nothing changed: %v", err)
			}
			after := records(f)
			again, err := submit(t.Context())
			if name == "SetBase" { // it is the main currency by now
				if !errors.Is(err, kernel.ErrInvalid) {
					t.Errorf("the second submit got %v", err)
				}
			} else if err != nil || again.Changed() {
				t.Errorf("the second submit changed %d records: %v", len(again.Changes), err)
			}
			if !reflect.DeepEqual(after, records(f)) {
				t.Error("the second submit changed something")
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, records(f)) {
				t.Errorf("undo left something behind:\n%v\n%v", before, records(f))
			}
		})
	}
}

func TestNoCommandTouchesOtherPreferences(t *testing.T) {
	f, api, _ := household(t)
	for _, name := range []string{"SetWeekStart", "SetLook", "SetDateStyle", "SetPayday"} {
		if _, err := commands[name](t, api)(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	const want = `"{\"dateStyle\":\"iso\",\"later\":{\"a\":1},\"monthlyIncomeMinor\":400000,\"payCycleAnchor\":\"2026-03-13\",\"serverToken\":\"secret\",\"weekStart\":\"monday\"}"`
	if got := f.Store.Dump()["settingskv"]["cashflux:prefs"]; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestStaleStampsAreRefused(t *testing.T) {
	_, api, _ := household(t)
	field := fieldOf(t, api, "f1")
	field.Name = "Office"
	limit := money.New(1, "USD")
	worth, _ := money.ParseRate("2")
	for name, submit := range map[string]func(context.Context) (kernel.Receipt, error){
		"rate": func(ctx context.Context) (kernel.Receipt, error) {
			return api.SetRate(ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: "2", Day: today}})
		},
		"rate to remove": func(ctx context.Context) (kernel.Receipt, error) { return api.RemoveRate(ctx, "EUR", "old") },
		"proposal": func(ctx context.Context) (kernel.Receipt, error) {
			return api.SaveProposals(ctx, []settings.Proposal{{Code: "EUR", Worth: worth, Base: "USD", Day: today, Stamp: "old"}})
		},
		"proposal in another currency": func(ctx context.Context) (kernel.Receipt, error) {
			return api.SaveProposals(ctx, []settings.Proposal{{Code: "EUR", Worth: worth, Base: "GBP", Day: today}})
		},
		"main currency": func(ctx context.Context) (kernel.Receipt, error) {
			return api.SetBase(ctx, settings.BaseDraft{Code: "EUR"}, "old")
		},
		"field": func(ctx context.Context) (kernel.Receipt, error) {
			return api.EditField(ctx, settings.FieldEdit{FieldDraft: field.FieldDraft, Stamp: "old"})
		},
		"alert": func(ctx context.Context) (kernel.Receipt, error) {
			return api.SetAlert(ctx, settings.AlertEdit{Kind: settings.AlertLow, On: true, Limit: &limit, Stamp: "old"})
		},
	} {
		if receipt, err := submit(t.Context()); !errors.Is(err, kernel.ErrConflict) || receipt.Changed() {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// problems returns "field: code" for each problem of a refused input.
func problems(t *testing.T, err error) []string {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want an InvalidError", err)
	}
	var out []string
	for _, p := range invalid.Problems {
		out = append(out, p.Field+": "+p.Code)
	}
	return out
}

func expect(t *testing.T, what string, err error, want ...string) {
	t.Helper()
	if got := problems(t, err); !slices.Equal(got, want) {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestWithoutAHostThereIsNoArea(t *testing.T) {
	f := kerneltest.New(t)
	if settings.NewWithHost(f.Kernel, nil) != nil || settings.New(f.Kernel) != nil {
		t.Error("the page would take this for real answers")
	}
	if len(settings.Reactions()) != 0 {
		t.Error("hooks are not tested here")
	}
}

func TestSetAITextRejectsOverlongInstructionsAndInvisibleText(t *testing.T) {
	_, api, _ := household(t)
	_, err := api.SetAIText(t.Context(), settings.AIText{Instructions: strings.Repeat("z", domain.LongestText+1)})
	expect(t, "overlong instructions", err, "instructions: "+settings.ProblemTooLong)

	if _, err := api.SetAIText(t.Context(), settings.AIText{Instructions: "\u200b\u202e", Facts: []string{"\u200b", " ok\u200btext "}}); err != nil {
		t.Fatalf("SetAIText invisible: %v", err)
	}
	got := must(t, api.Service).Text
	if got.Instructions != "" {
		t.Errorf("Instructions = %q, want empty", got.Instructions)
	}
	if !reflect.DeepEqual(got.Facts, []string{"oktext"}) {
		t.Errorf("Facts = %q, want [oktext]", got.Facts)
	}
}
