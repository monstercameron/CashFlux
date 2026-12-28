// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fake is the example with some of its answers replaced.
type fake struct {
	documents.API
	page    func(documents.Page) documents.Page
	review  func(documents.Review) documents.Review
	offer   func(documents.Offer) documents.Offer
	read    func(context.Context) error
	add     func() error
	send    func() error
	sent    atomic.Int32
	answers atomic.Int32
	filed   atomic.Int32
}

func (f *fake) Page(ctx context.Context, view documents.View) (documents.Page, error) {
	p, err := f.API.Page(ctx, view)
	if f.page != nil {
		p = f.page(p)
	}
	return p, err
}

func (f *fake) Review(ctx context.Context, id string) (documents.Review, error) {
	r, err := f.API.Review(ctx, id)
	if f.review != nil {
		r = f.review(r)
	}
	return r, err
}

func (f *fake) Offer(ctx context.Context, id string, ask documents.Ask) (documents.Offer, error) {
	o, err := f.API.Offer(ctx, id, ask)
	if f.offer != nil {
		o = f.offer(o)
	}
	return o, err
}

func (f *fake) Read(ctx context.Context, id string, file documents.File) (documents.Outcome, error) {
	if f.read != nil {
		if err := f.read(ctx); err != nil {
			return documents.Outcome{}, err
		}
	}
	return f.API.Read(ctx, id, file)
}

func (f *fake) ReadWithService(ctx context.Context, id string, agreed documents.Agreed) (documents.Outcome, error) {
	f.sent.Add(1)
	if f.send != nil {
		if err := f.send(); err != nil {
			return documents.Outcome{}, err
		}
	}
	return f.API.ReadWithService(ctx, id, agreed)
}

func (f *fake) Categorize(ctx context.Context, id, categoryID string, lines ...string) (kernel.Receipt, error) {
	f.filed.Add(1)
	return f.API.Categorize(ctx, id, categoryID, lines...)
}

func (f *fake) Decide(ctx context.Context, id string, decision documents.Decision, lines ...string) (kernel.Receipt, error) {
	f.answers.Add(1)
	return f.API.Decide(ctx, id, decision, lines...)
}

func (f *fake) Add(ctx context.Context, id string, seen kernel.Stamp) (kernel.Receipt, error) {
	if f.add != nil {
		if err := f.add(); err != nil {
			return kernel.Receipt{}, err
		}
	}
	return f.API.Add(ctx, id, seen)
}

func open(t *testing.T, api *fake, address string) *webuitest.Screen {
	t.Helper()
	if api.API == nil {
		api.API = page.Example()
	}
	return webuitest.New(t).Open(t, "/documents", address, page.Page(api), page.Copy)
}

func shows(s *webuitest.Screen, texts ...string) {
	for _, text := range texts {
		s.WaitFor(text, func() bool { return strings.Contains(s.Text(), text) })
	}
}

func hides(s *webuitest.Screen, text string) {
	s.WaitFor("no "+text, func() bool { return !strings.Contains(s.Text(), text) })
}

func TestTheListSaysWhatIsNotFinishedAndWhatBecameOfTheRest(t *testing.T) {
	s := open(t, &fake{}, "/documents")
	shows(s, "4 imports are not finished.", "The lines of May.pdf are $12.40 short of the statement.", "Not read yet", "5 lines need an answer.", "Off by $12.40", "1 was here", "Taken back", "Waits for its payment", "Pasted text")
}

func TestAnAccountThatIsBehindIsNamed(t *testing.T) {
	s := open(t, &fake{page: func(p documents.Page) documents.Page {
		p.Open = nil
		p.Answer = documents.Answer{Case: documents.Behind, Account: "Sapphire Card", Through: p.Today.AddDate(0, 0, -46), Others: p.Today.AddDate(0, 0, -6)}
		return p
	}}, "/documents")
	shows(s, "Sapphire Card is filled in through", "Your other accounts reach at least")
}

