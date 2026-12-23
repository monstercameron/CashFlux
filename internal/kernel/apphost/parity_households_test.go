// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// parityHousehold is one complete dataset evaluated at one exact clock instant (including timezone).
type parityHousehold struct {
	name string
	now  time.Time
	data store.Dataset
}

func parityDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func parityBaseSettings(base string, fx map[string]float64) settings.Settings {
	return settings.Settings{
		BaseCurrency: base,
		FXRates:      currency.Quotes(fx),
	}
}

func paritySampleHousehold() parityHousehold {
	now := time.Date(2026, time.March, 18, 19, 30, 0, 0, time.UTC)
	return parityHousehold{
		name: "sample",
		now:  now,
		data: store.SampleDatasetAt(now),
	}
}

func parityHardHouseholds() []parityHousehold {
	stdNow := time.Date(2026, time.March, 18, 19, 30, 0, 0, time.UTC)
	nyLoc := time.FixedZone("America/New_York", -4*3600)
	tokyoLoc := time.FixedZone("Asia/Tokyo", 9*3600)
	dstLoc := time.FixedZone("America/New_York-DST", -4*3600)

	return []parityHousehold{
		hardMultiCurrencyJPYUnrated(stdNow),
		hardRefundsAndOverRefunds(stdNow),
		hardSplitsAndDeductibles(stdNow),
		hardCrossCurrencyTransfers(stdNow),
		hardSharedAndMembers(stdNow),
		hardLeapDay(),
		hardClockBoundary("clock-new-york-2330", time.Date(2026, time.March, 18, 23, 30, 0, 0, nyLoc)),
		hardClockBoundary("clock-tokyo-0030", time.Date(2026, time.March, 19, 0, 30, 0, 0, tokyoLoc)),
		hardClockBoundary("clock-dst-spring", time.Date(2026, time.March, 8, 2, 30, 0, 0, dstLoc)),
		hardArchivedAccounts(stdNow),
		hardOldPositiveDebts(stdNow),
	}
}

