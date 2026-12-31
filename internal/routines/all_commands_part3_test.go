// SPDX-License-Identifier: MIT

package routines_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func commandCasesPart3() map[string]cmdCase {
	today := cmdTestToday
	return map[string]cmdCase{
		// === Investments (16) ===
		"Investments.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				paid := usd(1000_00)
				price := investments.Price{Units: 100_000_000, Currency: "USD"}
				return env.host.Investments.Add(t.Context(), investments.Draft{
					ID: "h-new", AccountID: "a-inv",
					Details: investments.Details{Ticker: "BND", Name: "Total Bond", Class: investments.Bonds},
					Shares:  10_000_000, Paid: &paid, Price: &price, Priced: today, Bought: today.AddDate(0, -1, 0),
				})
			},
		},
		"Investments.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Investments.Form(t.Context(), "h-1")
				ok(t, err)
				edit := *form.Edit
				edit.Name = "Vanguard Total Stock Updated"
				return env.host.Investments.Edit(t.Context(), edit)
			},
		},
		"Investments.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Investments.Remove(t.Context(), "h-1")
			},
		},
		"Investments.SetPrices": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				quotes, err := env.host.Investments.Prices(t.Context())
				ok(t, err)
				if len(quotes.Rows) == 0 {
					t.Fatal("expected at least one quote")
				}
				return env.host.Investments.SetPrices(t.Context(), today, investments.NewPrice{
					SecurityID: quotes.Rows[0].SecurityID,
					Price:      investments.Price{Units: 260_000_000, Currency: "USD"},
					Shown:      quotes.Rows[0].Price,
				})
			},
		},
		"Investments.ConfirmPrices": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				quotes, err := env.host.Investments.Prices(t.Context())
				ok(t, err)
				return env.host.Investments.ConfirmPrices(t.Context(), today, quotes.Rows[0].SecurityID)
			},
		},
		"Investments.Buy": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Investments.Buy(t.Context(), investments.Purchase{
					ID: "lot-new", HoldingID: "h-1", Day: today, Shares: 2_000_000, Paid: usd(500_00),
				})
			},
		},
		"Investments.EditPurchase": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Investments.Buy(t.Context(), investments.Purchase{
					ID: "lot-edit", HoldingID: "h-1", Day: today.AddDate(0, -1, 0), Shares: 2_000_000, Paid: usd(500_00),
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Holdings, "h-1")
				return env.host.Investments.EditPurchase(t.Context(), investments.PurchaseEdit{
					Purchase: investments.Purchase{
						ID: "lot-edit", HoldingID: "h-1", Day: today.AddDate(0, -1, 0),
						Shares: 2_000_000, Paid: usd(520_00),
					},
					Stamp: st,
				})
			},
		},
		"Investments.RemovePurchase": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Investments.Buy(t.Context(), investments.Purchase{
					ID: "lot-rm", HoldingID: "h-1", Day: today, Shares: 2_000_000, Paid: usd(500_00),
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Investments.RemovePurchase(t.Context(), "h-1", "lot-rm")
			},
		},
		"Investments.Sell": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Holdings, "h-1")
				return env.host.Investments.Sell(t.Context(), investments.Order{
					ID: "sale-1", HoldingID: "h-1", Day: today, Shares: 2_000_000,
					Received: usd(520_00), Pick: investments.OldestFirst, Stamp: st,
				})
			},
		},
		"Investments.TakeBack": {
			prepare: func(t *testing.T, env *cmdEnv) {
				st := stampOf(t, env.host.Kernel, kernel.Holdings, "h-1")
				_, err := env.host.Investments.Sell(t.Context(), investments.Order{
					ID: "sale-tb", HoldingID: "h-1", Day: today, Shares: 2_000_000,
					Received: usd(520_00), Pick: investments.OldestFirst, Stamp: st,
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Investments.TakeBack(t.Context(), "sale-tb")
			},
		},
		"Investments.RecordIncome": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Investments.RecordIncome(t.Context(), investments.Income{
					ID: "div-1", HoldingID: "h-1", Day: today, Amount: usd(25_00),
					CategoryID: "cat-pay", Description: "Dividend from VTI",
				})
			},
		},
		"Investments.Import": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				imp := investments.Import{
					ID: "inv-imp-1", AccountID: "a-inv", Day: today,
					Table: "Symbol,Description,Quantity,Price,Cost Basis Total\nVXUS,Intl Stock,5,60,280\n",
				}
				prev, err := env.host.Investments.PreviewImport(t.Context(), imp)
				ok(t, err)
				imp.Stamp = prev.Stamp
				return env.host.Investments.Import(t.Context(), imp)
			},
		},
		"Investments.SetCurrency": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Seed an EUR investment account with a legacy currency-less holding so SetCurrency resolves it.
				ok(t, env.app.Store().PutAccount(domain.Account{
					ID: "a-inv-eur", Name: "Euro Broker", Class: domain.ClassAsset, Type: domain.TypeInvestment,
					Currency: "EUR", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				}))
				ok(t, env.app.Store().PutHolding(domain.Holding{
					ID: "h-unclear", AccountID: "a-inv-eur", Ticker: "EFA", Name: "Unclear Fund",
					AssetClass: "Stocks", Shares: 1_000_000, CostBasisMinor: 100_00,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Investments.SetCurrency(t.Context(), "a-inv-eur", investments.Answer{Currency: "EUR"})
			},
		},
		"Investments.SetTargets": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				p70, p30 := 7000, 3000
				return env.host.Investments.SetTargets(t.Context(), []investments.Target{
					{Class: investments.Stocks, Percent: &p70},
					{Class: investments.Bonds, Percent: &p30},
				})
			},
		},
		"Investments.SetIndex": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Investments.SetIndex(t.Context(), investments.Index{
					Name:  "S&P 500",
					Table: "Date,Close\n2026-01-01,5000\n2026-02-01,5100\n2026-03-01,5200\n",
				})
			},
		},
		"Investments.RemoveIndex": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Investments.SetIndex(t.Context(), investments.Index{
					Name:  "S&P 500",
					Table: "Date,Close\n2026-01-01,5000\n2026-02-01,5100\n2026-03-01,5200\n",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Investments.RemoveIndex(t.Context())
			},
		},

		// === Loans (2) ===
		"Loans.SetTerms": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Loans.Form(t.Context(), "a-loan")
				ok(t, err)
				edit := form.Edit
				r := mustRate(t, 55, 1000)
				pay := usd(320_00)
				edit.Rate = &r
				edit.Payment = &pay
				return env.host.Loans.SetTerms(t.Context(), edit)
			},
		},
		"Loans.UseEstimate": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Accounts.Transfer(t.Context(), accounts.Transfer{
					ID: "xf-loan-est", FromAccountID: "a-chk", ToAccountID: "a-loan",
					Amount: usd(300_00), Day: today, Description: "Loan payment",
				})
				ok(t, err)
				// Find the auto-booked interest entry on a-loan and manually change its amount so UseEstimate restores it.
				var intTxn domain.Transaction
				for _, tx := range env.app.Transactions() {
					if tx.AccountID == "a-loan" && strings.HasPrefix(tx.ID, "loan-interest-a-loan-") {
						intTxn = tx
						break
					}
				}
				if intTxn.ID == "" {
					t.Fatal("expected auto-booked loan interest entry")
				}
				st := stampOf(t, env.host.Kernel, kernel.Transactions, intTxn.ID)
				edited := usd(42_00)
				_, err = env.host.Transactions.Edit(t.Context(), transactions.Edit{
					Draft: transactions.Draft{
						ID: intTxn.ID, AccountID: "a-loan", Amount: &edited,
						CategoryID: "cat-fun", Payee: "Lender Interest", Day: intTxn.Date,
					},
					Stamp: st,
				})
				ok(t, err)
				env.extra["loanMonth"] = intTxn.Date
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Loans.UseEstimate(t.Context(), "a-loan", env.extra["loanMonth"].(time.Time))
			},
		},

		// === Menu (9) ===
		"Menu.Hide": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				m, err := env.host.Menu.Menu(t.Context())
				ok(t, err)
				g := m.Groups[0]
				return env.host.Menu.Hide(t.Context(), menu.Place{Group: g.ID, Entry: g.Entries[0].ID}, true)
			},
		},
		"Menu.ShowAll": {
			prepare: func(t *testing.T, env *cmdEnv) {
				m, err := env.host.Menu.Menu(t.Context())
				ok(t, err)
				g := m.Groups[0]
				_, err = env.host.Menu.Hide(t.Context(), menu.Place{Group: g.ID, Entry: g.Entries[0].ID}, true)
				ok(t, err)
				env.extra["groupID"] = g.ID
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Menu.ShowAll(t.Context(), env.extra["groupID"].(string))
			},
		},
		"Menu.Favourite": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				m, err := env.host.Menu.Menu(t.Context())
				ok(t, err)
				g := m.Groups[0]
				return env.host.Menu.Favourite(t.Context(), menu.Place{Group: g.ID, Entry: g.Entries[0].ID}, true)
			},
		},
		"Menu.Move": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				m, err := env.host.Menu.Menu(t.Context())
				ok(t, err)
				g := m.Groups[0]
				return env.host.Menu.Move(t.Context(), menu.Place{Group: g.ID, Entry: g.Entries[0].ID}, g.Entries[1].ID)
			},
		},
		"Menu.Arrange": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				m, err := env.host.Menu.Menu(t.Context())
				ok(t, err)
				return env.host.Menu.Arrange(t.Context(), m.Groups[0].ID, menu.Tiles)
			},
		},
		"Menu.AddGroup": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Menu.AddGroup(t.Context(), menu.Draft{
					ID: "mg-1", Name: "Quick Links", Layout: menu.List,
					Entries: []menu.DraftEntry{{ID: "me-1", Name: "Accounts", Address: "/accounts"}},
				})
			},
		},
		"Menu.EditGroup": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Menu.AddGroup(t.Context(), menu.Draft{
					ID: "mg-edit", Name: "Quick Links", Layout: menu.List,
					Entries: []menu.DraftEntry{{ID: "me-1", Name: "Accounts", Address: "/accounts"}},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Menu.EditGroup(t.Context(), menu.Draft{
					ID: "mg-edit", Name: "Daily Links", Layout: menu.Signs,
					Entries: []menu.DraftEntry{{ID: "me-1", Name: "Accounts", Address: "/accounts"}},
				})
			},
		},
		"Menu.RemoveGroup": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Menu.AddGroup(t.Context(), menu.Draft{
					ID: "mg-rm", Name: "Remove Me", Layout: menu.List,
					Entries: []menu.DraftEntry{{ID: "me-1", Name: "Accounts", Address: "/accounts"}},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Menu.RemoveGroup(t.Context(), "mg-rm")
			},
		},
		"Menu.Reset": {
			prepare: func(t *testing.T, env *cmdEnv) {
				m, err := env.host.Menu.Menu(t.Context())
				ok(t, err)
				_, err = env.host.Menu.Arrange(t.Context(), m.Groups[0].ID, menu.Tiles)
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Menu.Reset(t.Context())
			},
		},

		// === NetWorth (1) ===
		"NetWorth.Choose": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.NetWorth.Choose(t.Context(), networth.Choice{Months: 12})
			},
		},

		// === Notifications (10) ===
		"Notifications.Check": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Notifications.Check(t.Context())
				return out.Receipt, err
			},
		},
		"Notifications.Post": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Notifications.Post(t.Context(), notifications.Note{
					ID: "note-1", Severity: notifications.Info,
					Title: notifications.Text{Fallback: "Heads up"}, Body: notifications.Text{Fallback: "Check bills"},
				})
			},
		},
		"Notifications.SetRead": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Notifications.Post(t.Context(), notifications.Note{
					ID: "note-read", Severity: notifications.Info,
					Title: notifications.Text{Fallback: "Note"}, Body: notifications.Text{Fallback: "Body"},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Notifications.SetRead(t.Context(), true, "note-read")
			},
		},
		"Notifications.Snooze": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Notifications.Post(t.Context(), notifications.Note{
					ID: "note-snz", Severity: notifications.Warning,
					Title: notifications.Text{Fallback: "Note"}, Body: notifications.Text{Fallback: "Body"},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Notifications.Snooze(t.Context(), 3, "note-snz")
			},
		},
		"Notifications.Dismiss": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Notifications.Post(t.Context(), notifications.Note{
					ID: "note-dis", Severity: notifications.Info,
					Title: notifications.Text{Fallback: "Note"}, Body: notifications.Text{Fallback: "Body"},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Notifications.Dismiss(t.Context(), "note-dis")
				return out.Receipt, err
			},
		},
		"Notifications.Wake": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Notifications.Post(t.Context(), notifications.Note{
					ID: "note-wake", Severity: notifications.Info,
					Title: notifications.Text{Fallback: "Note"}, Body: notifications.Text{Fallback: "Body"},
				})
				ok(t, err)
				_, err = env.host.Notifications.Snooze(t.Context(), 3, "note-wake")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Notifications.Wake(t.Context(), "note-wake")
			},
		},
		"Notifications.DismissAll": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Notifications.Post(t.Context(), notifications.Note{
					ID: "note-all", Severity: notifications.Info,
					Title: notifications.Text{Fallback: "Note"}, Body: notifications.Text{Fallback: "Body"},
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Notifications.DismissAll(t.Context())
				return out.Receipt, err
			},
		},
		"Notifications.Restore": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Notifications.Post(t.Context(), notifications.Note{
					ID: "note-res", Severity: notifications.Info,
					Title: notifications.Text{Fallback: "Note"}, Body: notifications.Text{Fallback: "Body"},
				})
				ok(t, err)
				dis, err := env.host.Notifications.Dismiss(t.Context(), "note-res")
				ok(t, err)
				env.extra["dismissed"] = dis
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Notifications.Restore(t.Context(), env.extra["dismissed"].(notifications.Dismissed))
			},
		},
		"Notifications.Visit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Notifications.Visit(t.Context(), "win-1")
			},
		},
		"Notifications.ClearHistory": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Notifications.Post(t.Context(), notifications.Note{
					ID: "note-hist", Severity: notifications.Info,
					Title: notifications.Text{Fallback: "Note"}, Body: notifications.Text{Fallback: "Body"},
				})
				ok(t, err)
				_, err = env.host.Notifications.Dismiss(t.Context(), "note-hist")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Notifications.ClearHistory(t.Context())
			},
		},

		// === Pages (9) ===
		"Pages.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Pages.Add(t.Context(), pages.Draft{ID: "pg-new", Name: "Cash Board"})
			},
		},
		"Pages.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				list, err := env.host.Pages.List(t.Context())
				ok(t, err)
				return env.host.Pages.Edit(t.Context(), pages.Edit{
					Draft: pages.Draft{ID: "pg-1", Name: "Renamed Board"},
					Stamp: list.Pages[0].Stamp,
				})
			},
		},
		"Pages.Move": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Pages.Add(t.Context(), pages.Draft{ID: "pg-2", Name: "Second Board"})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Pages.Move(t.Context(), "pg-2", "pg-1")
			},
		},
		"Pages.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Pages.Remove(t.Context(), "pg-1")
			},
		},
		"Pages.PutTile": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Pages.PutTile(t.Context(), "pg-1", "custom:st1")
			},
		},
		"Pages.TakeOff": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Pages.PutTile(t.Context(), "pg-1", "custom:st1")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Pages.TakeOff(t.Context(), "pg-1", "custom:st1")
			},
		},
		"Pages.PlaceTile": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Studio.AddTile(t.Context(), studio.Draft{
					ID: "custom:st2", Title: "Tile Two", Kind: studio.Figure, Width: studio.Half,
					Lines: []studio.Line{{Formula: "2 + 2", Shown: studio.Number}},
				})
				ok(t, err)
				_, err = env.host.Pages.PutTile(t.Context(), "pg-1", "custom:st1")
				ok(t, err)
				_, err = env.host.Pages.PutTile(t.Context(), "pg-1", "custom:st2")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Pages.PlaceTile(t.Context(), "pg-1", "custom:st2", "custom:st1")
			},
		},
		"Pages.ResizeTile": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Pages.PutTile(t.Context(), "pg-1", "custom:st1")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Pages.ResizeTile(t.Context(), "pg-1", "custom:st1", pages.Full)
			},
		},
		"Pages.RemoveLeft": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Seed an old-format non-studio widget on pg-1 so RemoveLeft removes it.
				pg, found, err := env.app.Store().GetCustomPage("pg-1")
				ok(t, err)
				if !found {
					t.Fatal("pg-1 missing")
				}
				pg.Widgets = []domain.PageWidget{{
					ID: "highlight", Type: "highlight", Title: "Highlight",
				}}
				ok(t, env.app.Store().PutCustomPage(pg))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Pages.RemoveLeft(t.Context(), "pg-1")
			},
		},

		// === Planning (4) ===
		"Planning.AddPlan": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				amt := usd(1000_00)
				monthly := usd(200_00)
				return env.host.Planning.AddPlan(t.Context(), planning.PlanDraft{
					ID: "pl-new", Name: "House Downpayment", StartsWith: planning.StartAmount,
					Amount: &amt, From: today, To: today.AddDate(3, 0, 0), Monthly: &monthly,
				})
			},
		},
		"Planning.EditPlan": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				st := stampOf(t, env.host.Kernel, kernel.Plans, "pl-1")
				amt, monthly := usd(500_00), usd(150_00)
				return env.host.Planning.EditPlan(t.Context(), planning.PlanEdit{
					PlanDraft: planning.PlanDraft{
						ID: "pl-1", Name: "Updated Plan", StartsWith: planning.StartAmount,
						Amount: &amt, Monthly: &monthly, From: today, To: today.AddDate(5, 0, 0),
					},
					Stamp: st,
				})
			},
		},
		"Planning.RemovePlan": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Planning.RemovePlan(t.Context(), "pl-1")
			},
		},
		"Planning.SetRetirement": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutAccount(domain.Account{
					ID: "a-ret", Name: "401k", Class: domain.ClassAsset, Type: domain.TypeRetirement,
					Currency: "USD", OpeningBalance: usd(50000_00), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				ret, err := env.host.Planning.Retirement(t.Context(), nil)
				ok(t, err)
				yr, r, inf := 2050, 700, 300
				add, spend := usd(12000_00), usd(48000_00)
				return env.host.Planning.SetRetirement(t.Context(), planning.Assumptions{
					Stamp: ret.Saved.Stamp, Year: &yr, Added: &add, Spent: &spend, Return: &r, Inflation: &inf,
				})
			},
		},

		// === Recurring (25) ===
		"Recurring.Add": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Add(t.Context(), recurring.Draft{
					ID: "rec-new", Name: "Internet", Amount: usd(-65_00),
					Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 5),
					AccountID: "a-chk", CategoryID: "cat-rent",
				})
			},
		},
		"Recurring.Edit": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				form, err := env.host.Recurring.Form(t.Context(), "rec-manual")
				ok(t, err)
				form.Amount = usd(-50_00)
				return env.host.Recurring.Edit(t.Context(), form)
			},
		},
		"Recurring.Remove": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Remove(t.Context(), "rec-manual")
			},
		},
		"Recurring.Pause": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Pause(t.Context(), "rec-manual", true)
			},
		},
		"Recurring.Pay": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Recurring.Pay(t.Context(), recurring.Payment{
					ID: "rec-manual", Due: today.AddDate(0, 0, 2), On: today,
				})
				return out.Receipt, err
			},
		},
		"Recurring.MarkPaid": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.MarkPaid(t.Context(), bills.RecurringBill("rec-manual"), today.AddDate(0, 0, 2))
			},
		},
		"Recurring.MarkAllPaid": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.MarkAllPaid(t.Context(), recurring.Bill{
					ID: bills.RecurringBill("rec-manual"), Due: today.AddDate(0, 0, 2),
				})
			},
		},
		"Recurring.Skip": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Skip(t.Context(), "rec-manual", today.AddDate(0, 0, 2))
			},
		},
		"Recurring.Move": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Move(t.Context(), "rec-manual", today.AddDate(0, 0, 2), today.AddDate(0, 0, 6))
			},
		},
		"Recurring.SetKeep": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.SetKeep(t.Context(), usd(1000_00))
			},
		},
		"Recurring.PostDue": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				out, err := env.host.Recurring.PostDue(t.Context())
				return out.Receipt, err
			},
		},
		"Recurring.Match": {
			prepare: func(t *testing.T, env *cmdEnv) {
				// Seed an unmatched transaction matching rec-manual (Gym -$45 near due date).
				ok(t, env.app.Store().PutTransaction(domain.Transaction{
					ID: "t-gym-match", AccountID: "a-chk", Date: today, Amount: usd(-45_00),
					CategoryID: "cat-fun", Payee: "Gym", Desc: "Gym", Source: domain.TxnSourceManual,
				}))
				ok(t, env.app.AfterReversal())
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Match(t.Context())
			},
		},
		"Recurring.Unmatch": {
			prepare: func(t *testing.T, env *cmdEnv) {
				ok(t, env.app.Store().PutTransaction(domain.Transaction{
					ID: "t-gym-match", AccountID: "a-chk", Date: today, Amount: usd(-45_00),
					CategoryID: "cat-fun", Payee: "Gym", Desc: "Gym", Source: domain.TxnSourceManual,
				}))
				ok(t, env.app.AfterReversal())
				_, err := env.host.Recurring.Match(t.Context())
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Unmatch(t.Context(), recurring.Match{TransactionID: "t-gym-match"})
			},
		},
		"Recurring.AcceptPrice": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.AcceptPrice(t.Context(), recurring.PriceChange{
					ID: "rec-manual", Price: usd(55_00),
				})
			},
		},
		"Recurring.QuestionPrice": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.QuestionPrice(t.Context(), recurring.PriceQuestion{
					TaskID: "tk-price-q", ID: "rec-manual", OldPrice: usd(40_00),
				})
			},
		},
		"Recurring.Track": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Track(t.Context(), recurring.Charge{
					ID: "rec-sub", Name: "StreamFlix", Amount: usd(-15_00), Cadence: domain.CadenceMonthly,
					LastSeen: today.AddDate(0, 0, -1), AccountID: "a-chk",
					TransactionIDs: []string{"t-sub-1", "t-sub-2", "t-sub-3"},
				})
			},
		},
		"Recurring.Dismiss": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Dismiss(t.Context(), "streamflix|monthly|-1500", "StreamFlix")
			},
		},
		"Recurring.Restore": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Recurring.Dismiss(t.Context(), "streamflix|monthly|-1500", "StreamFlix")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Restore(t.Context(), "streamflix|monthly|-1500")
			},
		},
		"Recurring.Confirm": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Confirm(t.Context(), "StreamFlix")
			},
		},
		"Recurring.Cancel": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Cancel(t.Context(), "StreamFlix")
			},
		},
		"Recurring.CancelItem": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.CancelItem(t.Context(), "rec-manual")
			},
		},
		"Recurring.Uncancel": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Recurring.Cancel(t.Context(), "StreamFlix")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Uncancel(t.Context(), "StreamFlix")
			},
		},
		"Recurring.Ignore": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Ignore(t.Context(), "StreamFlix")
			},
		},
		"Recurring.Unignore": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Recurring.Ignore(t.Context(), "StreamFlix")
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.Unignore(t.Context(), "StreamFlix")
			},
		},
		"Recurring.UseCard": {
			prepare: func(t *testing.T, env *cmdEnv) {
				_, err := env.host.Recurring.Add(t.Context(), recurring.Draft{
					ID: "rec-noacct", Name: "Streaming", Amount: usd(-20_00),
					Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 3), CategoryID: "cat-fun",
				})
				ok(t, err)
			},
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.UseCard(t.Context(), "rec-noacct", "a-card")
			},
		},
		"Recurring.DismissCardOffer": {
			run: func(t *testing.T, env *cmdEnv) (kernel.Receipt, error) {
				return env.host.Recurring.DismissCardOffer(t.Context(), "rec-manual")
			},
		},
	}
}
