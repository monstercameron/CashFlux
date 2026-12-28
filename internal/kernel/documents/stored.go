// SPDX-License-Identifier: MIT

package documents

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// A finished import is kept in three places: a domain.Document, which other areas know, a head with
// what the list shows, and the lines. The list reads the heads alone.
//
// Until then it is a document and a draft. A draft is written with every answer and is not part of
// the history. It stays when the import is added, so that undoing that brings the review back.
func headName(id string) string  { return "cashflux:import:" + id }
func linesName(id string) string { return "cashflux:import-lines:" + id }
func draftName(id string) string { return "cashflux:import-draft:" + id }

// fileName is where a file is kept that a service can read, until the import is added or thrown away.
func fileName(id string) string { return "cashflux:import-file:" + id }

type draft struct {
	Head  head   `json:"head"`
	Lines []line `json:"lines,omitempty"`
}

// head is what an import is, without its lines.
type head struct {
	ID        string `json:"id"`
	File      string `json:"file,omitempty"`
	MIME      string `json:"mime,omitempty"`
	Kind      Kind   `json:"kind"`
	Sum       string `json:"sum,omitempty"` // of the contents, to know the file again
	AccountID string `json:"account,omitempty"`
	FileID    string `json:"fileId,omitempty"` // the copy in Files
	// Part is what the file calls the account, with only the last four digits of a number. Alike means
	// that another account of the file is called the same.
	Part  string    `json:"part,omitempty"`
	Alike bool      `json:"alike,omitempty"`
	Begun time.Time `json:"begun"`
	Added time.Time `json:"added,omitzero"`
	Taken time.Time `json:"taken,omitzero"`
	// Old: it was added by a version that did not keep its lines.
	Old bool `json:"old,omitempty"`
	// Only is the one payment such an import brought in.
	Only *purchase `json:"only,omitempty"`
	// Unread: only a service can read the file. Locked says that it is because the file is protected.
	Unread bool `json:"unread,omitempty"`
	Locked bool `json:"locked,omitempty"`
	// Held: the file is kept until the import is added, because a service can read it, or read it again.
	Held bool `json:"held,omitempty"`
	// ReadBy is the service that read the lines, and Readings how often one did. An answer to an earlier
	// question never takes the place of a later reading. Model: formal/documents/Reading.tla.
	ReadBy   string `json:"readBy,omitempty"`
	Readings int    `json:"readings,omitempty"`
	// For is the account that a person chose for the file before it was read.
	For string `json:"for,omitempty"`
	// Text is there when it can be read as a list and as one receipt, and only until that is settled.
	Text string `json:"text,omitempty"`
	// PaymentID is the transaction a person wanted to divide with this receipt.
	PaymentID string `json:"payment,omitempty"`
	// Waiting is how many of its receipts and orders wait for their payment.
	Waiting int `json:"waiting,omitempty"`

	// What the list shows of a finished import.
	Counts Counts    `json:"counts,omitzero"`
	From   time.Time `json:"from,omitzero"`
	To     time.Time `json:"to,omitzero"`
	Check  *balances `json:"check,omitempty"`

	layout
}

func (h head) finished() bool { return !h.Added.IsZero() }

// live reports whether what the import added is there.
func (h head) live() bool { return h.finished() && h.Taken.IsZero() }

// layout is how the lines of a file are read.
type layout struct {
	Bank        bool     `json:"bank,omitempty"` // OFX, which has no columns
	Header      []string `json:"header,omitempty"`
	Separator   rune     `json:"separator,omitempty"`
	Spreadsheet bool     `json:"spreadsheet,omitempty"`
	From1904    bool     `json:"from1904,omitempty"` // the numbers of its days count from January 1, 1904
	// The end of a printed statement in either order, and the order that its headings show: see statement.Source.
	Last         time.Time           `json:"last,omitzero"`
	LastDayFirst time.Time           `json:"lastDayFirst,omitzero"`
	Shown        statement.DateOrder `json:"shown,omitempty"`
	// Cut: the file ends too early. CutLine is the number of the line that is not whole, if one is.
	Cut      bool              `json:"cut,omitempty"`
	CutLine  int               `json:"cutLine,omitempty"`
	Currency string            `json:"currency,omitempty"`
	Columns  *statement.Layout `json:"columns,omitempty"` // chosen by a person
	// Answers are what a person said about the whole file.
	Answers map[QuestionKind]string `json:"answers,omitempty"`
	// StartRaw and EndRaw are the balances of the statement as the file writes them. They are read in the
	// decimals of the account. Start and End are the ones that a person gave, or an earlier version read.
	StartRaw string    `json:"startRaw,omitempty"`
	EndRaw   string    `json:"endRaw,omitempty"`
	Start    *int64    `json:"start,omitempty"`
	End      *int64    `json:"end,omitempty"`
	Begin    time.Time `json:"begin,omitzero"`
	Until    time.Time `json:"until,omitzero"`
	// Sheet is the worksheet of a file that has several, and Omitted is what of the file is in no import.
	Sheet   string              `json:"sheet,omitempty"`
	Omitted []statement.Omitted `json:"omitted,omitempty"`
	// Printed: the balances are as a statement prints them, which is what is owed for a debt.
	Printed bool `json:"printed,omitempty"`
}

