// SPDX-License-Identifier: MIT

package shell

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type personCache struct {
	mu      sync.Mutex
	has     bool
	version uint64
	value   household.Using
}

var personCaches sync.Map // map[any]*personCache, keyed by *kernel.Kernel (or *design.Runtime)

func personCacheFor(rt *design.Runtime) *personCache {
	var key any = rt
	if rt != nil && rt.Kernel != nil {
		key = rt.Kernel
	}
	if v, ok := personCaches.Load(key); ok {
		return v.(*personCache)
	}
	v, _ := personCaches.LoadOrStore(key, &personCache{})
	return v.(*personCache)
}

const iconPerson design.Icon = "M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8M4 20a8 8 0 0 1 16 0"

// choosing is what the drawer with the people shows. asked is the id of who has to type a PIN.
type choosing struct {
	open  bool
	asked string
}

// person says who is using the app and lets somebody else take over. With an app lock it also locks now.
type person struct {
	area        household.API
	gate        settings.Gate
	runtime     *design.Runtime
	data        *design.Data[household.Using]
	lockOn      *design.Data[bool]
	shown       *rx.Signal[choosing]
	mounted     *rx.Signal[bool]
	open        *rx.Signal[bool]
	confirmLock *rx.Signal[bool]
	command     *design.Command
	back        wayBack
}

func newPerson(ctx context.Context, area household.API, prefs settings.API, gate settings.Gate) *person {
	rt := design.Use(ctx)
	cache := personCacheFor(rt)
	read := func(ctx context.Context) (household.Using, error) {
		if err := ctx.Err(); err != nil {
			return household.Using{}, err
		}
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return household.Using{}, err
		}
		ver := rt.Commits.Peek()
		if cache.has && cache.version == ver {
			return cache.value, nil
		}
		got, err := area.Using(ctx)
		if err != nil {
			return household.Using{}, err
		}
		cache.has, cache.version, cache.value = true, ver, got
		return got, nil
	}
	p := &person{
		area: area, gate: gate, runtime: rt,
		data: design.Read(ctx, read),
		lockOn: design.Read(ctx, func(ctx context.Context) (bool, error) {
			if gate == nil || prefs == nil {
				return false, nil
			}
			status, err := prefs.LockStatus(ctx)
			if err != nil {
				return false, nil
			}
			return status.On, nil
		}),
		shown: rx.New(choosing{}), mounted: rx.New(false), open: rx.New(false), confirmLock: rx.New(false),
		command: design.NewCommand(ctx),
	}
	locked := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		using, _ := p.data.Get(t)
		if using.Locked && !locked { // asked once, so that somebody who only looks can go on looking
			p.ask(choosing{open: true})
		}
		locked = using.Locked
	})
	return p
}

func (p *person) hasLock(t *rx.Track) bool {
	on, _ := p.lockOn.Get(t)
	return on
}

// ask shows the people or a PIN. The drawer closes by its own signal, and keeps what it shows meanwhile.
func (p *person) ask(what choosing) {
	if what.open {
		p.mounted.Set(true)
		p.shown.Set(what)
	}
	p.open.Set(what.open)
}

func (p *person) close() { p.ask(choosing{}) }

// now returns who is using the app, or nobody.
func (p *person) now(t *rx.Track) household.User {
	using, _ := p.data.Get(t)
	return find(using, using.PersonID)
}

func find(using household.Using, id string) household.User {
	for _, user := range using.People {
		if user.ID == id {
			return user
		}
	}
	return household.User{}
}

// button stands in the bar. On a phone it is a symbol.
func (p *person) button(ctx context.Context) h.Node {
	shown := func(t *rx.Track) bool {
		using, _ := p.data.Get(t)
		return len(using.People) > 1 || p.hasLock(t)
	}
	language := design.Tongue(ctx)
	name := kit.Fn(func(t *rx.Track) string {
		language(t)
		if now := p.now(t); now.ID != "" {
			return now.Name
		}
		if using, _ := p.data.Get(t); len(using.People) <= 1 && p.hasLock(t) {
			return i18n.T(ctx, "web.person.lock.title")
		}
		return i18n.T(ctx, "web.person.title")
	})
	says := kit.Fn(func(t *rx.Track) string {
		language(t)
		if now := p.now(t); now.ID != "" {
			return i18n.T(ctx, "web.person.now", design.Named("name", now.Name))
		}
		if using, _ := p.data.Get(t); len(using.People) <= 1 && p.hasLock(t) {
			return i18n.T(ctx, "web.person.lock.title")
		}
		return i18n.T(ctx, "web.person.title")
	})
	return h.If(shown, func(ctx context.Context) h.Node {
		phone := observers.MatchMedia(ctx, ds.BelowMD)
		return h.Key(rx.Getter[bool](phone), func(ctx context.Context, small bool) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "person", AriaLabel: says}, Label: name, IconOnly: small, Variant: kit.Ghost, Leading: iconPerson.Draw,
				OnClick: func() { p.ask(choosing{open: true}) },
			})
		})
	})
}

