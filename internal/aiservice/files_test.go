// SPDX-License-Identifier: MIT

package aiservice

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// files gives the world a service that reads files. asked is what it got.
func (w *world) files(t *testing.T, answer string, used ai.Usage) (asked *[]Asked) {
	t.Helper()
	asked = &[]Asked{}
	w.Service.send.file = func(a Asked, done func(string, ai.Usage), failed func(ai.Failure)) func() {
		now := w.route()
		if now.Off || a.Agreed == "" || a.Agreed != aiprovider.ServiceAt(now.Address, now.Relay != "") || !now.KeyFits(a.Key, now.Address) {
			failed(ai.Failure{Cause: ai.CauseNotSent, Message: "not agreed"})
			return func() {}
		}
		*asked = append(*asked, a)
		switch {
		case w.hang:
		case w.fails != nil:
			failed(*w.fails)
		default:
			done(answer, used)
		}
		return func() { w.sent = append(w.sent, "stopped") }
	}
	return asked
}

func smallPicture(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	ok(t, png.Encode(&out, image.NewGray(image.Rect(0, 0, 320, 320))))
	return out.Bytes()
}

func readRequest(t *testing.T, mime string, data []byte) aidesk.Job {
	t.Helper()
	return aidesk.Job{Kind: aidesk.KindFile, Name: "a.file", MIME: mime, Data: data, Instruction: "Read it.", Schema: []byte(`{"type":"object"}`)}
}

// on switches AI on with the model that costs 2 dollars for a million tokens in and 10 out.
func (w *world) on(t *testing.T) {
	t.Helper()
	ok(t, w.SetKey(t.Context(), settings.KeyDraft{Key: rightKey, Address: ownPlace}))
	ok(t, w.SetAIMode(t.Context(), settings.AIKey))
	ok(t, w.SetModel(t.Context(), "gpt-6.2-sol"))
}

func (w *world) terms(t *testing.T, r aidesk.Job) aidesk.Terms {
	t.Helper()
	got, err := w.Terms(t.Context(), r)
	ok(t, err)
	return got
}

// Without a service, with AI off, with a refused key and without a connection it says what is in the way.
func TestWhatIsInTheWayOfAFile(t *testing.T) {
	r := readRequest(t, "image/png", smallPicture(t))
	if got, err := (&Service{}).Terms(t.Context(), r); err != nil || got.Blocked != aidesk.BlockedKey {
		t.Errorf("without settings: %+v, %v", got, err)
	}
	w := newWorld(t)
	asked := w.files(t, "{}", ai.Usage{})
	if got := w.terms(t, r); got.Blocked != aidesk.BlockedOff || got.To != "" {
		t.Errorf("off: %+v", got)
	}
	w.on(t)
	if got := w.terms(t, r); got.Blocked != "" || got.To != aiprovider.ServiceAt(ownPlace, false) || got.Through != aidesk.OwnKey || !strings.HasSuffix(got.Service, " gpt-6.2-sol") {
		t.Errorf("on: %+v", got)
	}
	w.offline = true
	if got := w.terms(t, r); got.Blocked != aidesk.BlockedOffline {
		t.Errorf("offline: %+v", got)
	}
	w.offline, w.fails = false, &ai.Failure{Cause: ai.CauseKey, Message: "no"}
	r.To = aiprovider.ServiceAt(ownPlace, false)
	if got, err := w.Send(t.Context(), r); !errors.Is(err, aidesk.ErrKey) || got.Reached {
		t.Errorf("a key that is not accepted: %+v, %v", got, err)
	}
	if got := w.terms(t, r); got.Blocked != aidesk.BlockedRefused || len(*asked) != 1 {
		t.Errorf("after that: %+v", got)
	}
	if got, err := w.Connection(t.Context()); err != nil || got.State != aidesk.KeyRefused {
		t.Errorf("the assistant: %+v, %v", got, err)
	}
}