func hardMultiCurrencyJPYUnrated(now time.Time) parityHousehold {
	apr := 18.0
	return parityHousehold{
		name: "hard/multi-currency-jpy-unrated",
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", map[string]float64{"EUR": 1.0837, "GBP": 1.27, "JPY": 0.0067}),
			SettingsKV: map[string]string{
				"cashflux:taxes": `{"2026":{"incomeCategoryIds":["sal"],"rate":2500,"lastTax":{"minor":500000,"currency":"USD"},"lastIncome":{"minor":12000000,"currency":"USD"},"sent":[{"minor":50000,"currency":"USD"},null,null,null]}}`,
			},
			Members: []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "food", Name: "Food", Kind: domain.KindExpense},
				{ID: "travel", Name: "Travel", Kind: domain.KindExpense, Deductible: true, TaxLine: "24a"},
			},
			Accounts: []domain.Account{
				{ID: "usd-chk", Name: "USD Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5000_00, "USD"), BalanceAsOf: parityDay(2026, 3, 1)},
				{ID: "eur-sav", Name: "EUR Savings", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(2000_00, "EUR"), BalanceAsOf: parityDay(2026, 3, 1)},
				{ID: "jpy-cash", Name: "JPY Cash", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "JPY", OpeningBalance: money.New(150000, "JPY"), BalanceAsOf: parityDay(2026, 3, 1)},
				{ID: "chf-unrated", Name: "CHF Account", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF", OpeningBalance: money.New(900_00, "CHF"), BalanceAsOf: parityDay(2026, 3, 1)},
				{ID: "gbp-card", Name: "GBP Card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "GBP", OpeningBalance: money.New(-400_00, "GBP"), LiabilitySign: domain.LiabilityNegativeOwed, InterestRateAPR: &apr, MinPayment: money.New(40_00, "GBP"), DueDayOfMonth: 25},
				{ID: "usd-brok", Name: "Brokerage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: money.New(10000_00, "USD"), BalanceAsOf: parityDay(2026, 3, 1)},
			},
			Budgets: []domain.Budget{
				{ID: "b-food", Name: "Food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(600_00, "USD"), Rollover: true, RolloverStart: parityDay(2026, 2, 1)},
				{ID: "b-travel", Name: "Travel", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "travel", Period: domain.PeriodMonthly, Limit: money.New(500_00, "EUR")},
				{ID: "b-chf", Name: "Swiss", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(200_00, "CHF")},
			},
			Goals: []domain.Goal{
				{ID: "g-japan", Name: "Tokyo Trip", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(200000, "JPY"), CurrentAmount: money.New(50000, "JPY"), TargetDate: parityDay(2026, 12, 31)},
				{ID: "g-usd", Name: "Reserve", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(5000_00, "USD"), CurrentAmount: money.New(1000_00, "USD"), Allocations: []domain.GoalAllocation{{AccountID: "usd-chk", Amount: money.New(500_00, "USD")}}, TargetDate: parityDay(2026, 9, 30)},
				{ID: "g-growth", Name: "Down Payment", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(50000_00, "USD"), CurrentAmount: money.New(5000_00, "USD"), TargetDate: parityDay(2029, 3, 18), ExpectedReturnBips: 500},
			},
			Recurring: []domain.Recurring{
				{ID: "rec-eur", Label: "EU Cloud", AccountID: "eur-sav", CategoryID: "travel", Amount: money.New(-35_00, "EUR"), Cadence: domain.CadenceMonthly, NextDue: parityDay(2026, 3, 22)},
				{ID: "rec-jpy", Label: "Train Pass", AccountID: "jpy-cash", CategoryID: "travel", Amount: money.New(-12000, "JPY"), Cadence: domain.CadenceMonthly, NextDue: parityDay(2026, 3, 25)},
				{ID: "rec-chf", Label: "Swiss Box", AccountID: "chf-unrated", CategoryID: "travel", Amount: money.New(-50_00, "CHF"), Cadence: domain.CadenceMonthly, NextDue: parityDay(2026, 3, 27)},
			},
			Holdings: []domain.Holding{
				{ID: "h-vti", AccountID: "usd-brok", Ticker: "VTI", Name: "Total Market", Shares: 25, CostBasisMinor: 6000_00, CurrentPriceMinorPerShare: 280_00, AssetClass: "Stocks", SecurityType: domain.SecurityETF, HoldingDetails: domain.HoldingDetails{Currency: "USD", CostKnown: true}},
			},
			RealizedSales: []domain.RealizedSale{
				{ID: "s-1", AccountID: "usd-brok", HoldingID: "h-vti", Ticker: "VTI", Name: "Total Market", Date: parityDay(2026, 2, 10), Shares: 5, ProceedsMinor: 1400_00, BasisMinor: 1100_00, GainMinor: 300_00, LongTermGainMinor: 300_00, Method: "fifo", SaleDetails: domain.SaleDetails{Currency: "USD"}},
			},
			Transactions: []domain.Transaction{
				{ID: "t1", AccountID: "usd-chk", Date: parityDay(2026, 2, 1), Payee: "Employer", CategoryID: "sal", Amount: money.New(4000_00, "USD"), Cleared: true},
				{ID: "t2", AccountID: "usd-chk", Date: parityDay(2026, 2, 12), Payee: "Grocer", CategoryID: "food", Amount: money.New(-450_00, "USD"), Cleared: true},
				{ID: "t3", AccountID: "usd-chk", Date: parityDay(2026, 3, 1), Payee: "Employer", CategoryID: "sal", Amount: money.New(4000_00, "USD"), Cleared: true},
				{ID: "t4", AccountID: "eur-sav", Date: parityDay(2026, 3, 5), Payee: "Paris Hotel", CategoryID: "travel", Amount: money.New(-210_50, "EUR"), Cleared: true},
				{ID: "t5", AccountID: "jpy-cash", Date: parityDay(2026, 3, 8), Payee: "Ramen Shop", CategoryID: "food", Amount: money.New(-2450, "JPY"), Cleared: true},
				{ID: "t6", AccountID: "chf-unrated", Date: parityDay(2026, 3, 10), Payee: "Zurich Cafe", CategoryID: "food", Amount: money.New(-45_00, "CHF"), Cleared: true},
				{ID: "t7", AccountID: "gbp-card", Date: parityDay(2026, 3, 12), Payee: "London Rail", CategoryID: "travel", Amount: money.New(-85_00, "GBP"), Cleared: false},
			},
		},
	}
}

func hardRefundsAndOverRefunds(now time.Time) parityHousehold {
	return parityHousehold{
		name: "hard/refunds-and-over-refunds",
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", nil),
			SettingsKV: map[string]string{
				"cashflux:taxes": `{"2026":{"incomeCategoryIds":["sal"],"rate":2500,"lastTax":{"minor":500000,"currency":"USD"},"lastIncome":{"minor":12000000,"currency":"USD"},"sent":[{"minor":50000,"currency":"USD"},null,null,null]}}`,
			},
			Members: []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
				{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
			},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(3000_00, "USD"), BalanceAsOf: parityDay(2026, 1, 1)},
			},
			Budgets: []domain.Budget{
				{ID: "b-shop", Name: "Shopping", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "shop", Period: domain.PeriodMonthly, Limit: money.New(300_00, "USD"), Rollover: true, RolloverStart: parityDay(2026, 2, 1)},
			},
			Transactions: []domain.Transaction{
				{ID: "feb-sal", AccountID: "chk", Date: parityDay(2026, 2, 1), Payee: "Employer", CategoryID: "sal", Amount: money.New(2500_00, "USD"), Cleared: true},
				{ID: "feb-coat", AccountID: "chk", Date: parityDay(2026, 2, 20), Payee: "Store", CategoryID: "shop", Amount: money.New(-200_00, "USD"), Cleared: true},
				{ID: "mar-sal", AccountID: "chk", Date: parityDay(2026, 3, 1), Payee: "Employer", CategoryID: "sal", Amount: money.New(2500_00, "USD"), Cleared: true},
				// Cross-month linked refund for Feb coat:
				{ID: "mar-coat-ref", AccountID: "chk", Date: parityDay(2026, 3, 4), Payee: "Store Refund", CategoryID: "shop", Amount: money.New(80_00, "USD"), Cleared: true},
				// Same-month linked refund:
				{ID: "mar-desk", AccountID: "chk", Date: parityDay(2026, 3, 5), Payee: "Office Depot", CategoryID: "office", Amount: money.New(-150_00, "USD"), Cleared: true},
				{ID: "mar-desk-ref", AccountID: "chk", Date: parityDay(2026, 3, 9), Payee: "Office Depot", CategoryID: "office", Amount: money.New(50_00, "USD"), Cleared: true},
				// Over-refund (credit exceeds original purchase):
				{ID: "mar-hat", AccountID: "chk", Date: parityDay(2026, 3, 10), Payee: "Hat Co", CategoryID: "shop", Amount: money.New(-40_00, "USD"), Cleared: true},
				{ID: "mar-hat-ref", AccountID: "chk", Date: parityDay(2026, 3, 12), Payee: "Hat Co Bonus", CategoryID: "shop", Amount: money.New(65_00, "USD"), Cleared: true},
			},
			TxnLinks: []domain.TxnLink{
				{ID: "lnk-coat", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"feb-coat", "mar-coat-ref"}},
				{ID: "lnk-desk", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"mar-desk", "mar-desk-ref"}},
				{ID: "lnk-hat", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"mar-hat", "mar-hat-ref"}},
			},
		},
	}
}