func TestOlderImportsSayWhenTheLastOneCame(t *testing.T) {
	s := open(t, &fake{page: func(p documents.Page) documents.Page {
		p.Open, p.DoneCount, p.Answer = nil, len(p.Done), documents.Answer{Case: documents.Unknown, Count: len(p.Done), Last: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
		return p
	}}, "/documents")
	shows(s, "files are imported. The last one came in Dec 1.", "Receipt", "Statement", "Imported May 6")
}

func TestARowSaysWhatItBroughtAndTheListWhatItCanShow(t *testing.T) {
	s := open(t, &fake{}, "/documents")
	shows(s, "Corner Market", "−$42.10", "How far your files go", "Through Dec 14", "Through Nov 4")
	r := open(t, &fake{}, "/documents?kind=receipt")
	shows(r, "Finished 1")
	hides(r, "Off by $12.40")
}

func TestAnEmptyPageLeadsToTheFirstFile(t *testing.T) {
	s := open(t, &fake{page: func(p documents.Page) documents.Page {
		p.Open, p.Done, p.Concerns, p.Answer = nil, nil, nil, documents.Answer{Case: documents.Empty}
		return p
	}}, "/documents")
	shows(s, "Fill an account from your bank")
	s.Press("button", "Import a file")
	shows(s, "Choose or drop a file")
}

func TestPastedTextLeadsToItsReviewAndNothingIsAddedYet(t *testing.T) {
	s := open(t, &fake{}, "/documents?open=new&account=checking")
	s.Fill("Lines from your bank, a receipt or an order", "12/03 Coffee 5.50")
	s.Press("button", "Read this text")
	shows(s, "Pasted text has 5 new transactions for Everyday Checking.", "5 lines need an answer.", "What becomes of the 11 lines in the file")
}

func TestAFileThatCannotBeReadKeepsWhatWasTyped(t *testing.T) {
	broken := atomic.Bool{}
	broken.Store(true)
	s := open(t, &fake{read: func(context.Context) error {
		if broken.Load() {
			return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "file", Code: documents.ProblemLines, Args: []any{"", 20000}}}}
		}
		return nil
	}}, "/documents?open=new&account=checking")
	s.Fill("Lines from your bank, a receipt or an order", "a lot")
	s.Press("button", "Read this text")
	shows(s, "Pasted text has more than 20000 lines.")
	if got, _ := s.Field("Lines from your bank, a receipt or an order").Attr("value"); got != "" && got != "a lot" {
		t.Errorf("the text became %q", got)
	}
	broken.Store(false)
	s.Press("button", "Try again")
	shows(s, "Need an answer")
}

func TestAnAnswerLeadsToTheNextQuestion(t *testing.T) {
	api := &fake{}
	s := open(t, api, "/documents?review=june")
	shows(s, "June.csv has 5 new transactions for Everyday Checking.")
	s.Press("button", "Next question")
	shows(s, "Question 1 of 5", "The amount cannot be read. Correct it, or leave the line out.", "1.200,00")
	s.Press("button", "Leave it out")
	shows(s, "Question 1 of 4", "Blue Bottle, −$5.50, Dec 3, is already here. Is it the same payment?")
	s.Press("button", "Same payment")
	shows(s, "Question 1 of 3", "City Power")
	s.WaitFor("the answered question to leave", func() bool { return strings.Count(s.Text(), "Skip") == 1 })
	s.Press("button", "Skip")
	shows(s, "Question 2 of 3", "You had this transaction and deleted it Dec 11. Add it again?")
	if api.answers.Load() != 2 {
		t.Errorf("%d answers were saved, not 2", api.answers.Load())
	}
}

func TestALineIsCorrected(t *testing.T) {
	s := open(t, &fake{}, "/documents?review=june&line=june-1")
	s.Press("button", "Correct it")
	shows(s, "With a minus when the money left the account.")
	s.Fill("Amount", "-1200")
	s.Press("button", "Save line")
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	shows(s, "June.csv has 6 new transactions", "4 lines need an answer.")
}

func TestNothingIsAddedWhileALineHasNoAnswer(t *testing.T) {
	answered := func(r documents.Review) documents.Review {
		r.Lines.Need, r.Counts.Need, r.SameIDs = nil, 0, nil
		return r
	}
	added := atomic.Int32{}
	s := open(t, &fake{review: answered, add: func() error { added.Add(1); return kernel.ErrConflict }}, "/documents?review=june")
	s.Press("button", "Add 5 transactions")
	shows(s, "Your transactions changed meanwhile. Look at the lines again before you add them.")
	if added.Load() != 1 {
		t.Errorf("Add ran %d times", added.Load())
	}
	unanswered := open(t, &fake{add: func() error { t.Error("Add ran while lines had no answer"); return nil }}, "/documents?review=june")
	unanswered.Press("button", "Next question")
	shows(unanswered, "Question 1 of 5")
}

func TestAFinishedImportSaysWhatItDidAndIsTakenBack(t *testing.T) {
	s := open(t, &fake{}, "/documents?open=may")
	shows(s, "5 transactions were added May 6.", "3 were changed or deleted since.", "Its lines are $12.40 short of the statement.", "The balance in the file stops adding up at line 4.")
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if strings.HasPrefix(button.Text(), "More") {
			s.User.Click(button)
		}
	}
	s.Press("menuitem", "Take back")
	shows(s, "3 transactions from May.pdf were changed since.", "1 is ticked on a statement.")
	s.Press("button", "Keep the 3 that changed")
	hides(s, "3 transactions from May.pdf were changed since.")
}

