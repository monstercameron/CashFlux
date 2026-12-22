// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/validate"
)

// ExpectedTransferPreview binds the ordinary transfer preview to the accounts,
// saved FX settings and account ledger rows used to calculate it.
type ExpectedTransferPreview struct {
	Params          TransferParams
	Balances        TransferPreview
	FromAccountName string
	ToAccountName   string
	FromAmount      money.Money
	ToAmount        money.Money

	params      TransferParams
	balances    TransferPreview
	fromAccount domain.Account
	toAccount   domain.Account
	settings    store.Settings
	fromRows    []domain.Transaction
	toRows      []domain.Transaction
	fromAmount  money.Money
	toAmount    money.Money
}

// PreviewExpectedTransfer normalizes defaults, then records all financial
// inputs used by the shared transfer preview math.
func (a *App) PreviewExpectedTransfer(p TransferParams) (ExpectedTransferPreview, error) {
	if err := a.ready(); err != nil {
		return ExpectedTransferPreview{}, err
	}
	if p.FromAccountID == "" || p.ToAccountID == "" || p.FromAccountID == p.ToAccountID || p.AmountMinor <= 0 || p.ReceivedMinor < 0 || p.FeeMinor < 0 {
		return ExpectedTransferPreview{}, fmt.Errorf("transfer preview: invalid account or amount")
	}
	if strings.TrimSpace(p.OperationID) == "" {
		p.OperationID = id.New()
	}
	if p.Date.IsZero() {
		p.Date = a.clock()
	}
	p.Date = normalizeTransactionDate(p.Date)
	if p.Desc == "" {
		p.Desc = "Transfer"
	}
	if p.Source == "" {
		p.Source = domain.TxnSourceManual
	}
	from, to, err := a.expectedTransferAccounts(p.FromAccountID, p.ToAccountID)
	if err != nil {
		return ExpectedTransferPreview{}, err
	}
	if from.Archived || to.Archived {
		return ExpectedTransferPreview{}, fmt.Errorf("transfer: archived accounts cannot be used")
	}
	settings, err := a.store.GetSettings()
	if err != nil {
		return ExpectedTransferPreview{}, fmt.Errorf("transfer preview: read settings: %w", err)
	}
	settings.OpenAIKey = ""
	allRows, err := a.store.ListTransactions()
	if err != nil {
		return ExpectedTransferPreview{}, fmt.Errorf("transfer preview: read ledger: %w", err)
	}
	rows := allRows
	fromRows, toRows := accountTransactions(rows, from.ID), accountTransactions(rows, to.ID)
	fromBal, err := ledger.Balance(from, fromRows)
	if err != nil {
		return ExpectedTransferPreview{}, err
	}
	toBal, err := ledger.Balance(to, toRows)
	if err != nil {
		return ExpectedTransferPreview{}, err
	}
	rates := settingsRates(settings)
	fromLeg, toLeg, err := transferLegsWithRates(from, to, p.AmountMinor, p.ReceivedMinor, rates)
	if err != nil {
		return ExpectedTransferPreview{}, err
	}
	pv, err := transferPreviewBalances(from, to, fromBal, toBal, fromLeg, toLeg, p.FeeMinor)
	if err != nil {
		return ExpectedTransferPreview{}, err
	}
	settingsCopy, err := cloneSettings(settings)
	if err != nil {
		return ExpectedTransferPreview{}, fmt.Errorf("transfer preview: copy settings: %w", err)
	}
	fromCopy, err := cloneTransactionsChecked(fromRows)
	if err != nil {
		return ExpectedTransferPreview{}, fmt.Errorf("transfer preview: copy source ledger: %w", err)
	}
	toCopy, err := cloneTransactionsChecked(toRows)
	if err != nil {
		return ExpectedTransferPreview{}, fmt.Errorf("transfer preview: copy destination ledger: %w", err)
	}
	return ExpectedTransferPreview{Params: p, Balances: pv, FromAccountName: from.Name, ToAccountName: to.Name,
		FromAmount: fromLeg, ToAmount: toLeg, params: p, balances: pv, fromAccount: from, toAccount: to,
		settings: settingsCopy, fromRows: fromCopy, toRows: toCopy,
		fromAmount: fromLeg, toAmount: toLeg}, nil
}

