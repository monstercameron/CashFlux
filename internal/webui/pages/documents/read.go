// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// questions asks what the file does not say about itself. Nothing can be added before that.
func (r *review) questions(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return openQuestion(r.now(t)) }, func(ctx context.Context) h.Node {
		return h.Div(h.Ref(r.reading), design.Panel(ctx, widgets.PanelOpts{
			Common: kit.Common{ID: "questions"}, Title: kit.Msg("web.documents.read.open"), HeadingLevel: 2,
			Body: func(ctx context.Context) h.Node { return r.settings(ctx, true) },
		}))
	})
}

// read shows how the file was read, for who wants to change that.
func (r *review) read(context.Context) h.Node {
	some := func(t *rx.Track) bool {
		now := r.now(t)
		return !openQuestion(now) && len(now.Questions)+len(now.Columns) > 0
	}
	return h.If(some, func(ctx context.Context) h.Node {
		return kit.Disclosure(ctx, kit.DisclosureOpts{Common: kit.Common{ID: "how"}, Quiet: true, Summary: kit.Msg("web.documents.read"), Body: func(ctx context.Context) h.Node {
			return r.settings(ctx, false)
		}})
	})
}

// settings are the controls for the questions, only the open ones if asked for.
func (r *review) settings(ctx context.Context, open bool) h.Node {
	same := func(a, b documents.Review) bool {
		return a.CanEdit == b.CanEdit && a.ReadBy == b.ReadBy && a.Account == b.Account && a.Today.Equal(b.Today) && a.ColumnsOpen == b.ColumnsOpen &&
			design.Same(a.Questions, b.Questions) && design.Same(a.Columns, b.Columns)
	}
	return design.Anew(ctx, r.now, same, func(ctx context.Context, now documents.Review) h.Node { return r.asks(ctx, now, open) })
}

func (r *review) asks(ctx context.Context, now documents.Review, open bool) h.Node {
	var items []func(context.Context) h.Node
	if !open && now.ReadBy != "" {
		items = append(items, func(ctx context.Context) h.Node {
			return h.P(kit.Msg("web.documents.read.by", i18n.Str("service", now.ReadBy)).Node(ctx))
		})
	}
	for _, question := range now.Questions {
		if !open || r.stays(question) {
			items = append(items, func(ctx context.Context) h.Node { return r.question(ctx, now, question) })
		}
	}
	if len(now.Columns) > 0 && (now.ColumnsOpen || !open) {
		items = append(items, func(ctx context.Context) h.Node { return r.columns(ctx, now) })
	}
	remembered := func(q documents.Question) bool { return q.Kind != documents.QuestionEnd }
	if !open && now.Account != "" && now.ReadBy == "" && (len(now.Columns) > 0 || slices.ContainsFunc(now.Questions, remembered)) {
		items = append(items, func(ctx context.Context) h.Node {
			return h.P(kit.Msg("web.documents.read.kept", design.Named("account", now.Account)).Node(ctx))
		})
	}
	return stack(ctx, "", items...)
}

// stays reports whether a question stands among the open ones. One that was answered here stays with its answer until
// all are: the next question would take its place, and the second tap of a double one would answer that as well.
func (r *review) stays(question documents.Question) bool {
	key := string(question.Kind) + " " + question.Example
	if question.Open {
		r.asked.Store(key, true)
		return true
	}
	_, here := r.asked.Load(key)
	return here
}

