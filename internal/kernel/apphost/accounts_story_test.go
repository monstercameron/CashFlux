// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A story is what a household does with its accounts in one evening: several people with different rights add, name,
// share, group, put away and delete accounts, and what hangs on them. Beside it goes a sketch, which knows only who may do
// what and what belongs to what. After every step the records and the page have to be as in the sketch.
type sketch struct {
	people   map[string]domain.MemberRole
	accounts map[string]drawn
	groups   map[string]string // the name of each group
	banks    map[string]string
	sweeps   map[string][2]string
	first    string            // the account that new transactions of the household start with
	firsts   map[string]string // and those of a person
}

// drawn is one account of the sketch. Holds is what moved it, by the id of the entry, and strays are entries in another
// currency, which only two devices that met can leave.
type drawn struct {
	name, currency, owner, group, bank string
	bankName                           string // of a bank that is no record any more
	away                               bool
	opening                            int64
	holds                              map[string]int64
	ticked                             map[string]bool // which of them are on a statement
	strays                             map[string]int64
	files                              []string
}

func (a drawn) balance() int64 {
	sum := a.opening
	for _, amount := range a.holds {
		sum += amount
	}
	return sum
}

// matched is what the ticked entries come to.
func (a drawn) matched() int64 {
	sum := a.opening
	for id := range a.ticked {
		sum += a.holds[id]
	}
	return sum
}

func (s sketch) clone() sketch {
	out := sketch{people: maps.Clone(s.people), accounts: maps.Clone(s.accounts), groups: maps.Clone(s.groups), banks: maps.Clone(s.banks),
		sweeps: maps.Clone(s.sweeps), first: s.first, firsts: maps.Clone(s.firsts)}
	for id, a := range out.accounts {
		a.holds, a.ticked, a.strays, a.files = maps.Clone(a.holds), maps.Clone(a.ticked), maps.Clone(a.strays), slices.Clone(a.files)
		out.accounts[id] = a
	}
	return out
}

// change edits an account of the sketch.
func (s *sketch) change(id string, how func(*drawn)) {
	a := s.accounts[id]
	how(&a)
	s.accounts[id] = a
}

// told is one step that was done, with what was there before and after it.
type told struct {
	entry         string
	receipt       kernel.Receipt
	needs         kernel.Access
	before, after sketch
	was, is       map[string]string
	who           string
}

type story struct {
	*books
	rnd    *rand.Rand
	now    sketch
	who    string
	n      int
	ever   map[string]bool // every account there ever was
	steps  []string
	past   []told // what can be taken back one after the other, the last one at the end
	all    []told
	counts map[string]int
}

func (s *story) newID(prefix string) string { s.n++; return fmt.Sprintf("%s-%03d", prefix, s.n) }

func (s *story) fail(format string, args ...any) {
	s.t.Helper()
	s.t.Fatalf("%s\n  after %s", fmt.Sprintf(format, args...), strings.Join(s.steps, "\n  "))
}

// saved are all records but the history, by table and id.
func (s *story) saved() map[string]string {
	s.t.Helper()
	out := make(map[string]string)
	for _, table := range store.RecordTables() {
		if table == kernel.History.Table() {
			continue
		}
		rows, _, err := s.app.Store().ListRecords(s.ctx, table)
		s.ok(err)
		for _, row := range rows {
			if row.ID != "cashflux:setup:currencyConfirmed" { // what somebody has seen of the setup is not in the history
				out[table+"/"+row.ID] = string(row.Data)
			}
		}
	}
	return out
}

func differs(want, got map[string]string) string {
	var out []string
	keys := maps.Clone(want)
	maps.Copy(keys, got)
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if want[key] != got[key] {
			out = append(out, fmt.Sprintf("%s\n    want %s\n    got  %s", key, want[key], got[key]))
		}
	}
	return strings.Join(out, "\n  ")
}

func (s *story) may(needs kernel.Access) bool {
	switch s.now.people[s.who] {
	case domain.RoleOwner:
		return true
	case domain.RoleAdmin:
		return needs != kernel.ManageMembers
	default:
		return needs == kernel.EditOwn
	}
}

