// SPDX-License-Identifier: MIT

package importdraft

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/staging"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// RunningBalance keeps the balance printed beside one imported row.
type RunningBalance struct {
	Amount int64
	Has    bool
}

// RunningBalanceCheck reports whether running balances printed beside rows add up.
// It reuses statement.Breaks and statement.Off (proved in Lean and used by the kernel).
type RunningBalanceCheck struct {
	HasBalances bool
	LineCount   int
	BreakLine   int // 1-based row number where balance stopped adding up; 0 means OK
	BreakCount  int
	Start       int64
	End         int64
	Off         int64
	HasOff      bool
}

// StatementParseOptions holds user overrides for parsing pasted or file statements.
type StatementParseOptions struct {
	DateOrder    string
	NumberFormat string
	TurnSigns    bool
	SignChoice   string // "", "minus", or "plus"
}

// StatementDraftResult holds every line returned by statement.OpenTextIn, keeping
// unreadable lines with their raw text and reasons so nothing is silently dropped.
type StatementDraftResult struct {
	Rows             []extract.Row
	Errors           map[string]string
	Balances         map[string]RunningBalance
	DateOrder        statement.DateOrder
	NumberFormat     string
	AmbiguousDates   int
	AmbiguousNumbers int
	InvalidRows      int
	SignExample      string
	Meta             StatementMeta
	NeedsWizard      bool
	Structured       bool
	Err              error
}

// ContraryCardSign returns an example amount when a credit-card statement appears
// to write purchases as positive numbers: either a likely card repayment came out
// negative, or most non-repayment lines in a single-amount file are positive.
// Shared with internal/kernel/documents so both apps use the exact same rule.
func ContraryCardSign(account domain.Account, lines []statement.Line, code string, units currency.Units, singleAmount bool) string {
	var firstPositive string
	positive, negative := 0, 0
	for _, line := range lines {
		if !line.HasAmount || line.Amount == 0 {
			continue
		}
		if line.Amount < 0 {
			if IsLikelyCardRepayment(account, line.Text, -line.Amount) {
				return units.Plain(money.New(line.Amount, code))
			}
			negative++
			continue
		}
		if account.Type == domain.TypeCreditCard && !IsLikelyCardRepayment(account, line.Text, line.Amount) {
			positive++
			firstPositive = cmp.Or(firstPositive, units.Plain(money.New(line.Amount, code)))
		}
	}
	if singleAmount && account.Type == domain.TypeCreditCard && positive > negative {
		return firstPositive
	}
	return ""
}

// ContraryCardSignForBatch checks a staged batch on a credit card account using
// the same ContraryCardSign rule as the kernel.
func ContraryCardSignForBatch(account domain.Account, batch staging.Batch, units currency.Units) string {
	if account.Type != domain.TypeCreditCard {
		return ""
	}
	lines := make([]statement.Line, 0, len(batch.Rows))
	for _, row := range batch.Rows {
		if !row.Approved() {
			continue
		}
		lines = append(lines, statement.Line{
			Text:      row.RawDescription,
			Amount:    row.AmountMinor,
			HasAmount: true,
		})
	}
	return ContraryCardSign(account, lines, account.Currency, units, true)
}

// PreflightSummary computes the CSV batch preview and, unless signs were already
// flipped, checks whether a credit-card CSV appears to list purchases as positive.
func PreflightSummary(batch staging.Batch, accounts []domain.Account, txns []domain.Transaction, accountID string, units currency.Units, turnSigns bool) (Preview, string) {
	preview := BatchPreview(batch, accounts, txns, accountID, units)
	signExample := ""
	if !turnSigns {
		if ac, ok := domain.AccountByID(accounts, accountID); ok {
			signExample = ContraryCardSignForBatch(ac, batch, units)
		}
	}
	return preview, signExample
}

// ParseStatementDraftForAccount looks up accountID in accounts and parses the statement text.
func ParseStatementDraftForAccount(data string, accounts []domain.Account, accountID, cur string, units currency.Units, opts StatementParseOptions, translate Translate) StatementDraftResult {
	acct, hasAcct := domain.AccountByID(accounts, accountID)
	return ParseStatementDraft(data, acct, hasAcct, cur, units, opts, translate)
}

