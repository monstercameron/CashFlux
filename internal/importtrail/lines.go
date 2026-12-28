// SPDX-License-Identifier: MIT

package importtrail

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Said is what a file says about one payment. Amount is money into the account in minor units, whatever
// sign the account books it with.
type Said struct {
	Day    time.Time `json:"day,omitzero"`
	Text   string    `json:"text,omitempty"`
	Amount int64     `json:"amount"`
	// BankID is the bank's own number for it, if the file has one.
	BankID string `json:"bankId,omitempty"`
	// Pending: the bank says that it is still on its way, so that its amount can change.
	Pending bool `json:"pending,omitempty"`
}

// Outcome is the part of what is kept about a line of a finished import that tells the line apart from
// others, and what became of it.
type Outcome struct {
	// Key says which line it is, in any file of this account that is written the same way. BankID is the
	// bank's own number.
	Key    string `json:"key"`
	BankID string `json:"bankId,omitempty"`

	Day      time.Time `json:"day,omitzero"`
	Text     string    `json:"text,omitempty"`
	Amount   *int64    `json:"amount,omitempty"`
	Currency string    `json:"currency,omitempty"`
	// Foreign is the currency of the amount when it is not that of the account. No other file can be compared with it.
	Foreign string `json:"foreign,omitempty"`
	// Pending: the bank said that the payment was still on its way.
	Pending bool `json:"pending,omitempty"`
	// File is what the file says when a person corrected the line. The other fields are what they made of it.
	File *Said `json:"file,omitempty"`

	TransactionID string `json:"transaction,omitempty"`
	// Kept: the import was taken back, but a person wanted to keep this transaction.
	Kept bool `json:"kept,omitempty"`
}

// Stands reports whether a line of an import still stands for its transaction. live says that the import
// was not taken back, and booked that it added the transaction. One that was taken back has forgotten
// what it added. It still knows what was there without it, and what a person kept.
func (o Outcome) Stands(live, booked bool) bool {
	return o.TransactionID != "" && (live || !booked || o.Kept)
}

// Says returns what the file says about a line, and what a person made of it when that is something
// else. It is empty for a line that nobody could read.
func (o Outcome) Says() []Said {
	var out []Said
	if o.File != nil {
		out = append(out, *o.File)
	}
	if o.Amount != nil && o.Foreign == "" && !o.Day.IsZero() {
		out = append(out, Said{Day: o.Day, Text: o.Text, Amount: *o.Amount, BankID: o.BankID, Pending: o.Pending})
	}
	return out
}

// Line is one line of a file and what became of it.
type Line struct {
	// Says has the same payment in one or two versions, as Outcome.Says returns them.
	Says []Said
	// ID is the transaction it became or was found to be. It may be gone or merged by now. Left says that
	// a person left the line out.
	ID   string
	Left bool
}

// File is an import as other files are compared with it.
type File struct {
	ID, AccountID string
	// Format names the way the file is written. Two files of the same format give one payment the same
	// day; in files of two formats the bank may have written the day it was made in one, and the day it was
	// booked in the other.
	Format string
	// Earlier says that a version before this one imported it. Its amounts have the sign of the file.
	Earlier bool
	// From and To are the first and the last day that it covers, zero when that is not known.
	From, To time.Time
	Lines    []Line
}

// cutText is how long a text has to be before the end of it may have been cut off. Bank formats allow
// 22 letters and more for a name.
const cutText = 20

// Contradict reports whether two texts cannot be about the same payment, and otherwise how much
// more one says than the other: 0 when they say the same.
func Contradict(a, b string) (more int, contradict bool) {
	x, y := tokens(a), tokens(b)
	if slices.Equal(x, y) {
		return 0, false
	}
	if len(x) > len(y) {
		x, y, a, b = y, x, b, a
	}
	rest := slices.Clone(y)
	for _, word := range x {
		at := slices.Index(rest, word)
		if at < 0 {
			short, long := strings.Join(x, " "), strings.Join(y, " ")
			if len(short) > len(long) {
				short, long = long, short
			}
			return 1, len(short) < cutText || !strings.HasPrefix(long, short)
		}
		rest = slices.Delete(rest, at, at+1)
	}
	return max(len(rest), 1), false
}

// tokens are the words and numbers of a text, without capitals and signs.
func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// same reports whether two files say the same payment, and how much more one of them says about it.
func same(a, b Said) (more int, ok bool) {
	if a.Amount != b.Amount || !dateutil.CalendarDayUTC(a.Day).Equal(dateutil.CalendarDayUTC(b.Day)) ||
		a.BankID != "" && b.BankID != "" && a.BankID != b.BankID {
		return 0, false
	}
	more, contradict := Contradict(a.Text, b.Text)
	return more, !contradict
}

// Pair is a line of one file and the line of another that is the same payment. Exact says that their
// texts say the same, too.
type Pair struct {
	Mine, Theirs int
	Exact        bool
}

