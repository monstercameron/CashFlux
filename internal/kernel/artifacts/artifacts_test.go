// SPDX-License-Identifier: MIT

package artifacts_test

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	noted "github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	pdfText = "%PDF-1.7 lease"
	pngText = "\x89PNG\r\n\x1a\n receipt"
)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func start(t testing.TB) (*kerneltest.Fixture, *kerneltest.Files, artifacts.API) {
	t.Helper()
	files := &kerneltest.Files{}
	f := kerneltest.New(t, kerneltest.WithFiles(files))
	return f, files, artifacts.New(f.Kernel)
}

func add(t testing.TB, api artifacts.API, id, name, mime, data string) kernel.Receipt {
	t.Helper()
	receipt, err := api.Add(t.Context(), artifacts.Draft{FileID: id, Upload: artifacts.Upload{Name: name, MIME: mime, Data: []byte(data)}})
	if err != nil {
		t.Fatalf("add %s: %v", name, err)
	}
	return receipt
}

func file(t testing.TB, api artifacts.API, id string) artifacts.File {
	t.Helper()
	out, err := api.File(t.Context(), id)
	if err != nil {
		t.Fatalf("file %s: %v", id, err)
	}
	return out
}

func page(t testing.TB, api artifacts.API, view artifacts.View) artifacts.Page {
	t.Helper()
	out, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	return out
}

func wantProblem(t testing.TB, err error, code string, args ...any) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != code || len(args) > 0 && !reflect.DeepEqual(invalid.Problems[0].Args, args) {
		t.Errorf("got %v, want %s %v", err, code, args)
	}
}

// household has two members, an account of each and one they share, and a payment on each account.
func household(t testing.TB, f *kerneltest.Fixture) {
	t.Helper()
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "member-owner", Name: "Ann", Role: domain.RoleOwner}, domain.Member{ID: "bob", Name: "Bob"})
	for id, owner := range map[string]string{"mine": "member-owner", "his": "bob", "ours": domain.GroupOwnerID} {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: id, Name: "Account " + id, Currency: "USD", OwnerID: owner, Type: domain.TypeChecking, Class: domain.ClassAsset})
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "pay-" + id, AccountID: id, Date: day(time.March, 5), Payee: "Shop " + id, Amount: money.New(-1250, "USD")})
	}
}

// useElsewhere attaches files to Bob's payment, which the member who is signed in may not see.
func useElsewhere(t testing.TB, f *kerneltest.Fixture, fileIDs ...string) {
	t.Helper()
	payment := domain.Transaction{ID: "pay-his", AccountID: "his", Date: day(time.March, 5), Payee: "Shop his", Amount: money.New(-1250, "USD")}
	for _, id := range fileIDs {
		payment.Attachments = append(payment.Attachments, domain.AttachmentRef{ArtifactID: id})
	}
	kerneltest.Seed(t, f, kernel.Transactions, payment)
}

// notes is what the device has noted about where files are.
func notes(t testing.TB, f *kerneltest.Fixture, places map[string]noted.Place) {
	t.Helper()
	all := noted.Places{}
	for id, place := range places {
		all.Note(id, place)
	}
	f.Store.Write(t, kernel.Values.Table(), noted.PlacesKey, all.Text())
}

func TestAddKeepsTheFileAsItIs(t *testing.T) {
	f, files, api := start(t)
	receipt := add(t, api, "a", "  March rent.PDF ", "application/pdf", pdfText)
	if !receipt.Changed() || receipt.EntryID == "" {
		t.Errorf("the receipt is %+v", receipt)
	}
	got := file(t, api, "a")
	if got.Name != "March rent" || got.FileName != "March rent.PDF" || got.Kind != artifacts.PDF || got.State != artifacts.Here ||
		got.Bytes != int64(len(pdfText)) || !got.Added.Equal(day(time.March, 18)) || !got.CanRemove || !got.CanImport {
		t.Errorf("got %+v", got)
	}
	contents, err := api.Contents(t.Context(), "a")
	if err != nil || contents.Name != "March rent.PDF" || contents.MIME != "application/pdf" || string(contents.Data) != pdfText {
		t.Errorf("got %+v, %v", contents, err)
	}
	if record := kerneltest.All(t, f, kernel.Artifacts)[0]; len(record.Bytes) != 0 || record.Digest == "" {
		t.Errorf("the contents belong in the store and not in the record: %+v", record)
	}
	if again := add(t, api, "a", "March rent.pdf", "application/pdf", pdfText); again.Changed() {
		t.Error("the same file under the same id changed something")
	}
	if _, err := api.Add(t.Context(), artifacts.Draft{FileID: "a", Upload: artifacts.Upload{Name: "b.pdf", Data: []byte("%PDF-other")}}); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("another file under the same id: %v", err)
	}
	// It must not even reach the store when the contents of the first one are gone.
	files.Lose("a")
	if _, err := api.Add(t.Context(), artifacts.Draft{FileID: "a", Upload: artifacts.Upload{Name: "b.pdf", Data: []byte("%PDF-other")}}); !errors.Is(err, kernel.ErrExists) || len(files.IDs()) != 0 {
		t.Errorf("another file under the id of a missing one: %v, kept %v", err, files.IDs())
	}
}

func TestKinds(t *testing.T) {
	_, _, api := start(t)
	for name, c := range map[string]struct {
		mime, data string
		want       artifacts.Kind
	}{
		"a.png":       {"image/png", pngText, artifacts.Picture},
		"no ending":   {"", pdfText, artifacts.PDF},
		"b.csv":       {"application/vnd.ms-excel", "a;b\n1;2", artifacts.Sheet},
		"c.txt":       {"text/csv", "a,b\n1,2", artifacts.Sheet},
		"d.csv":       {"text/csv", "a\x00b", artifacts.Other},
		"letter.docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "PK..", artifacts.Other},
	} {
		add(t, api, name, name, c.mime, c.data)
		if got := file(t, api, name); got.Kind != c.want || got.FileName == "" || got.State != artifacts.Here {
			t.Errorf("%s: got %+v, want %s", name, got.Row, c.want)
		}
	}
	if got := file(t, api, "no ending").FileName; got != "no ending.pdf" {
		t.Errorf("the name for downloading has no ending: %q", got)
	}
}

