// SPDX-License-Identifier: MIT

package aiservice

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/money"
)

type importWorld struct {
	*testing.T
	app   *appstate.App
	dev   *device.Device
	svc   *Service
	host  *apphost.Host
	asked []Asked
	reply string
	usage ai.Usage
	fails *ai.Failure
}

func newImportWorld(t *testing.T) *importWorld {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	iw := &importWorld{T: t, app: app}
	iw.svc = &Service{send: sending{
		server: "https://cashflux.example",
		models: func(agreed aiprovider.Service, address, relay, key string, done func([]string), failed func(ai.Failure)) func() {
			if agreed == "" || agreed != aiprovider.ServiceAt(address, relay != "") {
				failed(ai.Failure{Cause: ai.CauseNotSent, Message: "not agreed"})
				return func() {}
			}
			if iw.fails != nil {
				failed(*iw.fails)
				return func() {}
			}
			done([]string{"gpt-6.2-sol"})
			return func() {}
		},
		file: func(a Asked, done func(string, ai.Usage), failed func(ai.Failure)) func() {
			now := iw.svc.route()
			if now.Off || a.Agreed == "" || a.Agreed != aiprovider.ServiceAt(now.Address, now.Relay != "") || !now.KeyFits(a.Key, now.Address) {
				failed(ai.Failure{Cause: ai.CauseNotSent, Message: "not agreed"})
				return func() {}
			}
			iw.asked = append(iw.asked, a)
			if iw.fails != nil {
				failed(*iw.fails)
				return func() {}
			}
			done(iw.reply, iw.usage)
			return func() {}
		},
		online: func() bool { return true },
	}}
	iw.dev = device.New(app, device.Options{AI: iw.svc})
	iw.svc.Follow(iw.dev)
	t.Cleanup(func() { ai.SetRoute(func() ai.Route { return ai.Route{Off: true} }) })

	host, err := apphost.New(app, apphost.Options{AI: iw.svc, Settings: iw.dev})
	if err != nil {
		t.Fatal(err)
	}
	iw.host = host
	iw.seedAccountAndCategory()
	return iw
}

func (iw *importWorld) seedAccountAndCategory() {
	iw.Helper()
	_, err := iw.host.Kernel.Do(iw.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Accounts, domain.Account{
			ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: money.New(1000_00, "USD"),
		}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	}})
	if err != nil {
		iw.Fatal(err)
	}
}

func (iw *importWorld) switchOn() {
	iw.Helper()
	ok(iw.T, iw.dev.SetKey(iw.Context(), settings.KeyDraft{Key: rightKey, Address: ownPlace}))
	ok(iw.T, iw.dev.SetAIMode(iw.Context(), settings.AIKey))
	ok(iw.T, iw.dev.SetModel(iw.Context(), "gpt-6.2-sol"))
}

func (iw *importWorld) setLimit(dollars float64) {
	iw.Helper()
	_, err := iw.host.Kernel.Do(iw.Context(), kernel.Command{Name: "test.limit", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		s, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		s.AISpendCapUSD = dollars
		return kernel.PutSettings(tx, s)
	}})
	if err != nil {
		iw.Fatal(err)
	}
}

func (iw *importWorld) spent() (cost int64, calls int) {
	iw.Helper()
	s, err := kernel.Query(iw.Context(), iw.host.Kernel, kernel.Settings)
	if err != nil {
		iw.Fatal(err)
	}
	for _, use := range aispend.NewLedger(s.AISpend).Month(iw.host.Kernel.Now()).ByFeature {
		cost += int64(use.CostUSD*aicost.PerDollar + 0.5)
		calls += use.Calls
	}
	return cost, calls
}

func (iw *importWorld) txnCount() int {
	iw.Helper()
	rows, err := kernel.Query(iw.Context(), iw.host.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	if err != nil {
		iw.Fatal(err)
	}
	return len(rows)
}

func hasProblem(t *testing.T, err error, code string) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != code {
		t.Fatalf("got error %v, want problem %s", err, code)
	}
}

const (
	scannedPDF   = "%PDF-1.4\n1 0 obj\n<</Type /Page /Parent 2 0 R>>\nendobj\n2 0 obj\n<</Type /Pages /Count 1 /Kids [1 0 R]>>\nendobj\n%%EOF\n"
	receiptReply = `{"kind":"receipt","shop":"Harbor Bakery","day":"2026-06-14","total":"7.45","currency":"USD","accounts":[],` +
		`"rows":[{"day":"","text":"Sourdough loaf","amount":"5.20","category":"Food","currency":""},{"day":"","text":"Espresso","amount":"2.25","category":"","currency":""}]}`
)

