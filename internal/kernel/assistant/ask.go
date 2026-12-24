// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// longestTitle is how many letters of a question become the title of its conversation.
	longestTitle = 80
	// besideFound is how many letters are shown on either side of what a search found.
	besideFound = 40
)

var ranks = map[Share]int{Nothing: 0, Totals: 1, Detail: 2}

// covers says whether one share allows everything that another one does.
func covers(share, needs Share) bool { return ranks[share] >= ranks[needs] }

func more(a, b Share) Share {
	if covers(a, b) {
		return a
	}
	return b
}

func isShare(share Share) bool { _, ok := ranks[share]; return ok }

// connection says how the service stands on this device. It is asked before the household's records
// are read, because it may read them itself.
func (s service) connection(ctx context.Context) (aidesk.Connection, error) {
	if s.outside.Talker == nil {
		return aidesk.Connection{State: NoService}, nil
	}
	return s.outside.Talker.Connection(ctx)
}

// identity is that of the service of the settings. It is empty when nobody can tell, because taking a
// consent back has to work then too, and nothing is sent for one without a service.
func (s service) identity(ctx context.Context) string {
	c, err := s.connection(ctx)
	if err != nil {
		return ""
	}
	return string(c.To())
}

func serviceOf(c aidesk.Connection, sp aibudget.Spending) Service {
	out := Service{State: c.State, Name: c.Name, ByServer: c.ByServer}
	if sp.Limit != nil {
		limit := money.New(*sp.Limit/aicost.PerCent, aicost.Currency)
		out.Limit = &limit
	}
	if sp.Reached() && (c.State == KeyRefused || c.State == Ready) {
		out.State = LimitReached
	}
	return out
}

func (b *books) service(c aidesk.Connection) (Service, error) {
	sp, err := aibudget.Read(b.r, b.now)
	return serviceOf(c, sp), err
}

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return s.page(ctx, view, true)
}

// PageWithoutFindings returns Page without running the unusual-findings scan so the page can open
// immediately with the question box, starters, service banner, and conversations list. Call
// FindingsSummary after the first paint to populate Findings, First, and Unchecked.
func (s service) PageWithoutFindings(ctx context.Context, view View) (Page, error) {
	return s.page(ctx, view, false)
}

// FindingsSummary computes only the unusual-findings opening summary for PageWithoutFindings.
func (s service) FindingsSummary(ctx context.Context) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		b, err := readPageBooks(r, s.k.Now())
		if err != nil {
			return Page{}, err
		}
		out := Page{Today: b.Today, Empty: len(b.Accounts) == 0}
		found, err := b.findings()
		if err != nil {
			return out, err
		}
		out.Findings, out.Unchecked = count(found.list), found.unchecked
		if len(found.list) > 0 {
			out.First = &found.list[0]
		}
		return out, nil
	})
}

func (s service) page(ctx context.Context, view View, withFindings bool) (Page, error) {
	c, err := s.connection(ctx)
	if err != nil {
		return Page{}, err
	}
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		b, err := readPageBooks(r, s.k.Now())
		if err != nil {
			return Page{}, err
		}
		out := Page{Today: b.Today, Empty: len(b.Accounts) == 0, CanEdit: s.k.Allows(kernel.EditRecords)}
		if withFindings {
			found, err := b.findings()
			if err != nil {
				return out, err
			}
			out.Findings, out.Unchecked = count(found.list), found.unchecked
			if len(found.list) > 0 {
				out.First = &found.list[0]
			}
		}
		if out.Service, err = b.service(c); err != nil {
			return out, err
		}
		if out.Starters, err = b.starters(); err != nil {
			return out, err
		}
		all, err := kernel.List(b.r, kernel.Conversations)
		if err != nil {
			return out, err
		}
		zone := s.k.Now().Location()
		lines := linesOf(all, view.Words, zone)
		out.Total = len(all)
		if kept, hasPins, matched, err := keptLine(b.r, all, view.Words, zone); err != nil {
			return out, err
		} else if hasPins {
			out.Total++
			if matched {
				lines = append(lines, kept)
				sortLines(lines)
			}
		}
		out.Conversations = lines
		members, err := kernel.List(b.r, kernel.Members)
		out.Shared = len(members) > 1
		return out, err
	})
}

