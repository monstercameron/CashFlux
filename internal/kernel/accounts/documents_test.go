// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/docfile"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

var renewal = accounts.RenewalTask{Title: func(document string) string { return "Renew: " + document }, Notes: "Soon."}

func pdf(accountID, fileID string, renews time.Time) accounts.DocumentDraft {
	return accounts.DocumentDraft{
		AccountID: accountID, FileID: fileID, Name: fileID + ".pdf", MIME: "Application/PDF", Data: []byte("%PDF-1.4"),
		Label: " Policy ", Renews: renews,
	}
}

func TestAttachDocument(t *testing.T) {
	f, api := household(t)
	if _, err := api.AttachDocument(t.Context(), pdf("spare", "policy", day(30).Add(5*time.Hour)), renewal); err != nil {
		t.Fatal(err)
	}
	ref := domain.AccountDocRef{ArtifactID: "policy", Label: "Policy", AttachedAt: kerneltest.Now, ExpiresAt: day(30)}
	got := record(t, f, kernel.Accounts, "spare").DocRefs
	if len(got) != 1 || !got[0].AttachedAt.Equal(ref.AttachedAt) || got[0].Label != ref.Label || !got[0].ExpiresAt.Equal(ref.ExpiresAt) {
		t.Errorf("reference %+v", got)
	}
	file := record(t, f, kernel.Artifacts, "policy")
	if string(file.Bytes) != "%PDF-1.4" || file.Size != 8 || file.MIME != "application/pdf" || file.Kind != "document" {
		t.Errorf("file %+v", file)
	}
	tasks := kerneltest.All(t, f, kernel.Tasks)
	if len(tasks) != 1 || tasks[0].Title != "Renew: Policy" || tasks[0].Notes != "Soon." || !tasks[0].Due.Equal(day(30)) || tasks[0].RelatedID != "spare" {
		t.Errorf("tasks %+v", tasks)
	}

	scan := pdf("spare", "scan", time.Time{})
	scan.Label, scan.Kept = "", true
	if _, err := api.AttachDocument(t.Context(), scan, renewal); err != nil {
		t.Fatal(err)
	}
	if file := record(t, f, kernel.Artifacts, "scan"); len(file.Bytes) != 0 || file.Size != 8 {
		t.Errorf("the contents are in the file store, but the record has %+v", file)
	}
	view, err := api.Documents(t.Context(), "spare")
	if err != nil || !view.CanEdit || len(view.Rows) != 2 {
		t.Fatalf("got %+v, %v", view, err)
	}
	for _, row := range view.Rows {
		if want := map[string]string{"policy": "Policy", "scan": "scan.pdf"}[row.FileID]; row.Name != want || !row.CanOpen {
			t.Errorf("row %+v, want the name %q", row, want)
		}
		if today := f.Kernel.Today(); !row.FiledOn.Equal(today) { // in the evening west of UTC it was tomorrow
			t.Errorf("%s was filed on %v, want today, %v", row.Name, row.FiledOn, today)
		}
	}
}

// Where the device keeps files, the contents go there and not into the record.
func TestAttachDocumentKeepsTheContentsOnTheDevice(t *testing.T) {
	files := &kerneltest.Files{}
	f, api := household(t, kerneltest.WithFiles(files))
	if _, err := api.AttachDocument(t.Context(), pdf("nope", "lost", time.Time{}), renewal); !errors.Is(err, kernel.ErrNotFound) || len(files.IDs()) != 0 {
		t.Errorf("without its account: %v, kept %v", err, files.IDs())
	}
	for range 2 { // the second press changes nothing
		if _, err := api.AttachDocument(t.Context(), pdf("spare", "policy", day(30)), renewal); err != nil {
			t.Fatal(err)
		}
	}
	kept, err := files.Get(t.Context(), "policy")
	if err != nil || string(kept.Data) != "%PDF-1.4" || kept.MIME != "application/pdf" {
		t.Errorf("kept %+v, %v", kept, err)
	}
	if file := record(t, f, kernel.Artifacts, "policy"); len(file.Bytes) != 0 || file.Size != 8 || file.Digest == "" || len(record(t, f, kernel.Accounts, "spare").DocRefs) != 1 {
		t.Errorf("file %+v", file)
	}
	files.Allow(1)
	_, err = api.AttachDocument(t.Context(), pdf("spare", "second", time.Time{}), renewal)
	wantProblems(t, err, accounts.ProblemFileNoRoom)
}

func TestAttachDocumentRefusesFiles(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	for code, change := range map[string]func(*accounts.DocumentDraft){
		accounts.ProblemFileEmpty:    func(d *accounts.DocumentDraft) { d.Data = nil },
		accounts.ProblemFileTooLarge: func(d *accounts.DocumentDraft) { d.Data = make([]byte, docfile.MaxBytes+1) },
		accounts.ProblemFileUnnamed:  func(d *accounts.DocumentDraft) { d.Name = " " },
		accounts.ProblemFileType:     func(d *accounts.DocumentDraft) { d.Data = []byte(strings.Repeat(" ", 600) + "<svg/>") },
	} {
		draft := pdf("spare", "policy", day(30))
		change(&draft)
		_, err := api.AttachDocument(t.Context(), draft, renewal)
		wantProblems(t, err, code)
	}
	if _, err := api.AttachDocument(t.Context(), pdf("nope", "policy", day(30)), renewal); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused file left something behind")
	}
}