func TestAddRefuses(t *testing.T) {
	f, files, api := start(t)
	before := f.Store.Dump()
	for code, upload := range map[string]artifacts.Upload{
		artifacts.ProblemEmpty:    {Name: "a.pdf"},
		artifacts.ProblemTooLarge: {Name: "a.pdf", Data: make([]byte, artifacts.MaxBytes+1)},
		artifacts.ProblemUnnamed:  {Name: " ", Data: []byte(pdfText)},
		artifacts.ProblemType:     {Name: "a.svg", MIME: "image/svg+xml", Data: []byte("<svg/>")},
	} {
		_, err := api.Add(t.Context(), artifacts.Draft{FileID: "a", Upload: upload})
		wantProblem(t, err, code)
	}
	files.Allow(4)
	_, err := api.Add(t.Context(), artifacts.Draft{FileID: "a", Upload: artifacts.Upload{Name: "a.pdf", Data: []byte(pdfText)}})
	wantProblem(t, err, artifacts.ProblemNoRoomFor, int64(1))
	files.Fail("Put", kernel.ErrNoRoom)
	_, err = api.Add(t.Context(), artifacts.Draft{FileID: "a", Upload: artifacts.Upload{Name: "a.pdf", Data: []byte(pdfText)}})
	wantProblem(t, err, artifacts.ProblemNoRoom)
	if len(files.IDs()) != 0 || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused file left something behind")
	}
}

// TestTablesComeBackAsTheyWere fails when a table is written anew instead of handed back (#606).
func TestTablesComeBackAsTheyWere(t *testing.T) {
	f, _, api := start(t)
	const original = "\ufeffMonat;Umsatz\r\n\"Jan\"; 1012,65;x\r\n"
	add(t, api, "a", "umsatz.csv", "text/csv", original)
	contents, err := api.Contents(t.Context(), "a")
	if err != nil || string(contents.Data) != original {
		t.Errorf("got %q, %v", contents.Data, err)
	}
	table := file(t, api, "a").Table
	if table == nil || table.Count != 1 || !slices.Equal(table.Columns, []string{"Monat", "Umsatz", ""}) || len(table.Rows) != 1 || table.Rows[0][2] != "x" {
		t.Errorf("the table is %+v", table)
	}
	// A table of an earlier version has only its rows.
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "old", Name: "Old", Kind: "csv", Columns: []string{"a", "b"}, Rows: [][]string{{"1", "2"}}, Size: 4})
	contents, err = api.Contents(t.Context(), "old")
	if err != nil || string(contents.Data) != "a,b\n1,2\n" || contents.Name != "Old.csv" || contents.MIME != "text/csv" {
		t.Errorf("got %+v, %v", contents, err)
	}
	if old := file(t, api, "old"); old.State != artifacts.Here || old.Bytes != 8 {
		t.Errorf("got %+v", old.Row)
	}
}

// Earlier versions took SVG drawings, scripts and links in them included. They are shown again (#742),
// and nothing else that a browser runs is, whatever its record says.
func TestADrawingOfAnEarlierVersion(t *testing.T) {
	const drawing = `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><script>alert(2)</script><image href="https://elsewhere.example/a.png"/></svg>`
	const page = `<html xmlns="http://www.w3.org/1999/xhtml">` + drawing + `</html>`
	f, _, api := start(t)
	for id, c := range map[string]struct{ kind, name, mime, data, wantName, want string }{
		"logo":       {"image", "Logo", "image/svg+xml", drawing, "Logo.svg", "image/svg+xml"},
		"paper":      {"", "plan.svg", "image/svg+xml", drawing, "plan.svg", "image/svg+xml"},
		"named":      {"image", "plan.svg", "", drawing, "plan.svg", "image/svg+xml"},
		"page":       {"image", "page.svg", "image/svg+xml", page, "page.svg", "application/octet-stream"},
		"html":       {"image", "page.html", "text/html", page, "page.html", "application/octet-stream"},
		"xml":        {"image", "a.xml", "text/xml", "<?xml version=\"1.0\"?><note/>", "a.xml", "application/octet-stream"},
		"no picture": {"document", "plan.txt", "text/plain", drawing, "plan.txt", "application/octet-stream"},
	} {
		kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: id, Name: c.name, Kind: c.kind, MIME: c.mime, Bytes: []byte(c.data), Size: len(c.data)})
		got, err := api.Contents(t.Context(), id)
		if err != nil || got.MIME != c.want || got.Name != c.wantName || string(got.Data) != c.data {
			t.Errorf("%s: got %q %q %q, %v", id, got.Name, got.MIME, got.Data, err)
		}
	}
	_, err := api.Add(t.Context(), artifacts.Draft{FileID: "new", Upload: artifacts.Upload{Name: "Logo", MIME: "image/svg+xml", Data: []byte(drawing)}})
	wantProblem(t, err, artifacts.ProblemType)
}

// A file of an earlier version, of a type that is not taken any more, stays and can be downloaded as it
// is. It is handed out as plain data, which no page draws or opens.
func TestAnEarlierTypeIsPlainData(t *testing.T) {
	for name, one := range map[string]struct{ kind, mime, data string }{
		"Offer.html":  {"document", "text/html", "<p>Offer</p>"},
		"Offer.xhtml": {"document", "application/xhtml+xml; charset=utf-8", "<html/>"},
		"Bank.xml":    {"document", "", "<?xml version='1.0'?><bank/>"},
		"Bank":        {"document", "text/xml", "<bank/>"},
		"Large.html":  {"document", "text/html", "<p>" + strings.Repeat(" ", artifacts.MaxBytes) + "</p>"},
	} {
		f, _, api := start(t)
		kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "old", Name: name, Kind: one.kind, MIME: one.mime, Bytes: []byte(one.data), Size: len(one.data)})
		if got := file(t, api, "old"); got.State != artifacts.Here {
			t.Errorf("%s: got %+v", name, got.Row)
		}
		got, err := api.Contents(t.Context(), "old")
		if err != nil || got.MIME != "application/octet-stream" || string(got.Data) != one.data || !strings.HasPrefix(got.Name, name) {
			t.Errorf("%s: got %d bytes as %q, called %q, %v", name, len(got.Data), got.MIME, got.Name, err)
		}
	}
}

// FuzzBytesInAreBytesOut keeps the rule of #430: what is downloaded is what was uploaded.
func FuzzBytesInAreBytesOut(f *testing.F) {
	f.Add("a.csv", "text/csv", []byte("a,b\n1,2,3\n"))
	f.Add("b.pdf", "", []byte(pdfText))
	f.Add(".csv", "text/csv", []byte("\xff\xfe;"))
	f.Add("\u023a.\u023a", "", []byte{0})
	f.Fuzz(func(t *testing.T, name, mime string, data []byte) {
		_, files, api := start(t)
		_, err := api.Add(t.Context(), artifacts.Draft{FileID: "a", Upload: artifacts.Upload{Name: name, MIME: mime, Data: data}})
		if err != nil {
			if !errors.Is(err, kernel.ErrInvalid) || len(files.IDs()) != 0 {
				t.Fatalf("%v, kept %v", err, files.IDs())
			}
			return
		}
		contents, err := api.Contents(t.Context(), "a")
		if err != nil || !bytes.Equal(contents.Data, data) || contents.Name == "" {
			t.Fatalf("got %+v, %v", contents, err)
		}
		file(t, api, "a")
	})
}