// imported is an import with its lines.
type imported struct {
	head
	lines []line
	data  []byte // to be kept, because a service can read it
}

// line is one line of a file as it is kept.
type line struct {
	ID     string           `json:"id"`
	Number int              `json:"n,omitempty"`
	Raw    string           `json:"raw,omitempty"`
	Bank   *ofx.Transaction `json:"bank,omitempty"`
	// Section is the heading above the line in a printed statement, when it says the direction of the line.
	Section string `json:"section,omitempty"`
	// Purchase is what a line of a receipt or a list of orders stands for. Bad says why there is none.
	Purchase *purchase      `json:"purchase,omitempty"`
	Bad      statement.Flaw `json:"bad,omitempty"`
	// Edit replaces what the line says. A line that a person added has nothing else.
	Edit *edit `json:"edit,omitempty"`
	// Direction is what a person said when the file does not say whether the money of the line came or went.
	Direction statement.Meaning `json:"direction,omitempty"`
	// CategoryID is what a person chose, also when that is no category at all.
	CategoryID *string `json:"category,omitempty"`
	// AsIncome is set when a person said that a line is income although its category is for spending.
	AsIncome bool `json:"asIncome,omitempty"`
	// ProposedID is a category an AI service proposed, not accepted yet.
	ProposedID string   `json:"proposed,omitempty"`
	FromID     string   `json:"from,omitempty"`
	Decided    *decided `json:"decided,omitempty"`
	Done       *outcome `json:"done,omitempty"`
}

type edit struct {
	Day    time.Time `json:"day"`
	Text   string    `json:"text"`
	Amount int64     `json:"amount"`
}

// decided is an answer, with what the line said then. It holds only while the line says the same.
type decided struct {
	Kind          DecisionKind `json:"kind"`
	TransactionID string       `json:"transaction,omitempty"`
	AccountID     string       `json:"account,omitempty"`
	Said          string       `json:"said"`
	// IDs are the payments of a receipt or an order. WaitingID is the receipt a line pays.
	IDs       []string `json:"payments,omitempty"`
	WaitingID string   `json:"waiting,omitempty"`
	// Beside are the transactions that a person was shown when they said that the line is a payment of its
	// own. Any other one is compared all the same.
	Beside []string `json:"beside,omitempty"`
}

// outcome is what became of a line when the import was added.
type outcome struct {
	State State `json:"state"`
	// Outcome says which line it is and which transaction it became.
	importtrail.Outcome
	Balance *int64 `json:"balance,omitempty"`
	// CalledOff is the word of the bank for a payment that did not happen.
	CalledOff string `json:"calledOff,omitempty"`

	// Booked are the transactions this import added for it, and Print what they said then.
	Booked []string          `json:"booked,omitempty"`
	Print  map[string]string `json:"print,omitempty"`
	// Joined is a transaction that was there and became the other side of a transfer.
	Joined *joined `json:"joined,omitempty"`
	// Waits: a receipt or an order without its payment.
	Waits bool `json:"waits,omitempty"`
	// Divided are payments that a receipt divided, and LinkID ties those of an order.
	Divided []wasDivided `json:"divided,omitempty"`
	LinkID  string       `json:"link,omitempty"`
	// TakenOut is the payment that this line called off, when a person had it taken out of the books.
	TakenOut *takenOut `json:"takenOut,omitempty"`
}

// ties are what a transaction lost when it was deleted or became one side of a transfer.
type ties struct {
	ID string `json:"id"`
	// Links and DebtPayments are those it was part of until then, and Gained the ids of the links it got.
	Links        []domain.TxnLink         `json:"links,omitempty"`
	DebtPayments []domain.DebtPaymentLink `json:"debtPayments,omitempty"`
	Gained       []string                 `json:"gained,omitempty"`
	// Costs are the ids of the shared costs that it paid.
	Costs []string `json:"costs,omitempty"`
}