// CreateTransferPairExpected commits only if both previewed accounts, their
// ledger rows and saved FX settings are still current. It uses the same transfer
// legs and row construction as CreateTransferPair.
func (a *App) CreateTransferPairExpected(preview ExpectedTransferPreview) (string, string, error) {
	if err := a.roleGuard(); err != nil {
		return "", "", err
	}
	p := preview.params
	if strings.TrimSpace(p.OperationID) == "" || !sameJSON(preview.Params, preview.params) || !sameJSON(preview.Balances, preview.balances) ||
		preview.FromAccountName != preview.fromAccount.Name || preview.ToAccountName != preview.toAccount.Name ||
		!sameJSON(preview.FromAmount, preview.fromAmount) || !sameJSON(preview.ToAmount, preview.toAmount) ||
		preview.fromAccount.ID != p.FromAccountID || preview.toAccount.ID != p.ToAccountID {
		return "", "", fmt.Errorf("transfer: invalid preview")
	}
	legs, outID, inID, err := buildTransferRows(p, preview.fromAccount, preview.toAccount, settingsRates(preview.settings))
	if err != nil {
		return "", "", err
	}
	exists, err := a.expectedTransferAlreadyCommitted(legs)
	if err != nil {
		return "", "", err
	}
	if exists {
		return outID, inID, nil
	}
	from, to, err := a.expectedTransferAccounts(p.FromAccountID, p.ToAccountID)
	if err != nil || from.Archived || to.Archived || !sameJSON(from, preview.fromAccount) || !sameJSON(to, preview.toAccount) {
		return "", "", fmt.Errorf("transfer: account changed since preview")
	}
	settings, err := a.store.GetSettings()
	if err != nil {
		return "", "", fmt.Errorf("transfer: read settings: %w", err)
	}
	settings.OpenAIKey = ""
	if !sameTransferCurrencySettings(settings, preview.settings) {
		return "", "", fmt.Errorf("transfer: saved currency settings changed since preview")
	}
	rows, err := a.store.ListTransactions()
	if err != nil {
		return "", "", fmt.Errorf("transfer: read ledger: %w", err)
	}
	if !sameTransactionSet(accountTransactions(rows, from.ID), preview.fromRows) ||
		!sameTransactionSet(accountTransactions(rows, to.ID), preview.toRows) {
		return "", "", fmt.Errorf("transfer: account ledger changed since preview")
	}
	if err := a.writeExpectedTransfer(preview, legs); err != nil {
		return "", "", err
	}
	return outID, inID, nil
}

func (a *App) expectedTransferAlreadyCommitted(rows []domain.Transaction) (bool, error) {
	found := 0
	for _, expected := range rows {
		current, ok, err := a.store.GetTransaction(expected.ID)
		if err != nil {
			return false, fmt.Errorf("transfer: check operation ID: %w", err)
		}
		if !ok {
			continue
		}
		found++
		if !sameTransaction(current, expected) {
			return false, fmt.Errorf("transfer: operation ID already belongs to a different transfer")
		}
	}
	if found == 0 {
		return false, nil
	}
	if found != len(rows) {
		return false, fmt.Errorf("transfer: a previous attempt left an incomplete transfer; no additional rows were written")
	}
	return true, nil
}

func buildTransferRows(p TransferParams, from, to domain.Account, rates currency.Rates) ([]domain.Transaction, string, string, error) {
	if p.AmountMinor <= 0 || p.ReceivedMinor < 0 || p.FeeMinor < 0 {
		return nil, "", "", fmt.Errorf("transfer: invalid amount")
	}
	fromMoney, toMoney, err := transferLegsWithRates(from, to, p.AmountMinor, p.ReceivedMinor, rates)
	if err != nil {
		return nil, "", "", err
	}
	when := normalizeTransactionDate(p.Date)
	desc := p.Desc
	if desc == "" {
		desc = "Transfer"
	}
	source := p.Source
	if source == "" {
		source = domain.TxnSourceManual
	}
	outID, inID := transferID(p.OperationID, "out"), transferID(p.OperationID, "in")
	// One id names the relationship and both legs carry it, so later pair operations never have to
	// re-derive the partner from date, amount, sign and account (an edited amount or an FX pair
	// would defeat that).
	groupID := transferGroupID(p, when, desc, source)
	out := domain.Transaction{ID: outID, AccountID: from.ID, TransferAccountID: to.ID,
		TransferGroupID: groupID, Amount: fromMoney, Date: when, Desc: desc, Payee: to.Name,
		Reviewed: true, Source: source}
	in := domain.Transaction{ID: inID, AccountID: to.ID, TransferAccountID: from.ID,
		TransferGroupID: groupID, Amount: toMoney, Date: when, Desc: desc, Payee: from.Name,
		Reviewed: true, Source: source}
	legs := []domain.Transaction{out, in}
	if p.FeeMinor > 0 {
		legs = append(legs, domain.Transaction{ID: transferID(p.OperationID, "fee"), AccountID: from.ID,
			Amount: money.New(-from.InflowSign()*p.FeeMinor, from.Currency), Date: when,
			Desc: desc + " — fee", Payee: to.Name, Reviewed: true, Source: source})
	}
	return legs, outID, inID, nil
}

