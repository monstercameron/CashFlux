// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// question is a short form about this device: some words, a few fields and one button.
type question[T any] struct {
	text    []kit.Text
	links   []widgets.Action // other ways to do the same
	initial T
	fields  func(*validate.TypedForm[T]) []widgets.FormField[T]
	// says is what the button would send, and has to be read before it works.
	says       func(context.Context, T) ([]design.Sentence, error)
	save, done kit.Text
	// slow says what do waits for when it takes long and is not saving.
	slow kit.Text
	do   func(context.Context, T) error
	// close closes the drawer. A question that is one step of several stays, and the next one follows.
	close func()
	stays bool
}

func ask[T any](ctx context.Context, p *page, q question[T]) h.Node {
	o := design.EditorOpts[T]{
		Initial: q.initial, Fields: q.fields, SaveLabel: q.save, Save: onDevice(p, q.done, q.do), Close: q.close,
		Slow: q.slow, Links: q.links, Says: q.says, SaysFirst: q.says != nil,
	}
	if q.stays {
		o.Close, o.GiveUp = func() {}, q.close
	}
	parts := make([]func(context.Context) h.Node, 0, len(q.text)+1)
	for _, text := range q.text {
		parts = append(parts, func(ctx context.Context) h.Node { return h.P(ds.Prose, text.Node(ctx)) })
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: append(parts, func(ctx context.Context) h.Node {
		return design.Editor(ctx, o)
	})})
}

// secretInput is a field whose text is hidden.
func secretInput[T any](model *validate.TypedForm[T], name, label, help, autocomplete string, get func(T) string, set func(*T, string)) widgets.FormField[T] {
	field := widgets.Field{Name: name, Kind: widgets.FieldPassword, Label: kit.Msg(label), Autocomplete: autocomplete}
	if help != "" {
		field.Help = kit.Msg(help)
	}
	return design.TextInput(model, field, get, set)
}

// deliver gives a file to the browser. Exports download straight away so async generation never
// loses the browser's save-picker activation. Backups keep the picker when available so saying no
// skips marking the backup as handed over, and fall back to a download when the picker is
// unavailable or its user activation expired (ErrPermissionDenied).
func (p *page) deliver(ctx context.Context, file settings.File, backup bool) (taken bool, err error) {
	if !backup {
		return downloadFile(ctx, file)
	}
	err = device.SaveFile(ctx, file.Data, device.SaveFileOptions{SuggestedName: file.Name, MIMEType: file.Type})
	switch {
	case errors.Is(err, device.ErrPickerCancelled):
		return false, nil
	case errors.Is(err, device.ErrUnavailable), errors.Is(err, device.ErrPermissionDenied):
		if err = design.DownloadFile(ctx, design.PickedFile{Name: file.Name, MIME: file.Type, Data: file.Data}); err != nil {
			return false, err
		}
	case err != nil:
		return false, err
	}
	return true, p.area.Handed(ctx, file.ID)
}

func downloadFile(ctx context.Context, file settings.File) (bool, error) {
	if err := design.DownloadFile(ctx, design.PickedFile{Name: file.Name, MIME: file.Type, Data: file.Data}); err != nil {
		return false, err
	}
	return true, nil
}

// saveFile makes a file and hands it over. It says so, warns if attachments were left out, or says
// that nothing was saved.
func (p *page) saveFile(make func(context.Context) (settings.File, error)) func() {
	return func() {
		var (
			taken bool
			left  []string
			done  kit.Text
		)
		p.act(kit.Text{}, func(ctx context.Context) error {
			file, err := make(ctx)
			if err != nil {
				return err
			}
			left = file.Left
			taken, err = p.deliver(ctx, file, false)
			if err != nil {
				return err
			}
			done = fileOutcome(taken, "web.settings.file.saved")
			if taken && len(left) > 0 {
				names := strings.Join(left, i18n.T(ctx, "web.settings.sep"))
				done = kit.Lit(message(ctx, "export.missing", len(left), design.Named("names", names)))
			}
			return nil
		}, func() {
			tone := widgets.ToneSuccess
			switch {
			case !taken:
				tone = widgets.ToneInfo
			case len(left) > 0:
				tone = widgets.ToneWarning
			}
			p.tell(tone, done, kit.Text{}, nil)
		})
	}
}

func fileOutcome(taken bool, done string) kit.Text {
	if taken {
		return kit.Msg(done)
	}
	return kit.Msg("web.settings.file.notSaved")
}

// refusedWith reports whether the kernel refused an input for this reason.
func refusedWith(err error, code string) bool {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return false
	}
	for _, problem := range invalid.Problems {
		if problem.Code == code {
			return true
		}
	}
	return false
}

// amounts says how much there is: "2 accounts and 40 transactions".
func amounts(ctx context.Context, all settings.Amounts) string {
	return i18n.T(ctx, "web.settings.count.both", i18n.Str("accounts", message(ctx, "count.accounts", all.Accounts)),
		i18n.Str("transactions", message(ctx, "count.transactions", all.Transactions)))
}

// always is a value that does not change while a part is shown.
func always[T any](value T) rx.Getter[T] { return func(*rx.Track) T { return value } }

// number writes a count as people do: "4,112".
func number(n int) string { return design.Decimal(int64(n), 0) }

// message fills in the words of a plural message.
func message(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return design.Plural(ctx, "web.settings."+key, count, args...)
}

// counted is message with words of its own for none.
func counted(ctx context.Context, key string, count int) string {
	if count == 0 {
		return i18n.T(ctx, "web.settings."+key+".zero")
	}
	return message(ctx, key, count)
}