// drawer lists the people, and asks for the PIN of the one who was chosen when there is one.
// It is mounted only once opened so households of one and normal page changes pay no portal or dialog cost.
func (p *person) drawer(ctx context.Context) h.Node {
	language := design.Tongue(ctx)
	return h.If(p.mounted.Get, func(ctx context.Context) h.Node {
		return h.Fragment(
			widgets.Drawer(ctx, widgets.DrawerOpts{Edge: widgets.EdgeEnd, NarrowEdge: widgets.EdgeBottom, SurfaceOpts: widgets.SurfaceOpts{
				Common: kit.Common{ID: "people"}, Open: p.open, Dismissible: true, CloseOnOutside: true,
				Title: kit.Fn(func(t *rx.Track) string {
					language(t)
					if asked := p.shown.Get(t).asked; asked != "" {
						return i18n.T(ctx, "web.person.pin.title", design.Named("name", find(p.data.Peek(), asked).Name))
					}
					if using, _ := p.data.Get(t); len(using.People) <= 1 && p.hasLock(t) {
						return i18n.T(ctx, "web.person.lock.title")
					}
					return i18n.T(ctx, "web.person.title")
				}),
				Body: func(context.Context) h.Node {
					return h.Key(p.shown.Get, func(ctx context.Context, what choosing) h.Node {
						if what.asked != "" {
							return h.Div(design.StartInForm(ctx), p.pin(ctx, find(p.data.Peek(), what.asked)))
						}
						return h.Div(p.back.leads(ctx, "[data-person] button"), p.people(ctx))
					})
				},
			}}),
			widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
				Common: kit.Common{ID: "lock-unsaved"}, Open: p.confirmLock,
				Title: kit.Msg("web.person.lock.unsaved"), Text: kit.Msg("web.person.lock.unsaved.text"),
				InitialFocusActionID: "stay",
				Actions: []widgets.Action{
					{ID: "stay", Label: kit.Msg("web.person.lock.stay"), Variant: kit.Ghost},
					{ID: "lock-anyway", Label: kit.Msg("web.person.lock.anyway"), Variant: kit.Danger, OnClick: p.lock},
				},
			}}),
		)
	})
}

var (
	peopleListStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding: 0; list-style: none"))
	}}
	// Each person row keeps the name on the left and the status chip or action button vertically centred
	// on the right on one line, wrapping cleanly only on extreme narrow viewports or enlarged text.
	personRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-xs) var(--fw-space-md); padding-block: var(--fw-space-sm); border-block-start: var(--fw-line-subtle)"),
			css.Media(ds.Coarse, css.Decls("min-height: calc(var(--fw-touch-target) + var(--fw-border-width))")),
			css.AttrSel(`[data-first="true"]`, css.Decls("border-block-start: none")),
		)
	}}
	personNameStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 1 0%; min-width: min(100%, 10ch); font-size: var(--fw-text-base); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-normal); color: var(--fw-fg); overflow-wrap: anywhere"))
	}}
	personEndStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 0 0 auto; display: flex; align-items: center; max-width: 100%; margin-inline-start: auto"))
	}}
	personLockStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.AttrSel(`[data-divided="true"]`, css.Decls("border-block-start: var(--fw-line-default); padding-block-start: var(--fw-space-xs)")))
	}}
)

type personRowData struct {
	user   household.User
	active bool
	first  bool
}

func (p *person) people(ctx context.Context) h.Node {
	locked := func(t *rx.Track) bool { using, _ := p.data.Get(t); return using.Locked }
	several := func(t *rx.Track) bool { using, _ := p.data.Get(t); return len(using.People) > 1 }
	return h.Fragment(
		h.If(locked, func(ctx context.Context) h.Node {
			return h.P(peopleNoteStyle.Sheet(), kit.Msg("web.person.locked").Node(ctx))
		}),
		h.If(several, p.personList),
		h.If(p.hasLock, func(ctx context.Context) h.Node {
			return p.lockRow(ctx, several)
		}),
	)
}

func (p *person) personList(ctx context.Context) h.Node {
	entries := func(t *rx.Track) []personRowData {
		using, _ := p.data.Get(t)
		out := make([]personRowData, len(using.People))
		for i, user := range using.People {
			out[i] = personRowData{user: user, active: user.ID == using.PersonID, first: i == 0}
		}
		return out
	}
	return h.Ul(peopleListStyle.Sheet(), h.Role("list"), kit.Msg("web.person.title").Attr(ctx, "aria-label"),
		h.ForSlice(entries, func(e personRowData) string { return e.user.ID }, func(a, b personRowData) bool { return a == b },
			func(ctx context.Context, entry rx.Read[personRowData], _ rx.Read[int]) h.Node {
				return p.personRow(ctx, entry)
			}))
}

