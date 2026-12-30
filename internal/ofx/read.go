// SPDX-License-Identifier: MIT

package ofx

import (
	"errors"
	"html"
	"strings"
)

// ErrFormat reports a text that is not OFX.
var ErrFormat = errors.New("ofx: unrecognized format")

// ErrDamaged reports an OFX text that holds no statement, or ends before its first transaction does.
var ErrDamaged = errors.New("ofx: the file is damaged")

// Transaction is one transaction as it stands in the file, whether or not it can be read.
type Transaction struct {
	// Raw is the part of the file it was read from.
	Raw                             string
	Posted, Amount, ID, Name, Memo  string
	Kind, CheckNumber, CurrencyCode string
}

// Statement is one account's part of a file, with every value as it stands there.
type Statement struct {
	AccountID, Currency string
	Start, End          string
	Balance, BalanceDay string
	Card                bool
	// Investment is an account with securities. Transactions are the payments from and to its cash, and Trades
	// is how many purchases, sales and dividends of securities there are, which are not read.
	Investment   bool
	Trades       int
	Transactions []Transaction
	// Cut says that the file ends before the end of this statement, its last one, or right after it:
	// later transactions may be missing, and so may further accounts.
	Cut bool
}

// IsOFX reports whether a text looks like OFX or QFX.
func IsOFX(text string) bool {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if len(text) > 4096 {
		text = text[:4096]
	}
	text = strings.ToUpper(text)
	return strings.HasPrefix(text, "OFXHEADER:") || strings.Contains(text, "<OFX>")
}

// Read splits OFX into statements and transactions. It reads the older kind (1.x, where a value ends
// at the next tag) and the newer one (2.x, XML) alike, however the tags are spread over lines, and
// leaves out no transaction: what a value says is for the caller to judge. Transactions of accounts
// that the file names more than once are put together. Of a file that breaks off, only whole
// transactions are returned, because half an amount looks like another amount.
func Read(text string) ([]Statement, error) {
	if !IsOFX(text) {
		return nil, ErrFormat
	}
	r := reader{text: text}
	r.run()
	var out []Statement
	whole := 0
	for _, s := range r.statements {
		whole += len(s.Transactions)
		if s.Investment && len(s.Transactions) == 0 && s.Trades == 0 {
			continue
		}
		if len(s.Transactions) > 0 || s.AccountID != "" || s.Balance != "" {
			out = append(out, *s)
		}
	}
	switch {
	case len(r.statements) == 0, !r.ended && whole == 0:
		return nil, ErrDamaged
	case !r.ended:
		out[len(out)-1].Cut = true
	}
	return out, nil
}

type reader struct {
	text       string
	statements []*Statement
	within     []string // the open aggregates that matter: LEDGERBAL, AVAILBAL, BANKACCTTO, …
	current    *Transaction
	start      int  // where current began
	ended      bool // the end of the OFX was there
}

// aggregates are the tags whose content belongs to them and not to what is around them.
var aggregates = map[string]bool{
	"LEDGERBAL": true, "AVAILBAL": true, "BANKACCTFROM": true, "CCACCTFROM": true, "BANKACCTTO": true,
	"CCACCTTO": true, "INVACCTFROM": true, "PAYEE": true, "CURRENCY": true, "ORIGCURRENCY": true, "BAL": true,
}

func (r *reader) run() {
	for at := 0; ; {
		open := strings.IndexByte(r.text[at:], '<')
		if open < 0 {
			return
		}
		open += at
		end := strings.IndexByte(r.text[open:], '>')
		if end < 0 {
			return
		}
		end += open
		// A "<" that no tag begins with is part of the text, as in "A < B".
		open += strings.LastIndexByte(r.text[open:end], '<')
		tag := r.text[open+1 : end]
		if strings.HasPrefix(tag, "![CDATA[") || strings.HasPrefix(tag, "?") || strings.HasPrefix(tag, "!") {
			at = end + 1
			continue
		}
		value, next := r.value(end + 1)
		if closing, ok := strings.CutPrefix(tag, "/"); ok {
			r.close(strings.ToUpper(strings.TrimSpace(closing)), end+1)
		} else {
			r.open(strings.ToUpper(strings.TrimSpace(strings.TrimSuffix(tag, "/"))), value, open)
		}
		at = next
	}
}

