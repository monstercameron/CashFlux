// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// coming is an answer of the service that is on its way. It stays until the finished one is there.
type coming struct {
	id, text string
	done     bool
}

// prefill puts the question another page sent people here with into the box. It is not asked: that
// is for the person to do.
func (p *page) prefill(ctx context.Context) {
	p.starter = design.ReadBy(ctx, rx.At(p.rc.Query, aboutKey), func(ctx context.Context, about string) (*assistant.Fact, error) {
		kind, id, _ := strings.Cut(about, ":")
		if kind == "" {
			return nil, nil
		}
		fact, err := p.area.Starter(ctx, kind, id)
		return &fact, err
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		if fact, _ := p.starter.Get(t); fact != nil {
			p.suggest(ctx, *fact)
		}
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		p.talk.Get(t)
		if p.coming.Peek().done {
			p.coming.Set(coming{})
		}
	})
}

// suggest writes a suggestion into the box and remembers what it means.
func (p *page) suggest(ctx context.Context, fact assistant.Fact) {
	p.means.Set(&fact)
	p.draft.Set(said(ctx, fact, p.start.Peek().Today))
}

// ask puts a question to the device. When only the service can answer it, the person is asked first,
// unless the conversation allows it already. It reports whether the question was taken: while an answer
// is on its way it is not, and stays in the box.
func (p *page) ask(ctx context.Context, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || p.asking.IsBusy(rx.Untracked()) {
		return false
	}
	q := assistant.Question{
		ID: kernel.NewID(), AnswerID: kernel.NewID(), ConversationID: p.rc.PeekQuery(design.OpenKey), Text: text, Replaces: p.replaces.Peek(),
	}
	if q.ConversationID == "" {
		q.ConversationID = kernel.NewID()
	}
	if means := p.means.Peek(); means != nil && said(ctx, *means, p.start.Peek().Today) == text {
		q.Means = means
	}
	if p.starter == nil || p.starter.Err(rx.Untracked()) == nil { // else the page said that it is not here
		q.About, q.AboutID, _ = strings.Cut(p.rc.PeekQuery(aboutKey), ":")
	}
	var asked assistant.Asked
	p.asking.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			var err error
			if asked, err = p.area.Ask(ctx, q); err != nil && p.draft.Peek() == "" {
				p.draft.Set(text) // what was typed is never lost
			}
			return asked.Receipt, err
		},
		Then: func(kernel.Receipt) { p.answered(q, asked) },
	})
	return true
}

func (p *page) answered(q assistant.Question, asked assistant.Asked) {
	p.means.Set(nil)
	p.replaces.Set("")
	p.goTo(design.OpenKey, q.ConversationID)
	p.reload()
	switch {
	case asked.Agreed:
		p.send(assistant.Sending{MessageID: q.AnswerID, Share: p.talk.Peek().Share})
	case asked.Needs != assistant.Nothing && p.start.Peek().Service.State == assistant.Ready:
		p.goTo(sendKey, q.AnswerID)
	}
}

// again asks a question once more, in place of the first time.
func (p *page) again(ctx context.Context, id string) {
	p.replaces.Set(id)
	p.ask(ctx, p.message(rx.Untracked(), id).Text)
}

// edit puts a question back into the box.
func (p *page) edit(id string) {
	p.replaces.Set(id)
	p.draft.Set(p.message(rx.Untracked(), id).Text)
	p.around.Find("textarea").Focus()
}

// send asks the service. It is called from the button of the drawer that shows what goes along, and
// for the next question of a conversation whose owner agreed there.
func (p *page) send(sending assistant.Sending) {
	if p.asking.IsBusy(rx.Untracked()) {
		return
	}
	// "Stop" appears before the command begins, and has to work from then on.
	halted, stop := context.WithCancel(context.Background())
	p.mu.Lock()
	p.stop = stop
	p.mu.Unlock()
	p.coming.Set(coming{id: sending.MessageID})
	open := p.rc.PeekQuery(design.OpenKey)
	p.asking.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			defer context.AfterFunc(halted, cancel)()
			defer stop()
			_, err := p.area.Send(ctx, sending, func(soFar string) { p.coming.Set(coming{id: sending.MessageID, text: soFar}) })
			if err != nil {
				p.coming.Set(coming{})
			}
			if errors.Is(err, kernel.ErrNotFound) {
				err = nil // the conversation was removed meanwhile, so nobody waits for the answer
			}
			return kernel.Receipt{}, err
		},
		Then: func(kernel.Receipt) {
			last := p.coming.Peek()
			last.done = true
			p.coming.Set(last)
			p.reload()
		},
		// Nothing was sent, because the service or what it would get is not what was agreed to. The person
		// is asked again, unless they went on to something else.
		Conflict: func() {
			p.reload()
			if p.rc.PeekQuery(design.OpenKey) == open {
				p.unsent.Set(sending.MessageID)
				p.goTo(sendKey, sending.MessageID)
			}
		},
	})
}

// halt stops the answer that is on its way.
func (p *page) halt() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stop != nil {
		p.stop()
	}
}

// remove deletes the open conversation.
func (p *page) remove() {
	id := p.rc.PeekQuery(design.OpenKey)
	p.change(kit.Msg("web.assistant.removed"), func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, id) },
		func() { p.goTo(design.OpenKey, "") })
}