// A program renamed to .pdf, or a picture whose bytes do not begin as its kind does, is refused
// with the same problem as other wrong files and leaves the store untouched.
func TestAttachDocumentRefusesWrongFileHeaders(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	for _, tc := range []struct {
		name, mime string
		data       []byte
	}{
		{"prog.pdf", "application/pdf", []byte("MZ\x90\x00\x03\x00")},
		{"prog.pdf", "", []byte("MZ\x90\x00\x03\x00")},
		{"fake.png", "image/png", jpeg},
		{"fake.jpg", "image/jpeg", png},
		{"fake.webp", "image/webp", png},
	} {
		draft := accounts.DocumentDraft{AccountID: "spare", FileID: "bad", Name: tc.name, MIME: tc.mime, Data: tc.data}
		_, err := api.AttachDocument(t.Context(), draft, renewal)
		wantProblems(t, err, accounts.ProblemFileType)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused file left something behind")
	}
}

func TestRemoveDocumentKeepsAFileThatIsStillUsed(t *testing.T) {
	ref := []domain.AccountDocRef{{ArtifactID: "title", Label: "Title"}}
	for name, use := range map[string]func(*kerneltest.Fixture){
		"": func(*kerneltest.Fixture) {},
		"another account": func(f *kerneltest.Fixture) {
			boat := asset("boat", "Boat", domain.TypeOther)
			boat.DocRefs = ref
			kerneltest.Seed(t, f, kernel.Accounts, boat)
		},
		"a transaction": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "r", AccountID: "checking", Amount: usd(-1_00), Attachments: []domain.AttachmentRef{{ArtifactID: "title"}}})
		},
		"an import": func(f *kerneltest.Fixture) {
			f.Store.Write(t, "appkv", "cashflux:import:may", `{"id":"may","fileId":"title"}`)
		},
		"a page": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "p", Widgets: []domain.PageWidget{{ID: "w", Binding: domain.WidgetBinding{ArtifactID: "title"}}}})
		},
	} {
		f, api := organised(t)
		use(f)
		_, err := api.RemoveDocument(t.Context(), "held", "title", renewal)
		if there := exists(t, f, kernel.Artifacts, "title"); err != nil || there != (name != "") {
			t.Errorf("used by %q: still there %t, %v", name, there, err)
		}
		if refs := record(t, f, kernel.Accounts, "held").DocRefs; len(refs) != 0 {
			t.Errorf("used by %q: still filed: %+v", name, refs)
		}
	}
	_, api := organised(t)
	if _, err := api.RemoveDocument(t.Context(), "spare", "title", renewal); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := api.RemoveDocument(t.Context(), "nope", "title", renewal); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := api.Documents(t.Context(), "nope"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

// A document that is renewed every year gets a reminder every year. Before, only the first one came.
func TestEveryRenewalIsRemindedOf(t *testing.T) {
	f, api := household(t)
	open := func() (due []string) {
		for _, task := range kerneltest.All(t, f, kernel.Tasks) {
			if task.Status == domain.StatusOpen {
				due = append(due, task.Due.Format(time.DateOnly))
			}
		}
		return due
	}
	attach := func(id string, renews time.Time) {
		t.Helper()
		if _, err := api.AttachDocument(t.Context(), pdf("spare", id, renews), renewal); err != nil {
			t.Fatal(err)
		}
	}
	attach("first", day(30))
	if got := open(); !reflect.DeepEqual(got, []string{"2026-03-30"}) {
		t.Fatalf("open reminders %v", got)
	}
	f.Clock.Set(kerneltest.Now.AddDate(0, 0, 1))
	attach("second", day(30).AddDate(1, 0, 0))
	if got := open(); len(got) != 0 {
		t.Fatalf("the document was renewed, but the reminder is still open: %v", got)
	}
	f.Clock.Set(kerneltest.Now.AddDate(1, 0, 0))
	if _, err := api.RemindOfRenewals(t.Context(), renewal); err != nil {
		t.Fatal(err)
	}
	if got := open(); !reflect.DeepEqual(got, []string{"2027-03-30"}) {
		t.Errorf("a year later: open reminders %v", got)
	}
}

// A document whose file is lost stays on the list, and is not offered to be opened.
func TestADocumentWithoutItsFileCannotBeOpened(t *testing.T) {
	f, api := household(t)
	spare := record(t, f, kernel.Accounts, "spare")
	files := map[string]domain.Artifact{
		"here": {ID: "here", Bytes: []byte("%PDF")}, "elsewhere": {ID: "elsewhere", Size: 4}, "stored": {ID: "stored", BlobRef: &domain.BlobRef{}}, "empty": {ID: "empty"},
	}
	for id, file := range files {
		spare.DocRefs = append(spare.DocRefs, domain.AccountDocRef{ArtifactID: id})
		kerneltest.Seed(t, f, kernel.Artifacts, file)
	}
	spare.DocRefs = append(spare.DocRefs, domain.AccountDocRef{ArtifactID: "gone"})
	kerneltest.Seed(t, f, kernel.Accounts, spare)
	view, err := api.Documents(t.Context(), "spare")
	if err != nil || len(view.Rows) != 5 {
		t.Fatalf("got %+v, %v", view, err)
	}
	for _, row := range view.Rows {
		if want := row.FileID != "empty" && row.FileID != "gone"; row.CanOpen != want {
			t.Errorf("%s can be opened: %v", row.FileID, row.CanOpen)
		}
	}
}