func TestMissingAndDamagedAndBack(t *testing.T) {
	f, files, api := start(t)
	add(t, api, "gone", "gone.pdf", "", pdfText)
	add(t, api, "torn", "torn.png", "image/png", pngText)
	add(t, api, "fine", "fine.pdf", "", pdfText+"!")
	household(t, f)
	notes(t, f, map[string]noted.Place{"gone": noted.WasHere, "torn": noted.WasHere, "fine": noted.WasHere})
	if _, err := api.Attach(t.Context(), "gone", artifacts.Target{Kind: artifacts.ForAccount, RecordID: "mine"}); err != nil {
		t.Fatal(err)
	}
	files.Damage(t, "torn")
	// Listing all files returns immediately without reading contents.
	before := page(t, api, artifacts.View{})
	if len(before.Alerts) != 0 {
		t.Errorf("initial list read contents before showing: %+v", before.Alerts)
	}
	// Checking broken files discovers the damage and remembers it for subsequent lists.
	checked := page(t, api, artifacts.View{Show: artifacts.ShowBroken})
	if len(checked.Alerts) != 1 || checked.Alerts[0] != (artifacts.Alert{Kind: artifacts.AlertDamaged, Count: 1, FileID: "torn", Name: "torn"}) {
		t.Errorf("the broken-view alerts are %+v", checked.Alerts)
	}
	got := page(t, api, artifacts.View{})
	if len(got.Alerts) != 1 || got.Alerts[0] != (artifacts.Alert{Kind: artifacts.AlertDamaged, Count: 1, FileID: "torn", Name: "torn"}) {
		t.Errorf("the alerts are %+v", got.Alerts)
	}
	files.Lose("gone")
	got = page(t, api, artifacts.View{Show: artifacts.ShowBroken})
	if got.Opening.Broken != 2 || got.Found != 2 || len(got.Alerts) != 1 || got.Alerts[0] != (artifacts.Alert{Kind: artifacts.AlertMissing, Count: 2}) {
		t.Errorf("got %+v, %+v", got.Opening, got.Alerts)
	}
	_, err := api.Contents(t.Context(), "gone")
	wantProblem(t, err, artifacts.ProblemMissing)
	_, err = api.Contents(t.Context(), "torn")
	wantProblem(t, err, artifacts.ProblemDamaged)
	if row := file(t, api, "gone"); row.State != artifacts.Missing || row.Bytes != 0 || row.Table != nil || row.CanImport {
		t.Errorf("got %+v", row)
	}
	if row := file(t, api, "torn"); row.State != artifacts.Damaged {
		t.Errorf("got %+v", row.Row)
	}

	receipt, err := api.Restore(t.Context(), "gone", artifacts.Upload{Name: "other name.pdf", Data: []byte(pdfText)})
	if err != nil || len(receipt.Notices) != 0 {
		t.Errorf("the same file again: %+v, %v", receipt, err)
	}
	if back := file(t, api, "gone"); back.State != artifacts.Here || back.Name != "gone" || back.FileName != "gone.pdf" || len(back.Uses) != 1 {
		t.Errorf("got %+v", back)
	}
	receipt, err = api.Restore(t.Context(), "torn", artifacts.Upload{Name: "scan.pdf", Data: []byte(pdfText)})
	if err != nil || len(receipt.Notices) != 1 || receipt.Notices[0].Code != artifacts.NoticeDiffers || receipt.Final != artifacts.FinalRestore {
		t.Errorf("another file: %+v, %v", receipt, err)
	}
	if back := file(t, api, "torn"); back.State != artifacts.Here || back.Name != "torn" || back.FileName != "scan.pdf" || back.Kind != artifacts.PDF {
		t.Errorf("got %+v", back)
	}
	_, err = api.Restore(t.Context(), "fine", artifacts.Upload{Name: "a.pdf", Data: []byte(pdfText)})
	wantProblem(t, err, artifacts.ProblemNotBroken)
	files.Lose("fine")
	_, err = api.Restore(t.Context(), "fine", artifacts.Upload{Name: "a.pdf"})
	wantProblem(t, err, artifacts.ProblemEmpty)
	files.Fail("Get", errors.New("locked"))
	if _, err = api.Restore(t.Context(), "torn", artifacts.Upload{Name: "a.pdf", Data: []byte(pdfText)}); err == nil || errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("contents that cannot be read now are not broken: %v", err)
	}
}

// Contents that are not here are only a fault when this device had them. A file that came by sync is on
// another device, and one that nothing is noted of is not here, whatever the reason.
func TestFilesOnAnotherDevice(t *testing.T) {
	f, files, api := start(t)
	for _, id := range []string{"came", "unsure", "lost", "torn", "fine"} {
		add(t, api, id, id+".pdf", "", pdfText+id)
	}
	household(t, f)
	notes(t, f, map[string]noted.Place{"came": noted.CameAlone, "lost": noted.WasHere, "torn": noted.CameAlone, "fine": noted.CameAlone})
	for _, id := range []string{"came", "unsure"} {
		files.Lose(id)
	}
	files.Damage(t, "torn") // nobody knows before it is looked at
	got := page(t, api, artifacts.View{})
	if o := got.Opening; o.Broken != 0 || o.Elsewhere != 1 || o.NotHere != 1 || len(got.Alerts) != 0 {
		t.Errorf("nothing is wrong: %+v, %+v", o, got.Alerts)
	}
	files.Lose("lost")
	got = page(t, api, artifacts.View{Show: artifacts.ShowBroken})
	if o := got.Opening; o.Broken != 2 || o.Elsewhere != 1 || o.NotHere != 1 || got.Found != 2 || len(got.Alerts) != 1 || got.Alerts[0].Count != 2 {
		t.Errorf("two are wrong: %+v, %+v", o, got.Alerts)
	}
	if away := page(t, api, artifacts.View{Show: artifacts.ShowElsewhere}); away.Found != 2 {
		t.Errorf("%d files are elsewhere", away.Found)
	}
	for id, want := range map[string]artifacts.State{"came": artifacts.Elsewhere, "unsure": artifacts.NotHere, "lost": artifacts.Missing, "torn": artifacts.Damaged, "fine": artifacts.Here} {
		if state := file(t, api, id).State; state != want {
			t.Errorf("%s is %s, want %s", id, state, want)
		}
	}
	if _, err := api.Restore(t.Context(), "came", artifacts.Upload{Name: "came.pdf", Data: []byte(pdfText + "came")}); err != nil {
		t.Fatal(err)
	}
	if state := file(t, api, "came").State; state != artifacts.Here {
		t.Errorf("after it was chosen again it is %s", state)
	}
}