// RunningBalanceNotice checks printed running balances and formats the review banner message.
func RunningBalanceNotice(rows []extract.Row, balances map[string]RunningBalance, accounts []domain.Account, accountID, cur string, units currency.Units, translate Translate, formatMoney func(money.Money) string) (msg string, warn bool, show bool) {
	isLiability := false
	if ac, ok := domain.AccountByID(accounts, accountID); ok {
		isLiability = ac.IsLiability()
	}
	check := CheckRunningBalances(rows, balances, isLiability, units.Decimals(cur))
	if !check.HasBalances {
		return "", false, false
	}
	if check.BreakLine == 0 {
		return translate("importux.runningBalanceOk", check.LineCount), false, true
	}
	if check.HasOff && check.Off != 0 {
		gap := check.Off
		if gap < 0 {
			gap = -gap
		}
		return translate("importux.runningBalanceGap", check.BreakLine, formatMoney(money.New(gap, cur))), true, true
	}
	return translate("importux.runningBalanceBreak", check.BreakLine), true, true
}

// ParseStatementDraft parses pasted bank/card text (CSV, TSV, pipe, plain-text
// listing, or OFX/QFX) using statement.OpenTextIn so every line is accounted for.
// Unreadable lines are kept in Rows with their raw text and explained in Errors.
func ParseStatementDraft(data string, account domain.Account, hasAccount bool, cur string, units currency.Units, opts StatementParseOptions, translate Translate) StatementDraftResult {
	res := StatementDraftResult{
		Errors:       map[string]string{},
		Balances:     map[string]RunningBalance{},
		NumberFormat: opts.NumberFormat,
	}
	dec := units.Decimals(cur)
	src, err := statement.OpenTextIn(data, cur, units)
	if err != nil {
		res.Err = err
		return res
	}
	turned := opts.TurnSigns || opts.SignChoice == "plus"
	if len(src.Accounts) > 0 {
		res.Structured = true
		var allLines []statement.Line
		for _, acct := range src.Accounts {
			allLines = append(allLines, statement.ReadAccount(acct, turned, dec)...)
		}
		if ofxRes, oerr := ofx.ParseDetailed(strings.NewReader(data), dec); oerr == nil {
			res.Meta = StatementMeta{
				StatementStart: ofxRes.StatementStart,
				StatementEnd:   ofxRes.StatementEnd,
				HasClosing:     ofxRes.HasClosingBalance,
				ClosingMinor:   ofxRes.ClosingBalanceMinor,
				ClosingAsOf:    ofxRes.ClosingBalanceAsOf,
			}
		}
		appendDraftLines(&res, allLines, cur, dec, translate)
		if hasAccount && opts.SignChoice == "" {
			res.SignExample = ContraryCardSign(account, allLines, cur, units, true)
		}
		return res
	}

	reading, doubts := src.Settle(dec)
	if src.Separator != 0 && !reading.Layout.Usable() {
		res.NeedsWizard = true
		return res
	}
	reading.Turned = turned
	reading.Card = hasAccount && account.Type == domain.TypeCreditCard
	if opts.DateOrder != "" {
		reading.Order = statement.DateOrder(opts.DateOrder)
		doubts.Order.Settled = true
	}
	switch opts.NumberFormat {
	case "dot":
		reading.Decimal = '.'
		doubts.Decimal.Settled = true
	case "comma":
		reading.Decimal = ','
		doubts.Decimal.Settled = true
	}
	res.DateOrder = reading.Order
	if reading.Decimal == ',' {
		res.NumberFormat = "comma"
	} else if reading.Decimal == '.' {
		res.NumberFormat = "dot"
	} else if res.NumberFormat == "" {
		res.NumberFormat = "auto"
	}
	if doubts.Order.Open() {
		res.AmbiguousDates = 1
	}
	if doubts.Decimal.Open() {
		res.AmbiguousNumbers = 1
	}
	lines := src.Read(reading, dec)
	appendDraftLines(&res, lines, cur, dec, translate)
	if hasAccount && opts.SignChoice == "" {
		res.SignExample = ContraryCardSign(account, lines, cur, units, reading.Layout.Amount >= 0)
		if res.SignExample == "" && doubts.Sign.Open() && account.Type == domain.TypeCreditCard {
			res.SignExample = doubts.Sign.Example
		}
	}
	return res
}