// Match finds the lines that two files of one account have in common: the same day, amount and a text
// that does not contradict. A bank lists a payment once in each file, so every line is in one pair at
// most, and two payments that look the same stay two. rank says which pairs go first, the lowest
// number, and which first among those whose texts are equally close.
func Match(mine, theirs []Line, rank func(mine, theirs int) (first, then int)) []Pair {
	type place struct {
		day    int64
		amount int64
	}
	at := func(s Said) place { return place{dateutil.CalendarDayUTC(s.Day).Unix(), s.Amount} }
	places := map[place][]int{}
	for j, line := range theirs {
		for _, said := range line.Says {
			if p := at(said); !slices.Contains(places[p], j) {
				places[p] = append(places[p], j)
			}
		}
	}
	type candidate struct{ mine, theirs, more, first, then int }
	var found []candidate
	for i, line := range mine {
		for k, said := range line.Says {
			if k > 0 && at(said) == at(line.Says[0]) {
				continue // both versions are at the same place, and closest looks at both
			}
			for _, j := range places[at(said)] {
				if more, ok := closest(line, theirs[j]); ok {
					first, then := rank(i, j)
					found = append(found, candidate{i, j, more, first, then})
				}
			}
		}
	}
	slices.SortFunc(found, func(a, b candidate) int {
		return cmp.Or(a.first-b.first, a.more-b.more, a.then-b.then, a.mine-b.mine, a.theirs-b.theirs)
	})
	var out []Pair
	usedMine, usedTheirs := make([]bool, len(mine)), make([]bool, len(theirs))
	for _, c := range found {
		if !usedMine[c.mine] && !usedTheirs[c.theirs] {
			usedMine[c.mine], usedTheirs[c.theirs] = true, true
			out = append(out, Pair{Mine: c.mine, Theirs: c.theirs, Exact: c.more == 0})
		}
	}
	return out
}

func closest(a, b Line) (more int, ok bool) {
	for _, x := range a.Says {
		for _, y := range b.Says {
			if n, fits := same(x, y); fits && (!ok || n < more) {
				more, ok = n, true
			}
		}
	}
	return more, ok
}

// Written is what tells the ways files are written apart.
type Written struct {
	ImportID    string
	Bank        bool   // OFX
	ReadBy      string // the service that read it
	MIME        string
	Separator   rune
	Spreadsheet bool
	Header      []string
	Width       int // how many columns there are, for a file that does not name them
}

// FormatOf returns the name of a way to write files, for File.Format. What a service read is a way of
// its own each time, because nobody knows which day it took.
func FormatOf(w Written) string {
	switch {
	case w.ReadBy != "":
		return "read " + w.ImportID
	case w.Bank:
		return "bank"
	case w.MIME == "application/pdf":
		return "pdf"
	case w.Separator == 0:
		return "text " + w.ImportID
	}
	parts := []string{"table", string(w.Separator), strconv.FormatBool(w.Spreadsheet), strconv.Itoa(w.Width)}
	for _, name := range w.Header {
		parts = append(parts, strings.Join(tokens(name), " "))
	}
	return strings.Join(parts, "\x1f")
}

// Twice returns the pairs of transactions that two files booked for one line of the bank, each with the
// smaller id first. now returns the transaction that stands for one, or "" when it is gone. Two
// transactions that one file lists beside each other are two payments, whatever other files say.
func Twice(files []File, now func(id string) (string, error)) ([][2]string, error) {
	type place struct {
		account string
		day     int64
		amount  int64
	}
	type listed struct {
		file int
		line Line
	}
	places, order, in := map[place][]listed{}, []place{}, map[string][]int{} // and the files that a transaction is in
	for i, f := range files {
		for _, line := range f.Lines {
			id, err := now(line.ID)
			if err != nil {
				return nil, err
			}
			if id == "" {
				continue
			}
			line.ID = id
			in[id] = append(in[id], i)
			for k, said := range line.Says {
				at := place{f.AccountID, dateutil.CalendarDayUTC(said.Day).Unix(), said.Amount}
				if k > 0 && len(places[at]) > 0 && places[at][len(places[at])-1].file == i && places[at][len(places[at])-1].line.ID == id {
					continue
				}
				if places[at] == nil {
					order = append(order, at)
				}
				places[at] = append(places[at], listed{i, line})
			}
		}
	}
	found := map[[2]string]bool{}
	var out [][2]string
	for _, at := range order {
		of := map[int][]Line{}
		var here []int
		for _, l := range places[at] {
			if of[l.file] == nil {
				here = append(here, l.file)
			}
			of[l.file] = append(of[l.file], l.line)
		}
		for i, a := range here {
			for _, b := range here[i+1:] {
				mine, theirs := of[a], of[b]
				for _, p := range Match(mine, theirs, func(m, t int) (int, int) {
					if mine[m].ID == theirs[t].ID {
						return 0, 0
					}
					return 1, 0
				}) {
					a, b := mine[p.Mine].ID, theirs[p.Theirs].ID
					pair := [2]string{min(a, b), max(a, b)}
					if pair[0] != pair[1] && !found[pair] {
						found[pair] = true
						out = append(out, pair)
					}
				}
			}
		}
	}
	return slices.DeleteFunc(out, func(p [2]string) bool {
		return slices.ContainsFunc(in[p[0]], func(file int) bool { return slices.Contains(in[p[1]], file) })
	}), nil
}