func hardSplitsAndDeductibles(now time.Time) parityHousehold {
	return parityHousehold{
		name: "hard/splits-and-deductibles",
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", nil),
			SettingsKV: map[string]string{
				"cashflux:taxes": `{"2026":{"incomeCategoryIds":["sal"],"rate":2500,"lastTax":{"minor":500000,"currency":"USD"},"lastIncome":{"minor":12000000,"currency":"USD"},"sent":[{"minor":50000,"currency":"USD"},null,null,null]}}`,
			},
			Members: []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "food", Name: "Food", Kind: domain.KindExpense},
				{ID: "snacks", Name: "Snacks", Kind: domain.KindExpense, ParentID: "food"},
				{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
				{ID: "supplies", Name: "Supplies", Kind: domain.KindExpense, Deductible: true, TaxLine: "22"},
				{ID: "ded-unassigned", Name: "Misc Business", Kind: domain.KindExpense, Deductible: true},
			},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(4000_00, "USD"), BalanceAsOf: parityDay(2026, 1, 1)},
			},
			Budgets: []domain.Budget{
				{ID: "b-food", Name: "Food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD")},
				{ID: "b-office", Name: "Office", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "office", Period: domain.PeriodMonthly, Limit: money.New(200_00, "USD")},
			},
			Transactions: []domain.Transaction{
				{ID: "t-sal", AccountID: "chk", Date: parityDay(2026, 3, 1), Payee: "Client", CategoryID: "sal", Amount: money.New(3000_00, "USD"), Cleared: true},
				{
					ID: "t-split1", AccountID: "chk", Date: parityDay(2026, 3, 5), Payee: "MegaMart", Amount: money.New(-140_00, "USD"), Cleared: true,
					Splits: []domain.CategorySplit{
						{CategoryID: "snacks", Amount: money.New(-40_00, "USD")},
						{CategoryID: "office", Amount: money.New(-60_00, "USD")},
						{CategoryID: "supplies", Amount: money.New(-40_00, "USD")},
					},
				},
				// Split with a positive bottle-deposit return line:
				{
					ID: "t-split-dep", AccountID: "chk", Date: parityDay(2026, 3, 7), Payee: "Grocer", Amount: money.New(-45_00, "USD"), Cleared: true,
					Splits: []domain.CategorySplit{
						{CategoryID: "food", Amount: money.New(-50_00, "USD")},
						{CategoryID: "snacks", Amount: money.New(5_00, "USD")},
					},
				},
				{ID: "t-unassigned-ded", AccountID: "chk", Date: parityDay(2026, 3, 9), Payee: "Biz Fee", CategoryID: "ded-unassigned", Amount: money.New(-75_00, "USD"), Cleared: true},
				{ID: "t-uncat", AccountID: "chk", Date: parityDay(2026, 3, 11), Payee: "Mystery", CategoryID: "", Amount: money.New(-25_00, "USD"), Cleared: true},
			},
		},
	}
}

