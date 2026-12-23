// SPDX-License-Identifier: MIT

package aiservice

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// files gives the world a service that reads files. asked is what it got.
func (w *world) files(t *testing.T, answer string, used ai.Usage) (asked *[]Asked) {
	t.Helper()
	asked = &[]Asked{}
	w.Service.send.file = func(a Asked, done func(string, ai.Usage), failed func(ai.Failure)) func() {
		now := w.route()
		if now.Off || a.Agreed == "" || a.Agreed != aiprovider.ServiceAt(now.Address, false) || !now.KeyFits(a.Key, now.Address) {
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

func readRequest(t *testing.T, mime string, data []byte) documents.Request {
	t.Helper()
	return documents.Request{Ask: documents.AskRead, Name: "a.file", MIME: mime, Data: data, Instruction: "Read it.", Schema: []byte(`{"type":"object"}`)}
}

// on switches AI on with the model that costs 2 dollars for a million tokens in and 10 out.
func (w *world) on(t *testing.T) {
	t.Helper()
	ok(t, w.SetKey(t.Context(), settings.KeyDraft{Key: rightKey, Address: ownPlace}))
	ok(t, w.SetAIMode(t.Context(), settings.AIKey))
	ok(t, w.SetModel(t.Context(), "gpt-6.2-sol"))
}

func (w *world) terms(t *testing.T, r documents.Request) documents.Terms {
	t.Helper()
	got, err := w.Terms(t.Context(), r)
	ok(t, err)
	return got
}

// Without a service, with AI off, with a refused key and without a connection it says what is in the way.
func TestWhatIsInTheWayOfAFile(t *testing.T) {
	r := readRequest(t, "image/png", smallPicture(t))
	if got, err := (&Service{}).Terms(t.Context(), r); err != nil || got.Blocked != documents.BlockedKey {
		t.Errorf("without settings: %+v, %v", got, err)
	}
	w := newWorld(t)
	asked := w.files(t, "{}", ai.Usage{})
	if got := w.terms(t, r); got.Blocked != documents.BlockedOff || got.To != "" {
		t.Errorf("off: %+v", got)
	}
	w.on(t)
	if got := w.terms(t, r); got.Blocked != "" || got.To != aiprovider.ServiceAt(ownPlace, false) || got.Through != documents.OwnKey || !strings.HasSuffix(got.Service, " gpt-6.2-sol") {
		t.Errorf("on: %+v", got)
	}
	w.offline = true
	if got := w.terms(t, r); got.Blocked != documents.BlockedOffline {
		t.Errorf("offline: %+v", got)
	}
	w.offline, w.fails = false, &ai.Failure{Cause: ai.CauseKey, Message: "no"}
	r.To = aiprovider.ServiceAt(ownPlace, false)
	if got, err := w.Send(t.Context(), r); !errors.Is(err, documents.ErrKey) || got.Reached {
		t.Errorf("a key that is not accepted: %+v, %v", got, err)
	}
	if got := w.terms(t, r); got.Blocked != documents.BlockedRefused || len(*asked) != 1 {
		t.Errorf("after that: %+v", got)
	}
	if got, err := w.Connection(t.Context()); err != nil || got.State != assistant.KeyRefused {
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
	texts := documents.Request{Ask: documents.AskCategories, Name: "a.pdf", MIME: "application/pdf", Texts: "zorp"}
	if got, err = CostOf(texts, "gpt-6.2-sol"); err != nil || got.About == nil || got.AtMost != 1004*2000+16_000*10_000 {
		t.Errorf("texts: %+v, %v", got, err)
	}
}

func TestWhatIsSentForAFile(t *testing.T) {
	w := newWorld(t)
	w.on(t)
	asked := w.files(t, `{"kind":"receipt"}`, ai.Usage{PromptTokens: 1500, CompletionTokens: 200, TotalTokens: 1700})
	place := aiprovider.ServiceAt(ownPlace, false)
	for name, r := range map[string]documents.Request{
		"a picture": readRequest(t, "image/png", []byte("abc")), "a file": readRequest(t, "application/pdf", []byte("abc")),
		"texts": {Ask: documents.AskCategories, Name: "june.csv", MIME: "text/csv", Instruction: "Sort them.", Texts: "zorp", Schema: []byte("{}")},
	} {
		*asked, r.To = nil, place
		answer, err := w.Send(t.Context(), r)
		if err != nil || answer != (documents.Reply{Text: `{"kind":"receipt"}`, Reached: true, Tokens: 1700, Cost: 1500*2000 + 200*10_000}) || len(*asked) != 1 {
			t.Fatalf("%s: %+v, %v, %d requests", name, answer, err, len(*asked))
		}
		got := (*asked)[0]
		if got.Agreed != place || got.Key != rightKey || got.Model != "gpt-6.2-sol" || got.Instruction != r.Instruction || string(got.Schema) != string(r.Schema) {
			t.Errorf("%s: %+v", name, got)
		}
		if got.Options.Within <= AnswerWithin { // which is what makes it one request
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
	refused := func(when string, r documents.Request) {
		t.Helper()
		if got, err := w.Send(t.Context(), r); !errors.Is(err, documents.ErrSettings) || got.Reached || len(*asked) != 0 {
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
	if _, err := (&Service{}).Send(t.Context(), r); !errors.Is(err, documents.ErrSettings) {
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
		ai.CauseKey: {documents.ErrKey, false}, ai.CauseNotReached: {documents.ErrOffline, false}, ai.CauseBusy: {documents.ErrBusy, false},
		ai.CauseGaveUp: {documents.ErrBusy, true}, ai.CauseNoCredit: {documents.ErrCredit, false}, ai.CauseModel: {documents.ErrSettings, false},
		ai.CauseOff: {documents.ErrSettings, false}, ai.CauseNotSent: {documents.ErrSettings, false}, ai.CauseStopped: {documents.ErrSettings, true},
		ai.CauseRejected: {nil, false}, ai.CauseOther: {nil, true},
	} {
		// The service writes part of some messages, so the words decide nothing.
		w.fails = &ai.Failure{Cause: cause, Message: "your key may not have access, quota, rate-limiting"}
		got, err := w.Send(t.Context(), r)
		if err == nil || want.err != nil && !errors.Is(err, want.err) || want.err == nil && err.Error() != w.fails.Message || got != (documents.Reply{Reached: want.reached}) {
			t.Errorf("cause %d: %+v, %v", cause, got, err)
		}
	}
}

func TestNobodyWaitsForeverForAFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stops := 0
		never := func(func(string, ai.Usage), func(ai.Failure)) func() { return func() { stops++ } }
		if got, err := WaitFor(t.Context(), "m", never); !errors.Is(err, documents.ErrBusy) || !got.Reached || stops != 1 {
			t.Errorf("too late: %+v, %v, stopped %d times", got, err, stops)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if got, err := WaitFor(ctx, "m", never); !errors.Is(err, context.Canceled) || !got.Reached || stops != 2 {
			t.Errorf("stopped: %+v, %v, stopped %d times", got, err, stops)
		}
	})
	w := newWorld(t)
	w.on(t)
	asked := w.files(t, "{}", ai.Usage{})
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if got, err := w.Send(ctx, documents.Request{}); !errors.Is(err, context.Canceled) || got.Reached || len(*asked) != 0 {
		t.Errorf("stopped before it was sent: %+v, %v", got, err)
	}
}

func TestAnAnswerWithoutCounts(t *testing.T) {
	for _, c := range []struct {
		used  ai.Usage
		model string
		want  documents.Reply
	}{
		{ai.Usage{}, "gpt-6.2-sol", documents.Reply{Text: "x", Reached: true}},
		{ai.Usage{PromptTokens: 10, CompletionTokens: 5}, "a-model-at-home", documents.Reply{Text: "x", Reached: true, Tokens: 15}},
		{ai.Usage{PromptTokens: -10, CompletionTokens: 5}, "gpt-6.2-sol", documents.Reply{Text: "x", Reached: true, Tokens: 5, Cost: 50_000}},
	} {
		if got, err := AnswerOf("x", c.used, c.model); err != nil || got != c.want {
			t.Errorf("%+v: got %+v, %v", c.used, got, err)
		}
	}
}
