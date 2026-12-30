// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// lineRow is a line of a file in a list. A line that cannot be read is shown as the file has it.
func lineRow(ctx context.Context, line documents.Line, today time.Time) design.Row {
	out := design.Row{ID: line.ID, Title: line.Text}
	if line.Problem != "" || out.Title == "" {
		out.Title = line.Raw
	}
	if !line.Day.IsZero() {
		out.Facts = plainFacts(design.DayAlone(ctx, line.Day, today))
	}
	switch {
	case line.State == documents.StateNeed:
		out.Note, out.NoteTone = doubtText(ctx, line), design.Watch
	case line.TookBack != nil:
		out.Note = tookBackNote(ctx, *line.TookBack, today)
		if line.TookBack.Answer == "" {
			out.NoteTone = design.Watch
		}
	case line.Was != nil:
		out.Note = design.Say("web.documents.line.was", design.Figure("amount", design.AmountText(*line.Was), design.Plain)).String(ctx)
	case line.State == documents.StateLeft && line.CalledOff != "":
		out.Note = i18n.T(ctx, "web.documents.line.calledOff", i18n.Str("word", line.CalledOff))
	case line.Category != "":
		out.Facts = append(out.Facts, design.Fact{Text: line.Category})
		if line.MoneyBack {
			out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.line.moneyBack")})
		}
	case line.ProposedCategory != "":
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.line.proposed", design.Named("category", line.ProposedCategory))})
	case line.State == documents.StateNew:
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.documents.line.noCategory")})
	}
	if line.Amount != nil {
		out.Total, out.Signed = &kernel.Total{Amount: *line.Amount}, true
		if line.Amount.IsPositive() {
			out.Tone = design.Good
		}
	}
	return out
}

// doubtText is the question about a line in a few words.
func doubtText(ctx context.Context, line documents.Line) string {
	var first documents.Other
	if len(line.Others) > 0 {
		first = line.Others[0]
	}
	switch line.Doubt {
	case documents.DoubtUnreadable:
		return problemText(ctx, line)
	case documents.DoubtSettled:
		return i18n.T(ctx, "web.documents.line.settled", design.Named("name", first.Name))
	case documents.DoubtDeleted:
		return i18n.T(ctx, "web.documents.line.deleted")
	case documents.DoubtCalledOff:
		return i18n.T(ctx, "web.documents.line.calledOffIn", i18n.Str("word", line.CalledOff), design.Named("file", line.CalledOffIn))
	case documents.DoubtTransfer:
		return i18n.T(ctx, "web.documents.line.transfer", design.Named("account", first.Account))
	case documents.DoubtReceipt:
		return i18n.T(ctx, "web.documents.line.receipt", i18n.Str("shop", first.Shop))
	case documents.DoubtPayment:
		if len(line.Others) == 0 {
			return i18n.T(ctx, "web.documents.line.noPayment")
		}
		return i18n.T(ctx, "web.documents.line.payment")
	}
	return i18n.T(ctx, "web.documents.line.same", design.Named("name", first.Name))
}

func problemText(ctx context.Context, line documents.Line) string {
	if line.Problem == documents.UnreadableAmount && line.Amount != nil && line.Amount.IsZero() {
		return i18n.T(ctx, "web.documents.line.bad.amountZero")
	}
	return i18n.T(ctx, "web.documents.line.bad."+string(line.Problem), i18n.Str("currency", line.Currency))
}

// source says where a transaction came from.
func source(ctx context.Context, other documents.Other) string {
	if other.File != "" {
		return i18n.T(ctx, "web.documents.from.file", design.Named("file", other.File))
	}
	if other.Source == "" {
		return ""
	}
	return i18n.T(ctx, "web.documents.from."+string(other.Source))
}