// joined is what a transaction was before it became one side of a transfer, and after.
type joined struct {
	ties
	CategoryID       string                 `json:"category,omitempty"`
	Splits           []domain.CategorySplit `json:"splits,omitempty"`
	MoneyBack        bool                   `json:"moneyBack,omitempty"`
	BillAccountID    string                 `json:"billAccount,omitempty"`
	SubscriptionName string                 `json:"subscription,omitempty"`
	OtherID          string                 `json:"other,omitempty"`
	GroupID          string                 `json:"group,omitempty"`
	BecameOtherID    string                 `json:"becameOther"`
	BecameGroupID    string                 `json:"becameGroup"`
	// Aside is the category that it had before it was marked as money back.
	Aside json.RawMessage `json:"aside,omitempty"`
}

func readHead(r kernel.Reader, id string) (head, bool, error) {
	var h head
	ok, err := readJSON(r, headName(id), &h)
	if err != nil || ok {
		return h, ok, err
	}
	var d draft
	ok, err = readJSON(r, draftName(id), &d)
	return d.Head, ok, err
}

// open returns an import with its lines.
func open(r kernel.Reader, id string) (*imported, error) {
	h, ok, err := readHead(r, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: import %q", kernel.ErrNotFound, id)
	}
	if h.finished() {
		in := &imported{head: h}
		_, err = readJSON(r, linesName(id), &in.lines)
		return in, err
	}
	var d draft
	_, err = readJSON(r, draftName(id), &d)
	return &imported{head: d.Head, lines: d.Lines}, err
}

// openReview returns an import that is not finished.
func openReview(r kernel.Reader, id string) (*imported, error) {
	in, err := open(r, id)
	if err == nil && in.finished() {
		return nil, refuse("", ProblemFinished)
	}
	return in, err
}

func readJSON(r kernel.Reader, name string, to any) (bool, error) {
	text, ok, err := kernel.Value(r, kernel.Values, name)
	if err != nil || !ok || text == "" {
		return false, err
	}
	if err := json.Unmarshal([]byte(text), to); err != nil {
		return false, fmt.Errorf("documents: decode %q: %w", name, err)
	}
	return true, nil
}

func writeJSON(tx *kernel.Tx, name string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("documents: encode %q: %w", name, err)
	}
	return kernel.SetValue(tx, kernel.Values, name, string(raw))
}

func (in *imported) write(tx *kernel.Tx) error {
	if in.finished() {
		h := in.head
		h.Text, h.Held = "", false
		if err := writeJSON(tx, headName(in.ID), h); err != nil {
			return err
		}
		return writeJSON(tx, linesName(in.ID), in.lines)
	}
	if in.data != nil {
		if err := writeJSON(tx, fileName(in.ID), in.data); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(draft{Head: in.head, Lines: in.lines})
	if err != nil {
		return fmt.Errorf("documents: encode %q: %w", draftName(in.ID), err)
	}
	return kernel.SetRead(tx, kernel.Values, draftName(in.ID), string(raw))
}

// forget removes the draft of an import and the file that waits.
func forget(tx *kernel.Tx, id string) error {
	for _, name := range []string{draftName(id), fileName(id)} {
		if err := kernel.ClearValue(tx, kernel.Values, name); err != nil {
			return err
		}
	}
	return nil
}

// save writes an import and the record other areas see.
func (in *imported) save(tx *kernel.Tx) error {
	if err := in.write(tx); err != nil {
		return err
	}
	document := domain.Document{
		ID: in.ID, Filename: in.File, Kind: domain.DocCSV, UploadedAt: in.Begun, AccountID: in.AccountID, Status: domain.DocPending,
		RowsLinked: true, ReadBy: in.ReadBy,
	}
	if in.Kind == Receipt {
		document.Kind = domain.DocImage
	}
	if in.finished() {
		document.Status, document.UploadedAt = domain.DocImported, in.Added
	}
	if in.live() {
		document.RowCount, document.DuplicateCount = in.Counts.New, in.Counts.Here
		document.SkippedCount = in.Counts.Here + in.Counts.Left
	}
	return kernel.Put(tx, kernel.Documents, document)
}

func (in *imported) line(id string) *line {
	at := slices.IndexFunc(in.lines, func(l line) bool { return l.ID == id })
	if at < 0 {
		return nil
	}
	return &in.lines[at]
}

// heads returns every import this area keeps, by id. Those of earlier versions have only a document.
func heads(r kernel.Reader) ([]head, []domain.Document, error) {
	documents, err := kernel.List(r, kernel.Documents)
	if err != nil {
		return nil, nil, err
	}
	var out []head
	var old []domain.Document
	for _, d := range documents {
		h, ok, err := readHead(r, d.ID)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case ok:
			out = append(out, h)
		case d.Status == domain.DocPending && d.RowCount == 0:
			// The review it stood for was thrown away.
		default:
			old = append(old, d)
		}
	}
	return out, old, nil
}

func sortedKeys[T any](m map[string]T) []string { return slices.Sorted(maps.Keys(m)) }

// refuse returns the error for one problem with what was asked.
func refuse(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}
