// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// backKey says in the address where somebody came from, and backToSetup is the only place there is.
const (
	backKey     = "back"
	backToSetup = "setup"
)

// messageFor is how long a message about this device stays.
const messageFor = 8 * time.Second

// refresh makes every part of the page read again.
func (p *page) refresh() { p.app.Commits.Update(func(n uint64) uint64 { return n + 1 }) }

func (p *page) open(id string) func() { return func() { p.rc.SetQuery(design.OpenKey, id) } }

// close takes the drawer away. Whom Setup sent to the form for the main currency goes back there. The
// address only names a known page and is never followed, and it makes way for the other one, so that the
// browser's Back button does not open the form again.
func (p *page) close() {
	if p.rc.Query(rx.Untracked(), backKey) == backToSetup && p.rc.Query(rx.Untracked(), design.OpenKey) == baseDrawer {
		p.rc.Navigate("/setup", router.WithReplace())
		return
	}
	design.CloseDrawer(p.rc)
}

// say shows a success message, with a way back when there is one.
func (p *page) say(text, back kit.Text, goBack func()) {
	p.tell(widgets.ToneSuccess, text, back, goBack)
}

// tell shows a message with the chosen tone, with a way back when there is one.
func (p *page) tell(tone widgets.Tone, text, back kit.Text, goBack func()) {
	p.app.Toasts.Dismiss("failed")
	p.app.Toasts.Show(widgets.Toast{
		ID: "outcome", Tone: tone, Text: text, Duration: messageFor, ActionLabel: back, OnAction: goBack,
	})
}

// do runs a command on the household's settings, which can be undone.
func (p *page) do(done kit.Text, command func(context.Context) (kernel.Receipt, error)) {
	p.run.Run(design.RunOpts{Do: command, Done: done, Then: func(kernel.Receipt) { p.refresh() }})
}

// act runs a command on this device. There is no Undo for those, so then may offer a way back.
func (p *page) act(done kit.Text, command func(context.Context) error, then func()) {
	p.undeleted.Set("")
	p.run.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) { return kernel.Receipt{}, command(ctx) },
		Then: func(kernel.Receipt) {
			if then != nil {
				then()
			}
			p.refresh()
			if !done.Zero() {
				p.say(done, kit.Text{}, nil)
			}
		},
	})
}

// refusedFor tells whether code is among the reasons of a refusal.
func refusedFor(err error, code string) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool { return p.Code == code })
}

// onDevice makes a command on this device fit a form.
func onDevice[T any](p *page, done kit.Text, command func(context.Context, T) error) func(context.Context, T) (kernel.Receipt, error) {
	return func(ctx context.Context, draft T) (kernel.Receipt, error) {
		if err := command(ctx, draft); err != nil {
			return kernel.Receipt{}, err
		}
		p.refresh()
		if !done.Zero() {
			p.say(done, kit.Text{}, nil)
		}
		return kernel.Receipt{}, nil
	}
}

// saved ties a control to one saved value: it follows the value, saves a change at once, and goes
// back when that is refused.
func saved[T comparable](ctx context.Context, p *page, now rx.Getter[T], save func(context.Context, T) (kernel.Receipt, error)) (*rx.Signal[T], func(T)) {
	s := design.NewSaved(ctx, design.SavedOpts[T]{Value: now, Done: kit.Msg("web.settings.saved"), Save: func(ctx context.Context, want T) (kernel.Receipt, error) {
		return p.then(save(ctx, want))
	}})
	return s.Signal(), s.Change
}

// ofDevice makes a command on this device fit saved.
func ofDevice[T any](command func(context.Context, T) error) func(context.Context, T) (kernel.Receipt, error) {
	return func(ctx context.Context, want T) (kernel.Receipt, error) { return kernel.Receipt{}, command(ctx, want) }
}

type headingLevelKey struct{}

