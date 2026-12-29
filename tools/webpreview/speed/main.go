// SPDX-License-Identifier: MIT

//go:build js && wasm

// Command speed is the new interface for measuring how fast it is: tools/webpreview/speed.mjs builds
// it, uses it and writes down the times. It is never shipped. The address says for whom it runs:
// /about?household=many is a household with forty accounts and 50,000 transactions of ten years, made
// from a fixed seed, and everything else is the sample household.
package main

import (
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"syscall/js"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/web/scheduler"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/heaproom"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/version"
	"github.com/monstercameron/CashFlux/internal/webui"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	manyTransactions = 50_000
	manyAccounts     = 40
	manyYears        = 10
	seed             = 361
)

func main() {
	heaproom.Give() // as in cmd/cashflux-web
	if err := run(); err != nil {
		os.Stderr.WriteString("speed: " + err.Error() + "\n")
		os.Exit(1)
	}
	select {}
}

func run() error {
	js.Global().Set("speedCalls", js.Global().Get("Array").New())
	js.Global().Set("speedMemory", js.FuncOf(func(js.Value, []js.Value) any { return memory() }))
	state, err := appstate.New(os.Stderr, false)
	if err != nil {
		return err
	}
	if err := state.LoadSample(); err != nil {
		return err
	}
	address, err := url.Parse(js.Global().Get("location").Get("href").String())
	if err != nil {
		return err
	}
	if address.Query().Get("household") == "many" {
		count := manyTransactions
		if raw := address.Query().Get("txns"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				count = n
			}
		}
		for _, account := range moreAccounts(state.Accounts()) {
			if err := state.Store().PutAccount(account); err != nil {
				return err
			}
		}
		if err := state.Store().PutTransactionsAtomic(many(state, count)); err != nil {
			return err
		}
	}
	if raw := address.Query().Get("tasks"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			for _, task := range manyTasks(state, n) {
				if err := state.Store().PutTask(task); err != nil {
					return err
				}
			}
		}
	}
	// As in cmd/cashflux-web: without these, Settings, Files and Help have next to nothing to show.
	if err := state.SetKV("cashflux:sampleActive", "1"); err != nil {
		return err
	}
	commits := design.NewCommits()
	observers := []kernel.Observer{commits}
	host, err := apphost.New(state, apphost.Options{
		Observers: observers,
		// As in cmd/cashflux-web. Without it long work only pauses for a timer, which a slowed-down browser
		// has missed before it could draw, and the pauses measured here are not those of the app.
		GiveTurn: scheduler.Yield,
		Files:    artifactstore.NewMemoryFiles(state.ClockNow),
		Settings: device.New(state, device.Options{Observers: observers, Version: version.Version}),
	})
	if err != nil {
		return err
	}
	timeQuestions(host)
	return webui.New(host, commits, webui.Options{Translate: kerneltext.Say}).Mount("#app")
}

// memory is what the app holds after everything it can do without is given back.
func memory() map[string]any {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	const mega = 1 << 20
	return map[string]any{"used": float64(m.HeapAlloc) / mega, "taken": float64(m.Sys) / mega, "objects": float64(m.HeapObjects)}
}

// moreAccounts makes up what is missing to forty accounts: more of each kind that the sample household uses.
func moreAccounts(sample []domain.Account) []domain.Account {
	inUse := slices.DeleteFunc(slices.Clone(sample), func(a domain.Account) bool { return a.Archived })
	var out []domain.Account
	for i := 0; len(sample)+len(out) < manyAccounts; i++ {
		account := inUse[i%len(inUse)]
		account.ID = fmt.Sprintf("many-account-%02d", i)
		account.Name = fmt.Sprintf("%s %d", account.Name, 2+i/len(inUse))
		account.DocRefs = nil
		out = append(out, account)
	}
	return out
}