func TestRestoreOfAnOlderFile(t *testing.T) {
	f, _, api := start(t)
	old := domain.Artifact{ID: "a", Name: "Old", Kind: "image", MIME: "image/png", Size: len(pngText)}
	kerneltest.Seed(t, f, kernel.Artifacts, old)
	receipt, err := api.Restore(t.Context(), "a", artifacts.Upload{Name: "x.png", MIME: "image/png", Data: []byte(pngText)})
	if err != nil || len(receipt.Notices) != 0 {
		t.Errorf("the size is the same: %+v, %v", receipt, err)
	}
	old.ID, old.Size = "b", 7
	kerneltest.Seed(t, f, kernel.Artifacts, old)
	receipt, err = api.Restore(t.Context(), "b", artifacts.Upload{Name: "x.png", MIME: "image/png", Data: []byte(pngText)})
	if err != nil || len(receipt.Notices) != 1 {
		t.Errorf("the size is another: %+v, %v", receipt, err)
	}
}

// TestFilesAboveTheLimit fails when a file that an earlier version took cannot be opened, or be chosen
// again, because it is larger than what can be added today (#741).
func TestFilesAboveTheLimit(t *testing.T) {
	f, files, api := start(t)
	large := bytes.Repeat([]byte("%PDF-"), 4_100_000)
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "deed", Name: "Deed", Kind: "pdf", MIME: "application/pdf", Size: len(large), Bytes: large},
		domain.Artifact{ID: "lost", Name: "Lost", Kind: "pdf", MIME: "application/pdf", Size: len(large)})
	upload := artifacts.Upload{Name: "deed.pdf", MIME: "application/pdf", Data: large}
	if got, err := api.Contents(t.Context(), "deed"); err != nil || !bytes.Equal(got.Data, large) {
		t.Errorf("%d bytes, %v", len(got.Data), err)
	}
	if receipt, err := api.Restore(t.Context(), "lost", upload); err != nil || len(receipt.Notices) != 0 || !slices.Equal(files.IDs(), []string{"lost"}) {
		t.Errorf("chosen again: %+v, %v", receipt, err)
	}
	_, err := api.Add(t.Context(), artifacts.Draft{FileID: "new", Upload: upload})
	wantProblem(t, err, artifacts.ProblemTooLarge, 20)
}

func TestWithoutAStore(t *testing.T) {
	for name, build := range map[string]func() (*kerneltest.Fixture, error){
		"no store": func() (*kerneltest.Fixture, error) { return kerneltest.New(t), kernel.ErrNoFiles },
		"no answer": func() (*kerneltest.Fixture, error) {
			files := &kerneltest.Files{}
			files.Fail("Held", errors.New("closed"))
			return kerneltest.New(t, kerneltest.WithFiles(files)), kernel.ErrNoFiles
		},
	} {
		f, want := build()
		api := artifacts.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "a", Name: "Scan", Kind: "image", MIME: "image/png", Size: 900})
		got := page(t, api, artifacts.View{})
		if !got.Opening.Closed || got.Opening.Broken != 0 || got.Opening.Bytes != 900 || got.Groups[0].Rows[0].State != artifacts.Unknown {
			t.Errorf("%s: got %+v", name, got)
		}
		if file(t, api, "a").State != artifacts.Unknown {
			t.Errorf("%s: the state is known", name)
		}
		if _, err := api.Contents(t.Context(), "a"); !errors.Is(err, want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestUsesAndWhoSeesThem(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	for _, id := range []string{"both", "his", "free"} {
		add(t, api, id, id+".pdf", "", pdfText)
	}
	ref := func(id string) []domain.AttachmentRef { return []domain.AttachmentRef{{ArtifactID: id}} }
	hers := kerneltest.All(t, f, kernel.Transactions)
	for _, payment := range hers {
		switch payment.ID {
		case "pay-his":
			payment.Attachments = slices.Concat(ref("both"), ref("his"))
		case "pay-mine":
			payment.Attachments = ref("both")
		}
		kerneltest.Seed(t, f, kernel.Transactions, payment)
	}
	both := file(t, api, "both")
	if len(both.Uses) != 1 || both.HiddenUses != 1 || both.Use.Name != "Shop mine" || both.Use.Account != "Account mine" || both.Use.Amount.Amount != -1250 ||
		!both.Use.CanDetach || both.CanRemove {
		t.Errorf("got %+v", both)
	}
	got := page(t, api, artifacts.View{})
	if got.Opening.Files != 2 || slices.Contains(got.IDs, "his") {
		t.Errorf("a file for something of somebody else is shown: %+v", got)
	}
	for name, call := range map[string]func() error{
		"File":     func() error { _, err := api.File(t.Context(), "his"); return err },
		"Contents": func() error { _, err := api.Contents(t.Context(), "his"); return err },
		"Targets":  func() error { _, err := api.Targets(t.Context(), "his"); return err },
		"Rename":   func() error { _, err := api.Rename(t.Context(), "his", "x", ""); return err },
		"Remove":   func() error { _, err := api.Remove(t.Context(), []string{"free", "his"}); return err },
		"Restore":  func() error { _, err := api.Restore(t.Context(), "his", artifacts.Upload{}); return err },
		"Attach": func() error {
			_, err := api.Attach(t.Context(), "free", artifacts.Target{Kind: artifacts.ForAccount, RecordID: "his"})
			return err
		},
		"Detach": func() error {
			_, err := api.Detach(t.Context(), "both", artifacts.Target{Kind: artifacts.ForTransaction, RecordID: "pay-his"})
			return err
		},
		"no such file": func() error { _, err := api.File(t.Context(), "nope"); return err },
	} {
		if err := call(); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	targets, err := api.Targets(t.Context(), "both")
	if err != nil || len(targets.Transactions) != 1 || targets.Transactions[0].Name != "Shop ours" || len(targets.Accounts) != 2 {
		t.Errorf("got %+v, %v", targets, err)
	}
}

func TestTargets(t *testing.T) {
	f, _, api := start(t)
	add(t, api, "a", "a.pdf", "", pdfText)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "b", Name: "Bank", Currency: "USD"}, domain.Account{ID: "s", Name: "alpha", Currency: "USD"}, domain.Account{ID: "x", Name: "Old", Currency: "USD", Archived: true})
	pay := func(id string, on time.Time, cents int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "b", Date: on, Desc: id, Amount: money.New(cents, "USD")}
	}
	out, in := pay("out", day(time.March, 2), -300), pay("in", day(time.March, 2), 300)
	out.TransferAccountID, in.AccountID, in.TransferAccountID = "s", "s", "b"
	kerneltest.Seed(t, f, kernel.Transactions, out, in, pay("later", day(time.April, 1), -100), pay("first", time.Date(2025, time.March, 19, 0, 0, 0, 0, time.UTC), -100), pay("too old", time.Date(2025, time.March, 18, 0, 0, 0, 0, time.UTC), -100))
	got, err := api.Targets(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	names := func(choices []artifacts.Choice) (out []string) {
		for _, c := range choices {
			out = append(out, c.Name)
		}
		return out
	}
	if n := names(got.Transactions); !slices.Equal(n, []string{"later", "out", "first"}) {
		t.Errorf("the transactions are %v", n)
	}
	if n := names(got.Accounts); !slices.Equal(n, []string{"alpha", "Bank"}) {
		t.Errorf("the accounts are %v", n)
	}
}