func linesOf(all []domain.Conversation, words string, zone *time.Location) []Line {
	var out []Line
	for _, c := range all {
		line := Line{ID: c.ID, Title: c.Title, Helper: HelperKind(c.Helper), At: c.UpdatedAt}
		if len(c.Messages) > 0 {
			line.At = c.Messages[len(c.Messages)-1].CreatedAt
		}
		line.At = atIn(line.At, zone)
		if filled(words) && !matches(c.Title, words) {
			if line.Found = foundIn(c.Messages, words); line.Found == "" {
				continue
			}
		}
		out = append(out, line)
	}
	sortLines(out)
	return out
}

func sortLines(lines []Line) {
	slices.SortStableFunc(lines, func(a, b Line) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.ID, b.ID)) })
}

func foundIn(messages []domain.ChatMessage, words string) string {
	for _, m := range messages {
		texts := []string{m.Text}
		for _, fact := range m.Says {
			texts = append(texts, fact.Name, fact.Other)
		}
		for _, text := range texts {
			if part := around(text, words); part != "" {
				return part
			}
		}
	}
	return ""
}

// around returns the part of a text with the words in it, empty when they are not there.
func around(text, words string) string {
	small := func(s string) []rune { return []rune(strings.Map(unicode.ToLower, s)) }
	in, of := small(text), small(strings.TrimSpace(words))
	for at := 0; at+len(of) <= len(in); at++ {
		if !slices.Equal(in[at:at+len(of)], of) {
			continue
		}
		from, to := max(at-besideFound, 0), min(at+len(of)+besideFound, len(in))
		part := strings.Join(strings.Fields(string([]rune(text)[from:to])), " ")
		if from > 0 {
			part = "…" + part
		}
		if to < len(in) {
			part += "…"
		}
		return part
	}
	return ""
}

func (s service) Conversation(ctx context.Context, id string) (Conversation, error) {
	c, err := s.connection(ctx)
	if err != nil {
		return Conversation{}, err
	}
	now := s.k.Now()
	fast, needBooks, err := s.conversationFast(ctx, id, c, now)
	if err != nil || !needBooks {
		return fast, err
	}
	return ask(ctx, s, func(b *books) (Conversation, error) {
		stored, found, err := kernel.Get(b.r, kernel.Conversations, id)
		if err != nil {
			return Conversation{}, err
		}
		if !found {
			if kid, err := keptIDFor(b.r); err != nil {
				return Conversation{}, err
			} else if id == kid {
				return s.keptConversation(b, c, kid)
			}
			return Conversation{}, notFound(kernel.Conversations, id)
		}
		out := Conversation{ID: stored.ID, Title: stored.Title, Helper: HelperKind(stored.Helper), Today: b.Today, Share: Share(stored.Share),
			Moved: moved(stored, string(c.To())), CanEdit: s.owns(stored), Stamp: titleStamp(stored)}
		if out.Service, err = b.service(c); err != nil {
			return out, err
		}
		for _, m := range stored.Messages {
			message, err := b.readMessage(m)
			if err != nil {
				return out, err
			}
			out.Messages = append(out.Messages, message)
		}
		return out, nil
	})
}

// owns says whether the member may rename a conversation, remove it and ask one of its questions anew.
func (s service) owns(c domain.Conversation) bool {
	return s.k.Allows(kernel.EditRecords) || c.StartedBy != "" && c.StartedBy == s.k.Actor().MemberID
}

// titleStamp only changes with the title, so that an answer that arrives is not in the way of renaming.
func titleStamp(c domain.Conversation) kernel.Stamp {
	sum := sha256.Sum256([]byte(c.ID + "\n" + c.Title))
	return kernel.Stamp(hex.EncodeToString(sum[:16]))
}

// leastFor is what the service has to see for a question about a record or a page.
var leastFor = map[string]Share{
	"": Nothing, AboutBudget: Totals, AboutFinding: Detail, AboutCredit: Detail, AboutRules: Detail, AboutHealth: Totals, AboutReport: Totals,
}