func hardCrossCurrencyTransfers(now time.Time) parityHousehold {
	return parityHousehold{
		name: "hard/cross-currency-transfers",
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", map[string]float64{"EUR": 1.10}),
			SettingsKV: map[string]string{
				"cashflux:taxes": `{"2026":{"incomeCategoryIds":["sal"],"rate":2500,"lastTax":{"minor":500000,"currency":"USD"},"lastIncome":{"minor":12000000,"currency":"USD"},"sent":[{"minor":50000,"currency":"USD"},null,null,null]}}`,
			},
			Members: []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "food", Name: "Food", Kind: domain.KindExpense},
			},
			Accounts: []domain.Account{
				{ID: "usd", Name: "USD Bank", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5000_00, "USD"), BalanceAsOf: parityDay(2026, 1, 1)},
				{ID: "eur", Name: "EUR Bank", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(1000_00, "EUR"), BalanceAsOf: parityDay(2026, 1, 1)},
				{ID: "card", Name: "Visa", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(-600_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed},
			},
			Transactions: []domain.Transaction{
				{ID: "t-sal", AccountID: "usd", Date: parityDay(2026, 3, 1), Payee: "Payroll", CategoryID: "sal", Amount: money.New(2000_00, "USD"), Cleared: true},
				{ID: "t-food", AccountID: "card", Date: parityDay(2026, 3, 4), Payee: "Bistro", CategoryID: "food", Amount: money.New(-120_00, "USD"), Cleared: true},
				// USD -> EUR cross-currency transfer (1100 USD -> 1000 EUR):
				{ID: "x-out", AccountID: "usd", TransferAccountID: "eur", TransferGroupID: "fx1", Date: parityDay(2026, 3, 6), Payee: "FX Transfer", Amount: money.New(-1100_00, "USD"), Cleared: true},
				{ID: "x-in", AccountID: "eur", TransferAccountID: "usd", TransferGroupID: "fx1", Date: parityDay(2026, 3, 6), Payee: "FX Transfer", Amount: money.New(1000_00, "EUR"), Cleared: true},
				// Card payment transfer:
				{ID: "p-out", AccountID: "usd", TransferAccountID: "card", TransferGroupID: "cp1", Date: parityDay(2026, 3, 10), Payee: "Visa Payment", Amount: money.New(-300_00, "USD"), Cleared: true},
				{ID: "p-in", AccountID: "card", TransferAccountID: "usd", TransferGroupID: "cp1", Date: parityDay(2026, 3, 10), Payee: "Visa Payment", Amount: money.New(300_00, "USD"), Cleared: true},
			},
		},
	}
}

func hardSharedAndMembers(now time.Time) parityHousehold {
	tShared := domain.Transaction{ID: "t-rent", AccountID: "joint", Date: parityDay(2026, 3, 2), Payee: "Landlord", CategoryID: "home", Amount: money.New(-1600_00, "USD"), Cleared: true}
	tShared.SetOwners([]string{"ana", "ben"})
	return parityHousehold{
		name: "hard/shared-and-members",
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", nil),
			Members: []domain.Member{
				{ID: "ana", Name: "Ana", Role: domain.RoleOwner},
				{ID: "ben", Name: "Ben", Role: domain.RoleAdmin},
			},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "home", Name: "Home", Kind: domain.KindExpense},
				{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
			},
			Accounts: []domain.Account{
				{ID: "joint", Name: "Joint Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5000_00, "USD"), BalanceAsOf: parityDay(2026, 1, 1)},
				{ID: "ana-chk", Name: "Ana Checking", OwnerID: "ana", Scope: domain.ScopeIndividual, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1500_00, "USD"), BalanceAsOf: parityDay(2026, 1, 1)},
				{ID: "ben-chk", Name: "Ben Checking", OwnerID: "ben", Scope: domain.ScopeIndividual, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1200_00, "USD"), BalanceAsOf: parityDay(2026, 1, 1)},
			},
			Budgets: []domain.Budget{
				{ID: "b-home", Name: "Shared Home", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(1800_00, "USD")},
				{ID: "b-ana", Name: "Ana Fun", OwnerID: "ana", Scope: domain.ScopeIndividual, CategoryID: "fun", Period: domain.PeriodMonthly, Limit: money.New(300_00, "USD")},
				{ID: "b-ben", Name: "Ben Fun", OwnerID: "ben", Scope: domain.ScopeIndividual, CategoryID: "fun", Period: domain.PeriodMonthly, Limit: money.New(250_00, "USD")},
			},
			Goals: []domain.Goal{
				{ID: "g-shared", Name: "Vacation", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(3000_00, "USD"), CurrentAmount: money.New(800_00, "USD"), TargetDate: parityDay(2026, 10, 1)},
				{ID: "g-ana", Name: "Bike", OwnerID: "ana", Scope: domain.ScopeIndividual, TargetAmount: money.New(1000_00, "USD"), CurrentAmount: money.New(200_00, "USD"), TargetDate: parityDay(2026, 8, 1)},
			},
			Transactions: []domain.Transaction{
				{ID: "t-sal-ana", AccountID: "joint", MemberID: "ana", Date: parityDay(2026, 3, 1), Payee: "Ana Job", CategoryID: "sal", Amount: money.New(3500_00, "USD"), Cleared: true},
				{ID: "t-sal-ben", AccountID: "joint", MemberID: "ben", Date: parityDay(2026, 3, 1), Payee: "Ben Job", CategoryID: "sal", Amount: money.New(3000_00, "USD"), Cleared: true},
				tShared,
				{ID: "t-ana-fun", AccountID: "ana-chk", MemberID: "ana", Date: parityDay(2026, 3, 5), Payee: "Concert", CategoryID: "fun", Amount: money.New(-140_00, "USD"), Cleared: true},
				{ID: "t-ben-fun", AccountID: "ben-chk", MemberID: "ben", Date: parityDay(2026, 3, 6), Payee: "Games", CategoryID: "fun", Amount: money.New(-90_00, "USD"), Cleared: true},
			},
		},
	}
}