func TestAttachDetachRemove(t *testing.T) {
	f, files, api := start(t)
	household(t, f)
	add(t, api, "a", "a.pdf", "", pdfText)
	ctx := t.Context()
	for _, to := range []artifacts.Target{{Kind: artifacts.ForTransaction, RecordID: "pay-ours"}, {Kind: artifacts.ForAccount, RecordID: "ours"}} {
		first, err := api.Attach(ctx, "a", to)
		if err != nil || !first.Changed() {
			t.Fatalf("attach: %+v, %v", first, err)
		}
		if again, err := api.Attach(ctx, "a", to); err != nil || again.Changed() {
			t.Errorf("attached twice: %+v, %v", again, err)
		}
	}
	_, err := api.Remove(ctx, []string{"a"})
	wantProblem(t, err, artifacts.ProblemInUse, "a", "Shop ours")
	before := f.Store.Dump()
	for _, from := range []artifacts.Target{{Kind: artifacts.ForTransaction, RecordID: "pay-ours"}, {Kind: artifacts.ForAccount, RecordID: "ours"}, {Kind: artifacts.ForAccount, RecordID: "mine"}} {
		if _, err := api.Detach(ctx, "a", from); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []artifacts.UseKind{artifacts.ForGoal, artifacts.ForPage, artifacts.ForTile, artifacts.ForImport, "x"} {
		_, err := api.Attach(ctx, "a", artifacts.Target{Kind: kind, RecordID: "ours"})
		wantProblem(t, err, artifacts.ProblemTarget)
	}
	removed, err := api.Remove(ctx, []string{"a", "a"})
	if err != nil || len(files.IDs()) != 1 {
		t.Fatalf("the contents have to stay for undo: %v, %v", files.IDs(), err)
	}
	if _, err := f.Undo(ctx, removed); err != nil {
		t.Fatal(err)
	}
	if contents, err := api.Contents(ctx, "a"); err != nil || string(contents.Data) != pdfText {
		t.Errorf("after undo: %+v, %v", contents, err)
	}
	if reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("nothing was taken off")
	}
}

func TestAttachAll(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	for _, id := range []string{"a", "b", "c"} {
		add(t, api, id, id+".pdf", "", pdfText+id)
	}
	ctx := t.Context()
	attached := func(id string) int { return len(file(t, api, id).Uses) }
	for _, to := range []artifacts.Target{{Kind: artifacts.ForTransaction, RecordID: "pay-ours"}, {Kind: artifacts.ForAccount, RecordID: "ours"}} {
		before := attached("a")
		if _, err := api.Attach(ctx, "a", to); err != nil {
			t.Fatal(err)
		}
		if _, err := api.AttachAll(ctx, []string{"b", "gone"}, to); !errors.Is(err, kernel.ErrNotFound) || attached("b") != before {
			t.Errorf("%s: one is gone, and b has %d uses, %v", to.Kind, attached("b"), err)
		}
		all, err := api.AttachAll(ctx, []string{"a", "b", "c", "b"}, to)
		if err != nil || attached("a") != before+1 || attached("b") != before+1 || attached("c") != before+1 {
			t.Fatalf("%s: %d, %d and %d uses, %v", to.Kind, attached("a"), attached("b"), attached("c"), err)
		}
		undone, err := f.Undo(ctx, all)
		if err != nil || attached("a") != before+1 || attached("b") != before || attached("c") != before {
			t.Fatalf("%s: undo leaves %d, %d and %d uses, %v", to.Kind, attached("a"), attached("b"), attached("c"), err)
		}
		if _, err := f.Undo(ctx, undone); err != nil || attached("c") != before+1 {
			t.Fatalf("%s: redo leaves %d uses, %v", to.Kind, attached("c"), err)
		}
	}
	// Nothing to attach is no change.
	if none, err := api.AttachAll(ctx, nil, artifacts.Target{Kind: artifacts.ForAccount, RecordID: "ours"}); err != nil || none.Changed() {
		t.Errorf("no file: %+v, %v", none, err)
	}
	if all, err := api.Targets(ctx, ""); err != nil || !slices.ContainsFunc(all.Accounts, func(c artifacts.Choice) bool { return c.ID == "ours" }) ||
		!slices.ContainsFunc(all.Transactions, func(c artifacts.Choice) bool { return c.ID == "pay-ours" }) {
		t.Errorf("without a file: %+v, %v", all, err)
	}
}

