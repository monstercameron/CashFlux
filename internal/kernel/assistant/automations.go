// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

const (
	workflowHelper = "workflow:"
	codeDigest     = "SMART-DIGEST"
)

// builtIn are the helpers every household has. The tasks are for a model.
var builtIn = []helper{
	{id: string(HelperWeek), kind: HelperWeek, least: Totals, task: "Sum up the last seven days of this household as far as the data shows them: what came in, what was spent on what, and what comes next. Name at most one thing to look at."},
	{id: string(HelperMonth), kind: HelperMonth, least: Totals, task: "Look back at the last whole month of this household: what came in, what was spent on what, how that compares with the months before, and how the budgets and goals stand."},
	{id: string(HelperBills), kind: HelperBills, least: Detail, task: "Look at the bills of this household and say which of them could be cheaper, what a year of each costs, and what to ask the provider."},
}

// helper is something that asks the service by itself.
type helper struct {
	id    string
	kind  HelperKind
	name  string
	task  string
	least Share
	share Share
	often Often
	// service is the identity of the one it was agreed for, and since is when that was.
	service string
	since   time.Time
	last    time.Time
	// answer is the message that was left the last time.
	answer string
}

func (h helper) on() bool { return h.often != Never && covers(h.share, h.least) }

// moved reports whether the settings name another service than the one a helper was allowed for. What was
// agreed does not hold for that one.
func (h helper) moved(service string) bool {
	return h.share != Nothing && service != "" && h.service != service
}

// helpers lists the helpers with what was agreed for them.
func (b *books) helpers() ([]helper, error) {
	settings, err := hints(b.r)
	if err != nil {
		return nil, err
	}
	workflows, err := kernel.List(b.r, kernel.Workflows)
	if err != nil {
		return nil, err
	}
	calls, err := kernelread.Calls(b.r)
	if err != nil {
		return nil, err
	}
	all := slices.Clone(builtIn)
	for _, w := range workflows {
		var asks []string
		for _, action := range w.Actions {
			if action.Kind == workflow.ActionAgentRun && filled(action.Prompt) {
				asks = append(asks, tiles.RenameText(strings.TrimSpace(action.Prompt), calls.Today))
			}
		}
		if len(asks) > 0 {
			all = append(all, helper{id: workflowHelper + w.ID, kind: HelperWorkflow, name: w.Name, task: strings.Join(asks, "\n"), least: Totals})
		}
	}
	for i := range all {
		agreed := settings.Helpers[all[i].id]
		all[i].share, all[i].often, all[i].service = Share(agreed.Share), Never, agreed.Service
		if agreed.Often != "" {
			all[i].often = Often(agreed.Often)
		}
		if agreed.Since > 0 {
			all[i].since = b.moment(agreed.Since)
		}
		if agreed.LastRun > 0 {
			all[i].last, all[i].answer = b.moment(agreed.LastRun), agreed.LastAnswer
		}
	}
	return all, nil
}

func (b *books) helper(id string) (helper, error) {
	all, err := b.helpers()
	if err != nil {
		return helper{}, err
	}
	at := slices.IndexFunc(all, func(h helper) bool { return h.id == id })
	if at < 0 {
		return helper{}, fmt.Errorf("%w (helper %q)", kernel.ErrNotFound, id)
	}
	return all[at], nil
}

func (s service) Automations(ctx context.Context) (Automations, error) {
	c, err := s.connection(ctx)
	if err != nil {
		return Automations{}, err
	}
	return ask(ctx, s, func(b *books) (Automations, error) {
		out := Automations{Today: b.Today, CanEdit: s.k.Allows(kernel.EditRecords)}
		var err error
		if out.Service, err = b.service(c); err != nil {
			return out, err
		}
		helpers, err := b.helpers()
		if err != nil {
			return out, err
		}
		for _, h := range helpers {
			p, err := s.prepare(b, c, h.id, more(h.share, h.least))
			if err != nil {
				return out, err
			}
			last, err := b.lastRun(h)
			if err != nil {
				return out, err
			}
			out.Senders = append(out.Senders, Helper{ID: h.id, Kind: h.kind, Name: h.name, Often: h.often, Share: h.share, Least: h.least,
				AtMost: costOf(p.atMost, p.priced), Last: last, Moved: h.moved(string(c.To()))})
			if h.on() && !h.moved(string(c.To())) {
				out.On++
			}
		}
		settings, err := hints(b.r)
		if err != nil {
			return out, err
		}
		out.Checks, out.Digest = groupsOf(settings), Often(digestOf(settings, s.k.Actor().MemberID).Often)
		out.Cost, err = s.spent(b.r)
		return out, err
	})
}

