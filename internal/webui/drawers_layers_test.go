// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// layer is something that lies over a page, or a step in it: the address, and what is pressed and filled in to
// get there.
type layer struct {
	address string
	steps   []func(*livedScreen)
	// alone gives it a household of its own, because it leaves something behind for whoever opens it next.
	alone bool
	// with puts into such a household what only this layer is about.
	with func(*store.Dataset)
	// page says that it is a view of the page itself and lies over nothing.
	page bool
	// steady says that a line stays where it stands while somebody works through the list. Nothing else may differ.
	steady bool
}

// statement fills in what a statement says, unless somebody has done that before.
func statement(day, balance string) func(*livedScreen) {
	return func(s *livedScreen) {
		if s.field("Last day") != nil {
			s.fill("Last day", day)
			s.fill("Balance on that day", balance)
			s.press("button", "Next")
		}
	}
}

// pressing presses a button that is there only on the way to the layer.
func pressing(name string) func(*livedScreen) {
	return func(s *livedScreen) {
		if strings.Contains(s.said(), "\n"+name+"\n") {
			s.press("button", name)
		}
	}
}

// layers are every drawer, form and step that the household of followedBooks can open.
var layers = map[string][]layer{
	"transactions": {
		{address: "/transactions?open=new"}, {address: "/transactions?open=med"}, {address: "/transactions?open=split"}, {address: "/transactions?open=shoes"}, {address: "/transactions?open=rent-2603"},
		{address: "/transactions?open=tosav-2603-out"}, {address: "/transactions?edit=med"}, {address: "/transactions?edit=split"}, {address: "/transactions?categorize=nocat"}, {address: "/transactions?categorize=med"},
		{address: "/transactions?split=split"}, {address: "/transactions?split=med"}, {address: "/transactions?transfer=med"}, {address: "/transactions?link=med"}, {address: "/transactions?link=shoes"},
		{address: "/transactions?open=line"}, {address: "/transactions?open=templates"}, {address: "/transactions?open=import"}, {address: "/transactions?view=review", page: true},
	},
	"accounts": {
		{address: "/accounts?open=chk"}, {address: "/accounts?open=mc"}, {address: "/accounts?open=new"}, {address: "/accounts?edit=chk"}, {address: "/accounts?edit=car"}, {address: "/accounts?confirm=chk"},
		{address: "/accounts?open=confirm", steady: true}, {address: "/accounts?confirm=mc"}, {address: "/accounts?attach=chk"}, {address: "/accounts?open=transfer"}, {address: "/accounts?open=transfer&account=chk&to=visa&amount=100"},
		{address: "/accounts?open=groups"}, {address: "/accounts?open=groups&group=new"}, {address: "/accounts?open=groups&group=ag1"}, {address: "/accounts?open=banks"}, {address: "/accounts?open=banks&bank=bank1"},
		{address: "/accounts?open=spare"}, {address: "/accounts?open=spare&rule=new"}, {address: "/accounts?match=chk", alone: true},
		{address: "/accounts?match=chk", alone: true, steps: []func(*livedScreen){statement("2026-03-18", "10,700.00")}},
		{address: "/accounts?match=chk", alone: true, steps: []func(*livedScreen){statement("2026-02-28", "10,000.00")}},
		{address: "/accounts?match=chk", alone: true, steps: []func(*livedScreen){statement("2026-03-18", "10,700.00"), pressing("Find the difference")}},
		{address: "/accounts?match=chk", alone: true, steps: []func(*livedScreen){statement("2026-03-18", "10,700.00"), pressing("It does not add up")}},
	},
	"plans": {
		{address: "/budgets?open=b-groc"}, {address: "/budgets?open=b-shop"}, {address: "/budgets?open=new"}, {address: "/budgets?edit=b-groc"}, {address: "/budgets?cover=b-groc"}, {address: "/budgets?cover=all"},
		{address: "/budgets?open=saving"}, {address: "/budgets?open=everyday"}, {address: "/budgets?open=plan"}, {address: "/budgets?open=close"}, {address: "/budgets?open=adjust"}, {address: "/budgets?open=rules"}, {address: "/budgets?open=categories"},
		{address: "/categories?open=food"}, {address: "/categories?edit=groc"}, {address: "/categories?merge=groc"}, {address: "/categories?merge=groc&into=dine"}, {address: "/categories?open=merge"}, {address: "/categories?open=unused"}, {address: "/categories?open=icons"}, {address: "/categories?open=new"},
	},
	"goals": {
		{address: "/goals?open=g-trip"}, {address: "/goals?open=new"}, {address: "/goals?edit=g-trip"}, {address: "/goals?aside=g-trip"}, {address: "/goals?take=g-trip"}, {address: "/goals?locate=g-loose"}, {address: "/goals?pause=g-trip"},
		{address: "/goals?open=aside"}, {address: "/goals?open=order"}, {address: "/goals?open=roundups"},
		{address: "/allocate?open=rules"}, {address: "/allocate?open=points"}, {address: "/allocate?open=goal:g-trip"}, {address: "/allocate?amount=1000&open=account:sav"},
	},
	"bills": {
		{address: "/recurring?open=gym"}, {address: "/recurring?open=new"}, {address: "/recurring?edit=gym"}, {address: "/recurring?pay=gym&due=2026-03-23"}, {address: "/recurring?pay=phone"}, {address: "/recurring?move=gym"},
		{address: "/recurring?open=check"}, {address: "/recurring?open=sum"}, {address: "/recurring?open=keep"}, {address: "/recurring?open=help"}, {address: "/recurring?open=day&due=2026-03-23"},
		{address: "/recurring?price=gym", with: gymCostsMore}, {address: "/recurring?open=mc"},
		{address: "/debt?open=visa"}, {address: "/debt?open=combine"}, {address: "/debt?open=estimate"}, {address: "/debt?view=loans&account=car", page: true}, {address: "/debt?view=loans&edit=car"}, {address: "/debt?view=loans&account=car&details=yes", page: true},
	},
	"people": {
		{address: "/household?open=ben"}, {address: "/household?open=new"}, {address: "/household?edit=ben"}, {address: "/household?remove=ben"}, {address: "/household?view=split&open=new"}, {address: "/household?view=split&open=se1"},
		{address: "/household?view=split&edit=se1"}, {address: "/household?view=split&pay=66350382c5d12433ee268b65e1b5cc3e"}, {address: "/household?view=split&open=set1"},
		{address: "/events?open=ev1"}, {address: "/events?open=new"}, {address: "/events?choose=ev1"},
		{address: "/todo?open=k1"}, {address: "/todo?open=new"}, {address: "/todo?edit=k1"}, {address: "/todo?step=k1"}, {address: "/todo?open=checklist"},
	},
	"rules": {
		{address: "/rules?open=r1"}, {address: "/rules?edit=r1"}, {address: "/rules?open=new"}, {address: "/rules?open=order"}, {address: "/rules?open=past"}, {address: "/rules?apply=r1"},
		{address: "/rules?view=names&open=new"}, {address: "/rules?view=names&edit=al1"},
		{address: "/investments?open=h-vti"}, {address: "/investments?open=new"}, {address: "/investments?edit=h-vti"}, {address: "/investments?buy=h-vti"}, {address: "/investments?sell=h-vti"}, {address: "/investments?income=h-vti"},
		{address: "/investments?price=h-vti"}, {address: "/investments?open=h-vti&purchase=l1"}, {address: "/investments?open=prices"}, {address: "/investments?open=import"}, {address: "/investments?open=index"}, {address: "/investments?open=targets"},
		{address: "/investments?currency=depot", with: sharesInEuros}, {address: "/investments?open=s1"},
	},
	"figures": {
		{address: "/networth?open=counts"}, {address: "/networth?open=chk"}, {address: "/networth?open=kept"}, {address: "/planning?view=year&open=new"}, {address: "/planning?open=basis"}, {address: "/planning?view=year&open=p1"}, {address: "/planning?view=year&edit=p1"},
		{address: "/reports?open=sum"}, {address: "/reports?open=days"}, {address: "/reports?open=files"}, {address: "/reports?open=copies"}, {address: "/reports?open=food"}, {address: "/reports?months=all&open=2025-09"}, {address: "/reports?view=tax&open=taxes"},
		{address: "/health?open=score"}, {address: "/plan?open=plan"}, {address: "/activity", page: true}, {address: "/duplicates", page: true},
		{address: "/?open=look"}, {address: "/?open=tiles"},
	},
	"studio": {
		{address: "/studio?view=figures&open=new"}, {address: "/studio?view=figures&open=expense_count"}, {address: "/studio?view=figures&open=half_of_it"}, {address: "/studio?view=figures&edit=half_of_it"},
		{address: "/studio?view=tiles&edit=new", page: true}, {address: "/studio?view=tiles&edit=new&from=largest", page: true}, {address: "/studio?view=tiles&open=new"},
		{address: "/studio?view=workflows&open=new"}, {address: "/studio?view=workflows&open=new&from=large"}, {address: "/studio?view=pages&open=new"},
		{address: "/studio?view=workflows&open=w1"}, {address: "/studio?view=workflows&edit=w1"}, {address: "/studio?view=figures&open=new&figure=expense"}, {address: "/studio?view=workflows", page: true}, {address: "/studio?view=pages", page: true},
	},
	"others": {
		{address: "/documents?open=new"}, {address: "/documents?open=new&account=chk"}, {address: "/documents?open=d1"}, {address: "/documents?review=imp", page: true}, {address: "/documents?review=imp&line=2"}, {address: "/documents?review=imp&line=new"}, {address: "/documents?takeback=d1"},
		{address: "/artifacts?open=new"}, {address: "/artifacts?open=a1"}, {address: "/artifacts?edit=a1"}, {address: "/artifacts?remove=a1"},
		{address: "/assistant?open=c1", page: true}, {address: "/assistant?open=c1&edit=c1"}, {address: "/p/ours?open=settings"}, {address: "/p/ours?open=tiles"},
		{address: "/setup?view=accounts", page: true}, {address: "/setup?view=bills", page: true}, {address: "/setup?view=pay", page: true}, {address: "/setup?view=categories", page: true}, {address: "/setup?view=people", page: true},
		{address: "/planning?view=purchase&amount=2400", page: true}, {address: "/planning?view=retirement&open=basis"}, {address: "/planning?view=year&amount=150", page: true},
		{address: "/plan?open=reserve"}, {address: "/plan?open=match"}, {address: "/plan?open=debt"}, {address: "/health?open=kept"}, {address: "/health?open=reserve"}, {address: "/health?open=payments"}, {address: "/health?open=cards"}, {address: "/health?open=worth"},
		{address: "/health?open=pay"}, {address: "/health?open=bill"}, {address: "/notifications", page: true}, {address: "/notifications?view=history", page: true}, {address: "/debt?view=credit", page: true},
	},
	"settings": {
		{address: "/settings?view=ai&open=limit"}, {address: "/settings?view=ai&open=text"}, {address: "/settings?view=ai&open=key"}, {address: "/settings?view=alerts&open=ages"}, {address: "/settings?view=alerts&open=quiet"},
		{address: "/settings?view=alerts&open=default-low-balance"}, {address: "/settings?view=alerts&open=backup"}, {address: "/settings?view=currencies&open=base"}, {address: "/settings?view=currencies&open=EUR"}, {address: "/settings?view=currencies&open=new"}, {address: "/settings?view=currencies&open=lookup"},
		{address: "/settings?view=currencies&open=amounts", with: budgetOfUnknownCurrency}, {address: "/settings?view=appearance&open=colours"}, {address: "/settings?view=fields&open=new"}, {address: "/settings?view=data&open=check"}, {address: "/settings?view=data&open=backup"},
		{address: "/settings?view=ai&open=jevKey"}, {address: "/settings?view=appearance&open=menu"}, {address: "/settings?view=data&open=restore"}, {address: "/settings?view=erase&open=sample"}, {address: "/settings?view=workspaces&open=new"},
	},
}