// withHeadingLevel sets the heading level used by panel and controls inside a Settings topic body.
func withHeadingLevel(ctx context.Context, level int) context.Context {
	return context.WithValue(ctx, headingLevelKey{}, level)
}

func topicHeadingLevel(ctx context.Context) int {
	if level, ok := ctx.Value(headingLevelKey{}).(int); ok && level > 0 {
		return level
	}
	return 3
}

// belowTitle draws the body of a topic with the headings that follow its title. On a phone a topic is a page
// of its own, and its title the one of the page.
func (p *page) belowTitle(body func(context.Context) h.Node) h.Node {
	return h.Key(p.phone, func(ctx context.Context, phone bool) h.Node {
		level := 3
		if phone {
			level = 2
		}
		ctx = withHeadingLevel(ctx, level)
		return h.WithContext(ctx, body(ctx))
	})
}

// panel is a part of a section with controls.
func panel(ctx context.Context, title kit.Text, parts ...func(context.Context) h.Node) h.Node {
	return design.Panel(ctx, widgets.PanelOpts{Title: title, HeadingLevel: topicHeadingLevel(ctx), Body: func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: parts})
	}})
}

// options are choices whose labels are messages below prefix.
func options(prefix string, values ...string) []kit.Option {
	out := make([]kit.Option, len(values))
	for i, value := range values {
		word := value
		if word == "" {
			word = "standard"
		}
		out[i] = kit.Option{Value: value, Label: kit.Msg(prefix + word)}
	}
	return out
}

// button is a quiet button of a row.
func button(id, label string, press func()) widgets.Action {
	return widgets.Action{ID: id, Label: kit.Msg(label), Variant: kit.Ghost, OnClick: press}
}

// drawer shows one of the section's forms.
func (p *page) drawer(ctx context.Context, ready rx.Getter[bool], title func(id string) kit.Text, body func(ctx context.Context, id string, close func()) h.Node) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key:    rx.At(p.rc.Query, design.OpenKey),
		Ready:  ready,
		IsForm: func(id string) bool { return id != conflictDrawer },
		Close:  p.close,
		Title:  title,
		Body:   body,
	})
}

// drawerOf is drawer for forms made from data. They are drawn again when that changes, and what was typed
// stays. alike says what needs no new drawing in the drawer with an id; nil compares everything.
func drawerOf[T any](ctx context.Context, p *page, data *design.Data[T], title func(id string) kit.Text, alike func(id string, a, b T) bool, body func(ctx context.Context, now T, id string, close func()) h.Node) h.Node {
	return p.drawer(ctx, data.Ready, title, func(ctx context.Context, id string, close func()) h.Node {
		// It slides out as it was.
		now := data.Follow(ctx, func(T) bool { return p.rc.PeekQuery(design.OpenKey) == id })
		same := func(a, b T) bool {
			if alike == nil {
				return design.Same(a, b)
			}
			return alike(id, a, b)
		}
		return design.Anew(ctx, now, same, func(ctx context.Context, now T) h.Node { return body(ctx, now, id, close) })
	})
}

// viewOnlyDrawer explains why a drawer that changes household settings is not offered to a viewer.
func viewOnlyDrawer(ctx context.Context, close func()) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx),
		Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: close}},
	})
}

// control is a line of a section whose value is changed right there.
type control struct {
	key  string // the message with its name, below web.settings.
	help kit.Text
	// can and when are always true when they are nil. Whoever may not change it reads how it is.
	can, when rx.Getter[bool]
	// gallery puts the choices of show on a line of their own, each with its picture.
	gallery design.GalleryLook
	reading func(context.Context, *rx.Track) string
	draw    func(context.Context, kit.Common) h.Node
}

// helped says what the control is for, in the words that belong to its name.
func (c control) helped() control {
	c.help = kit.Msg("web.settings." + c.key + ".help")
	return c
}

func (c control) while(when rx.Getter[bool]) control {
	c.when = when
	return c
}