// lastRun says when a helper ran for the last time, and where what it sent can be seen.
func (b *books) lastRun(h helper) (*Run, error) {
	if h.last.IsZero() {
		return nil, nil
	}
	out := &Run{At: h.last}
	if h.answer == "" {
		return out, nil
	}
	conversation, _, err := find(b.r, h.answer)
	switch {
	case errors.Is(err, kernel.ErrNotFound):
		return out, nil
	case err != nil:
		return nil, err
	}
	out.ConversationID, out.AnswerID = conversation.ID, h.answer
	return out, nil
}

func groupsOf(settings smart.Settings) []CheckGroup {
	var out []CheckGroup
	for _, check := range checks {
		at := slices.IndexFunc(out, func(g CheckGroup) bool { return g.Owner == check.owner })
		if at < 0 {
			out, at = append(out, CheckGroup{Owner: check.owner}), len(out)
		}
		is := on(settings, check.code)
		out[at].Checks = append(out[at].Checks, Check{Kind: check.kind, On: is})
		if is {
			out[at].On++
		}
	}
	return out
}

// digestOf is the choice of a member, or the one all of the household shared before.
func digestOf(settings smart.Settings, memberID string) smart.Digest {
	if own, ok := settings.Digests[memberID]; ok {
		return own
	}
	out := smart.Digest{Often: string(Never)}
	if last := settings.LastRunAt(codeDigest); !last.IsZero() {
		out.LastRun = last.Unix()
	}
	if !settings.IsEnabled(codeDigest) {
		return out
	}
	switch settings.CadenceFor(codeDigest) {
	case smart.CadenceDaily:
		out.Often = string(Daily)
	case smart.CadenceWeekly:
		out.Often = string(Weekly)
	case smart.CadenceMonthly:
		out.Often = string(Monthly)
	case smart.CadenceManual:
	default:
		out.Often = string(AtOnce)
	}
	return out
}

// hint changes the settings of what the app looks for.
func hint(tx *kernel.Tx, change func(*smart.Settings) error) error {
	settings, err := hints(tx)
	if err != nil {
		return err
	}
	if err := change(&settings); err != nil {
		return err
	}
	return keep(tx, kernel.SettingValues, keySmart, settings)
}

func (s service) SetCheck(ctx context.Context, kind FactKind, on bool) (kernel.Receipt, error) {
	code, ok := checkCode(kind)
	if !ok {
		return kernel.Receipt{}, kernel.ErrInvalid
	}
	return s.do(ctx, "check", kernel.EditRecords, func(tx *kernel.Tx) error {
		return hint(tx, func(settings *smart.Settings) error {
			if _, known := smart.ByCode(code); known {
				*settings = settings.SetEnabled(code, on)
				return nil
			}
			if on {
				delete(settings.ExplicitOff, code)
				return nil
			}
			if settings.ExplicitOff == nil {
				settings.ExplicitOff = map[string]bool{}
			}
			settings.ExplicitOff[code] = true
			return nil
		})
	})
}

// setHelper changes what was agreed for a helper.
func setHelper(tx *kernel.Tx, id string, change func(*smart.Helper)) error {
	return hint(tx, func(settings *smart.Settings) error {
		if settings.Helpers == nil {
			settings.Helpers = map[string]smart.Helper{}
		}
		agreed := settings.Helpers[id]
		change(&agreed)
		settings.Helpers[id] = agreed
		return nil
	})
}

// allowHelper keeps what a helper may see, and for which service.
func (s service) allowHelper(tx *kernel.Tx, id string, share Share, service string) error {
	b, err := readBooks(tx, tx.Now())
	if err != nil {
		return err
	}
	h, err := b.helper(id)
	if err != nil {
		return err
	}
	if service, err = consent(s.running.showed(id, service), h.share, share, h.service, service); err != nil {
		return err
	}
	return setHelper(tx, id, func(agreed *smart.Helper) {
		if agreed.Share = string(share); !covers(share, h.least) {
			agreed.Often = string(Never)
		}
		if service != "" && agreed.Service != service {
			agreed.Since = tx.Now().Unix()
		}
		agreed.Service = service
	})
}