func TestAddForARecord(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	ctx := t.Context()
	for i, to := range []artifacts.Target{{Kind: artifacts.ForTransaction, RecordID: "pay-ours"}, {Kind: artifacts.ForAccount, RecordID: "ours"}} {
		id := []string{"photo", "contract"}[i]
		draft := artifacts.Draft{FileID: id, Upload: artifacts.Upload{Name: id + ".pdf", Data: []byte(pdfText + id)}, For: to}
		before := f.Store.Dump()
		added, err := api.Add(ctx, draft)
		if err != nil {
			t.Fatal(err)
		}
		uses := file(t, api, id).Uses
		if len(uses) != 1 || uses[0].Target != to {
			t.Errorf("%s: the uses are %+v", to.Kind, uses)
		}
		if again, err := api.Add(ctx, draft); err != nil || again.Changed() {
			t.Errorf("%s: the second time %+v, %v", to.Kind, again, err)
		}
		undone, err := f.Undo(ctx, added)
		if err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
			t.Fatalf("%s: one undo leaves something behind: %v", to.Kind, err)
		}
		if _, err := f.Undo(ctx, undone); err != nil || len(file(t, api, id).Uses) != 1 {
			t.Errorf("%s: redo: %v", to.Kind, err)
		}
	}
	// A file that was added before it had a record gets one when the whole is tried again.
	add(t, api, "early", "early.pdf", "", pdfText)
	to := artifacts.Target{Kind: artifacts.ForAccount, RecordID: "ours"}
	if _, err := api.Add(ctx, artifacts.Draft{FileID: "early", Upload: artifacts.Upload{Name: "early.pdf", Data: []byte(pdfText)}, For: to}); err != nil || len(file(t, api, "early").Uses) != 1 {
		t.Errorf("a file that was there: %v", err)
	}
	// A refused target means no file.
	for _, to := range []artifacts.Target{{Kind: artifacts.ForGoal, RecordID: "ours"}, {Kind: artifacts.ForTransaction, RecordID: "gone"}, {RecordID: "ours"}} {
		before := f.Store.Dump()
		_, err := api.Add(ctx, artifacts.Draft{FileID: "refused", Upload: artifacts.Upload{Name: "a.pdf", Data: []byte(pdfText)}, For: to})
		if err == nil || !reflect.DeepEqual(f.Store.Dump(), before) {
			t.Errorf("%+v: something was kept, %v", to, err)
		}
	}
}

// TestRemoveIsAllOrNothing covers #605: a file that something uses is never deleted, and neither are the
// others that were chosen with it.
func TestRemoveIsAllOrNothing(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	for _, id := range []string{"free", "goal", "import"} {
		add(t, api, id, id+".pdf", "", pdfText)
	}
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", GoalImageArtifactID: "goal", TargetAmount: money.New(100, "USD"), CurrentAmount: money.New(0, "USD")})
	f.Store.Write(t, "appkv", "cashflux:import:may", `{"id":"may","fileId":"import"}`)
	ctx := t.Context()
	before := f.Store.Dump()
	_, err := api.Remove(ctx, []string{"free", "goal"})
	wantProblem(t, err, artifacts.ProblemInUse, "goal", "Trip")
	_, err = api.Remove(ctx, []string{"free", "import"})
	wantProblem(t, err, artifacts.ProblemInUseUnnamed, "import")
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refusal deleted something")
	}
	if _, err := api.Remove(ctx, []string{"free"}); err != nil {
		t.Error(err)
	}
}

func TestRemoveUsedTakesItsUsesAlong(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	add(t, api, "a", "a.pdf", "", pdfText)
	add(t, api, "other", "b.pdf", "", pdfText)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", GoalImageArtifactID: "a", GoalImageText: "Beach cabin", TargetAmount: money.New(100, "USD"), CurrentAmount: money.New(0, "USD")})
	ctx := t.Context()
	for _, to := range []artifacts.Target{{Kind: artifacts.ForTransaction, RecordID: "pay-mine"}, {Kind: artifacts.ForAccount, RecordID: "ours"}} {
		for _, id := range []string{"a", "other"} {
			if _, err := api.Attach(ctx, id, to); err != nil {
				t.Fatal(err)
			}
		}
	}
	before := file(t, api, "a")
	if !before.CanRemoveUsed || before.CanRemove || len(before.Uses) != 3 {
		t.Fatalf("got %+v", before)
	}
	var known []artifacts.Target
	for _, use := range before.Uses {
		known = append(known, use.Target)
	}
	if _, err := api.RemoveUsed(ctx, "a", known[1:]); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a use that nobody was shown: %v", err)
	}
	if !reflect.DeepEqual(file(t, api, "a"), before) {
		t.Error("a refusal changed something")
	}
	receipt, err := api.RemoveUsed(ctx, "a", known)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.File(ctx, "a"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("the file is still there: %v", err)
	}
	if left := file(t, api, "other"); len(left.Uses) != 2 {
		t.Errorf("another file lost its uses: %+v", left.Uses)
	}
	if goals := kerneltest.All(t, f, kernel.Goals); len(goals) != 1 || goals[0].GoalImageArtifactID != "" || goals[0].GoalImageText != "" {
		t.Errorf("after remove, goal photo fields = %+v", goals)
	}
	if _, err := f.Undo(ctx, receipt); err != nil {
		t.Fatal(err)
	}
	if back := file(t, api, "a"); back.State != artifacts.Here || !reflect.DeepEqual(back.Uses, before.Uses) {
		t.Errorf("after undo: %+v", back)
	}
	if goals := kerneltest.All(t, f, kernel.Goals); len(goals) != 1 || goals[0].GoalImageArtifactID != "a" || goals[0].GoalImageText != "Beach cabin" {
		t.Errorf("after undo, goal photo fields = %+v", goals)
	}
}

func TestRemoveUsedIsRefused(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	for _, id := range []string{"import", "hidden", "free"} {
		add(t, api, id, id+".pdf", "", pdfText)
	}
	ctx := t.Context()
	ours := artifacts.Target{Kind: artifacts.ForAccount, RecordID: "ours"}
	for _, id := range []string{"import", "hidden"} {
		if _, err := api.Attach(ctx, id, ours); err != nil {
			t.Fatal(err)
		}
	}
	f.Store.Write(t, "appkv", "cashflux:import:may", `{"id":"may","fileId":"import"}`)
	useElsewhere(t, f, "hidden")
	before := f.Store.Dump()
	for id, code := range map[string]string{"import": artifacts.ProblemInUseUnnamed, "hidden": artifacts.ProblemInUseHidden} {
		if file(t, api, id).CanRemoveUsed {
			t.Errorf("%s: the page would offer it", id)
		}
		_, err := api.RemoveUsed(ctx, id, []artifacts.Target{ours})
		wantProblem(t, err, code, id)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refusal changed something")
	}
	if file(t, api, "free").CanRemoveUsed {
		t.Error("a file without uses has nothing to be taken off")
	}
	if _, err := api.RemoveUsed(ctx, "free", nil); err != nil {
		t.Error(err)
	}
}