func (r *review) question(ctx context.Context, now documents.Review, question documents.Question) h.Node {
	switch question.Kind {
	case documents.QuestionEnd:
		return r.ending(ctx)
	case documents.QuestionSums:
		return r.missing(ctx)
	}
	chosen := rx.New(question.Chosen)
	rx.WatchSync(ctx, func(t *rx.Track) {
		for _, newest := range r.now(t).Questions {
			if newest.Kind == question.Kind && (question.Kind != documents.QuestionWord || newest.Example == question.Example) {
				chosen.Set(newest.Chosen)
			}
		}
	})
	label := questionText(question)
	answer := func(choice string) {
		r.run(ctx, kit.Msg("web.documents.did.answer"), func(ctx context.Context) (kernel.Receipt, error) {
			return r.area.Answer(ctx, r.id, question.Kind, choice)
		}, nil)
	}
	common := kit.Common{ID: "question-" + string(question.Kind), Disabled: rx.Const(!now.CanEdit)}
	if question.Open {
		common.Attrs = []h.Item{h.Data("asks", "")}
	}
	if question.Kind == documents.QuestionWord { // There is one for each word.
		common.ID += "-" + strconv.Itoa(slices.IndexFunc(now.Questions, func(q documents.Question) bool { return q.Kind == question.Kind && q.Example == question.Example }))
	}
	if question.Kind == documents.QuestionAccount {
		return kit.Select(ctx, kit.SelectOpts{Common: common, Label: label, Value: chosen, Placeholder: kit.Msg("web.documents.read.choose"), Options: choices(question.Options), OnChange: answer})
	}
	options := make([]kit.Option, len(question.Options))
	for i, option := range question.Options {
		options[i] = kit.Option{Value: option.ID, Label: optionText(ctx, question.Kind, option, now.Today)}
	}
	return stack(ctx, widgets.GapXS, func(ctx context.Context) h.Node { return h.P(h.Aria("hidden", "true"), label.Node(ctx)) }, func(ctx context.Context) h.Node {
		return design.Segmented(ctx, kit.SegmentedOpts{Common: common, Label: label, Value: chosen, Options: options, Wrap: true, OnChange: answer})
	})
}

// ending says that the file stops too early and what may be missing. Nothing is added before a person
// has seen that.
func (r *review) ending(ctx context.Context) h.Node {
	asked := func(t *rx.Track) documents.Question {
		now := r.now(t)
		at := slices.IndexFunc(now.Questions, func(q documents.Question) bool { return q.Kind == documents.QuestionEnd })
		if at < 0 {
			return documents.Question{}
		}
		return now.Questions[at]
	}
	says := kit.Fn(func(t *rx.Track) string { return endingText(ctx, asked(t), r.now(t).Today) })
	return stack(ctx, widgets.GapSM, func(ctx context.Context) h.Node { return h.P(says.Node(ctx)) }, func(context.Context) h.Node {
		return h.If(func(t *rx.Track) bool { return asked(t).Open && r.now(t).CanEdit }, func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "question-end"}, Label: kit.Msg("web.documents.read.end.do"), Variant: kit.Secondary, Busy: r.do.IsBusy, OnClick: func() {
				r.run(ctx, kit.Msg("web.documents.did.answer"), func(ctx context.Context) (kernel.Receipt, error) {
					return r.area.Answer(ctx, r.id, documents.QuestionEnd, documents.Accept)
				}, nil)
			}}))
		})
	})
}

// missing says that the lines a service read do not add up to the statement, and leads to what can be done
// about it. Nothing is added before a person has seen that.
func (r *review) missing(ctx context.Context) h.Node {
	asked := func(t *rx.Track) documents.Question {
		for _, question := range r.now(t).Questions {
			if question.Kind == documents.QuestionSums {
				return question
			}
		}
		return documents.Question{}
	}
	says := kit.Fn(func(t *rx.Track) string {
		amount := asked(t).Amount
		if amount == nil {
			return ""
		}
		key := "web.documents.read.sums.over"
		if amount.IsNegative() {
			key = "web.documents.read.sums.short"
		}
		abs, err := amount.AbsChecked()
		if err != nil {
			return ""
		}
		return i18n.T(ctx, key, i18n.Str("amount", design.AmountText(abs)))
	})
	button := func(id, label string, variant kit.Variant, press func()) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: kit.Msg(label), Variant: variant, Busy: r.do.IsBusy, OnClick: press})
		}
	}
	return stack(ctx, widgets.GapSM, func(ctx context.Context) h.Node { return h.P(says.Node(ctx)) }, func(context.Context) h.Node {
		return h.If(func(t *rx.Track) bool { return asked(t).Open && r.now(t).CanEdit }, func(ctx context.Context) h.Node {
			items := []func(context.Context) h.Node{button("sums-line", "web.documents.review.line", kit.Secondary, func() { r.open(lineKey, design.OpenNew) })}
			if r.now(rx.Untracked()).ReadsAgain {
				items = append(items, button("sums-again", "web.documents.review.smartAgain", kit.Secondary, func() { r.open(sendKey, sendsFile) }))
			}
			items = append(items, button("question-sums", "web.documents.read.sums.do", kit.Ghost, func() {
				r.run(ctx, kit.Msg("web.documents.did.answer"), func(ctx context.Context) (kernel.Receipt, error) {
					return r.area.Answer(ctx, r.id, documents.QuestionSums, documents.Accept)
				}, nil)
			}))
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: items})
		})
	})
}