func hardLeapDay() parityHousehold {
	now := time.Date(2024, time.February, 29, 14, 0, 0, 0, time.UTC)
	apr := 15.0
	return parityHousehold{
		name: "hard/leap-day",
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", nil),
			SettingsKV: map[string]string{
				"cashflux:taxes": `{"2026":{"incomeCategoryIds":["sal"],"rate":2500,"lastTax":{"minor":500000,"currency":"USD"},"lastIncome":{"minor":12000000,"currency":"USD"},"sent":[{"minor":50000,"currency":"USD"},null,null,null]}}`,
			},
			Members: []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "food", Name: "Food", Kind: domain.KindExpense},
				{ID: "rent", Name: "Rent", Kind: domain.KindExpense},
			},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(6000_00, "USD"), BalanceAsOf: parityDay(2024, 1, 1)},
				{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(-1200_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed, InterestRateAPR: &apr, MinPayment: money.New(50_00, "USD"), DueDayOfMonth: 31},
			},
			Budgets: []domain.Budget{
				{ID: "b-food", Name: "Food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD"), Rollover: true, RolloverStart: parityDay(2024, 1, 1)},
			},
			Goals: []domain.Goal{
				{ID: "g-leap", Name: "Leap Goal", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(2000_00, "USD"), CurrentAmount: money.New(500_00, "USD"), TargetDate: parityDay(2024, 2, 29)},
				{ID: "g-next-leap", Name: "Future Leap", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(4800_00, "USD"), CurrentAmount: money.New(0, "USD"), TargetDate: parityDay(2028, 2, 29)},
			},
			Recurring: []domain.Recurring{
				{ID: "rec-31", Label: "Month-end Bill", AccountID: "chk", CategoryID: "rent", Amount: money.New(-1000_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: parityDay(2024, 2, 29)},
			},
			Transactions: []domain.Transaction{
				{ID: "t-jan-sal", AccountID: "chk", Date: parityDay(2024, 1, 15), Payee: "Job", CategoryID: "sal", Amount: money.New(3000_00, "USD"), Cleared: true},
				{ID: "t-jan-food", AccountID: "chk", Date: parityDay(2024, 1, 31), Payee: "Market", CategoryID: "food", Amount: money.New(-350_00, "USD"), Cleared: true},
				{ID: "t-feb-sal", AccountID: "chk", Date: parityDay(2024, 2, 15), Payee: "Job", CategoryID: "sal", Amount: money.New(3000_00, "USD"), Cleared: true},
				{ID: "t-feb-29", AccountID: "chk", Date: parityDay(2024, 2, 29), Payee: "Leap Dinner", CategoryID: "food", Amount: money.New(-120_00, "USD"), Cleared: true},
				{ID: "t-mar-1", AccountID: "chk", Date: parityDay(2024, 3, 1), Payee: "Tomorrow Entry", CategoryID: "food", Amount: money.New(-99_00, "USD"), Cleared: false},
			},
		},
	}
}

func hardClockBoundary(name string, now time.Time) parityHousehold {
	y, m, d := now.Date()
	localToday := parityDay(y, m, d)
	yesterday := localToday.AddDate(0, 0, -1)
	tomorrow := localToday.AddDate(0, 0, 1)
	return parityHousehold{
		name: "hard/" + name,
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", nil),
			SettingsKV: map[string]string{
				"cashflux:taxes": `{"2026":{"incomeCategoryIds":["sal"],"rate":2500,"lastTax":{"minor":500000,"currency":"USD"},"lastIncome":{"minor":12000000,"currency":"USD"},"sent":[{"minor":50000,"currency":"USD"},null,null,null]}}`,
			},
			Members: []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "food", Name: "Food", Kind: domain.KindExpense},
			},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(2000_00, "USD"), BalanceAsOf: parityDay(y, m, 1)},
			},
			Budgets: []domain.Budget{
				{ID: "b-food", Name: "Food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(400_00, "USD")},
			},
			Recurring: []domain.Recurring{
				{ID: "rec-today", Label: "Due Today", AccountID: "chk", CategoryID: "food", Amount: money.New(-30_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: localToday},
				{ID: "rec-tomorrow", Label: "Due Tomorrow", AccountID: "chk", CategoryID: "food", Amount: money.New(-40_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: tomorrow},
			},
			Transactions: []domain.Transaction{
				{ID: "t-sal", AccountID: "chk", Date: parityDay(y, m, 1), Payee: "Payroll", CategoryID: "sal", Amount: money.New(3000_00, "USD"), Cleared: true},
				{ID: "t-yest", AccountID: "chk", Date: yesterday, Payee: "Yesterday", CategoryID: "food", Amount: money.New(-50_00, "USD"), Cleared: true},
				{ID: "t-today", AccountID: "chk", Date: localToday, Payee: "Today", CategoryID: "food", Amount: money.New(-70_00, "USD"), Cleared: true},
				{ID: "t-tmrw", AccountID: "chk", Date: tomorrow, Payee: "Tomorrow", CategoryID: "food", Amount: money.New(-90_00, "USD"), Cleared: false},
			},
		},
	}
}