func (s service) SetHelper(ctx context.Context, id string, often Often) (kernel.Receipt, error) {
	service := s.identity(ctx)
	receipt, err := s.do(ctx, "helper", kernel.EditRecords, func(tx *kernel.Tx) error { return setOften(tx, id, often, service) })
	if err == nil && often == Never {
		s.running.withdraw(id, Nothing)
	}
	return receipt, err
}

func (s service) SwitchOn(ctx context.Context, id string, share Share, often Often) (kernel.Receipt, error) {
	if !isShare(share) || often == Never {
		return kernel.Receipt{}, kernel.ErrInvalid
	}
	service := s.identity(ctx)
	receipt, err := s.do(ctx, "switch-on", kernel.EditRecords, func(tx *kernel.Tx) error {
		if err := s.allowHelper(tx, id, share, service); err != nil {
			return err
		}
		return setOften(tx, id, often, service)
	})
	if err == nil {
		s.running.withdraw(id, share)
	}
	return receipt, err
}

// setOften keeps how often a helper runs, which it may once it may see what it needs.
func setOften(tx *kernel.Tx, id string, often Often, service string) error {
	b, err := readBooks(tx, tx.Now())
	if err != nil {
		return err
	}
	h, err := b.helper(id)
	if err != nil {
		return err
	}
	choices := []Often{Never, Daily, Weekly, Monthly}
	if h.kind == HelperWorkflow {
		choices = []Often{Never, WithWorkflow}
	}
	switch {
	case !slices.Contains(choices, often):
		return kernel.ErrInvalid
	case often != Never && (!covers(h.share, h.least) || h.moved(service)):
		return problem("often", ProblemShare)
	case often == h.often:
		return nil
	}
	return setHelper(tx, id, func(agreed *smart.Helper) { agreed.Often, agreed.Since = string(often), tx.Now().Unix() })
}

func (s service) SetDigest(ctx context.Context, often Often) (kernel.Receipt, error) {
	if !slices.Contains([]Often{Never, AtOnce, Daily, Weekly, Monthly}, often) {
		return kernel.Receipt{}, kernel.ErrInvalid
	}
	return s.do(ctx, "digest", kernel.EditOwn, func(tx *kernel.Tx) error {
		return setDigest(tx, func(digest *smart.Digest) { digest.Often = string(often) })
	})
}

func setDigest(tx *kernel.Tx, change func(*smart.Digest)) error {
	return hint(tx, func(settings *smart.Settings) error {
		member := tx.Actor().MemberID
		digest := digestOf(*settings, member)
		change(&digest)
		if settings.Digests == nil {
			settings.Digests = map[string]smart.Digest{}
		}
		settings.Digests[member] = digest
		return nil
	})
}

// moment is a stored moment on the clock of the household. The clock of the machine may be in another
// zone, where it was another day.
func (b *books) moment(seconds int64) time.Time { return time.Unix(seconds, 0).In(b.now.Location()) } // moment: when it last ran, on the clock of the household

// runs says whether a helper should ask the service now. Its first time is counted from when it was
// switched on.
func (b *books) runs(h helper) bool {
	last := h.last
	if h.since.After(last) {
		last = h.since
	}
	return h.on() && b.due(h.often, last)
}

// due says whether a new day, week or month has begun since the last time.
func (b *books) due(often Often, last time.Time) bool {
	day := dateutil.CalendarDayUTC(last)
	switch often {
	case AtOnce:
		return true
	case Daily:
		return day.Before(b.Today)
	case Weekly:
		return day.Before(dateutil.WeekStart(b.Today, b.weekStart))
	case Monthly:
		return day.Before(dateutil.MonthStart(b.Today))
	}
	return false
}

func (s service) RunDue(ctx context.Context) error {
	ids, err := ask(ctx, s, func(b *books) ([]string, error) {
		helpers, err := b.helpers()
		var out []string
		for _, h := range helpers {
			if b.runs(h) {
				out = append(out, h.id)
			}
		}
		return out, err
	})
	if err != nil {
		return err
	}
	failed := s.tell(ctx)
	if err := s.kept(ctx); err != nil {
		return errors.Join(failed, err)
	}
	for _, id := range ids {
		if _, err := s.run(ctx, id, ""); err != nil {
			if failed = errors.Join(failed, err); errors.Is(err, errNotKept) {
				break // the next one could not note that it has run
			}
		}
	}
	return failed
}