func endingText(ctx context.Context, question documents.Question, today time.Time) string {
	day, err := time.Parse(time.DateOnly, question.Example)
	switch {
	case err != nil:
		return i18n.T(ctx, "web.documents.read.end")
	case question.Older:
		return i18n.T(ctx, "web.documents.read.end.older", i18n.Str("day", design.Day(ctx, day, today)))
	}
	return i18n.T(ctx, "web.documents.read.end.newer", i18n.Str("day", design.Day(ctx, day, today)))
}

// optionText words a choice about the file.
func optionText(ctx context.Context, kind documents.QuestionKind, option documents.Choice, today time.Time) kit.Text {
	switch kind {
	case documents.QuestionOrder:
		if day, err := time.Parse(time.DateOnly, option.ID); err == nil {
			return kit.Lit(design.DayAlone(ctx, day, today))
		}
	case documents.QuestionSign, documents.QuestionReceipt:
		return kit.Msg("web.documents.read.is." + option.ID)
	case documents.QuestionWord:
		means, _, _ := strings.Cut(option.ID, ":")
		return kit.Msg("web.documents.read.word." + means)
	}
	return kit.Lit(option.Name)
}

// noColumn says that the file does not have a column.
const noColumn = ""

// columns asks which column is what. It is saved at once and not one by one, because one alone
// says nothing.
func (r *review) columns(ctx context.Context, now documents.Review) h.Node {
	options := []kit.Option{{Value: noColumn, Label: kit.Msg("web.documents.column.none")}}
	for i, column := range now.Columns {
		options = append(options, kit.Option{Value: strconv.Itoa(i), Label: kit.Lit(column.Name)})
	}
	kinds := []documents.Column{documents.ColumnDay, documents.ColumnText, documents.ColumnAmount, documents.ColumnOut, documents.ColumnIn}
	chosen := make(map[documents.Column]*rx.Signal[string], len(kinds))
	items := make([]widgets.GridItem, len(kinds))
	for i, kind := range kinds {
		at := noColumn
		for i, column := range now.Columns {
			if column.Is == kind {
				at = strconv.Itoa(i)
			}
		}
		chosen[kind] = design.RememberedChoice(ctx, "column "+string(kind), at)
		items[i] = widgets.GridItem{Body: func(ctx context.Context) h.Node {
			return kit.Select(ctx, kit.SelectOpts{
				Common: kit.Common{ID: "column-" + string(kind), Disabled: rx.Const(!now.CanEdit)}, Label: kit.Msg("web.documents.column." + string(kind)), Value: chosen[kind], Options: options,
			})
		}}
	}
	return stack(ctx, widgets.GapSM,
		func(ctx context.Context) h.Node { return h.P(kit.Msg("web.documents.read.columns").Node(ctx)) },
		func(ctx context.Context) h.Node {
			return widgets.Grid(ctx, widgets.GridOpts{Columns: 3, Gap: widgets.GapSM, Items: items})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "columns", Disabled: rx.Const(!now.CanEdit)}, Label: kit.Msg("web.documents.read.columns.do"), Variant: kit.Secondary, Busy: r.do.IsBusy,
				OnClick: func() { r.setColumns(ctx, chosen) },
			})
		},
	)
}

func (r *review) setColumns(ctx context.Context, chosen map[documents.Column]*rx.Signal[string]) {
	columns := map[documents.Column]int{}
	for kind, at := range chosen {
		if index, err := strconv.Atoi(at.Peek()); err == nil {
			columns[kind] = index
		}
	}
	r.run(ctx, kit.Msg("web.documents.did.answer"), func(ctx context.Context) (kernel.Receipt, error) {
		return r.area.SetColumns(ctx, r.id, columns)
	}, nil)
}

// sums is what adding would do to the account, and whether that fits the statement.
func (r *review) sums(context.Context) h.Node {
	shown := func(t *rx.Track) bool {
		now := r.now(t)
		return now.Kind == documents.Statement && now.Counts.Lines > 0
	}
	return h.If(shown, func(ctx context.Context) h.Node {
		return design.Panel(ctx, widgets.PanelOpts{Common: kit.Common{ID: "sums"}, Title: kit.Msg("web.documents.sum"), HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
			value := func(of func(documents.Review) string) kit.Text {
				return kit.Fn(func(t *rx.Track) string { return of(r.now(t)) })
			}
			return stack(ctx, widgets.GapSM, func(ctx context.Context) h.Node {
				return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Columns: 3, Items: []widgets.Description{
					{Term: kit.Msg("web.documents.sum.in"), Value: value(func(now documents.Review) string { return flow(ctx, now.Sums, moneyIn) })},
					{Term: kit.Msg("web.documents.sum.out"), Value: value(func(now documents.Review) string { return flow(ctx, now.Sums, moneyOut) })},
					{Term: kit.Msg("web.documents.sum.balance"), Value: value(func(now documents.Review) string { return balance(ctx, now.Sums) })},
				}})
			}, r.check)
		}})
	})
}

