// SPDX-License-Identifier: MIT

// Package documents is the page that brings in statements and receipts. page.go holds what both of
// its views share, list.go the imports, add.go and send.go how a file gets in, review.go what is in
// one, line.go its questions, details.go a finished one, and copy.go the wording.
package documents

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address.
const (
	accountKey  = "account"
	fileKey     = "file"
	kindKey     = "kind"
	lineKey     = "line"
	reviewKey   = "review"
	sendKey     = "send"
	showKey     = "show"
	smartKey    = "smart"
	smartValue  = "yes"
	takeBackKey = "takeback"
	paymentKey  = "transaction"
)

// imports is the page while it is open.
type imports struct {
	area documents.API
	rc   *router.Context
	do   *design.Command
	// refresh reads again what is on the page.
	refresh func()
}

// Page returns the page on the documents area.
func Page(area documents.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		return h.Key(rx.At(rc.Query, reviewKey), func(ctx context.Context, id string) h.Node {
			p := &imports{area: area, rc: rc, do: design.NewCommand(ctx)}
			if id != "" {
				return (&review{imports: p, id: id}).draw(ctx)
			}
			return (&list{imports: p}).draw(ctx)
		})
	}
}

// open adds words to the address, so that Back closes what they open.
func (p *imports) open(words ...string) { p.at(words) }

// replace changes the address without a step for Back.
func (p *imports) replace(words ...string) { p.at(words, router.WithReplace()) }

// at takes pairs of a word and its value. An empty value takes the word out.
func (p *imports) at(words []string, how ...router.NavOption) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for i := 0; i+1 < len(words); i += 2 {
		if words[i+1] == "" {
			query.Del(words[i])
		} else {
			query.Set(words[i], words[i+1])
		}
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), append(how, router.WithScroll(false))...)
}

// goTo leaves everything the address says behind.
func (p *imports) goTo(key, id string) {
	p.rc.Navigate(p.rc.Location(rx.Untracked()).Path + "?" + url.Values{key: {id}}.Encode())
}

// run runs a command and reads the page again. Problems of this area have their wording here.
func (p *imports) run(ctx context.Context, done kit.Text, do func(context.Context) (kernel.Receipt, error), then func()) {
	p.do.Run(design.RunOpts{Do: do, Done: done, Then: func(kernel.Receipt) {
		if p.refresh != nil {
			p.refresh()
		}
		if then != nil {
			then()
		}
	}, Invalid: func(problems []kernel.Problem) { p.say(ctx, kit.Lit(why(ctx, problems[0]))) }})
}

// say shows a message about something that did not work.
func (p *imports) say(ctx context.Context, text kit.Text) {
	design.Use(ctx).Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: text, Duration: -1})
}

// problemPrefix is what the codes of this area start with.
const problemPrefix = "documents.problem."

// why words a problem. Its first arguments are the name of the file and a limit.
func why(ctx context.Context, problem kernel.Problem) string {
	code, ours := strings.CutPrefix(problem.Code, problemPrefix)
	if !ours {
		return design.Wording(ctx, problem.Code, problem.Args...)
	}
	file, limit := fileName(ctx, ""), ""
	for _, arg := range problem.Args {
		switch arg := arg.(type) {
		case string:
			file = fileName(ctx, arg)
		case int64:
			limit = design.Bytes(ctx, arg)
		case int:
			limit = strconv.Itoa(arg)
		}
	}
	return i18n.T(ctx, "web.documents.bad."+code, i18n.Str("file", file), i18n.Str("limit", limit))
}

// failure words any error of the kernel.
func failure(ctx context.Context, err error) string {
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) && len(invalid.Problems) > 0 {
		return why(ctx, invalid.Problems[0])
	}
	return design.Use(ctx).Problem(err)
}

// fileName is the name of a file, or what to call one without.
func fileName(ctx context.Context, name string) string {
	if name == "" {
		return i18n.T(ctx, "web.documents.noName")
	}
	return name
}

// stack puts parts below each other.
func stack(ctx context.Context, gap widgets.Gap, items ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: gap, Items: items})
}

// choices are accounts or categories to choose from.
func choices(from []documents.Choice) []kit.Option {
	out := make([]kit.Option, len(from))
	for i, choice := range from {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)}
	}
	return out
}