// Transactions leads to this drawer for every import.
func TestTakingBackSaysWhatThereIsToTakeBack(t *testing.T) {
	s := open(t, &fake{}, "/documents?takeback=waits")
	shows(s, "Take back this import", "added")
	hides(s, "were changed since.")
	s.Press("button", "Take it back")
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
}

func TestAnImportThatCannotBeTakenBackSaysWhy(t *testing.T) {
	// Its lines were not kept yet.
	old := &changedImport{page.Example(), func(d *documents.Details) {
		d.CanEdit, d.CanTakeBack, d.NoLines, d.Changed, d.Ticked = true, false, true, 0, 0
	}}
	s := webuitest.New(t).Open(t, "/documents", "/documents?takeback=may", page.Page(old), page.Copy)
	shows(s, "5 transactions were added May 6.", "This import is from an earlier version and cannot be taken back.")
	hides(s, "were changed since.")
}

func TestNobodyWhoMayOnlyLookIsAskedToMatch(t *testing.T) {
	for _, canEdit := range []bool{true, false} {
		api := &changedImport{page.Example(), func(d *documents.Details) { d.CanEdit = canEdit }}
		s := webuitest.New(t).Open(t, "/documents", "/documents?open=may", page.Page(api), page.Copy)
		shows(s, "5 transactions were added May 6.")
		if got := strings.Contains(s.Text(), "Match with a statement"); got != canEdit {
			t.Errorf("may change %v, offered %v", canEdit, got)
		}
	}
}

// changedImport is an area whose imports differ from the example.
type changedImport struct {
	documents.API
	change func(*documents.Details)
}

func (c *changedImport) Details(ctx context.Context, id string) (documents.Details, error) {
	d, err := c.API.Details(ctx, id)
	c.change(&d)
	return d, err
}

func TestNothingIsSentBeforeAPersonSaysSo(t *testing.T) {
	api := &fake{}
	s := open(t, api, "/documents?send=photo")
	shows(s, "receipt.jpg can only be read by an AI service.", "OpenAI, with your key", "About $0.01")
	if api.sent.Load() != 0 {
		t.Fatal("the picture was sent before anybody agreed")
	}
	s.Press("button", "Read with Smart+")
	shows(s, "Corner Market, $42.10", "On the receipt", "Which payment is it?")
	if api.sent.Load() != 1 {
		t.Errorf("the picture was sent %d times", api.sent.Load())
	}
}

func TestARefusalOfTheServiceSaysWhy(t *testing.T) {
	for _, c := range []struct {
		code, says string
		settings   bool
	}{
		{documents.ProblemCredit, "Your account with the AI service has no credit left.", false},
		{documents.ProblemBusy, "The AI service is busy.", false},
		{documents.ProblemService, "The AI service did not answer as it should.", false},
		{documents.ProblemSettings, "The AI service cannot be used the way it is set up.", true},
		{documents.ProblemKey, "The AI service refused your key.", true},
		{documents.ProblemLimit, "This month's limit for the AI service is reached.", true},
		{documents.ProblemCost, "This can cost more than is left of this month's limit. Nothing was sent.", true},
		{documents.ProblemPrice, "There is a monthly limit, and what this model costs is not known. Nothing was sent.", true},
	} {
		t.Run(c.code, func(t *testing.T) {
			s := open(t, &fake{send: func() error {
				return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "file", Code: c.code, Args: []any{"receipt.jpg"}}}}
			}}, "/documents?send=photo")
			shows(s, "Read with Smart+")
			s.Press("button", "Read with Smart+")
			shows(s, c.says, "Read with Smart+")
			if got := strings.Contains(s.Text(), "Look at the settings"); got != c.settings {
				t.Errorf("a way to the settings: %v, not %v", got, c.settings)
			}
		})
	}
}

func TestWithoutAKeyNothingCanBeSent(t *testing.T) {
	s := open(t, &fake{offer: func(o documents.Offer) documents.Offer { o.Blocked = documents.BlockedKey; return o }}, "/documents?send=photo")
	shows(s, "This needs a key for an AI service. The file waits here.", "Add a key")
	hides(s, "Read with Smart+")
}