func hardArchivedAccounts(now time.Time) parityHousehold {
	return parityHousehold{
		name: "hard/archived-accounts",
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", nil),
			SettingsKV: map[string]string{
				"cashflux:taxes": `{"2026":{"incomeCategoryIds":["sal"],"rate":2500,"lastTax":{"minor":500000,"currency":"USD"},"lastIncome":{"minor":12000000,"currency":"USD"},"sent":[{"minor":50000,"currency":"USD"},null,null,null]}}`,
			},
			Members: []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "food", Name: "Food", Kind: domain.KindExpense},
			},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Active Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(3000_00, "USD"), BalanceAsOf: parityDay(2026, 1, 1)},
				{ID: "old-chk", Name: "Closed Bank", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_00, "USD"), Archived: true, BalanceAsOf: parityDay(2026, 1, 1)},
				{ID: "old-card", Name: "Closed Card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(-200_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed, Archived: true},
				{ID: "excl-sav", Name: "Excluded Vault", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(9000_00, "USD"), ExcludeFromNetWorth: true, BalanceAsOf: parityDay(2026, 1, 1)},
			},
			Budgets: []domain.Budget{
				{ID: "b-food", Name: "Food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD")},
			},
			Transactions: []domain.Transaction{
				{ID: "t-sal", AccountID: "chk", Date: parityDay(2026, 3, 1), Payee: "Job", CategoryID: "sal", Amount: money.New(2000_00, "USD"), Cleared: true},
				{ID: "t-active-food", AccountID: "chk", Date: parityDay(2026, 3, 5), Payee: "Cafe", CategoryID: "food", Amount: money.New(-60_00, "USD"), Cleared: true},
				{ID: "t-arch-food", AccountID: "old-chk", Date: parityDay(2026, 3, 6), Payee: "Old Card Spend", CategoryID: "food", Amount: money.New(-110_00, "USD"), Cleared: true},
			},
		},
	}
}