// The numbers are worked out by hand from the prices of the model: 2,000 and 10,000 billionths for a token.
func TestWhatAFileCosts(t *testing.T) {
	r := readRequest(t, "image/png", smallPicture(t)) // 100 squares, and 25 bytes of text
	got, err := CostOf(r, "gpt-6.2-sol")
	ok(t, err)
	if in, out := int64(25+1000+172), int64(16_000); !got.Priced || got.AtMost != in*2000+out*10_000 {
		t.Errorf("a picture: %+v", got)
	}
	if got.About == nil || got.About.Currency != "USD" || got.About.Amount != 5 { // 129 tokens and 4,000
		t.Errorf("a picture: about %+v", got.About)
	}
	r.MIME, r.Data = "application/pdf", []byte("%PDF-1.4\n<</Type /Page>>")
	if got, err = CostOf(r, "gpt-6.2-sol"); err != nil || got.About != nil || got.AtMost != (25+1000+26_000)*2000+64_000*10_000 {
		t.Errorf("a file: %+v, %v", got, err)
	}
	if got, err = CostOf(r, "a-model-at-home"); err != nil || got.Priced || got.About != nil || got.AtMost != 0 {
		t.Errorf("without a price: %+v, %v", got, err)
	}
	// Texts have no file, whatever the import came from.
	texts := aidesk.Job{Kind: aidesk.KindCategories, Name: "a.pdf", MIME: "application/pdf", Texts: "zorp"}
	if got, err = CostOf(texts, "gpt-6.2-sol"); err != nil || got.About == nil || got.AtMost != 1004*2000+16_000*10_000 {
		t.Errorf("texts: %+v, %v", got, err)
	}
}

// Text and CSV files are sized from their text bytes rather than treated as 100-page PDFs, so priced
// models return a real cent-rounded estimate while unpriced endpoints stay unknown.
func TestWhatTextAndCSVCost(t *testing.T) {
	for _, tc := range []struct {
		name, mime string
		data       []byte
	}{
		{"pasted text", "text/plain", bytes.Repeat([]byte("a"), 174)},
		{"csv", "text/csv", bytes.Repeat([]byte("b"), 124)},
		{"csv with charset", "text/csv; charset=utf-8", bytes.Repeat([]byte("b"), 124)},
	} {
		job := readRequest(t, tc.mime, tc.data)
		got, err := CostOf(job, "gpt-6.2-sol")
		ok(t, err)
		total := int64(len(job.Instruction) + len(job.Texts) + len(job.Schema) + len(tc.data))
		wantAtMost := (total+1000)*2000 + 16_000*10_000
		if !got.Priced || got.About == nil || got.About.Currency != "USD" || got.About.Amount <= 0 || got.AtMost != wantAtMost {
			t.Errorf("%s (priced): got %+v, want priced USD estimate > 0 and AtMost=%d", tc.name, got, wantAtMost)
		}
		unknown, err := CostOf(job, "a-model-at-home")
		ok(t, err)
		if unknown.Priced || unknown.About != nil || unknown.AtMost != 0 {
			t.Errorf("%s (unpriced): got %+v, want unpriced nil estimate", tc.name, unknown)
		}
	}
}

func TestWhatIsSentForAFile(t *testing.T) {
	w := newWorld(t)
	w.on(t)
	asked := w.files(t, `{"kind":"receipt"}`, ai.Usage{PromptTokens: 1500, CompletionTokens: 200, TotalTokens: 1700})
	place := aiprovider.ServiceAt(ownPlace, false)
	for name, r := range map[string]aidesk.Job{
		"a picture": readRequest(t, "image/png", []byte("abc")), "a file": readRequest(t, "application/pdf", []byte("abc")),
		"texts": {Kind: aidesk.KindCategories, Name: "june.csv", MIME: "text/csv", Instruction: "Sort them.", Texts: "zorp", Schema: []byte("{}")},
	} {
		*asked, r.To = nil, place
		answer, err := w.Send(t.Context(), r)
		if err != nil || !reflect.DeepEqual(answer, aidesk.Reply{Text: `{"kind":"receipt"}`, Reached: true, Tokens: 1700, Cost: 1500*2000 + 200*10_000}) || len(*asked) != 1 {
			t.Fatalf("%s: %+v, %v, %d requests", name, answer, err, len(*asked))
		}
		got := (*asked)[0]
		if got.Agreed != place || got.Key != rightKey || got.Model != "gpt-6.2-sol" || got.Instruction != r.Instruction || string(got.Schema) != string(r.Schema) {
			t.Errorf("%s: %+v", name, got)
		}
		if got.Options.Within <= Within(r) { // which is what makes it one request
			t.Errorf("%s: it may take %v", name, got.Options.Within)
		}
		most, want := 16_000, [5]string{"document", "Return the JSON object."}
		switch name {
		case "a picture":
			want[2] = "data:image/png;base64,YWJj"
		case "a file":
			most, want[3], want[4] = 64_000, "a.file", "data:application/pdf;base64,YWJj"
		default:
			want[0], want[1] = "categories", "zorp"
		}
		if had := [5]string{got.SchemaName, got.Text, got.Picture, got.Name, got.File}; had != want || got.Options.MaxCompletionTokens != most {
			t.Errorf("%s: %q, at most %d", name, had, got.Options.MaxCompletionTokens)
		}
	}
}