func (s service) Starter(ctx context.Context, about, id string) (Fact, error) {
	pages := map[string]FactKind{AboutCredit: StartCredit, AboutRules: StartRules, AboutHealth: StartHealth, AboutReport: StartReport}
	if kind, ok := pages[about]; ok {
		return Fact{Kind: kind}, nil
	}
	return ask(ctx, s, func(b *books) (Fact, error) {
		switch about {
		case AboutBudget:
			budget, err := kernel.Require(b.r, kernel.Budgets, id)
			return Fact{Kind: StartBudget, Name: b.budgetName(budget)}, err
		case AboutFinding:
			found, err := b.findings()
			if err != nil {
				return Fact{}, err
			}
			if f, ok := found.with(id); ok {
				return Fact{Kind: StartFinding, Name: f.Says.Name, Count: f.Says.Count}, nil
			}
			return Fact{}, fmt.Errorf("%w (finding %q)", kernel.ErrNotFound, id)
		}
		return Fact{}, kernel.ErrInvalid
	})
}

// with returns a finding by its id, also one that is part of another.
func (f found) with(id string) (Finding, bool) {
	for _, entry := range f.list {
		for _, each := range append(slices.Clone(entry.Each), entry) {
			if each.ID == id {
				return each, true
			}
		}
	}
	return Finding{}, false
}

func (b *books) asked(q Question) asks {
	if q.Means != nil {
		if out := means(*q.Means, b.known()); out.topic != "" {
			return out
		}
	}
	return understand(q.Text, b.known())
}

// listen asks the area a question belongs to: Planning whether something can be paid, and Health for
// the score.
func (s service) listen(ctx context.Context, q Question) (heard, error) {
	asked, err := ask(ctx, s, func(b *books) (asks, error) { return b.asked(q), nil })
	switch {
	case err != nil:
		return heard{}, err
	case asked.topic == onAfford && s.outside.Afford != nil:
		says, err := s.outside.Afford(ctx, asked.price, asked.month)
		return heard{afforded: &says}, err
	case asked.topic == onHealth && s.outside.Health != nil:
		says, err := s.outside.Health(ctx)
		return heard{health: &says}, err
	}
	return heard{}, nil
}

func (s service) Answer(ctx context.Context, text string) ([]Fact, error) {
	q := Question{Text: strings.TrimSpace(text)}
	if q.Text == "" {
		return nil, problem("text", ProblemQuestion)
	}
	from, err := s.listen(ctx, q)
	if err != nil {
		return nil, err
	}
	return ask(ctx, s, func(b *books) ([]Fact, error) {
		said, err := b.answer(b.asked(q), from)
		return said.says, err
	})
}

func (s service) Ask(ctx context.Context, q Question) (Asked, error) {
	q.Text = strings.TrimSpace(q.Text)
	needs, ok := leastFor[q.About]
	switch {
	case q.Text == "":
		return Asked{}, problem("text", ProblemQuestion)
	case !ok, q.ID == "", q.AnswerID == "", q.ConversationID == "", q.ID == q.AnswerID:
		return Asked{}, kernel.ErrInvalid
	}
	if err := s.refuseKept(ctx, q.ConversationID, q.ID, q.AnswerID, q.Replaces); err != nil {
		return Asked{}, err
	}
	c, err := s.connection(ctx)
	if err != nil {
		return Asked{}, err
	}
	from, err := s.listen(ctx, q)
	if err != nil {
		return Asked{}, err
	}
	var out Asked
	receipt, err := s.do(ctx, "ask", kernel.EditOwn, func(tx *kernel.Tx) error {
		conversation, err := s.place(tx, q)
		if err != nil {
			return err
		}
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		at := place(conversation, q.ID)
		if at < 0 {
			said, err := b.answer(b.asked(q), from)
			if err != nil {
				return err
			}
			if said.needs != Nothing {
				said.needs = more(said.needs, needs)
			}
			at = len(conversation.Messages)
			conversation.Messages = append(slices.Clone(conversation.Messages), questionOf(q, tx.Now()), answerOf(q, said, tx.Now()))
			conversation.UpdatedAt = tx.Now()
			if err := kernel.Put(tx, kernel.Conversations, conversation); err != nil {
				return err
			}
		}
		service, err := b.service(c)
		out = Asked{}
		if at+1 < len(conversation.Messages) {
			out.Needs = Share(conversation.Messages[at+1].Needs)
		}
		out.Agreed = out.Needs != Nothing && covers(allowed(conversation, string(c.To())), out.Needs) && service.State == Ready
		return err
	})
	out.Receipt = receipt
	return out, err
}