func appendDraftLines(res *StatementDraftResult, lines []statement.Line, cur string, dec int, translate Translate) {
	for i, line := range lines {
		num := line.Number
		if num <= 0 {
			num = i + 1
		}
		rowID := "stmt-line-" + strconv.Itoa(num)
		row := extract.Row{
			ID:          rowID,
			Description: line.Text,
			Category:    line.Category,
			Currency:    cmp.Or(line.Currency, cur),
		}
		if !line.Day.IsZero() {
			row.Date = dateutil.FormatDate(line.Day)
		}
		if line.HasAmount {
			row.Amount = money.FormatMinor(line.Amount, dec)
		}
		if line.Flaw != "" {
			raw := Clean(line.Raw)
			if strings.TrimSpace(row.Description) == "" {
				row.Description = raw
			} else if raw != "" && !strings.Contains(row.Description, raw) {
				row.Description = row.Description + " (" + raw + ")"
			}
			res.Errors[rowID] = unreadableLineReason(num, line.Flaw, raw, translate)
			res.InvalidRows++
		}
		row.File = row.Line()
		res.Rows = append(res.Rows, row)
		if line.HasBalance {
			res.Balances[rowID] = RunningBalance{Amount: line.Balance, Has: true}
		}
	}
}

func unreadableLineReason(num int, flaw statement.Flaw, raw string, translate Translate) string {
	key := "impc.unreadableOther"
	switch flaw {
	case statement.BadDay:
		key = "impc.unreadableDay"
	case statement.BadAmount:
		key = "impc.unreadableAmount"
	case statement.NoText:
		key = "impc.unreadableText"
	case statement.TooShort:
		key = "impc.unreadableShort"
	}
	if translate == nil {
		return key + ": " + raw
	}
	return translate("impc.unreadableLine", num, translate(key), raw)
}

// CheckRunningBalances compares amounts and running balances printed beside rows
// using statement.Breaks and statement.Off — the same Lean-proved check used by
// internal/kernel/documents. Both chronological and reverse-chronological orders
// (and positive-owed debt balances) are tried; the orientation with fewest breaks wins.
func CheckRunningBalances(rows []extract.Row, balances map[string]RunningBalance, isLiability bool, dec int) RunningBalanceCheck {
	type numberedStep struct {
		rowNum int
		step   statement.Step
	}
	var plain []numberedStep
	for i, row := range rows {
		bal, ok := balances[row.ID]
		if !ok || !bal.Has {
			continue
		}
		amt, err := money.ParseMinor(strings.TrimSpace(row.Amount), dec)
		if err != nil {
			continue
		}
		plain = append(plain, numberedStep{rowNum: i + 1, step: statement.Step{Amount: amt, Balance: bal.Amount}})
	}
	if len(plain) < 2 {
		return RunningBalanceCheck{}
	}
	rev := make([]numberedStep, len(plain))
	for i := range plain {
		rev[i] = plain[len(plain)-1-i]
	}
	ways := [][]numberedStep{plain, rev}
	if isLiability {
		for _, w := range [][]numberedStep{plain, rev} {
			owed := make([]numberedStep, len(w))
			for i, s := range w {
				owed[i] = numberedStep{rowNum: s.rowNum, step: statement.Step{Amount: s.step.Amount, Balance: -s.step.Balance}}
			}
			ways = append(ways, owed)
		}
	}
	var best []numberedStep
	bestFirst, bestCount := 0, -1
	for _, w := range ways {
		steps := make([]statement.Step, len(w))
		for i, s := range w {
			steps[i] = s.step
		}
		first, count := statement.Breaks(steps)
		if bestCount < 0 || count < bestCount {
			best, bestFirst, bestCount = w, first, count
		}
	}
	out := RunningBalanceCheck{
		HasBalances: true,
		LineCount:   len(best),
		BreakCount:  bestCount,
	}
	if bestFirst > 0 && bestFirst-1 < len(best) {
		out.BreakLine = best[bestFirst-1].rowNum
	}
	if start, err := money.Sub(best[0].step.Balance, best[0].step.Amount); err == nil {
		out.Start = start
		out.End = best[len(best)-1].step.Balance
		amounts := make([]int64, len(best))
		for i, s := range best {
			amounts[i] = s.step.Amount
		}
		if off, err := statement.Off(out.Start, out.End, amounts); err == nil {
			out.Off, out.HasOff = off, true
		}
	}
	return out
}

// FlipRowSigns negates every readable row amount in exact minor units.
func FlipRowSigns(rows []extract.Row, dec int) []extract.Row {
	out := make([]extract.Row, len(rows))
	for i, row := range rows {
		next := row
		if minor, err := money.ParseMinor(strings.TrimSpace(row.Amount), dec); err == nil && minor != 0 {
			if neg, nerr := money.Neg(minor); nerr == nil {
				next.Amount = money.FormatMinor(neg, dec)
			}
		}
		out[i] = next
	}
	return out
}