func (p *person) personRow(ctx context.Context, entry rx.Read[personRowData]) h.Node {
	first := func(t *rx.Track) string {
		if entry.Get(t).first {
			return "true"
		}
		return "false"
	}
	active := func(t *rx.Track) bool { return entry.Get(t).active }
	name := func(t *rx.Track) string { return entry.Get(t).user.Name }
	language := design.Tongue(ctx)
	// The row stays when the person is renamed, so what it is called has to follow the name.
	use := kit.Fn(func(t *rx.Track) string {
		language(t)
		return i18n.T(ctx, "web.person.use.of", design.Named("name", name(t)))
	})
	return h.Li(personRowStyle.Sheet(), h.Data("person", entry.Peek().user.ID), h.BindAttr("data-first", first),
		h.Span(personNameStyle.Sheet(), h.Text(name)),
		h.Div(personEndStyle.Sheet(), h.IfElse(active,
			func(ctx context.Context) h.Node {
				return kit.Chip(ctx, kit.ChipOpts{Label: kit.Msg("web.person.current"), Tone: kit.ChipSuccess})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common:  kit.Common{ID: a11y.UseID(ctx, "person"), Size: kit.SizeSm, AriaLabel: use},
					Label:   kit.Msg("web.person.use"),
					Variant: kit.Outline,
					Busy:    p.command.IsBusy,
					OnClick: func() { p.choose(entry.Peek().user) },
				})
			},
		)),
	)
}

func (p *person) lockRow(ctx context.Context, several rx.Getter[bool]) h.Node {
	divided := func(t *rx.Track) string {
		if several(t) {
			return "true"
		}
		return "false"
	}
	return h.Div(personLockStyle.Sheet(), h.BindAttr("data-divided", divided), h.Role("group"), kit.Msg("web.person.lock.title").Attr(ctx, "aria-label"),
		h.Div(personRowStyle.Sheet(), h.Data("first", "true"),
			h.Span(personNameStyle.Sheet(), kit.Msg("web.person.lock.title").Node(ctx)),
			h.Div(personEndStyle.Sheet(), design.Button(ctx, kit.ButtonOpts{
				Common:  kit.Common{ID: "lock-now", Size: kit.SizeSm},
				Label:   kit.Msg("web.person.lock"),
				Variant: kit.Outline,
				Busy:    p.command.IsBusy,
				OnClick: p.lockNow,
			})),
		),
	)
}

// lockNow locks CashFlux, or asks first when something on the page is typed and not saved.
func (p *person) lockNow() {
	p.close()
	if p.runtime.Unsaved() {
		p.confirmLock.Set(true)
		return
	}
	p.lock()
}

func (p *person) lock() {
	p.command.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return kernel.Receipt{}, p.gate.LockNow(context.WithoutCancel(ctx))
		},
		Final: true,
	})
}

func (p *person) choose(user household.User) {
	if user.AsksPIN {
		p.ask(choosing{open: true, asked: user.ID})
		return
	}
	p.command.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return kernel.Receipt{}, p.area.Use(ctx, user.ID, "")
		},
		Done: kit.Msg("web.person.now", design.Named("name", user.Name)), Final: true,
		Then: func(kernel.Receipt) { p.close() },
	})
}

// pin asks for the PIN of user. Giving up leads back to the people.
func (p *person) pin(ctx context.Context, user household.User) h.Node {
	return design.Editor(ctx, design.EditorOpts[string]{
		Fields: func(m *validate.TypedForm[string]) []widgets.FormField[string] {
			return []widgets.FormField[string]{design.TextInput(m, widgets.Field{
				Name: "pin", Kind: widgets.FieldPassword, Label: kit.Msg("web.person.pin"), Autocomplete: "off", Required: true,
				Help: kit.Msg("web.person.pin.lost"),
			}, func(pin string) string { return pin }, func(pin *string, v string) { *pin = v })}
		},
		Save: func(ctx context.Context, pin string) (kernel.Receipt, error) {
			return kernel.Receipt{}, p.area.Use(ctx, user.ID, pin)
		},
		SaveLabel: kit.Msg("web.person.use"), Saved: kit.Msg("web.person.now", design.Named("name", user.Name)), Final: true,
		Close: p.close, GiveUp: func() { p.back.asked.Store(true); p.ask(choosing{open: true}) }, GiveUpLabel: kit.Msg("web.person.back"),
	})
}