// act is a step of the story. does changes the sketch in the way that the command has to change the household. refused
// says that nobody can do it as things are.
type act struct {
	what    string
	needs   kernel.Access
	refused bool
	run     func() (kernel.Receipt, error)
	does    func(*sketch)
}

func (s *story) do(a act) {
	s.t.Helper()
	was, before := s.saved(), s.now.clone()
	receipt, err := a.run()
	name := s.who + " " + a.what
	s.steps = append(s.steps, name)
	var invalid *kernel.InvalidError
	switch {
	case !s.may(a.needs):
		s.counts["forbidden"]++
		if !errors.Is(err, kernel.ErrForbidden) {
			s.fail("somebody without the right for it got %v", err)
		}
	case a.refused:
		s.counts["refused"]++
		if !errors.As(err, &invalid) && !errors.Is(err, kernel.ErrNotFound) {
			s.fail("it has to be refused with a reason, and gave %v", err)
		}
	case err != nil:
		s.fail("refused: %v", err)
	default:
		s.counts["done"]++
		a.does(&s.now)
		if receipt.Changed() && receipt.EntryID == "" {
			s.onlyInTheMessage(receipt, was)
		} else if receipt.Changed() {
			s.past = append(s.past, told{entry: receipt.EntryID, receipt: receipt, needs: a.needs, before: before, after: s.now.clone(), was: was, is: s.saved(), who: s.who})
			s.all = append(s.all, s.past[len(s.past)-1])
		}
		s.compare()
		return
	}
	if left := differs(was, s.saved()); left != "" {
		s.fail("what was refused changed\n  %s", left)
	}
}

// onlyInTheMessage is for a change that is not in the history, as a statement that somebody has begun to match. The message
// takes it back exactly, and nothing else does.
func (s *story) onlyInTheMessage(receipt kernel.Receipt, was map[string]string) {
	s.t.Helper()
	s.past = nil // it stays when what was done before it is taken back
	if s.rnd.IntN(2) == 0 {
		return
	}
	s.steps = append(s.steps, s.who+" takes back "+receipt.Command)
	if _, err := s.h.Kernel.Undo(s.ctx, receipt); err != nil {
		s.fail("undo: %v", err)
	}
	if left := differs(was, s.saved()); left != "" {
		s.fail("undo of %s is not exact\n  %s", receipt.Command, left)
	}
}

// compare looks at the records and at what the page makes of them.
func (s *story) compare() {
	s.t.Helper()
	rows, err := s.app.Store().ListAccounts()
	s.ok(err)
	if len(rows) != len(s.now.accounts) {
		s.fail("there are %d accounts, not %d", len(rows), len(s.now.accounts))
	}
	for _, a := range rows {
		want, there := s.now.accounts[a.ID]
		var files []string
		for _, ref := range a.DocRefs {
			files = append(files, ref.ArtifactID)
		}
		got := drawn{name: a.Name, currency: a.Currency, owner: a.OwnerID, group: want.group, bank: a.InstitutionID, bankName: want.bankName,
			away: a.Archived, opening: want.opening, holds: want.holds, ticked: want.ticked, strays: want.strays, files: files}
		if !there || fmt.Sprint(got) != fmt.Sprint(want) {
			s.fail("account %s is %v, not %v", a.ID, got, want)
		}
		if a.InstitutionID == "" && a.Institution != want.bankName {
			s.fail("account %s is at %q, not %q", a.ID, a.Institution, want.bankName)
		}
		if held := s.balance(a.ID); held.Amount != want.balance() || held.Currency != want.currency {
			s.fail("account %s holds %v, not %d %s", a.ID, held, want.balance(), want.currency)
		}
	}
	s.compareLists()
	s.nothingNamesTheGone()
	for _, a := range s.now.accounts {
		if len(a.strays) > 0 {
			return // the check of the books names them
		}
	}
	tied, err := kernel.Query(s.ctx, s.h.Kernel, func(r kernel.Reader) (integrity.Input, error) { return kernelread.Books(r, s.h.Kernel.Today()) })
	s.ok(err)
	for _, finding := range integrity.Run(tied) {
		if finding.Severity == integrity.SevWarning {
			s.fail("the books do not tie out: %v", finding)
		}
	}
}