// value returns what follows a tag, up to the next one, and where that is.
func (r *reader) value(from int) (string, int) {
	rest := r.text[from:]
	if inside, ok := strings.CutPrefix(strings.TrimLeft(rest, " \t\r\n"), "<![CDATA["); ok {
		content, _, _ := strings.Cut(inside, "]]>")
		return strings.TrimSpace(content), from + strings.Index(rest, "<![CDATA[") + len("<![CDATA[") + len(content)
	}
	end := strings.IndexByte(rest, '<')
	if end < 0 {
		end = len(rest)
	}
	return strings.TrimSpace(html.UnescapeString(rest[:end])), from + end
}

func (r *reader) statement() *Statement {
	if len(r.statements) == 0 {
		r.statements = append(r.statements, &Statement{})
	}
	return r.statements[len(r.statements)-1]
}

func (r *reader) open(tag, value string, at int) {
	switch {
	case tag == "STMTRS" || tag == "CCSTMTRS" || tag == "INVSTMTRS":
		r.finish(at)
		r.statements = append(r.statements, &Statement{Card: tag == "CCSTMTRS", Investment: tag == "INVSTMTRS"})
		r.within = nil
	case tag == "INVTRAN":
		r.finish(at)
		r.statement().Trades++
	case tag == "STMTTRN":
		r.finish(at)
		r.current, r.start, r.within = &Transaction{}, at, nil
	case aggregates[tag]:
		r.within = append(r.within, tag)
	case value == "":
	case r.current != nil:
		r.transactionValue(tag, value)
	default:
		r.statementValue(tag, value)
	}
}

func (r *reader) transactionValue(tag, value string) {
	inside := ""
	if len(r.within) > 0 {
		inside = r.within[len(r.within)-1]
	}
	fields := map[string]*string{
		"DTPOSTED": &r.current.Posted, "TRNAMT": &r.current.Amount, "FITID": &r.current.ID, "NAME": &r.current.Name,
		"MEMO": &r.current.Memo, "TRNTYPE": &r.current.Kind, "CHECKNUM": &r.current.CheckNumber,
	}
	if inside == "CURRENCY" && tag == "CURSYM" {
		r.current.CurrencyCode = strings.ToUpper(value)
		return
	}
	field := fields[tag]
	if field == nil || *field != "" || inside != "" && !(inside == "PAYEE" && tag == "NAME") {
		return
	}
	*field = value
}

func (r *reader) statementValue(tag, value string) {
	s := r.statement()
	inside := ""
	if len(r.within) > 0 {
		inside = r.within[len(r.within)-1]
	}
	switch {
	case tag == "ACCTID" && (inside == "BANKACCTFROM" || inside == "CCACCTFROM" || inside == "INVACCTFROM"):
		r.account(value)
	case tag == "CURDEF":
		s.Currency = strings.ToUpper(value)
	case tag == "DTSTART":
		s.Start = value
	case tag == "DTEND":
		s.End = value
	case tag == "BALAMT" && inside == "LEDGERBAL":
		s.Balance = value
	case tag == "DTASOF" && inside == "LEDGERBAL":
		s.BalanceDay = value
	}
}

// account names the account of the statement being read, or goes on with the one that has it.
func (r *reader) account(id string) {
	last := len(r.statements) - 1
	for i, s := range r.statements[:last] {
		if s.AccountID == id && len(r.statements[last].Transactions) == 0 {
			r.statements = append(append(r.statements[:i:i], r.statements[i+1:last]...), s)
			return
		}
	}
	r.statements[last].AccountID = id
}

func (r *reader) close(tag string, end int) {
	if tag == "STMTTRN" {
		r.finish(end)
		return
	}
	if tag == "BANKTRANLIST" || tag == "INVTRANLIST" || tag == "STMTRS" || tag == "CCSTMTRS" || tag == "INVSTMTRS" || tag == "OFX" {
		// The older kind may leave out the end of a transaction.
		r.finish(end - len(tag) - 3)
		r.within, r.ended = nil, r.ended || tag == "OFX"
		return
	}
	for i := len(r.within) - 1; i >= 0; i-- {
		if r.within[i] == tag {
			r.within = r.within[:i]
			return
		}
	}
}

func (r *reader) finish(end int) {
	if r.current == nil {
		return
	}
	r.current.Raw = strings.Join(strings.Fields(r.text[r.start:end]), " ")
	s := r.statement()
	s.Transactions = append(s.Transactions, *r.current)
	r.current, r.within = nil, nil
}