// place returns the conversation a question goes into, without what it replaces.
func (s service) place(tx *kernel.Tx, q Question) (domain.Conversation, error) {
	if err := refuseKept(tx, q.ConversationID, q.ID, q.AnswerID, q.Replaces); err != nil {
		return domain.Conversation{}, err
	}
	c, found, err := kernel.Get(tx, kernel.Conversations, q.ConversationID)
	if err != nil {
		return c, err
	}
	if !found {
		c = domain.Conversation{ID: q.ConversationID, Title: titleOf(q.Text), CreatedAt: tx.Now()}
		c.StartedBy = tx.Actor().MemberID
	}
	if q.Replaces == "" || place(c, q.ID) >= 0 {
		return c, nil
	}
	at := place(c, q.Replaces)
	if at < 0 || authorOf(c.Messages[at]) != ByPerson {
		return c, notFound(kernel.Conversations, q.Replaces)
	}
	if !s.owns(c) {
		return c, s.k.Actor().Refusal()
	}
	if err := drop(tx, c, c.Messages[at:]); err != nil {
		return c, err
	}
	if at == 0 && c.Title == titleOf(c.Messages[0].Text) {
		c.Title = titleOf(q.Text)
	}
	c.Messages = slices.Clone(c.Messages[:at])
	return c, nil
}

// drop settles what messages leave behind when they go away: the cost of requests that are on their way,
// and their proposals. What was approved stays done, and is in the history.
func drop(tx *kernel.Tx, c domain.Conversation, messages []domain.ChatMessage) error {
	if err := settle(tx, c, slices.Clone(messages), func(domain.AIRequest) bool { return true }); err != nil {
		return err
	}
	for _, m := range messages {
		if m.ProposalID == "" {
			continue
		}
		if err := kernel.ClearValue(tx, kernel.Values, keyProposal+m.ProposalID); err != nil {
			return err
		}
	}
	return nil
}

func titleOf(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	letters := []rune(text)
	if len(letters) <= longestTitle {
		return text
	}
	return strings.TrimSpace(string(letters[:longestTitle-1])) + "…"
}

func questionOf(q Question, now time.Time) domain.ChatMessage {
	out := domain.ChatMessage{ID: q.ID, Role: roleUser, Text: q.Text, CreatedAt: now}
	out.By, out.About, out.AboutID = string(ByPerson), q.About, q.AboutID
	if q.Means != nil {
		means := storedFact(*q.Means)
		out.Means = &means
	}
	return out
}

func answerOf(q Question, said answer, now time.Time) domain.ChatMessage {
	out := domain.ChatMessage{ID: q.AnswerID, Role: roleAssistant, CreatedAt: now}
	out.By, out.Needs = string(ByDevice), string(said.needs)
	out.Says, out.Figures = mapped(said.says, storedFact), mapped(said.figures, storedFigure)
	return out
}

func (s service) Explain(ctx context.Context, messageID string) (Explanation, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Explanation, error) {
		c, at, err := find(r, messageID)
		if err != nil {
			return Explanation{}, err
		}
		m := c.Messages[at]
		out := Explanation{Today: s.k.Today(), Figures: mapped(m.Figures, readFigure)}
		if m.Request == nil {
			if authorOf(m) == ByService {
				// Older versions did not keep what they sent.
				out.Sent = &Sent{At: m.CreatedAt.In(s.k.Now().Location())} // moment: of the answer
			}
			return out, nil
		}
		cost := m.Request.Cost
		if m.Request.Open {
			cost = m.Request.AtMost
		}
		sent := m.Request.At.In(s.k.Now().Location()) // moment: when it was sent
		out.Sent = &Sent{Service: m.Request.Service, At: sent, Items: readItems(m.Request.Items), Cost: costOf(cost, m.Request.Priced)}
		return out, nil
	})
}