// tell gives the member a notification when there are findings they have not heard of.
func (s service) tell(ctx context.Context) error {
	if s.outside.Tell == nil {
		return nil
	}
	var fresh []Finding
	var id string
	_, err := s.do(ctx, "tell", kernel.EditOwn, func(tx *kernel.Tx) error {
		fresh = nil
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		settings, err := hints(tx)
		if err != nil {
			return err
		}
		digest := digestOf(settings, tx.Actor().MemberID)
		if !b.due(Often(digest.Often), b.moment(digest.LastRun)) {
			return nil
		}
		found, err := b.findings()
		if err != nil {
			return err
		}
		var now []string
		for _, entry := range found.list {
			for _, f := range singles(entry) {
				if now = append(now, f.ID); !slices.Contains(digest.Told, f.ID) {
					fresh = append(fresh, f)
				}
			}
		}
		if len(fresh) == 0 {
			return nil
		}
		id = notify.FindingsNote + tx.Actor().MemberID + ":" + fresh[0].ID
		return setDigest(tx, func(d *smart.Digest) { d.LastRun, d.Told = tx.Now().Unix(), now })
	})
	if err != nil || len(fresh) == 0 {
		return err
	}
	return s.outside.Tell(ctx, id, len(fresh), fresh[0].Says)
}

// singles are the findings an entry stands for, or itself.
func singles(f Finding) []Finding {
	if len(f.Each) > 0 {
		return f.Each
	}
	return []Finding{f}
}

func (s service) AskWorkflow(ctx context.Context, workflowID, question string) (bool, error) {
	if !filled(question) {
		return false, nil
	}
	return s.run(ctx, workflowHelper+workflowID, strings.TrimSpace(question))
}

// run asks the service for a helper, and leaves the answer as a conversation. question is what a workflow
// asks this time.
func (s service) run(ctx context.Context, id, question string) (bool, error) {
	c, err := s.connection(ctx)
	if err != nil {
		return false, err
	}
	var p prepared
	var answerID string
	var before smart.Helper
	ctx, one, end := s.running.begin(ctx)
	defer end()
	_, err = s.do(ctx, "run", kernel.Automatic, func(tx *kernel.Tx) error {
		answerID = ""
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		h, err := b.helper(id)
		if err != nil {
			return err
		}
		// Another tab may have been faster, or somebody switched it off.
		if !h.on() || h.often != WithWorkflow && !b.runs(h) {
			return nil
		}
		// Nobody agreed to send anything to this service.
		if h.service == "" || h.service != string(c.To()) {
			return nil
		}
		if question != "" {
			h.task = question
		}
		p = prepared{kind: ForHelper, at: 1, helper: id, agreed: h.share, share: h.share, least: h.least}
		if err := s.finish(b, c, subject{kind: ForHelper, share: h.share, task: h.task}, &p); err != nil {
			return err
		}
		if p.problem != nil || p.service.State != Ready {
			return nil
		}
		asked := domain.ChatMessage{ID: kernel.NewID(), Role: roleUser, Text: h.task, CreatedAt: tx.Now()}
		asked.By = string(ByPerson)
		waiting := domain.ChatMessage{ID: kernel.NewID(), Role: roleAssistant, CreatedAt: tx.Now()}
		waiting.By, waiting.Needs, waiting.Says = string(ByDevice), string(h.least), []domain.AssistantFact{{Kind: string(CannotSay)}}
		p.conversation = domain.Conversation{ID: kernel.NewID(), Title: h.name, CreatedAt: tx.Now(), UpdatedAt: tx.Now(), Messages: []domain.ChatMessage{asked, waiting}}
		p.conversation.Helper = string(h.kind)
		s.running.allowed(one, p.conversation.ID, id, p.share)
		if err := s.reserve(tx, c, &p); err != nil {
			return err
		}
		answerID = waiting.ID
		return setHelper(tx, id, func(agreed *smart.Helper) {
			before = *agreed
			agreed.LastRun, agreed.LastAnswer = tx.Now().Unix(), answerID
		})
	})
	if err != nil || answerID == "" {
		return false, err
	}
	if sends, err := s.stands(ctx, c, p, answerID); err != nil || !sends {
		return false, errors.Join(err, s.takeBack(ctx, p, answerID, before))
	}
	answer, err := s.request(ctx, c, p, answerID, nil)
	if err == nil && answer.State == Failed && slices.Contains(neverSent, answer.Problem.Code) {
		return false, errors.Join(s.takeBack(ctx, p, answerID, before), s.kept(ctx))
	}
	return true, errors.Join(err, s.kept(ctx))
}