func moneyIn(f documents.Flow) money.Money  { return f.In }
func moneyOut(f documents.Flow) money.Money { return f.Out }

// flow writes what comes in or goes out, each currency by itself.
func flow(ctx context.Context, sums documents.Sums, of func(documents.Flow) money.Money) string {
	var parts []string
	for _, one := range append([]documents.Flow{sums.Flow}, sums.Others...) {
		if amount := of(one); !amount.IsZero() {
			parts = append(parts, design.AmountText(amount))
		}
	}
	if len(parts) == 0 {
		return design.AmountText(of(sums.Flow))
	}
	return strings.Join(parts, i18n.T(ctx, "web.documents.sep"))
}

func balance(ctx context.Context, sums documents.Sums) string {
	if sums.Before == nil || sums.After == nil {
		return i18n.T(ctx, "web.documents.sum.unknown")
	}
	key, before, after := "web.documents.sum.change", *sums.Before, *sums.After
	if move := sums.DebtMove(); move != documents.NotDebt {
		key, before, after = "web.documents.sum."+string(move), before.Abs(), after.Abs()
	}
	return i18n.T(ctx, key, i18n.Str("before", design.AmountText(before)), i18n.Str("after", design.AmountText(after)))
}

// check says whether the lines fit the balances of the statement, or offers to enter those.
func (r *review) check(ctx context.Context) h.Node {
	return h.Fragment(
		h.P(h.Text(func(t *rx.Track) string { return checkText(ctx, r.now(t).Check) })),
		h.If(func(t *rx.Track) bool { return len(r.now(t).LeftOut) > 0 }, func(ctx context.Context) h.Node {
			return h.P(h.Text(func(t *rx.Track) string { return leftOut(ctx, r.now(t).LeftOut) }))
		}),
		h.If(func(t *rx.Track) bool {
			now := r.now(t)
			return now.CanEdit && (now.Check == nil || now.Check.Off == nil)
		}, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "balances"}, Label: kit.Msg("web.documents.check.enter"), Variant: kit.Secondary, OnClick: func() { r.open(lineKey, balancesID) }})
		}),
	)
}

// leftOut says what of the file was not read, so that nobody believes that all of it is there.
func leftOut(ctx context.Context, notices []kernel.Notice) string {
	texts := make([]string, len(notices))
	for i, n := range notices {
		texts[i] = design.Wording(ctx, n.Code, n.Args...)
	}
	return strings.Join(texts, " ")
}

func checkText(ctx context.Context, check *documents.Check) string {
	switch {
	case check == nil:
		return i18n.T(ctx, "web.documents.check.none")
	case check.Off == nil && check.Start != nil && check.End == nil:
		return i18n.T(ctx, "web.documents.check.needEnd")
	case check.Off == nil && check.End != nil && check.Start == nil:
		return i18n.T(ctx, "web.documents.check.needStart")
	case check.Off == nil:
		return i18n.T(ctx, "web.documents.check.none")
	case check.Off.IsZero():
		return i18n.T(ctx, "web.documents.review.adds")
	}
	key := "web.documents.check.over"
	if check.Off.IsNegative() {
		key = "web.documents.check.short"
	}
	abs, err := check.Off.AbsChecked()
	if err != nil {
		return i18n.T(ctx, "web.documents.check.none")
	}
	text := i18n.T(ctx, key, i18n.Str("amount", design.AmountText(abs)))
	if check.Line > 0 {
		text += " " + i18n.T(ctx, "web.documents.check.from", i18n.Int("line", check.Line))
	}
	return text
}

// questionText asks about the file, with something from it as the example when there is one.
func questionText(q documents.Question) kit.Text {
	key := "web.documents.read." + string(q.Kind)
	if q.Kind == documents.QuestionSign && q.Example == "" {
		return kit.Msg(key + ".plain")
	}
	return kit.Msg(key, i18n.Str("example", q.Example))
}