// many makes up transactions like those of the sample household: its categories and people, other amounts,
// eight times as many shops, and all accounts of the same kind. One in twenty is split, one in fifty is half of a
// transfer between two accounts, and all of them end today.
func many(state *appstate.App, count int) []domain.Transaction {
	random := rand.New(rand.NewPCG(seed, seed))
	today := dateutil.CalendarDayUTC(state.ClockNow())
	var like []domain.Transaction
	for _, t := range state.Transactions() {
		if t.TransferAccountID == "" && t.CategoryID != "" && !t.Amount.IsZero() {
			like = append(like, t)
		}
	}
	type kind struct {
		of       domain.AccountType
		currency string
	}
	kinds, alike := map[string]kind{}, map[kind][]string{}
	for _, a := range state.Accounts() {
		if k := (kind{a.Type, a.Currency}); !a.Archived {
			kinds[a.ID], alike[k] = k, append(alike[k], a.ID)
		}
	}
	accountLike := func(accountID string) string {
		if choice := alike[kinds[accountID]]; len(choice) > 0 {
			return choice[random.IntN(len(choice))]
		}
		return accountID
	}
	days := dateutil.DaysBetween(today.AddDate(-manyYears, 0, 0), today)
	out := make([]domain.Transaction, 0, count)
	for i := 0; len(out) < count; i++ {
		from := like[random.IntN(len(like))]
		shop := from.Payee
		if shop == "" {
			shop = from.Desc
		}
		t := domain.Transaction{
			ID: fmt.Sprintf("many-%06d", i), AccountID: accountLike(from.AccountID), Date: today.AddDate(0, 0, -random.IntN(days)), Payee: fmt.Sprintf("%s %d", shop, 1+random.IntN(8)), Desc: from.Desc,
			CategoryID: from.CategoryID, Amount: money.New(from.Amount.Amount*int64(20+random.IntN(60))/100, from.Amount.Currency), Cleared: true, MemberIDs: from.MemberIDs, Tags: from.Tags,
		}
		if t.Amount.IsZero() {
			continue
		}
		if to := like[random.IntN(len(like))]; random.IntN(100) == 0 && to.AccountID != from.AccountID && to.Amount.Currency == t.Amount.Currency && len(out)+1 < count {
			t.CategoryID, t.Tags, t.TransferAccountID, t.TransferGroupID = "", nil, accountLike(to.AccountID), t.ID
			other := t
			other.ID, other.AccountID, other.TransferAccountID, other.Amount = t.ID+"-to", t.TransferAccountID, t.AccountID, t.Amount.Neg()
			out = append(out, t, other)
			continue
		}
		if half := t.Amount.Amount / 2; half != 0 && random.IntN(20) == 0 {
			t.Splits = []domain.CategorySplit{
				{CategoryID: from.CategoryID, Amount: money.New(half, t.Amount.Currency)},
				{CategoryID: like[random.IntN(len(like))].CategoryID, Amount: money.New(t.Amount.Amount-half, t.Amount.Currency)},
			}
		}
		out = append(out, t)
	}
	return out
}

// manyTasks seeds count tasks (40% completed) across priorities and due dates from a fixed seed.
func manyTasks(state *appstate.App, count int) []domain.Task {
	random := rand.New(rand.NewPCG(seed+1, seed+1))
	today := dateutil.CalendarDayUTC(state.ClockNow())
	priorities := []domain.TaskPriority{domain.PriorityHigh, domain.PriorityMedium, domain.PriorityLow}
	out := make([]domain.Task, count)
	for i := range count {
		status := domain.StatusOpen
		var doneAt time.Time
		if i%5 < 2 {
			status = domain.StatusDone
			doneAt = today.AddDate(0, 0, -random.IntN(180))
		}
		out[i] = domain.Task{
			ID:       fmt.Sprintf("speed-task-%04d", i),
			Title:    fmt.Sprintf("Task %d review item", i+1),
			Status:   status,
			Priority: priorities[random.IntN(len(priorities))],
			Due:      today.AddDate(0, 0, random.IntN(120)-30),
			DoneAt:   doneAt,
		}
	}
	return out
}