// onOwn is the plan of a command on one conversation of a member who may change it.
func (s service) onOwn(id string, do func(*kernel.Tx, domain.Conversation) error) func(*kernel.Tx) error {
	return func(tx *kernel.Tx) error {
		c, err := kernel.Require(tx, kernel.Conversations, id)
		if err != nil {
			return err
		}
		if !s.owns(c) {
			return s.k.Actor().Refusal()
		}
		return do(tx, c)
	}
}

func (s service) Rename(ctx context.Context, title Title) (kernel.Receipt, error) {
	if err := s.refuseKept(ctx, title.ConversationID); err != nil {
		return kernel.Receipt{}, err
	}
	text := strings.Join(strings.Fields(title.Title), " ")
	if text == "" {
		return kernel.Receipt{}, problem("title", ProblemTitle)
	}
	return s.k.Do(ctx, kernel.Command{Name: "assistant.rename", Needs: kernel.EditOwn, Plan: s.onOwn(title.ConversationID, func(tx *kernel.Tx, c domain.Conversation) error {
		if err := refuseKept(tx, title.ConversationID); err != nil {
			return err
		}
		if c.Title == text {
			return nil
		}
		if titleStamp(c) != title.Stamp {
			return kernel.ErrConflict
		}
		c.Title, c.Named = text, true
		return kernel.Put(tx, kernel.Conversations, c)
	})})
}

var errOpenRequest = errors.New("assistant: open request")

func hasOpenRequest(messages []domain.ChatMessage) bool {
	return slices.ContainsFunc(messages, func(m domain.ChatMessage) bool {
		return m.Request != nil && m.Request.Open
	})
}

func (s service) Remove(ctx context.Context, id string) (kernel.Receipt, error) {
	if kept, err := s.isKeptTarget(ctx, id); err != nil {
		return kernel.Receipt{}, err
	} else if kept {
		return s.removeKept(ctx, id)
	}
	plan := func(allowOpen bool) func(*kernel.Tx, domain.Conversation) error {
		return func(tx *kernel.Tx, c domain.Conversation) error {
			if !allowOpen && hasOpenRequest(c.Messages) {
				return errOpenRequest
			}
			if err := drop(tx, c, c.Messages); err != nil {
				return err
			}
			_, err := kernel.Delete(tx, kernel.Conversations, id)
			return err
		}
	}
	receipt, err := s.k.Do(ctx, kernel.Command{Name: "assistant.remove", Needs: kernel.EditOwn, Plan: s.onOwn(id, plan(false))})
	if errors.Is(err, errOpenRequest) {
		receipt, err = s.k.Do(ctx, kernel.Command{Name: "assistant.remove", Needs: kernel.EditOwn, Final: FinalRemoved, Plan: s.onOwn(id, plan(true))})
	}
	if err == nil {
		s.running.withdraw(id, Nothing)
	}
	return receipt, err
}

func (s service) Allow(ctx context.Context, id string, share Share) (kernel.Receipt, error) {
	if !isShare(share) {
		return kernel.Receipt{}, kernel.ErrInvalid
	}
	if err := s.refuseKept(ctx, id); err != nil {
		return kernel.Receipt{}, err
	}
	service := s.identity(ctx)
	receipt, err := s.do(ctx, "allow", kernel.EditOwn, func(tx *kernel.Tx) error {
		if err := refuseKept(tx, id); err != nil {
			return err
		}
		c, found, err := kernel.Get(tx, kernel.Conversations, id)
		if err != nil {
			return err
		}
		if found {
			if c.Service, err = consent(s.running.showed(id, service), Share(c.Share), share, c.Service, service); err != nil {
				return err
			}
			c.Share = string(share)
			return kernel.Put(tx, kernel.Conversations, c)
		}
		if !s.k.Allows(kernel.EditRecords) {
			return s.k.Actor().Refusal()
		}
		return s.allowHelper(tx, id, share, service)
	})
	if err == nil {
		s.running.withdraw(id, share)
	}
	return receipt, err
}