// followedBooks is the household of livedBooks with one of each kind of record that it lacks.
func followedBooks() store.Dataset {
	ds := livedBooks()
	created := dayOf(2026, 3, 11)
	ds.Rules = []rules.Rule{{ID: "r1", Match: "Noodle", SetCategoryID: "dine"}, {ID: "r2", Match: "Berlin", SetCategoryID: "shop"}}
	ds.PayeeAliases = []domain.PayeeAlias{{ID: "al1", RawPayee: "Corner Shop", Display: "The Corner", CreatedAt: created}}
	ds.Institutions = []domain.Institution{{ID: "bank1", Name: "First Bank"}}
	ds.AccountGroups = []domain.AccountGroup{{ID: "ag1", Name: "Everyday", AccountIDs: []string{"chk", "joint"}}}
	ds.SweepRules = []domain.SweepRule{{ID: "sw1", SourceAccountID: "joint", DestAccountID: "sav", KeepMinor: 100000, Cadence: domain.SweepMonthly, Enabled: true}}
	ds.Plans = []domain.Plan{{ID: "p1", Name: "New roof", HorizonMonths: 12, StartBalance: 500000, From: dayOf(2026, 3, 1), Items: []domain.PlanItem{{ID: "pi1", Label: "Roof", Kind: domain.PlanItemRecurring, Amount: -20000}}}}
	ds.Molecules = []domain.Molecule{{Name: "half_of_it", Title: "Half of it", Formula: "expense / 2", Shown: "number"}}
	ds.Goals = append(ds.Goals, domain.Goal{ID: "g-loose", Name: "Piano", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, TargetAmount: usd(150000), CurrentAmount: usd(12000), CreatedAt: created, FundingOrder: 5})
	ds.Documents = []domain.Document{{ID: "d1", Filename: "march.csv", Kind: domain.DocCSV, UploadedAt: created, AccountID: "chk", Status: domain.DocExtracted, Extracted: []domain.DocumentRow{
		{Date: "2026-03-12", Description: "Noodle House", Amount: "-31.17"}, {Date: "2026-03-14", Description: "Corner Shop", Amount: "-9.80"}}}}
	ds.Artifacts = []domain.Artifact{{ID: "a1", Name: "Prices", Kind: "csv", MIME: "text/csv", Bytes: []byte("Day,Price\n1,2\n"), Columns: []string{"Day", "Price"}, Rows: [][]string{{"1", "2"}}, Size: 14, CreatedAt: created}}
	ds.Conversations = []domain.Conversation{{ID: "c1", Title: "How are we doing?", CreatedAt: created, UpdatedAt: created}}
	ds.CustomPages = []domain.CustomPage{{ID: "cp1", Slug: "ours", Name: "Ours", Opening: "We spent {{expense}}.", CreatedAt: created}}
	ds.Workflows = []workflow.Workflow{{ID: "w1", Name: "Look again", Enabled: true, Trigger: workflow.Trigger{Kind: workflow.TriggerTxnAdded}, Condition: "txn_abs > 50", Actions: []workflow.Action{{Kind: workflow.ActionFlagReview}}}}
	return ds
}

// gymCostsMore has a gym that took more than the bill says, three times in a row.
func gymCostsMore(ds *store.Dataset) {
	for i := range ds.Recurring {
		if ds.Recurring[i].ID == "gym" {
			ds.Recurring[i].Amount = usd(-2900)
		}
	}
}

// sharesInEuros has a holding of an earlier version, which does not say whether it is in euros or in dollars.
func sharesInEuros(ds *store.Dataset) {
	ds.Accounts = append(ds.Accounts, domain.Account{ID: "depot", Name: "Berlin Shares", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "EUR", OpeningBalance: money.New(0, "EUR")})
	ds.Holdings = append(ds.Holdings, domain.Holding{ID: "h-old", AccountID: "depot", Name: "Old shares", Shares: 10, CostBasisMinor: 90000, CurrentPriceMinorPerShare: 10000})
}

// budgetOfUnknownCurrency has a budget that an earlier version saved without its currency.
func budgetOfUnknownCurrency(ds *store.Dataset) {
	given := ds.Budgets[0].Limit
	ds.Budgets[0].Assumed = &given
}