// Without a service there is nobody it goes to, and the drawer does not begin to name one.
func TestWithoutAServiceNobodyIsNamed(t *testing.T) {
	none := func(o documents.Offer) documents.Offer {
		o.Service, o.Through, o.Blocked = "", documents.OwnKey, documents.BlockedOff
		return o
	}
	s := open(t, &fake{offer: none}, "/documents?send=photo")
	shows(s, "AI is switched off in Settings.")
	hides(s, "with your key")
	shows(open(t, &fake{}, "/documents?send=photo"), "Goes to")
}

// Each reason says what is in the way. Only a lost connection has no way to the settings.
func TestWhatIsInTheWay(t *testing.T) {
	for blocked, says := range map[documents.Blocked]string{
		documents.BlockedOff:     "AI is switched off in Settings. The file waits here.",
		documents.BlockedRefused: "The AI service did not accept your key. The file waits here.",
		documents.BlockedLimit:   "This month's limit for the AI service is reached. The file waits here.",
		documents.BlockedCost:    "This can cost more than is left of this month's limit. The file waits here.",
		documents.BlockedPrice:   "There is a monthly limit, and what this model costs is not known. The file waits here.",
		documents.BlockedOffline: "There is no connection. The file waits here.",
	} {
		s := open(t, &fake{offer: func(o documents.Offer) documents.Offer { o.Blocked = blocked; return o }}, "/documents?send=photo")
		shows(s, says)
		hides(s, "Read with Smart+")
		hides(s, "Add a key")
		if got := strings.Contains(s.Text(), "Look at the settings"); got != (blocked != documents.BlockedOffline) {
			t.Errorf("%s: a way to the settings: %v", blocked, got)
		}
		if blocked != documents.BlockedOffline && len(s.QueryAll("#setup svg")) == 0 {
			t.Errorf("%s: Look at the settings button is missing its leading sign", blocked)
		}
	}
}

func TestAMemberWhoMayOnlyLookGetsNoButtons(t *testing.T) {
	api := &fake{
		page:   func(p documents.Page) documents.Page { p.CanEdit = false; return p },
		review: func(r documents.Review) documents.Review { r.CanEdit = false; return r },
	}
	s := open(t, api, "/documents")
	shows(s, "Not finished")
	hides(s, "Import a file")
	r := open(t, api, "/documents?review=june&line=june-3")
	shows(r, "Is it the same payment?")
	hides(r, "Same payment")
	hides(r, "Next question")
}

func TestAnImportThatIsGone(t *testing.T) {
	shows(open(t, &fake{}, "/documents?review=nothing"), "All imports")
	shows(open(t, &fake{}, "/documents?open=nothing"), "Close")
}

// An AI-proposed category is shown as a suggestion and can be accepted by a person who may edit.
func TestProposedCategoryShowsSuggestionAndAccept(t *testing.T) {
	var proposed atomic.Value // the page reads again beside the test
	wantName := func() string { name, _ := proposed.Load().(string); return name }
	api := &fake{
		review: func(r documents.Review) documents.Review {
			if len(r.Lines.New) > 0 && len(r.Categories) > 0 {
				lines := append([]documents.Line(nil), r.Lines.New...)
				cat := r.Categories[0]
				proposed.Store(cat.Name)
				if lines[0].CategoryID != cat.ID {
					lines[0].CategoryID, lines[0].Category = "", ""
					lines[0].ProposedCategoryID, lines[0].ProposedCategory = cat.ID, cat.Name
				}
				r.Lines.New = lines
			}
			return r
		},
	}
	s := open(t, api, "/documents?review=june")
	shows(s, "Suggested: "+wantName(), "Accept")
	s.Press("button", "Accept: ACME INTERNATIONAL HOLDINGS PAYROLL")
	hides(s, "Suggested: "+wantName())
	hides(s, "Accept")
	shows(s, wantName())
	s.WaitFor("the category to be saved", func() bool { return api.filed.Load() == 1 })

	viewer := open(t, &fake{
		review: func(r documents.Review) documents.Review {
			r.CanEdit = false
			if len(r.Lines.New) > 0 && len(r.Categories) > 0 {
				lines := append([]documents.Line(nil), r.Lines.New...)
				cat := r.Categories[0]
				lines[0].CategoryID, lines[0].Category = "", ""
				lines[0].ProposedCategoryID, lines[0].ProposedCategory = cat.ID, cat.Name
				r.Lines.New = lines
			}
			return r
		},
	}, "/documents?review=june")
	shows(viewer, "Suggested: "+wantName())
	hides(viewer, "Accept")
}