// TestImportsThroughAppHost covers the full apphost + device + aiservice + documents flow with a stand-in
// service: no service, AI off, consent before send, review before save (photo, scanned PDF, categories),
// off after offer, refused key, service failures, and monthly limit reached.
func TestImportsThroughAppHost(t *testing.T) {
	docs := func(iw *importWorld) documents.API { return iw.host.Documents }
	photo := smallPicture(t)

	t.Run("no service wired reports BlockedKey", func(t *testing.T) {
		app, err := appstate.New(io.Discard, false)
		ok(t, err)
		host, err := apphost.New(app, apphost.Options{})
		ok(t, err)
		out, err := host.Documents.Read(t.Context(), "p", documents.File{Name: "receipt.png", MIME: "image/png", Data: photo})
		if err != nil || !out.NeedsService {
			t.Fatalf("Read: %+v, %v", out, err)
		}
		o, err := host.Documents.Offer(t.Context(), "p", documents.AskRead)
		if err != nil || o.Blocked != documents.BlockedKey || o.Agreed != "" {
			t.Fatalf("Offer: %+v, %v", o, err)
		}
	})

	t.Run("key saved while AI is off reports BlockedOff", func(t *testing.T) {
		iw := newImportWorld(t)
		ok(t, iw.dev.SetKey(t.Context(), settings.KeyDraft{Key: rightKey, Address: ownPlace}))
		out, err := docs(iw).Read(t.Context(), "p", documents.File{Name: "receipt.png", MIME: "image/png", Data: photo})
		if err != nil || !out.NeedsService {
			t.Fatalf("Read: %+v, %v", out, err)
		}
		o, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
		if err != nil || o.Blocked != documents.BlockedOff || o.Agreed != "" || len(iw.asked) != 0 {
			t.Fatalf("Offer: %+v, %v, sent %d", o, err, len(iw.asked))
		}
	})

	t.Run("photo is asked before sending and reviewed before saving", func(t *testing.T) {
		iw := newImportWorld(t)
		iw.switchOn()
		iw.reply = receiptReply
		iw.usage = ai.Usage{PromptTokens: 1000, CompletionTokens: 100, TotalTokens: 1100}

		out, err := docs(iw).Read(t.Context(), "p", documents.File{Name: "receipt.png", MIME: "image/png", Data: photo})
		if err != nil || !out.NeedsService || len(iw.asked) != 0 {
			t.Fatalf("Read: %+v, %v, sent %d", out, err, len(iw.asked))
		}
		o, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
		if err != nil || o.Blocked != "" || !o.Picture || o.Agreed == "" || o.Through != documents.OwnKey || len(iw.asked) != 0 {
			t.Fatalf("Offer: %+v, %v, sent %d", o, err, len(iw.asked))
		}
		_, err = docs(iw).ReadWithService(t.Context(), "p", "wrong")
		hasProblem(t, err, documents.ProblemAgreed)
		if len(iw.asked) != 0 {
			t.Fatalf("wrong agreement sent %d requests", len(iw.asked))
		}

		if _, err := docs(iw).ReadWithService(t.Context(), "p", o.Agreed); err != nil {
			t.Fatalf("ReadWithService: %v", err)
		}
		if len(iw.asked) != 1 || !strings.HasPrefix(iw.asked[0].Picture, "data:image/png;base64,") {
			t.Fatalf("asked: %+v", iw.asked)
		}
		if iw.txnCount() != 0 {
			t.Fatalf("ReadWithService saved %d transactions before review", iw.txnCount())
		}
		r, err := docs(iw).Review(t.Context(), "p")
		if err != nil || r.Unread || r.Receipt == nil || r.Receipt.Shop != "Harbor Bakery" || r.Receipt.Total.Amount != 7_45 {
			t.Fatalf("Review: %+v, %v", r, err)
		}
		if r.Receipt.Lines[0].CategoryID != "" || r.Receipt.Lines[0].ProposedCategory != "Food" {
			t.Fatalf("proposal was applied without review: %+v", r.Receipt.Lines[0])
		}
		if cost, calls := iw.spent(); calls != 1 || cost != 1000*2000+100*10_000 {
			t.Fatalf("spent %d in %d calls", cost, calls)
		}
		// User accepts the payment and adds the reviewed receipt.
		_, err = docs(iw).Decide(t.Context(), "p", documents.Decision{Kind: documents.Paid, AccountID: "checking"}, r.Lines.Need[0].ID)
		ok(t, err)
		r, err = docs(iw).Review(t.Context(), "p")
		ok(t, err)
		added, err := docs(iw).Add(t.Context(), "p", r.Stamp)
		ok(t, err)
		if iw.txnCount() != 1 {
			t.Fatalf("expected 1 transaction after Add, got %d", iw.txnCount())
		}
		_, err = iw.host.Kernel.Undo(t.Context(), added)
		ok(t, err)
		if iw.txnCount() != 0 {
			t.Fatalf("expected 0 transactions after Undo, got %d", iw.txnCount())
		}
	})

	t.Run("scanned PDF without text is asked and reviewed before saving", func(t *testing.T) {
		iw := newImportWorld(t)
		iw.switchOn()
		iw.reply = `{"kind":"statement","shop":"","day":"","total":"","currency":"","rows":[],"accounts":[` +
			`{"name":"Checking","number":"","currency":"USD","from":"2026-06-01","to":"2026-06-30","balance_at_start":"1000.00","balance_at_end":"957.90",` +
			`"rows":[{"day":"2026-06-04","text":"Corner Market","amount":"-42.10","category":"Food","currency":""}]}]}`
		out, err := docs(iw).Read(t.Context(), "scan", documents.File{Name: "scan.pdf", MIME: "application/pdf", Data: []byte(scannedPDF), AccountID: "checking"})
		if err != nil || !out.NeedsService || len(iw.asked) != 0 {
			t.Fatalf("Read: %+v, %v, sent %d", out, err, len(iw.asked))
		}
		o, err := docs(iw).Offer(t.Context(), "scan", documents.AskRead)
		if err != nil || o.Blocked != "" || o.Picture || o.Agreed == "" || len(iw.asked) != 0 {
			t.Fatalf("Offer: %+v, %v, sent %d", o, err, len(iw.asked))
		}
		if _, err := docs(iw).ReadWithService(t.Context(), "scan", o.Agreed); err != nil {
			t.Fatalf("ReadWithService: %v", err)
		}
		if len(iw.asked) != 1 || !strings.HasPrefix(iw.asked[0].File, "data:application/pdf;base64,") || iw.txnCount() != 0 {
			t.Fatalf("asked %d, txns %d", len(iw.asked), iw.txnCount())
		}
		r, err := docs(iw).Review(t.Context(), "scan")
		if err != nil || r.Unread || r.Counts.New != 1 || r.Lines.New[0].CategoryID != "" || r.Lines.New[0].ProposedCategory != "Food" {
			t.Fatalf("Review: %+v, %v", r, err)
		}
	})

	t.Run("suggested categories send texts only and stay proposals", func(t *testing.T) {
		iw := newImportWorld(t)
		iw.switchOn()
		iw.reply = `{"items":[{"i":0,"category":"Food"}]}`
		csv := []byte("Date,Description,Amount\n2026-06-15,ZORP GROCER,-912.34\n")
		if _, err := docs(iw).Read(t.Context(), "csv", documents.File{Name: "june.csv", Data: csv, AccountID: "checking"}); err != nil {
			t.Fatal(err)
		}
		o, err := docs(iw).Offer(t.Context(), "csv", documents.AskCategories)
		if err != nil || o.Blocked != "" || o.Lines != 1 || o.Agreed == "" || len(iw.asked) != 0 {
			t.Fatalf("Offer: %+v, %v, sent %d", o, err, len(iw.asked))
		}
		if _, err := docs(iw).ReadWithService(t.Context(), "csv", o.Agreed); err != nil {
			t.Fatalf("ReadWithService: %v", err)
		}
		if len(iw.asked) != 1 || strings.Contains(iw.asked[0].Text, "912") || strings.Contains(iw.asked[0].Text, "2026") || iw.txnCount() != 0 {
			t.Fatalf("asked: %+v, txns %d", iw.asked, iw.txnCount())
		}
		r, err := docs(iw).Review(t.Context(), "csv")
		if err != nil || r.Lines.New[0].CategoryID != "" || r.Lines.New[0].ProposedCategory != "Food" {
			t.Fatalf("Review: %+v, %v", r, err)
		}
	})

	t.Run("switching AI off after offer sends nothing", func(t *testing.T) {
		iw := newImportWorld(t)
		iw.switchOn()
		_, err := docs(iw).Read(t.Context(), "p", documents.File{Name: "receipt.png", MIME: "image/png", Data: photo})
		ok(t, err)
		o, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
		ok(t, err)
		ok(t, iw.dev.SetAIMode(t.Context(), settings.AIOff))
		_, err = docs(iw).ReadWithService(t.Context(), "p", o.Agreed)
		if err == nil || len(iw.asked) != 0 || iw.txnCount() != 0 {
			t.Fatalf("expected refusal with nothing sent: err=%v, sent=%d, txns=%d", err, len(iw.asked), iw.txnCount())
		}
		next, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
		if err != nil || next.Blocked != documents.BlockedOff || next.Agreed != "" {
			t.Fatalf("next Offer: %+v, %v", next, err)
		}
	})

	t.Run("refused key marks connection refused and books nothing", func(t *testing.T) {
		iw := newImportWorld(t)
		iw.switchOn()
		_, err := docs(iw).Read(t.Context(), "p", documents.File{Name: "receipt.png", MIME: "image/png", Data: photo})
		ok(t, err)
		o, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
		ok(t, err)
		iw.fails = &ai.Failure{Cause: ai.CauseKey, Message: "invalid key"}
		_, err = docs(iw).ReadWithService(t.Context(), "p", o.Agreed)
		hasProblem(t, err, documents.ProblemKey)
		if cost, calls := iw.spent(); cost != 0 || calls != 0 {
			t.Fatalf("refused key booked %d in %d calls", cost, calls)
		}
		next, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
		if err != nil || next.Blocked != documents.BlockedRefused || next.Agreed != "" {
			t.Fatalf("next Offer: %+v, %v", next, err)
		}
	})

	t.Run("service failures leave the import unread and report each cause", func(t *testing.T) {
		for name, c := range map[string]struct {
			fails  *ai.Failure
			reply  string
			code   string
			booked bool
		}{
			"offline":    {&ai.Failure{Cause: ai.CauseNotReached}, "", documents.ProblemOffline, false},
			"no credit":  {&ai.Failure{Cause: ai.CauseNoCredit}, "", documents.ProblemCredit, false},
			"busy":       {&ai.Failure{Cause: ai.CauseBusy}, "", documents.ProblemBusy, false},
			"model":      {&ai.Failure{Cause: ai.CauseModel}, "", documents.ProblemSettings, false},
			"rejected":   {&ai.Failure{Cause: ai.CauseRejected}, "", documents.ProblemService, false},
			"cut off":    {&ai.Failure{Cause: ai.CauseCut}, "", documents.ProblemLong, true},
			"gave up":    {&ai.Failure{Cause: ai.CauseGaveUp}, "", documents.ProblemBusy, true},
			"bad answer": {nil, "not json", documents.ProblemAnswer, true},
		} {
			t.Run(name, func(t *testing.T) {
				iw := newImportWorld(t)
				iw.switchOn()
				_, err := docs(iw).Read(t.Context(), "p", documents.File{Name: "receipt.png", MIME: "image/png", Data: photo})
				ok(t, err)
				o, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
				ok(t, err)
				iw.fails, iw.reply = c.fails, c.reply
				_, err = docs(iw).ReadWithService(t.Context(), "p", o.Agreed)
				hasProblem(t, err, c.code)
				r, err := docs(iw).Review(t.Context(), "p")
				if err != nil || !r.Unread || iw.txnCount() != 0 {
					t.Fatalf("Review: unread=%v, err=%v, txns=%d", r.Unread, err, iw.txnCount())
				}
				_, calls := iw.spent()
				if (calls > 0) != c.booked {
					t.Fatalf("calls=%d, want booked=%v", calls, c.booked)
				}
			})
		}
	})

	t.Run("monthly limit reached blocks before sending", func(t *testing.T) {
		iw := newImportWorld(t)
		iw.switchOn()
		iw.setLimit(0.05)
		_, err := iw.host.Kernel.Do(t.Context(), kernel.Command{Name: "test.book", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return aibudget.Book(tx, "import", 1000, 5*aicost.PerCent, true)
		}})
		ok(t, err)
		_, err = docs(iw).Read(t.Context(), "p", documents.File{Name: "receipt.png", MIME: "image/png", Data: photo})
		ok(t, err)
		o, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
		if err != nil || o.Blocked != documents.BlockedLimit || o.Agreed != "" || len(iw.asked) != 0 {
			t.Fatalf("Offer: %+v, %v, sent %d", o, err, len(iw.asked))
		}
	})

	t.Run("canceled context before send sends nothing", func(t *testing.T) {
		iw := newImportWorld(t)
		iw.switchOn()
		_, err := docs(iw).Read(t.Context(), "p", documents.File{Name: "receipt.png", MIME: "image/png", Data: photo})
		ok(t, err)
		o, err := docs(iw).Offer(t.Context(), "p", documents.AskRead)
		ok(t, err)
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if _, err := docs(iw).ReadWithService(ctx, "p", o.Agreed); !errors.Is(err, context.Canceled) || len(iw.asked) != 0 {
			t.Fatalf("got %v, sent %d", err, len(iw.asked))
		}
	})
}