func TestKindsAndUnused(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	add(t, api, "p", "p.pdf", "", pdfText)
	add(t, api, "q", "q.pdf", "", pdfText)
	add(t, api, "i", "i.png", "image/png", pngText)
	if _, err := api.Attach(t.Context(), "p", artifacts.Target{Kind: artifacts.ForAccount, RecordID: "ours"}); err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[artifacts.Kind][]string{artifacts.PDF: {"p", "q"}, artifacts.Picture: {"i"}, artifacts.Sheet: nil, "": {"i", "p", "q"}, "nonsense": {"i", "p", "q"}} {
		got := page(t, api, artifacts.View{Kind: kind})
		if ids := slices.Sorted(slices.Values(got.IDs)); !slices.Equal(ids, want) || got.Found != len(want) || got.Opening.Files != 3 {
			t.Errorf("%q: got %v of %d", kind, ids, got.Opening.Files)
		}
	}
	largest := []artifacts.KindSpace{{Kind: artifacts.PDF, Files: 2, Bytes: int64(2 * len(pdfText))}, {Kind: artifacts.Picture, Files: 1, Bytes: int64(len(pngText))}}
	if got := page(t, api, artifacts.View{}).Space.Kinds; !slices.Equal(got, largest) {
		t.Errorf("the largest kind first: got %+v", got)
	}
	unused := page(t, api, artifacts.View{Show: artifacts.ShowUnused})
	if unused.Found != 2 || unused.Opening.Unused != 2 || unused.Opening.UnusedBytes != int64(len(pdfText)+len(pngText)) {
		t.Errorf("got %+v", unused.Opening)
	}
	useElsewhere(t, f, "p", "i")
	if got := page(t, api, artifacts.View{}); got.Opening.Unused != 1 {
		t.Errorf("a use that is hidden does not count: %+v", got.Opening)
	}
}

func TestRename(t *testing.T) {
	f, _, api := start(t)
	add(t, api, "a", "a.pdf", "", pdfText)
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "old", Name: "photo.jpg", Kind: "image", MIME: "image/jpeg"})
	stamp := file(t, api, "a").Stamp
	_, err := api.Rename(t.Context(), "a", "  ", stamp)
	wantProblem(t, err, artifacts.ProblemName)
	if _, err := api.Rename(t.Context(), "a", " Lease ", stamp); err != nil {
		t.Fatal(err)
	}
	if got := file(t, api, "a"); got.Name != "Lease" || got.FileName != "a.pdf" {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Rename(t.Context(), "a", "Other", stamp); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a file that changed: %v", err)
	}
	if _, err := api.Rename(t.Context(), "old", "Beach", file(t, api, "old").Stamp); err != nil {
		t.Fatal(err)
	}
	if got := file(t, api, "old"); got.Name != "Beach" || got.FileName != "photo.jpg" {
		t.Errorf("got %+v", got)
	}
}

func TestViewersOnlyRead(t *testing.T) {
	f, files, api := start(t)
	household(t, f)
	add(t, api, "a", "a.pdf", "", pdfText)
	files.Lose("a")
	f.Identity.Become(domain.RoleViewer)
	if got := page(t, api, artifacts.View{}); got.CanEdit || got.Groups[0].Rows[0].CanRemove {
		t.Errorf("got %+v", got)
	}
	ours := artifacts.Target{Kind: artifacts.ForAccount, RecordID: "ours"}
	for name, call := range map[string]func() error{
		"Add": func() error {
			_, err := api.Add(t.Context(), artifacts.Draft{FileID: "b", Upload: artifacts.Upload{Name: "b.pdf", Data: []byte(pdfText)}})
			return err
		},
		"Restore": func() error {
			_, err := api.Restore(t.Context(), "a", artifacts.Upload{Name: "b.pdf", Data: []byte(pdfText)})
			return err
		},
		"Rename":     func() error { _, err := api.Rename(t.Context(), "a", "b", file(t, api, "a").Stamp); return err },
		"Attach":     func() error { _, err := api.Attach(t.Context(), "a", ours); return err },
		"Detach":     func() error { _, err := api.Detach(t.Context(), "a", ours); return err },
		"Remove":     func() error { _, err := api.Remove(t.Context(), []string{"a"}); return err },
		"RemoveUsed": func() error { _, err := api.RemoveUsed(t.Context(), "a", nil); return err },
	} {
		if err := call(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if len(files.IDs()) != 0 {
		t.Errorf("a viewer left contents behind: %v", files.IDs())
	}
}

func TestListing(t *testing.T) {
	f, _, api := start(t)
	at := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 9, 0, 0, 0, time.UTC) }
	record := func(id, name string, created time.Time, size int) domain.Artifact {
		return domain.Artifact{ID: id, Name: name, Kind: "document", Bytes: bytes.Repeat([]byte("x"), size), CreatedAt: created}
	}
	kerneltest.Seed(t, f, kernel.Artifacts, record("1", "Émile's lease", at(time.March, 3), 5), record("2", "beta", at(time.March, 1), 9), record("3", "Alpha", at(time.January, 9), 7), record("4", "Undated", time.Time{}, 1))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "b", Name: "Harbor", Currency: "USD", DocRefs: []domain.AccountDocRef{{ArtifactID: "2", ExpiresAt: day(time.April, 17)}}},
		domain.Account{ID: "c", Name: "Lake", Currency: "USD", DocRefs: []domain.AccountDocRef{{ArtifactID: "3", ExpiresAt: day(time.March, 17)}, {ArtifactID: "2", ExpiresAt: day(time.March, 18)}}})
	got := page(t, api, artifacts.View{Limit: 2})
	if !slices.Equal(got.IDs, []string{"1", "2", "3", "4"}) || got.Found != 4 || got.Left != 2 || len(got.Groups) != 1 || !got.Groups[0].Month.Equal(day(time.March, 1)) || got.Groups[0].Count != 2 {
		t.Errorf("newest first: %+v", got)
	}
	if got.Opening.Bytes != 22 || len(got.Space.Kinds) != 1 || got.Space.Kinds[0] != (artifacts.KindSpace{Kind: artifacts.Other, Files: 4, Bytes: 22}) {
		t.Errorf("got %+v, %+v", got.Opening, got.Space)
	}
	got = page(t, api, artifacts.View{})
	if len(got.Groups) != 3 || !got.Groups[2].Month.IsZero() {
		t.Errorf("the groups are %+v", got.Groups)
	}
	rows := got.Groups[0].Rows
	if !rows[1].Soon || rows[1].Over || !rows[1].Until.Equal(day(time.March, 18)) || rows[1].MoreUses != 1 {
		t.Errorf("a paper that runs out today: %+v", rows[1])
	}
	if late := got.Groups[1].Rows[0]; !late.Over || late.Soon || !late.Until.Equal(day(time.March, 17)) {
		t.Errorf("a paper that ran out: %+v", late)
	}
	for _, c := range []struct {
		view artifacts.View
		want string
	}{
		{artifacts.View{Sort: artifacts.SortName}, "3 2 1 4"},
		{artifacts.View{Sort: artifacts.SortSize}, "2 3 1 4"},
		{artifacts.View{Search: "EMILE lea"}, "1"},
		{artifacts.View{Search: "harbor"}, "2"},
		{artifacts.View{Search: "harbor lease"}, ""},
		{artifacts.View{Show: artifacts.ShowAccounts}, "2 3"},
		{artifacts.View{Show: artifacts.ShowUnused}, "1 4"},
		{artifacts.View{Show: artifacts.ShowPages}, ""},
		{artifacts.View{Show: "x", Sort: "x"}, "1 2 3 4"},
	} {
		if got := strings.Join(page(t, api, c.view).IDs, " "); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.view, got, c.want)
		}
	}
}