func TestSmartImportDrawerShowsCopyBlockedStateAndPlainLink(t *testing.T) {
	// Documents head shows Import statement beside Import a file.
	list := open(t, &fake{}, "/documents")
	shows(list, "Import statement", "Import a file")
	list.Press("button", "Import statement")
	shows(list, "Import a statement with Smart+",
		"Smart+ reads the file, finds every transaction and sorts it into your categories. You check each line before it is added, and you can take the whole import back.",
		"Import without Smart+",
		"CSV, OFX, QFX, Excel, PDF, photo")

	// Quiet link switches back to normal drawer.
	list.Press("button", "Import without Smart+")
	shows(list, "Import a file")
	hides(list, "Import without Smart+")

	// Closing the drawer clears smart=yes together with open=new.
	var rcRef *router.Context
	closing := webuitest.New(t).Open(t, "/documents", "/documents?open=new&smart=yes&account=checking", func(ctx context.Context, rc *router.Context) h.Node {
		rcRef = rc
		return page.Page(&fake{API: page.Example()})(ctx, rc)
	}, page.Copy)
	shows(closing, "Import a statement with Smart+")
	closing.Press("button", "Close")
	closing.WaitFor("drawer to close", func() bool {
		loc := rcRef.Location(rx.Untracked())
		return loc.RawQuery == ""
	})

	// Viewer does not see Import statement.
	viewer := open(t, &fake{page: func(p documents.Page) documents.Page { p.CanEdit = false; return p }}, "/documents")
	shows(viewer, "Not finished")
	hides(viewer, "Import statement")

	// Blocked states are shown before a file is chosen.
	for _, c := range []struct {
		blocked documents.Blocked
		says    string
		link    string
	}{
		{documents.BlockedKey, "This needs a key for an AI service. The file waits here.", "Add a key"},
		{documents.BlockedOff, "AI is switched off in Settings. The file waits here.", "Look at the settings"},
		{documents.BlockedOffline, "There is no connection. The file waits here.", ""},
	} {
		t.Run(string(c.blocked), func(t *testing.T) {
			s := open(t, &fake{page: func(p documents.Page) documents.Page { p.ServiceBlocked = c.blocked; return p }}, "/documents?open=new&smart=yes")
			shows(s, "Import a statement with Smart+", c.says)
			if c.link != "" {
				shows(s, c.link)
			} else {
				hides(s, "Add a key")
				hides(s, "Look at the settings")
			}
		})
	}
}

func TestReadingShowsProgressAndCanBeCancelled(t *testing.T) {
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	var calls atomic.Int32
	var rcRef *router.Context
	s := webuitest.New(t).Open(t, "/documents", "/documents?open=new&account=checking", func(ctx context.Context, rc *router.Context) h.Node {
		rcRef = rc
		return page.Page(&fake{
			API: page.Example(),
			read: func(ctx context.Context) error {
				calls.Add(1)
				select {
				case started <- struct{}{}:
				default:
				}
				<-ctx.Done()
				select {
				case canceled <- struct{}{}:
				default:
				}
				return ctx.Err()
			},
		})(ctx, rc)
	}, page.Copy)
	s.Fill("Lines from your bank, a receipt or an order", "12/03 Coffee 5.50")
	s.Press("button", "Read this text")
	<-started
	shows(s, "Reading Pasted text", "Cancel")
	s.Press("button", "Cancel")
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected read context to be cancelled")
	}
	hides(s, "Reading Pasted text")
	if got := rcRef.Location(rx.Untracked()).RawQuery; !strings.Contains(got, "open=new") {
		t.Fatalf("cancelled read navigated away: %q", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("read calls = %d, want 1", calls.Load())
	}
}

func TestViewerBlockedFromDirectDrawerURLs(t *testing.T) {
	viewer := &fake{
		API: page.Example(),
		page: func(p documents.Page) documents.Page {
			p.CanEdit = false
			return p
		},
		review: func(r documents.Review) documents.Review {
			r.CanEdit = false
			return r
		},
	}
	for _, addr := range []string{
		"/documents?send=photo",
		"/documents?review=june&send=file",
		"/documents?review=june&line=new",
		"/documents?review=june&line=balances",
	} {
		t.Run(addr, func(t *testing.T) {
			s := webuitest.New(t).Open(t, "/documents", addr, page.Page(viewer), page.Copy)
			s.WaitFor("view-only message", func() bool {
				return strings.Contains(s.Text(), "You can look at this page, but not change it.")
			})
			for _, label := range []string{"Save line", "Save balances", "Send"} {
				for _, btn := range s.QueryAll("button") {
					if strings.TrimSpace(btn.Text()) == label {
						t.Errorf("viewer on %s sees button %q", addr, label)
					}
				}
			}
		})
	}
}