func (a *App) writeExpectedTransfer(preview ExpectedTransferPreview, legs []domain.Transaction) error {
	accounts, err := a.store.ListAccounts()
	if err != nil {
		return fmt.Errorf("transfer: read accounts: %w", err)
	}
	for _, row := range legs {
		if issues := validate.ValidateTransaction(row, accounts...); !issues.OK() {
			return issues
		}
		if err := a.validateCustom("transaction", row.Custom); err != nil {
			return err
		}
	}
	receipt, err := json.Marshal(legs)
	if err != nil {
		return fmt.Errorf("transfer: encode operation receipt: %w", err)
	}
	fromData, err := json.Marshal(preview.fromAccount)
	if err != nil {
		return fmt.Errorf("transfer: encode expected source account: %w", err)
	}
	toData, err := json.Marshal(preview.toAccount)
	if err != nil {
		return fmt.Errorf("transfer: encode expected destination account: %w", err)
	}
	changes := []store.RecordChange{
		{Table: "accounts", ID: preview.fromAccount.ID, Before: fromData, After: fromData},
		{Table: "accounts", ID: preview.toAccount.ID, Before: toData, After: toData},
		{Table: "transfer_operations", ID: preview.params.OperationID, After: receipt},
	}
	for _, row := range append(append([]domain.Transaction(nil), preview.fromRows...), preview.toRows...) {
		data, err := json.Marshal(row)
		if err != nil {
			return fmt.Errorf("transfer: encode expected transaction %s: %w", row.ID, err)
		}
		changes = append(changes, store.RecordChange{Table: "transactions", ID: row.ID, Before: data, After: data})
	}
	for _, row := range legs {
		data, err := json.Marshal(row)
		if err != nil {
			return fmt.Errorf("transfer: encode leg: %w", err)
		}
		changes = append(changes, store.RecordChange{Table: "transactions", ID: row.ID, After: data})
	}
	if err := a.store.ReplayChangesExpected(changes); err != nil {
		return fmt.Errorf("transfer: commit expected preview: %w", err)
	}
	a.fireTxnMutated()
	return nil
}

func accountTransactions(rows []domain.Transaction, accountID string) []domain.Transaction {
	out := make([]domain.Transaction, 0)
	for _, row := range rows {
		if row.AccountID == accountID {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (a *App) expectedTransferAccounts(fromID, toID string) (domain.Account, domain.Account, error) {
	if fromID == "" || toID == "" || fromID == toID {
		return domain.Account{}, domain.Account{}, fmt.Errorf("transfer: source and destination accounts must differ")
	}
	from, ok, err := a.store.GetAccount(fromID)
	if err != nil {
		return domain.Account{}, domain.Account{}, fmt.Errorf("transfer: read source account: %w", err)
	}
	if !ok {
		return domain.Account{}, domain.Account{}, fmt.Errorf("transfer: source account no longer exists")
	}
	to, ok, err := a.store.GetAccount(toID)
	if err != nil {
		return domain.Account{}, domain.Account{}, fmt.Errorf("transfer: read destination account: %w", err)
	}
	if !ok {
		return domain.Account{}, domain.Account{}, fmt.Errorf("transfer: destination account no longer exists")
	}
	return from, to, nil
}

// sameTransferCurrencySettings reports whether two settings values price a transfer identically:
// only the base currency and the saved exchange rates matter, so unrelated settings writes (theme,
// music state, refresh timestamps) never fail a previewed transfer.
func sameTransferCurrencySettings(a, b store.Settings) bool {
	if settingsRates(a).Base != settingsRates(b).Base || len(a.FXRates) != len(b.FXRates) {
		return false
	}
	for code, rate := range a.FXRates {
		if other, ok := b.FXRates[code]; !ok || other != rate {
			return false
		}
	}
	return true
}

func settingsRates(settings store.Settings) currency.Rates {
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	return currency.Rates{Base: base, Rates: settings.FXRates}
}

// cloneTransactions deep-copies rows for callers that have no error path; the account and transfer
// previews use cloneTransactionsChecked and fail instead of keeping a bad copy.
func cloneTransactions(rows []domain.Transaction) []domain.Transaction {
	out, _ := cloneTransactionsChecked(rows)
	return out
}

func cloneTransactionsChecked(rows []domain.Transaction) ([]domain.Transaction, error) {
	encoded, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	var out []domain.Transaction
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func cloneSettings(s store.Settings) (store.Settings, error) {
	encoded, err := json.Marshal(s)
	if err != nil {
		return store.Settings{}, err
	}
	var out store.Settings
	if err := json.Unmarshal(encoded, &out); err != nil {
		return store.Settings{}, err
	}
	return out, nil
}

func sameTransactionSet(a, b []domain.Transaction) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || !sameTransaction(a[i], b[i]) {
			return false
		}
	}
	return true
}

func sameJSON(a, b any) bool {
	left, err1 := json.Marshal(a)
	right, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(left) == string(right)
}

// accountConvention is how the account stores its balance at rest, taken from its fixed liability
// sign rather than inferred from balances, so a corrected opening balance or a card in credit
// never flips the sign a typed figure is booked with.
func accountConvention(account domain.Account) reconcile.Convention {
	switch {
	case !account.IsLiability():
		return reconcile.AsStated
	case account.InflowSign() < 0:
		return reconcile.PositiveOwed
	default:
		return reconcile.NegativeOwed
	}
}

func storedBalance(stated int64, convention reconcile.Convention) (int64, error) {
	if convention == reconcile.PositiveOwed {
		return checkedNegate(stated)
	}
	return stated, nil
}

func checkedNegate(v int64) (int64, error) {
	if v == math.MinInt64 {
		return 0, fmt.Errorf("balance update: amount is outside the supported range")
	}
	return -v, nil
}

func checkedAdd(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, fmt.Errorf("amount is outside the supported range")
	}
	return a + b, nil
}