func hardOldPositiveDebts(now time.Time) parityHousehold {
	aprHigh := 22.0
	aprMid := 10.5
	aprMort := 6.0
	return parityHousehold{
		name: "hard/old-positive-debts",
		now:  now,
		data: store.Dataset{
			SchemaVersion: store.SchemaVersion,
			Settings:      parityBaseSettings("USD", nil),
			SettingsKV: map[string]string{
				"cashflux:taxes": `{"2026":{"incomeCategoryIds":["sal"],"rate":2500,"lastTax":{"minor":500000,"currency":"USD"},"lastIncome":{"minor":12000000,"currency":"USD"},"sent":[{"minor":50000,"currency":"USD"},null,null,null]}}`,
			},
			Members: []domain.Member{{ID: "m1", Name: "Alex", Role: domain.RoleOwner}},
			Categories: []domain.Category{
				{ID: "sal", Name: "Salary", Kind: domain.KindIncome},
				{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
			},
			Accounts: []domain.Account{
				{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(8000_00, "USD"), BalanceAsOf: parityDay(2026, 1, 1)},
				// Legacy positive-owed debt (#530):
				{ID: "old-card", Name: "Legacy Card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(1200_00, "USD"), LiabilitySign: domain.LiabilityPositiveOwed, InterestRateAPR: &aprHigh, MinPayment: money.New(60_00, "USD"), DueDayOfMonth: 22},
				// Modern negative-owed loan:
				{ID: "car-loan", Name: "Car Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-4000_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed, InterestRateAPR: &aprMid, MinPayment: money.New(180_00, "USD"), DueDayOfMonth: 26},
				// Mortgage (excluded from payoff by default unless opted in):
				{ID: "mortgage", Name: "Home Mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD", OpeningBalance: money.New(-200000_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed, InterestRateAPR: &aprMort, MinPayment: money.New(1400_00, "USD"), DueDayOfMonth: 1},
				// Overpaid card (positive balance on modern negative-owed card):
				{ID: "overpaid", Name: "Overpaid Card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(50_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed, InterestRateAPR: &aprHigh, MinPayment: money.New(25_00, "USD"), DueDayOfMonth: 28},
			},
			Transactions: []domain.Transaction{
				{ID: "t-sal", AccountID: "chk", Date: parityDay(2026, 3, 1), Payee: "Job", CategoryID: "sal", Amount: money.New(4000_00, "USD"), Cleared: true},
				{ID: "t-charge", AccountID: "old-card", Date: parityDay(2026, 3, 5), Payee: "Store", CategoryID: "shop", Amount: money.New(-100_00, "USD"), Cleared: true},
			},
		},
	}
}

// parityRandomHousehold creates a deterministic, realistic household from seed.
func parityRandomHousehold(seed uint64) parityHousehold {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	pick := func(n int) int { return rng.IntN(n) }
	now := time.Date(2026, time.March, 10+pick(15), 14, 0, 0, 0, time.UTC)

	base := []string{"USD", "USD", "USD", "EUR"}[pick(4)]
	fx := map[string]float64{"USD": 1.0, "EUR": 1.0837, "GBP": 1.27, "JPY": 0.0067}
	delete(fx, base)
	// Some seeds include an unrated currency (CHF) to test partial totals & Missing disclosure.
	includeUnrated := pick(3) == 0

	ds := store.Dataset{
		SchemaVersion: store.SchemaVersion,
		Settings:      parityBaseSettings(base, fx),
		Members: []domain.Member{
			{ID: "ana", Name: "Ana", Role: domain.RoleOwner},
			{ID: "ben", Name: "Ben", Role: domain.RoleAdmin},
		},
		Categories: []domain.Category{
			{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
			{ID: "freelance", Name: "Freelance", Kind: domain.KindIncome},
			{ID: "food", Name: "Food", Kind: domain.KindExpense},
			{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense, ParentID: "food"},
			{ID: "home", Name: "Home", Kind: domain.KindExpense},
			{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
			{ID: "travel", Name: "Travel", Kind: domain.KindExpense, Deductible: true, TaxLine: "24a"},
		},
	}

	curPool := []string{base, base, "USD", "EUR", "GBP", "JPY"}
	if includeUnrated {
		curPool = append(curPool, "CHF")
	}
	pickCur := func() string { return curPool[pick(len(curPool))] }
	owners := []string{domain.GroupOwnerID, "ana", "ben"}

	// Accounts: 2 cash, 1 card, 1 loan, 1 investment, optionally 1 archived.
	type acctSpec struct {
		id    string
		class domain.AccountClass
		kind  domain.AccountType
	}
	specs := []acctSpec{
		{"a-chk", domain.ClassAsset, domain.TypeChecking},
		{"a-sav", domain.ClassAsset, domain.TypeSavings},
		{"a-card", domain.ClassLiability, domain.TypeCreditCard},
		{"a-loan", domain.ClassLiability, domain.TypeLoan},
		{"a-inv", domain.ClassAsset, domain.TypeInvestment},
	}
	acctCur := map[string]string{}
	for i, s := range specs {
		c := base
		if i > 0 {
			c = pickCur()
		}
		if s.kind == domain.TypeInvestment {
			c = base // keep investment holdings in base currency for clean comparison
		}
		acctCur[s.id] = c
		owner := owners[pick(len(owners))]
		scope := domain.ScopeShared
		if owner != domain.GroupOwnerID {
			scope = domain.ScopeIndividual
		}
		a := domain.Account{
			ID: s.id, Name: fmt.Sprintf("Acct %s", s.id), OwnerID: owner, Scope: scope,
			Class: s.class, Type: s.kind, Currency: c, BalanceAsOf: parityDay(2026, 1, 1),
		}
		if s.class == domain.ClassAsset {
			a.OpeningBalance = money.New(int64(500_00+pick(9000_00)), c)
		} else {
			a.OpeningBalance = money.New(-int64(300_00+pick(3000_00)), c)
			a.LiabilitySign = domain.LiabilityNegativeOwed
			apr := float64(5+pick(20)) + 0.5
			a.InterestRateAPR = &apr
			a.MinPayment = money.New(int64(30_00+pick(150_00)), c)
			a.DueDayOfMonth = 1 + pick(28)
		}
		ds.Accounts = append(ds.Accounts, a)
	}
	if pick(2) == 0 {
		ds.Accounts = append(ds.Accounts, domain.Account{
			ID: "a-arch", Name: "Archived Bank", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: base,
			OpeningBalance: money.New(250_00, base), Archived: true, BalanceAsOf: parityDay(2026, 1, 1),
		})
		acctCur["a-arch"] = base
	}

	// Budgets (monthly + optional rollover + weekly/quarterly).
	expCats := []string{"food", "home", "office", "travel"}
	for i, cat := range expCats {
		b := domain.Budget{
			ID: fmt.Sprintf("b-%d", i), Name: "Budget " + cat, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			CategoryID: cat, Period: domain.PeriodMonthly, Limit: money.New(int64(200_00+pick(1200_00)), base),
		}
		if i == 0 && pick(2) == 0 {
			b.Rollover = true
			b.RolloverStart = parityDay(2026, 1, 1)
		}
		if i == 3 && pick(2) == 0 {
			b.Period = domain.PeriodQuarterly
		}
		ds.Budgets = append(ds.Budgets, b)
	}

	// Goals (1 cash goal with earmark, 1 savings goal with target date).
	ds.Goals = []domain.Goal{
		{
			ID: "g-1", Name: "Emergency", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			TargetAmount:  money.New(int64(2000_00+pick(5000_00)), base),
			CurrentAmount: money.New(int64(pick(1000_00)), base),
			Allocations:   []domain.GoalAllocation{{AccountID: "a-chk", Amount: money.New(int64(100_00+pick(400_00)), base)}},
			TargetDate:    parityDay(2026, 12, 31),
		},
		{
			ID: "g-2", Name: "Trip", OwnerID: "ana", Scope: domain.ScopeIndividual,
			TargetAmount:  money.New(int64(1000_00+pick(3000_00)), base),
			CurrentAmount: money.New(int64(pick(500_00)), base),
			TargetDate:    parityDay(2026, 9, 30),
		},
	}

	// Recurring bills & income.
	ds.Recurring = []domain.Recurring{
		{ID: "r-rent", Label: "Rent", AccountID: "a-chk", CategoryID: "home", Amount: money.New(-int64(800_00+pick(600_00)), acctCur["a-chk"]), Cadence: domain.CadenceMonthly, NextDue: now.AddDate(0, 0, 1+pick(15))},
		{ID: "r-util", Label: "Utility", AccountID: "a-sav", CategoryID: "home", Amount: money.New(-int64(40_00+pick(120_00)), acctCur["a-sav"]), Cadence: domain.CadenceMonthly, NextDue: now.AddDate(0, 0, 2+pick(20))},
		{ID: "r-pay", Label: "Paycheck", AccountID: "a-chk", CategoryID: "salary", Amount: money.New(int64(2000_00+pick(2000_00)), acctCur["a-chk"]), Cadence: domain.CadenceMonthly, NextDue: now.AddDate(0, 0, 3+pick(14))},
	}

	// Holdings & Realized sales in investment account.
	price := int64(50_00 + pick(250_00))
	shares := float64(5 + pick(40))
	cost := int64(float64(price) * shares * 0.85) // approximate cost basis in minor units
	ds.Holdings = []domain.Holding{
		{
			ID: "h-1", AccountID: "a-inv", Ticker: "IDX", Name: "Index ETF", Shares: shares,
			CostBasisMinor: cost, CurrentPriceMinorPerShare: price, AssetClass: "Stocks", SecurityType: domain.SecurityETF,
			HoldingDetails: domain.HoldingDetails{Currency: base, CostKnown: true},
		},
	}
	if pick(2) == 0 {
		proceeds := int64(500_00 + pick(1000_00))
		basis := int64(300_00 + pick(700_00))
		gain := proceeds - basis
		longGain := int64(0)
		shortGain := gain
		if pick(2) == 0 {
			longGain, shortGain = gain, 0
		}
		ds.RealizedSales = []domain.RealizedSale{
			{
				ID: "rs-1", AccountID: "a-inv", HoldingID: "h-1", Ticker: "IDX", Name: "Index ETF",
				Date: parityDay(2026, 2, 1+pick(25)), Shares: 3, ProceedsMinor: proceeds, BasisMinor: basis,
				GainMinor: gain, ShortTermGainMinor: shortGain, LongTermGainMinor: longGain, Method: "fifo",
				SaleDetails: domain.SaleDetails{Currency: base},
			},
		}
	}

	// Transactions across Jan-Mar 2026 + a couple future-dated ones.
	txnAccts := []string{"a-chk", "a-sav", "a-card"}
	spendCats := []string{"food", "groceries", "home", "office", "travel", ""}
	var purchaseIDs []string
	for i := range 35 {
		aid := txnAccts[pick(len(txnAccts))]
		c := acctCur[aid]
		dayOffset := pick(85) - 65 // spans roughly Jan..early Apr 2026
		dt := parityDay(now.Year(), now.Month(), now.Day()).AddDate(0, 0, dayOffset)
		tx := domain.Transaction{
			ID: fmt.Sprintf("tx-%02d", i), AccountID: aid, Date: dt, Payee: fmt.Sprintf("Merchant %d", pick(8)),
			MemberID: owners[pick(len(owners))], Cleared: pick(3) != 0,
		}
		if tx.MemberID == domain.GroupOwnerID {
			tx.MemberID = ""
		}
		switch pick(7) {
		case 0:
			tx.CategoryID = []string{"salary", "freelance"}[pick(2)]
			tx.Amount = money.New(int64(500_00+pick(3000_00)), c)
		case 1:
			// Split expense
			a1 := int64(10_00 + pick(60_00))
			a2 := int64(10_00 + pick(60_00))
			tx.Amount = money.New(-(a1 + a2), c)
			tx.Splits = []domain.CategorySplit{
				{CategoryID: "groceries", Amount: money.New(-a1, c)},
				{CategoryID: "office", Amount: money.New(-a2, c)},
			}
		default:
			tx.CategoryID = spendCats[pick(len(spendCats))]
			tx.Amount = money.New(-int64(5_00+pick(250_00)), c)
			if !dt.After(parityDay(now.Year(), now.Month(), now.Day())) {
				purchaseIDs = append(purchaseIDs, tx.ID)
			}
		}
		ds.Transactions = append(ds.Transactions, tx)
	}
	// Add 1 linked refund on a same-currency purchase if available.
	if len(purchaseIDs) > 0 {
		pid := purchaseIDs[0]
		for _, orig := range ds.Transactions {
			if orig.ID == pid && orig.Amount.Amount < -10_00 {
				refAmt := -orig.Amount.Amount / 2
				ref := domain.Transaction{
					ID: "tx-refund", AccountID: orig.AccountID, Date: orig.Date.AddDate(0, 0, 2),
					Payee: orig.Payee + " Refund", CategoryID: orig.CategoryID,
					Amount: money.New(refAmt, orig.Amount.Currency), Cleared: true,
				}
				if !ref.Date.After(parityDay(now.Year(), now.Month(), now.Day())) {
					ds.Transactions = append(ds.Transactions, ref)
					ds.TxnLinks = append(ds.TxnLinks, domain.TxnLink{
						ID: "lnk-r1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{orig.ID, ref.ID},
					})
				}
				break
			}
		}
	}
	// Add 1 same-currency transfer between checking and card (if same currency).
	if acctCur["a-chk"] == acctCur["a-card"] {
		c := acctCur["a-chk"]
		dt := parityDay(now.Year(), now.Month(), 2)
		ds.Transactions = append(ds.Transactions,
			domain.Transaction{ID: "tx-xfer-out", AccountID: "a-chk", TransferAccountID: "a-card", TransferGroupID: "tg1", Date: dt, Payee: "Card Pay", Amount: money.New(-100_00, c), Cleared: true},
			domain.Transaction{ID: "tx-xfer-in", AccountID: "a-card", TransferAccountID: "a-chk", TransferGroupID: "tg1", Date: dt, Payee: "Card Pay", Amount: money.New(100_00, c), Cleared: true},
		)
	}

	return parityHousehold{
		name: fmt.Sprintf("random/seed-%d", seed),
		now:  now,
		data: ds,
	}
}
