// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *page) row(ctx context.Context, s sheet, row accounts.Row) design.Row {
	out := design.Row{
		ID: row.AccountID, Title: accountName(ctx, row.Name), Href: panel{verb: openVerb, id: row.AccountID}.href(), Facts: facts(ctx, s, row),
		Reading: i18n.T(ctx, "web.accounts.unknown"), Part: row.AccountID, Course: design.DayAmounts(row.Past),
	}
	if row.Old && row.Worst == "" {
		out.Note, out.NoteTone = checked(ctx, row.Checked, true, s.Today), design.Watch
	}
	if row.Amount != nil {
		out.Reading, out.Total = "", &kernel.Total{Amount: *row.Amount}
	}
	return out
}

// facts are where an account is, whose it is, and one about trust. An old balance says so on a line
// of its own, so that nobody takes it for one from yesterday.
func facts(ctx context.Context, s sheet, row accounts.Row) []design.Fact {
	var out []design.Fact
	add := func(tone design.Tone, text string) {
		if text != "" {
			out = append(out, design.Fact{Text: text, Tone: tone})
		}
	}
	say := func(tone design.Tone, key string) { add(tone, i18n.T(ctx, "web.accounts."+key)) }
	if s.By == accounts.ByBank {
		say(design.Plain, "type."+string(row.Type))
	} else {
		add(design.Plain, row.Bank)
	}
	add(design.Plain, row.Owner)
	if row.InBase != nil {
		add(design.Plain, about(ctx, *row.InBase))
	}
	if row.LeftOut {
		say(design.Plain, "fact.leftOut")
	}
	if row.InFavor {
		say(design.Good, "fact.favor")
	}
	switch row.Worst {
	case accounts.Overdrawn:
		say(design.Bad, "fact.overdrawn")
	case accounts.OverLimit:
		say(design.Bad, "fact.overLimit")
	case accounts.WillRunShort:
		say(design.Watch, "fact.short")
	case "":
		if !row.Old {
			add(design.Plain, checked(ctx, row.Checked, false, s.Today))
		}
	}
	return out
}

// checked says when somebody last said a balance is right.
func checked(ctx context.Context, day time.Time, old bool, today time.Time) string {
	if day.IsZero() {
		return i18n.T(ctx, "web.accounts.checked.never")
	}
	key := "web.accounts.checked"
	if old {
		key += ".old"
	}
	return i18n.T(ctx, key, i18n.Str("day", design.Day(ctx, day, today)))
}

func about(ctx context.Context, amount money.Money) string {
	return i18n.T(ctx, "web.accounts.about", i18n.Str("amount", design.Whole(amount)))
}

// pageOf is the address of another page with one word in its query.
func pageOf(path, key, value string) string { return path + "?" + key + "=" + escape(value) }

func escape(value string) string { return url.QueryEscape(value) }

// accountName says what an account is called on the page without changing what is stored.
func accountName(ctx context.Context, name string) string {
	if !kernel.Seen(name) {
		return i18n.T(ctx, "web.accounts.unnamed")
	}
	return name
}

func accountNames(ctx context.Context, names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = accountName(ctx, name)
	}
	return out
}