// controls is a panel of them.
func controls(ctx context.Context, title kit.Text, all ...control) h.Node {
	lines := make([]design.Setting, 0, 2*len(all))
	for _, c := range all {
		shown := func(may bool) rx.Getter[bool] {
			return func(t *rx.Track) bool { return (c.when == nil || c.when(t)) && (c.can == nil || c.can(t)) == may }
		}
		label := kit.Msg("web.settings." + c.key)
		id := c.key[strings.LastIndex(c.key, ".")+1:]
		lines = append(lines,
			design.Setting{ID: id, Label: label, Help: c.help, Wide: c.gallery != "", When: shown(true), Control: func(ctx context.Context) h.Node {
				return c.draw(ctx, kit.Common{ID: id, AriaLabel: label})
			}},
			design.Setting{ID: id, Label: label, When: shown(false), Reading: func(t *rx.Track) string { return c.reading(ctx, t) }})
	}
	return design.SettingListAt(ctx, topicHeadingLevel(ctx), title, lines...)
}

// pick is a choice of a few values.
func (p *page) pick(key string, now rx.Getter[string], choices func(context.Context, *rx.Track) []kit.Option, save func(context.Context, string) (kernel.Receipt, error)) control {
	return control{
		key: key,
		reading: func(ctx context.Context, t *rx.Track) string {
			for _, option := range choices(ctx, t) {
				if option.Value == now(t) {
					return option.Label.Getter(ctx)(t)
				}
			}
			return now(t)
		},
		draw: func(ctx context.Context, common kit.Common) h.Node {
			value, change := saved(ctx, p, now, save)
			return kit.Select(ctx, kit.SelectOpts{Common: common, Value: value, OnChange: change, OptionsFn: func(t *rx.Track) []kit.Option { return choices(ctx, t) }})
		},
	}
}

// show is pick with all values in sight. The buttons are made again only
// when shape changes, so that the one somebody presses keeps the keyboard.
func (p *page) show(key string, look design.GalleryLook, now rx.Getter[string], shape rx.Getter[string], choices func(context.Context, *rx.Track) []kit.Option, save func(context.Context, string) (kernel.Receipt, error)) control {
	out := p.pick(key, now, choices, save)
	out.gallery = look
	out.draw = func(ctx context.Context, common kit.Common) h.Node {
		value, change := saved(ctx, p, now, save)
		return h.Key(shape, func(ctx context.Context, _ string) h.Node {
			o := kit.SegmentedOpts{Common: common, Label: common.AriaLabel, Wrap: true, Value: value, OnChange: change, Options: choices(ctx, rx.Untracked())}
			if look == "" {
				return design.Segmented(ctx, o)
			}
			return design.Gallery(ctx, look, o)
		})
	}
	return out
}

// flag is something that is on or off.
func (p *page) flag(key string, now rx.Getter[bool], save func(context.Context, bool) (kernel.Receipt, error)) control {
	return control{
		key:     key,
		reading: func(ctx context.Context, t *rx.Track) string { return onOff(ctx, now(t)) },
		draw: func(ctx context.Context, common kit.Common) h.Node {
			value, change := saved(ctx, p, now, save)
			return kit.Switch(ctx, kit.SwitchOpts{Common: common, On: value, OnChange: change})
		},
	}
}

func onOff(ctx context.Context, on bool) string {
	if on {
		return i18n.T(ctx, "web.settings.on")
	}
	return i18n.T(ctx, "web.settings.off")
}

// fixed are choices that do not depend on anything.
func fixed(options ...kit.Option) func(context.Context, *rx.Track) []kit.Option {
	return func(context.Context, *rx.Track) []kit.Option { return options }
}

func actionOf(ctx context.Context, action kit.Text, name string) kit.Text {
	return kit.Msg("web.settings.action.of", i18n.Str("action", action.Resolve(ctx)), design.Named("name", name))
}