// What was agreed to for one service goes to no other, and to none when AI is off.
func TestAFileGoesNowhereElse(t *testing.T) {
	w := newWorld(t)
	asked := w.files(t, "{}", ai.Usage{})
	r := readRequest(t, "image/png", smallPicture(t))
	r.To = aiprovider.ServiceAt(ownPlace, false)
	refused := func(when string, r aidesk.Job) {
		t.Helper()
		if got, err := w.Send(t.Context(), r); !errors.Is(err, aidesk.ErrNotSent) || got.Reached || len(*asked) != 0 {
			t.Errorf("%s: %+v, %v, %d requests", when, got, err, len(*asked))
		}
	}
	refused("AI was never on", r)
	w.on(t)
	other := r
	other.To = aiprovider.ServiceAt("https://elsewhere.example/v1", false)
	refused("another service", other)
	other.To = ""
	refused("nobody agreed", other)
	ok(t, w.SetAIMode(t.Context(), settings.AIOff))
	refused("AI was switched off", r)
	if _, err := (&Service{}).Send(t.Context(), r); !errors.Is(err, aidesk.ErrNotSent) {
		t.Errorf("without settings: %v", err)
	}
	broken := &Service{access: func(context.Context) (device.Access, error) { return device.Access{}, errors.New("no settings") }}
	if _, err := broken.Send(t.Context(), r); err == nil {
		t.Error("the settings cannot be read")
	}
	if _, err := broken.Terms(t.Context(), r); err == nil {
		t.Error("the settings cannot be read")
	}
}

// Each failure says what a person can do, and whether the request cost something.
func TestWhyAFileWasNotRead(t *testing.T) {
	w := newWorld(t)
	w.on(t)
	w.files(t, "", ai.Usage{})
	r := readRequest(t, "image/png", smallPicture(t))
	r.To = aiprovider.ServiceAt(ownPlace, false)
	for cause, want := range map[ai.Cause]struct {
		err     error
		reached bool
	}{
		ai.CauseKey: {aidesk.ErrKey, false}, ai.CauseNotReached: {aidesk.ErrOffline, false}, ai.CauseBusy: {aidesk.ErrBusy, false},
		ai.CauseGaveUp: {aidesk.ErrBusy, true}, ai.CauseNoCredit: {aidesk.ErrCredit, false}, ai.CauseModel: {aidesk.ErrModel, false},
		ai.CauseOff: {aidesk.ErrNotSent, false}, ai.CauseNotSent: {aidesk.ErrNotSent, false}, ai.CauseStopped: {aidesk.ErrStopped, true},
		ai.CauseRejected: {aidesk.ErrService, false}, ai.CauseOther: {aidesk.ErrService, true},
	} {
		// The service writes part of some messages, so the words decide nothing.
		w.fails = &ai.Failure{Cause: cause, Message: "your key may not have access, quota, rate-limiting"}
		got, err := w.Send(t.Context(), r)
		if !errors.Is(err, want.err) || got.Reached != want.reached || aidesk.Free(err) == want.reached {
			t.Errorf("cause %d: %+v, %v", cause, got, err)
		}
	}
}