// compareLists looks at every way to group the page, at the lists of groups and banks, and at who starts where.
func (s *story) compareLists() {
	s.t.Helper()
	inGroup, atBank, inUse := map[string]int{}, map[string]int{}, 0
	for id, a := range s.now.accounts {
		s.ever[id] = true
		if a.group != "" {
			inGroup[a.group]++
		}
		if a.bank != "" {
			atBank[a.bank]++
		}
		if !a.away {
			inUse++
		}
	}
	for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
		page, err := s.h.Accounts.Page(s.ctx, accounts.View{By: by, Archived: true})
		s.ok(err)
		listed := map[string]int{}
		for _, side := range page.Sides {
			for _, group := range side.Groups {
				for _, row := range group.Rows {
					listed[row.AccountID]++
					want := s.now.accounts[row.AccountID].group
					if page.By == accounts.ByGroup && s.now.groups[want] != "" && group.ID != want {
						s.fail("account %s stands in group %q, not %q", row.AccountID, group.ID, want)
					}
				}
			}
		}
		if len(listed) != inUse || page.Accounts != inUse || len(page.Archived) != len(s.now.accounts)-inUse {
			s.fail("by %s the page has %d of %d accounts, and %d archived", by, len(listed), inUse, len(page.Archived))
		}
		if page.CanEdit != s.may(kernel.EditRecords) {
			s.fail("the page offers changes: %v", page.CanEdit)
		}
	}
	groups, err := s.h.Accounts.Groups(s.ctx)
	s.ok(err)
	for _, row := range groups.Rows {
		if row.Name != s.now.groups[row.ID] || row.Accounts != inGroup[row.ID] {
			s.fail("group %+v, not %q with %d", row, s.now.groups[row.ID], inGroup[row.ID])
		}
	}
	banks, err := s.h.Accounts.Institutions(s.ctx)
	s.ok(err)
	for _, row := range banks.Rows {
		if row.ID != "" && (row.Name != s.now.banks[row.ID] || row.Accounts != atBank[row.ID]) {
			s.fail("bank %+v, not %q with %d", row, s.now.banks[row.ID], atBank[row.ID])
		}
	}
	rules, err := s.h.Accounts.Sweeps(s.ctx)
	s.ok(err)
	members, err := s.app.Store().ListMembers()
	s.ok(err)
	if len(groups.Rows) != len(s.now.groups) || len(rules.Rules) != len(s.now.sweeps) || len(members) != len(s.now.people) {
		s.fail("%d groups, %d rules and %d people, not %d, %d and %d", len(groups.Rows), len(rules.Rules), len(members), len(s.now.groups), len(s.now.sweeps), len(s.now.people))
	}
	for _, m := range members {
		if m.Role != s.now.people[m.ID] || m.Prefs.DefaultAccountID != s.now.firsts[m.ID] {
			s.fail("%s is %s and starts with %q, not %s and %q", m.ID, m.Role, m.Prefs.DefaultAccountID, s.now.people[m.ID], s.now.firsts[m.ID])
		}
	}
	if settings := s.settings(); settings.DefaultAccountID != s.now.first {
		s.fail("the household starts with %q, not %q", settings.DefaultAccountID, s.now.first)
	}
}

func (s *story) settings() store.Settings {
	s.t.Helper()
	ds, err := s.app.Store().Snapshot()
	s.ok(err)
	return ds.Settings
}

// nothingNamesTheGone looks for the ids of deleted accounts in all records but those that but names.
func (s *story) nothingNamesTheGone(but ...string) {
	s.t.Helper()
	saved := s.saved()
	for id := range s.ever {
		if _, there := s.now.accounts[id]; there {
			continue
		}
		for key, raw := range saved {
			if slices.ContainsFunc(but, func(table string) bool { return strings.HasPrefix(key, table+"/") }) {
				continue
			}
			apart := id + "-in-kwd" // the account for its other currency has a name of its own
			if strings.Contains(strings.ReplaceAll(key+raw, apart, ""), id) {
				s.fail("account %s is gone, and %s still names it: %s", id, key, raw)
			}
		}
	}
}

