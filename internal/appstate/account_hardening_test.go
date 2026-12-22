// SPDX-License-Identifier: MIT

package appstate

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

func hardeningCard(id string, sign domain.LiabilitySign) domain.Account {
	return domain.Account{ID: id, Name: id, Currency: "USD", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, LiabilitySign: sign}
}

func bookedBalance(t *testing.T, app *App, id string) int64 {
	t.Helper()
	ac, ok := app.findAccount(id)
	if !ok {
		t.Fatalf("account %q missing", id)
	}
	bal, err := ledger.Balance(ac, app.Transactions())
	if err != nil {
		t.Fatal(err)
	}
	return bal.Amount
}

func TestTransfersRefuseArchivedAccounts(t *testing.T) {
	app := newApp(t, false)
	for _, id := range []string{"a", "b"} {
		if err := app.PutAccount(refsAccount(id)); err != nil {
			t.Fatal(err)
		}
	}
	b := storedAccount(app, "b")
	b.Archived = true
	if err := app.PutAccount(b); err != nil {
		t.Fatal(err)
	}
	p := TransferParams{FromAccountID: "a", ToAccountID: "b", AmountMinor: 100}
	if _, _, err := app.CreateTransferPair(p); err == nil {
		t.Error("CreateTransferPair accepted an archived account")
	}
	if n := len(app.Transactions()); n != 0 {
		t.Errorf("%d transactions posted", n)
	}
}

func TestAttachAccountDocumentRefusesScriptCapableAndOversizeFiles(t *testing.T) {
	app := newTestAppAt(t, time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC))
	ac := docTestAccount(t, app)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)
	refused := []struct {
		name string
		in   AccountDocumentInput
	}{
		{"html with a charset", AccountDocumentInput{Name: "a.pdf", MIME: "text/html; charset=utf-8", Data: []byte("x")}},
		{"svg with parameters", AccountDocumentInput{Name: "a.png", MIME: "image/svg+xml;charset=utf-8", Data: []byte("x")}},
		{"upper-case svg", AccountDocumentInput{Name: "a.svg", MIME: "IMAGE/SVG+XML", Data: []byte("x")}},
		{"text javascript", AccountDocumentInput{Name: "a.txt", MIME: "text/javascript", Data: []byte("x")}},
		{"application javascript", AccountDocumentInput{Name: "a.txt", MIME: "application/javascript", Data: []byte("x")}},
		{"xslt", AccountDocumentInput{Name: "a.txt", MIME: "application/xslt+xml", Data: []byte("x")}},
		{"text xsl", AccountDocumentInput{Name: "a.txt", MIME: "text/xsl", Data: []byte("x")}},
		{"xhtml", AccountDocumentInput{Name: "a.txt", MIME: "application/xhtml+xml", Data: []byte("x")}},
		{"blank type but a .svg name", AccountDocumentInput{Name: "logo.SVG", Data: []byte("x")}},
		{"spoofed pdf type but a .html name", AccountDocumentInput{Name: "page.html", MIME: "application/pdf", Data: []byte("x")}},
		{"trailing dot hides the extension", AccountDocumentInput{Name: "page.htm.", MIME: "application/pdf", Data: []byte("x")}},
		{"png type with svg bytes", AccountDocumentInput{Name: "a.png", MIME: "image/png", Data: svg}},
		{"pdf type with html bytes", AccountDocumentInput{Name: "a.pdf", MIME: "application/pdf", Data: []byte("\n  <!DOCTYPE html><html></html>")}},
		{"unknown image subtype", AccountDocumentInput{Name: "a.png", MIME: "image/x-evil", Data: []byte("x")}},
		{"malformed type", AccountDocumentInput{Name: "a.pdf", MIME: "not a/type;;=", Data: []byte("x")}},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			if err := app.AttachAccountDocument(ac.ID, tt.in); !errors.Is(err, ErrUnsupportedDocType) {
				t.Fatalf("AttachAccountDocument = %v, want ErrUnsupportedDocType", err)
			}
		})
	}
	if err := app.AttachAccountDocument(ac.ID, AccountDocumentInput{Name: "a.pdf", MIME: "application/pdf"}); !errors.Is(err, ErrDocumentEmpty) {
		t.Errorf("empty file = %v, want ErrDocumentEmpty", err)
	}
	big := bytes.Repeat([]byte{'a'}, MaxAccountDocumentBytes+1)
	if err := app.AttachAccountDocument(ac.ID, AccountDocumentInput{Name: "a.pdf", MIME: "application/pdf", Data: big}); !errors.Is(err, ErrDocumentTooLarge) {
		t.Errorf("oversize file = %v, want ErrDocumentTooLarge", err)
	}
	if n := len(app.Artifacts()); n != 0 {
		t.Fatalf("%d artifacts stored by refused attachments", n)
	}

	accepted := []struct {
		name, mime, wantMIME, wantKind string
	}{
		{"scan.png", "IMAGE/PNG", "image/png", "image"},
		{"scan.jpg", "image/jpeg; q=1", "image/jpeg", "image"},
		{"policy.pdf", "Application/PDF", "application/pdf", "document"},
		{"letter.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document"},
		{"notes.bin", "", "", "document"},
	}
	for _, tt := range accepted {
		if err := app.AttachAccountDocument(ac.ID, AccountDocumentInput{Name: tt.name, MIME: tt.mime, Data: acceptedDocBytes(tt.name)}); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
	}
	got := map[string]domain.Artifact{}
	for _, art := range app.Artifacts() {
		got[art.Name] = art
	}
	for _, tt := range accepted {
		art := got[tt.name]
		if art.MIME != tt.wantMIME || art.Kind != tt.wantKind {
			t.Errorf("%s stored as kind %q type %q, want %q %q", tt.name, art.Kind, art.MIME, tt.wantKind, tt.wantMIME)
		}
	}
}

// acceptedDocBytes returns file bytes that suit the file name: raster magic for images, a PDF header otherwise.
func acceptedDocBytes(name string) []byte {
	switch {
	case strings.HasSuffix(name, ".png"):
		return pngTestBytes
	case strings.HasSuffix(name, ".jpg"):
		return jpegTestBytes
	}
	return []byte("%PDF-1.4 data")
}

func TestAccountMethodsOnAMissingAppReturnAnError(t *testing.T) {
	var app *App
	calls := map[string]func() error{
		"PutAccount":       func() error { return app.PutAccount(refsAccount("a")) },
		"SetDefaultMember": func() error { return app.SetDefaultMember("m") },
		"Transfer": func() error {
			_, _, err := app.CreateTransferPair(TransferParams{FromAccountID: "a", ToAccountID: "b", AmountMinor: 1})
			return err
		},
		"Attach": func() error {
			return app.AttachAccountDocument("a", AccountDocumentInput{Name: "a.pdf", MIME: "application/pdf", Data: []byte("x")})
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(); !errors.Is(err, ErrDurabilityUnavailable) {
				t.Fatalf("err = %v, want ErrDurabilityUnavailable", err)
			}
		})
	}
}