// A file with pages takes longer than a picture, and one that was read badly gets more thought.
func TestAFileWithPagesHasMoreTime(t *testing.T) {
	picture, pages := readRequest(t, "image/png", []byte("abc")), readRequest(t, "application/pdf", []byte("abc"))
	if Within(picture) != AnswerWithin || Within(pages) <= AnswerWithin || Within(aidesk.Job{Kind: aidesk.KindCategories, MIME: "application/pdf"}) != AnswerWithin {
		t.Errorf("a picture %v, a file %v", Within(picture), Within(pages))
	}
	pages.Texts = "Today is 2026-12-03."
	for careful, effort := range map[bool]string{false: "low", true: "medium"} {
		pages.Careful = careful
		got, err := AskedFor(pages, rightKey, "gpt-6.2-sol")
		if err != nil || got.Options.ReasoningEffort != effort || got.Text != "Today is 2026-12-03. Return the JSON object." {
			t.Errorf("careful %v: %q, %q, %v", careful, got.Options.ReasoningEffort, got.Text, err)
		}
	}
}

func TestNobodyWaitsForeverForAFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stops := 0
		never := func(func(string, ai.Usage), func(ai.Failure)) func() { return func() { stops++ } }
		if got, err := WaitFor(t.Context(), "m", AnswerWithin, never); !errors.Is(err, aidesk.ErrBusy) || !got.Reached || stops != 1 {
			t.Errorf("too late: %+v, %v, stopped %d times", got, err, stops)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if got, err := WaitFor(ctx, "m", AnswerWithin, never); !errors.Is(err, context.Canceled) || !got.Reached || stops != 2 {
			t.Errorf("stopped: %+v, %v, stopped %d times", got, err, stops)
		}
	})
	w := newWorld(t)
	w.on(t)
	asked := w.files(t, "{}", ai.Usage{})
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if got, err := w.Send(ctx, aidesk.Job{}); !errors.Is(err, context.Canceled) || got.Reached || len(*asked) != 0 {
		t.Errorf("stopped before it was sent: %+v, %v", got, err)
	}
}

func TestAnAnswerWithoutCounts(t *testing.T) {
	for _, c := range []struct {
		used  ai.Usage
		model string
		want  aidesk.Reply
	}{
		{ai.Usage{}, "gpt-6.2-sol", aidesk.Reply{Text: "x", Reached: true}},
		{ai.Usage{PromptTokens: 10, CompletionTokens: 5}, "a-model-at-home", aidesk.Reply{Text: "x", Reached: true, Tokens: 15, PriceUnknown: true}},
		{ai.Usage{TotalTokens: 25}, "gpt-6.2-sol", aidesk.Reply{Text: "x", Reached: true, Tokens: 25, PriceUnknown: true}},
		{ai.Usage{PromptTokens: -10, CompletionTokens: 5}, "gpt-6.2-sol", aidesk.Reply{Text: "x", Reached: true, Tokens: 5, Cost: 50_000}},
	} {
		if got, err := AnswerOf("x", c.used, c.model); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v: got %+v, %v", c.used, got, err)
		}
	}
}

func TestSearchCostAndReplyUsage(t *testing.T) {
	if cost, err := CostOf(aidesk.Search("fx rates"), "gpt-6.2-sol"); err != nil || cost.Priced {
		t.Fatalf("CostOf(KindSearch) = %+v, %v; want unpriced", cost, err)
	}
	w := newWorld(t)
	w.on(t)
	w.send.search = func(_ aiprovider.Service, _, _, _ string, done func(string, ai.Usage), _ func(ai.Failure)) func() {
		done("ok", ai.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15})
		return func() {}
	}
	job := aidesk.Search("fx rates")
	job.To = aiprovider.ServiceAt(ownPlace, false)
	reply, err := w.Send(t.Context(), job)
	if err != nil || reply.Text != "ok" || reply.Tokens != 15 || !reply.Reached {
		t.Fatalf("Send(KindSearch) = %+v, %v", reply, err)
	}
	if ans := replyOf(ai.Message{Content: "hi"}, ai.Usage{PromptTokens: 3, CompletionTokens: 4}); !ans.Counted || ans.In != 3 || ans.Out != 4 {
		t.Fatalf("replyOf split without TotalTokens = %+v", ans)
	}
}