// notAsIn is what differs from want. Activity leaves the match that somebody has not finished as it is, and the match reads
// past entries that are gone. Only the message brings it back too.
func (s *story) notAsIn(want map[string]string, listed bool) string {
	s.t.Helper()
	got := s.saved()
	if listed {
		want = maps.Clone(want)
		for _, records := range []map[string]string{want, got} {
			maps.DeleteFunc(records, func(key, _ string) bool { return strings.HasPrefix(key, "appkv/cashflux:reconcile:draft:") })
		}
	}
	return differs(want, got)
}

// back takes the last step back or puts it back again, in the message or in Activity, and brings the story there.
func (s *story) back() {
	s.t.Helper()
	at := len(s.past) - 1
	step := s.past[at]
	listed := false // whether Activity had a part in it
	undo := func(receipt kernel.Receipt, entry string) (kernel.Receipt, error) {
		if s.rnd.IntN(2) == 0 && step.who == s.who { // who has not made the change goes to Activity
			return s.h.Kernel.Undo(s.ctx, receipt)
		}
		listed = true
		plan, err := s.h.Activity.Plan(s.ctx, entry)
		s.ok(err)
		return s.h.Activity.Undo(s.ctx, entry, plan.Stamp)
	}
	s.steps = append(s.steps, s.who+" takes back "+step.receipt.Command)
	receipt, err := undo(step.receipt, step.entry)
	may := s.may(step.needs)
	if step.needs == kernel.EditOwn && step.who != s.who { // what somebody else chose for themselves
		may = s.may(kernel.EditRecords)
	}
	if !may {
		s.counts["undo forbidden"]++
		if !errors.Is(err, kernel.ErrForbidden) {
			s.fail("an undo without the right for it: %v", err)
		}
		if left := differs(step.is, s.saved()); left != "" {
			s.fail("a refused undo changed\n  %s", left)
		}
		return
	}
	if err != nil {
		s.fail("undo: %v", err)
	}
	s.counts["undone"]++
	s.now = step.before.clone()
	if left := s.notAsIn(step.was, listed); left != "" {
		s.fail("undo of %s is not exact\n  %s", step.receipt.Command, left)
	}
	s.compare()
	if s.past = s.past[:at]; differs(step.was, s.saved()) != "" {
		s.past = nil // the match that is not finished is another one than it was
		return
	}
	if s.rnd.IntN(3) == 0 || !s.may(step.needs) {
		return
	}
	s.steps = append(s.steps, s.who+" puts it back")
	if receipt, err = undo(receipt, step.entry); err != nil {
		s.fail("redo: %v", err)
	}
	s.counts["put back"]++
	s.now = step.after.clone()
	if left := s.notAsIn(step.is, listed); left != "" {
		s.fail("putting back %s is not exact\n  %s", step.receipt.Command, left)
	}
	s.compare()
	step.receipt = receipt
	s.past = append(s.past, step)
}

// amid takes back a step in the middle, in Activity. That may be refused, and then nothing changes. When it is done,
// the books still tie out and nothing names what is gone, and putting it back leaves everything as it was.
func (s *story) amid() {
	s.t.Helper()
	step := s.all[s.rnd.IntN(len(s.all))]
	was, people := s.saved(), s.now.people[s.who]
	plan, err := s.h.Activity.Plan(s.ctx, step.entry)
	s.ok(err)
	s.steps = append(s.steps, s.who+" takes back in the middle "+step.receipt.Command)
	if _, err = s.h.Activity.Undo(s.ctx, step.entry, plan.Stamp); err != nil {
		s.counts["not in the middle"]++
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) && !(errors.Is(err, kernel.ErrForbidden) && people != domain.RoleOwner) {
			s.fail("in the middle: %v", err)
		}
		if left := differs(was, s.saved()); left != "" {
			s.fail("a refused undo changed\n  %s", left)
		}
		return
	}
	s.counts["in the middle"]++
	s.past = nil // it has the last word now on what it changed
	s.accountsThereAre()
	if again, err := s.h.Activity.Plan(s.ctx, step.entry); err != nil {
		s.fail("%v", err)
	} else if _, err = s.h.Activity.Undo(s.ctx, step.entry, again.Stamp); errors.Is(err, kernel.ErrForbidden) {
		s.steps = append(s.steps, "m1 puts it back") // the right for it went with the undo
		s.ok(s.dev.Choose("m1"))
		s.who = "m1"
		if _, err = s.h.Activity.Undo(s.ctx, step.entry, again.Stamp); err != nil {
			s.fail("putting it back: %v", err)
		}
	} else if err != nil {
		s.fail("putting it back: %v", err)
	}
	if left := differs(was, s.saved()); left != "" {
		s.fail("undone in the middle and put back is not what it was\n  %s", left)
	}
}