// Regression test for #857: newly uploaded files with lexicographically larger
// IDs must still appear first in the default newest-first listing.
func TestListingPlacesNewestFirstRegardlessOfID(t *testing.T) {
	f, _, api := start(t)
	base := time.Date(2026, time.April, 1, 12, 0, 0, 0, time.UTC)
	for i := range 25 {
		kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{
			ID:        "art-" + string(rune('a'+i/26)) + string(rune('a'+i%26)),
			Name:      "older.png",
			Kind:      "image",
			Bytes:     []byte{1},
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{
		ID:        "ffff-newest",
		Name:      "erase-first-workspace.png",
		Kind:      "image",
		Bytes:     []byte{1},
		CreatedAt: base.Add(24 * time.Hour),
	})
	got := page(t, api, artifacts.View{})
	if len(got.IDs) == 0 || got.IDs[0] != "ffff-newest" {
		t.Fatalf("first ID = %v, want ffff-newest first", got.IDs)
	}
	if len(got.Groups) == 0 || len(got.Groups[0].Rows) == 0 || got.Groups[0].Rows[0].ID != "ffff-newest" {
		t.Fatalf("first visible row = %+v, want ffff-newest", got.Groups)
	}
}

// A payment can name a file that is gone, or none. Neither is a file.
func TestNoFiles(t *testing.T) {
	f, _, api := start(t)
	household(t, f)
	pay := kerneltest.All(t, f, kernel.Transactions)[0]
	pay.Attachments = []domain.AttachmentRef{{ArtifactID: "gone"}, {}}
	kerneltest.Seed(t, f, kernel.Transactions, pay)
	got := page(t, api, artifacts.View{})
	if got.Opening != (artifacts.Opening{}) || len(got.IDs)+len(got.Groups)+len(got.Alerts)+len(got.Space.Kinds)+got.Found+got.Left != 0 {
		t.Errorf("without files: %+v", got)
	}
}

// Without the store, sizes are what the records say. A record from elsewhere can say anything, and the
// sum must still be one.
func TestSizesThatRecordsState(t *testing.T) {
	f := kerneltest.New(t)
	api := artifacts.New(f.Kernel)
	const wide = math.MaxInt32 + 1
	record := func(id string, size int) domain.Artifact {
		return domain.Artifact{ID: id, Name: id, Kind: "document", Size: size}
	}
	kerneltest.Seed(t, f, kernel.Artifacts, record("a", wide), record("b", wide), record("c", -5))
	if got := page(t, api, artifacts.View{}); got.Opening.Bytes != 2*wide || got.Space.Kinds[0].Bytes != 2*wide {
		t.Errorf("wide sizes: %+v, %+v", got.Opening, got.Space)
	}
	kerneltest.Seed(t, f, kernel.Artifacts, record("d", math.MaxInt), record("e", math.MaxInt))
	if got := page(t, api, artifacts.View{}); got.Opening.Bytes <= 2*wide || got.Space.Kinds[0].Bytes != got.Opening.Bytes {
		t.Errorf("impossible sizes: %+v, %+v", got.Opening, got.Space)
	}
}

func TestSpace(t *testing.T) {
	_, files, api := start(t)
	add(t, api, "a", "a.pdf", "", "%PDF-"+strings.Repeat("x", 86))
	for _, c := range []struct {
		allowed int64
		want    string
	}{{0, "0 false 0"}, {100_000, "1 false 0"}, {101, "90 true 1"}, {102, "89 false 0"}, {91, "100 true 1"}, {50, "100 true 1"}} {
		files.Allow(c.allowed)
		got := page(t, api, artifacts.View{})
		if out := fmt.Sprint(got.Space.Percent, got.Space.Nearly, len(got.Alerts)); out != c.want {
			t.Errorf("%d allowed: got %s, want %s", c.allowed, out, c.want)
		}
	}
	files.Fail("Room", errors.New("no answer"))
	if got := page(t, api, artifacts.View{}); got.Space.Allowed != 0 {
		t.Errorf("got %+v", got.Space)
	}
}

func TestFileSkipsRereadForCheckedPicture(t *testing.T) {
	_, files, api := start(t)
	add(t, api, "pic", "receipt.png", "image/png", pngText)
	page(t, api, artifacts.View{})

	files.Fail("Get", errors.New("unexpected reread"))
	got := file(t, api, "pic")
	if got.State != artifacts.Here || got.Bytes != int64(len(pngText)) {
		t.Fatalf("got state=%v bytes=%d, want Here %d", got.State, got.Bytes, len(pngText))
	}
	files.Fail("Get", nil)
}

// After a restore the contents are in the record for a while. They are what the file has, whatever the
// store has under the same ID.
func TestContentsInTheRecordComeFirst(t *testing.T) {
	for name, set := range map[string]func(*kerneltest.Files){
		"nothing": func(*kerneltest.Files) {},
		"others":  func(files *kerneltest.Files) { files.KeepEarlier("a", "application/pdf", []byte("%PDF-1.7 another")) },
		"damaged": func(files *kerneltest.Files) {
			files.KeepEarlier("a", "application/pdf", []byte(pdfText))
			files.Damage(t, "a")
		},
	} {
		f, files, api := start(t)
		kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "a", Name: "Lease", Kind: "pdf", File: "lease.pdf", MIME: "application/pdf", Bytes: []byte(pdfText)})
		set(files)
		for range 2 { // the first reading tells the shelf what the store has
			if got, err := api.Contents(t.Context(), "a"); err != nil || string(got.Data) != pdfText {
				t.Errorf("%s in the store: it opens as %q, %v", name, got.Data, err)
			}
			if got := file(t, api, "a"); got.State != artifacts.Here || got.Bytes != int64(len(pdfText)) {
				t.Errorf("%s in the store: %+v", name, got)
			}
		}
	}
}