// accountsThereAre checks what holds in every household, whatever was taken back.
func (s *story) accountsThereAre() {
	s.t.Helper()
	rows, err := s.app.Store().ListAccounts()
	s.ok(err)
	there, now := map[string]drawn{}, s.now
	for _, a := range rows {
		there[a.ID] = drawn{}
		if _, err := s.h.Accounts.Details(s.ctx, a.ID, 0); err != nil {
			s.fail("account %s does not open: %v", a.ID, err)
		}
	}
	s.now.accounts = there
	// Taking back that an account was added leaves choices that count for nothing without it: a rule that asks for it, which
	// Rules marks, who starts with it, and values that the kernel reads around. See loosePointers and named.go in the kernel.
	s.nothingNamesTheGone(kernel.Rules.Table(), kernel.Values.Table(), kernel.Members.Table(), "settings")
	s.now = now
	groups, err := s.app.Store().ListAccountGroups()
	s.ok(err)
	in := map[string]string{}
	for _, g := range groups {
		for _, id := range g.AccountIDs {
			if in[id] != "" {
				s.fail("account %s is in %s and in %s", id, in[id], g.ID)
			}
			in[id] = g.ID
		}
	}
	for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
		_, err := s.h.Accounts.Page(s.ctx, accounts.View{By: by, Archived: true})
		s.ok(err)
	}
}

// again closes the app and opens it with what was saved. Messages are gone then, and Activity is not.
func (s *story) again() {
	s.t.Helper()
	was := s.saved()
	raw, err := json.Marshal(json.RawMessage(s.file()))
	s.ok(err)
	s.open(raw)
	s.steps = append(s.steps, "a reload")
	if left := differs(was, s.saved()); left != "" {
		s.fail("a reload changed\n  %s", left)
	}
	s.compare()
}

// storySeeds says which stories are told: a few in every run, and others with STORY=from:count.
func storySeeds() (from, count uint64) {
	from, count = 1, 8
	if ask := os.Getenv("STORY"); ask != "" {
		_, _ = fmt.Sscanf(ask, "%d:%d", &from, &count)
	}
	return from, count
}

func TestSeveralPeopleKeepTheirAccounts(t *testing.T) {
	counts := map[string]int{}
	from, count := storySeeds()
	for seed := from; seed < from+count; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			s := &story{books: newBooks(t), rnd: rand.New(rand.NewPCG(seed, 0x570A)), who: "m1", ever: map[string]bool{}, counts: counts}
			s.now = sketch{people: map[string]domain.MemberRole{"m1": domain.RoleOwner}, accounts: map[string]drawn{}, groups: map[string]string{},
				banks: map[string]string{}, sweeps: map[string][2]string{}, firsts: map[string]string{}}
			s.rate("EUR", "1.0837")
			s.rate("JPY", "0.0067")
			s.rate("KWD", "3.2541")
			for id, role := range map[string]domain.MemberRole{"ben": domain.RoleAdmin, "cleo": domain.RoleViewer} {
				_, err := s.h.Household.AddPerson(s.ctx, household.PersonDraft{ID: id, Name: id, Role: role})
				s.ok(err)
				s.now.people[id] = role
			}
			for range 5 {
				s.do(s.addAccount())
			}
			for range 60 {
				s.books.now = s.books.now.Add(1e9)
				s.who = pickOf(s, slices.Sorted(maps.Keys(s.now.people)))
				if s.rnd.IntN(3) > 0 {
					s.who = "m1"
				}
				s.ok(s.dev.Choose(s.who))
				switch at := s.rnd.IntN(20); {
				case at < 2 && len(s.past) > 0:
					s.back()
				case at == 2 && len(s.all) > 0:
					s.amid()
				case at == 3:
					s.again()
				default:
					s.do(s.anything())
				}
			}
		})
	}
	t.Logf("counts: %v", counts)
}
