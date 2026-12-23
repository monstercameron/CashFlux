// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package artifacts_test

import (
	"bytes"
	"cmp"
	"context"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// examples is a small household with files of every kind and in every state, so that a test of the page
// says only what it is about.
func examples() artifacts.API { return &example{files: exampleFiles()} }

// example checks little: the sentences in the contract are for the kernel to keep.
type example struct {
	mu      sync.Mutex
	files   []artifacts.File
	refresh func()
}

const mb = 1 << 20

func exampleDay(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

var exampleToday = exampleDay(time.December, 19)

// file describes an example. Missing parts are the usual ones.
func file(id, name, fileName string, kind artifacts.Kind, bytes int64, added time.Time, uses ...artifacts.Use) artifacts.File {
	return artifacts.File{FileName: fileName, Uses: uses, Row: artifacts.Row{
		ID: id, Name: name, Kind: kind, State: artifacts.Here, Bytes: bytes, Added: added,
	}}
}

func paid(id, name, account string, cents int64, currency string, day time.Time) artifacts.Use {
	amount := money.New(cents, currency)
	return artifacts.Use{Target: artifacts.Target{Kind: artifacts.ForTransaction, RecordID: id}, Name: name, Account: account, Amount: &amount, Day: day, CanDetach: true}
}

func keptWith(id, name string, day, until time.Time) artifacts.Use {
	return artifacts.Use{Target: artifacts.Target{Kind: artifacts.ForAccount, RecordID: id}, Name: name, Day: day, Until: until, CanDetach: true}
}

func usedBy(kind artifacts.UseKind, id, name, slug string, day time.Time) artifacts.Use {
	return artifacts.Use{Target: artifacts.Target{Kind: kind, RecordID: id}, Name: name, Slug: slug, Day: day}
}

func exampleFiles() []artifacts.File {
	const card = "Everyday Card"
	market := paid("market", "Greenfield Market", card, -14280, "USD", exampleDay(time.June, 22))
	lease := file("lease", "Garage lease", "garage-lease.pdf", artifacts.PDF, 0, exampleDay(time.September, 30), keptWith("rent", "Harbor Checking", exampleDay(time.September, 30), exampleDay(time.November, 30)))
	lease.State, lease.Until, lease.Over = artifacts.Missing, exampleDay(time.November, 30), true
	warranty := file("warranty", "Washing machine warranty", "warranty.pdf", artifacts.PDF, 310_000, exampleDay(time.July, 8), paid("washer", "Northside Appliances", card, -74900, "USD", exampleDay(time.July, 8)))
	warranty.State = artifacts.Damaged
	insurance := file("insurance", "Home insurance", "home-insurance-2026.pdf", artifacts.PDF, 420_000, exampleDay(time.December, 3), keptWith("savings", "Joint Savings", exampleDay(time.December, 3), exampleDay(time.December, 31)))
	insurance.Until, insurance.Soon = exampleDay(time.December, 31), true
	statement := file("statement", "Harbor Checking November", "harbor-2026-11.csv", artifacts.Sheet, 48_000, exampleDay(time.December, 3), usedBy(artifacts.ForImport, "import-11", "", "", exampleDay(time.December, 3)))
	statement.Table = &artifacts.Table{Columns: []string{"Date", "Description", "Amount"}, Count: 312, Rows: [][]string{
		{"2026-11-02", "Greenfield Market", "-61.20"}, {"2026-11-03", "Rent, November", "-1850.00"}, {"2026-11-05", "Salary", "3420.00"}, {"2026-11-06", "City Transit", "-48.00"},
	}}
	hours := file("hours", "Side hustle hours", "hours.csv", artifacts.Sheet, 9_200, exampleDay(time.October, 2), usedBy(artifacts.ForPage, "side", "Side hustle", "side-hustle", time.Time{}))
	hours.CanImport = true
	hours.Table = &artifacts.Table{Columns: []string{"Month", "Hours", "Client"}, Count: 3, Rows: [][]string{{"July", "12", "Lumen"}, {"August", "9", "Lumen"}, {"September", "21", "Ferry & Sons"}}}
	files := []artifacts.File{
		file("photo", "IMG_2231", "IMG_2231.jpg", artifacts.Picture, 34*mb/10, exampleToday),
		file("market", "greenfield-receipt", "greenfield-receipt.jpg", artifacts.Picture, 12*mb/10, exampleDay(time.June, 22), market),
		file("deed", "Purchase contract for the apartment, signed copy with all annexes and the notary's letter", "contract-signed-final-2.pdf", artifacts.PDF, 187*mb/10, exampleDay(time.December, 11),
			paid("notary", "Hartwell & Osei Notaries", "Joint Savings", -128435000, "USD", exampleDay(time.December, 10)), keptWith("mortgage", "Home loan", exampleDay(time.December, 11), time.Time{}), market),
		file("ryokan", "Ryokan bill", "ryokan.heic", artifacts.Picture, 28*mb/10, exampleDay(time.November, 14), paid("ryokan", "Ryokan Asagiri", "Travel Card", -48500, "JPY", exampleDay(time.November, 12))),
		file("coast", "Coast", "coast.jpg", artifacts.Picture, 22*mb/10, exampleDay(time.October, 18), usedBy(artifacts.ForGoal, "portugal", "Portugal", "", time.Time{})),
		file("notes", "", "notes.txt", artifacts.Other, 1_800, exampleDay(time.August, 20)),
		insurance, statement, lease, hours, warranty,
	}
	for month := time.January; month <= time.November; month++ {
		day := exampleDay(month, 6)
		files = append(files, file("power-"+month.String(), "Power bill "+month.String(), "power.pdf", artifacts.PDF, 190_000, day, paid("power-"+month.String(), "City Power & Light", card, -8_340, "USD", day)))
	}
	return files
}

// row fills in what follows from the rest of a file.
func (e *example) row(f artifacts.File) artifacts.Row {
	f.Use, f.MoreUses, f.CanRemove = nil, max(len(f.Uses)-1, 0), len(f.Uses) == 0
	if len(f.Uses) > 0 {
		f.Use = &f.Uses[0]
	}
	return f.Row
}

func (e *example) Page(ctx context.Context, view artifacts.View) (artifacts.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	commits := design.Use(ctx).Commits // what the kernel would raise after a command
	e.refresh = func() { commits.Update(func(n uint64) uint64 { return n + 1 }) }
	page := artifacts.Page{Today: exampleToday, CanEdit: true, Space: artifacts.Space{Used: 96 * mb, Allowed: 2150 * mb, Percent: 4}}
	kinds := map[artifacts.Kind]artifacts.KindSpace{}
	var found []artifacts.Row
	for _, f := range e.files {
		page.Opening.Files++
		page.Opening.Bytes += f.Bytes
		if f.State != artifacts.Here {
			page.Opening.Broken++
		}
		if len(f.Uses) == 0 {
			page.Opening.Unused++
			page.Opening.UnusedBytes += f.Bytes
		}
		kinds[f.Kind] = artifacts.KindSpace{Kind: f.Kind, Files: kinds[f.Kind].Files + 1, Bytes: kinds[f.Kind].Bytes + f.Bytes}
		if matches(f, view) {
			found = append(found, e.row(f))
		}
	}
	order := []artifacts.Kind{artifacts.Picture, artifacts.PDF, artifacts.Sheet, artifacts.Other}
	slices.SortStableFunc(order, func(a, b artifacts.Kind) int { return cmp.Compare(kinds[b].Bytes, kinds[a].Bytes) })
	for _, kind := range order {
		if kinds[kind].Files > 0 {
			page.Space.Kinds = append(page.Space.Kinds, kinds[kind])
		}
	}
	if page.Opening.Broken > 0 {
		page.Alerts = []artifacts.Alert{{Kind: artifacts.AlertMissing, Count: page.Opening.Broken}}
	}
	slices.SortStableFunc(found, func(a, b artifacts.Row) int {
		switch view.Sort {
		case artifacts.SortName:
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		case artifacts.SortSize:
			return cmp.Compare(b.Bytes, a.Bytes)
		}
		return b.Added.Compare(a.Added)
	})
	page.Found, page.Left = len(found), max(len(found)-view.Limit, 0)
	for i, row := range found {
		page.IDs = append(page.IDs, row.ID)
		var month time.Time
		if view.Sort == artifacts.SortNewest {
			month = row.Added.AddDate(0, 0, 1-row.Added.Day())
		}
		if last := len(page.Groups) - 1; last < 0 || !page.Groups[last].Month.Equal(month) {
			if i >= view.Limit {
				continue
			}
			page.Groups = append(page.Groups, artifacts.Group{Month: month})
		}
		group := &page.Groups[len(page.Groups)-1]
		group.Count++
		if i < view.Limit {
			group.Rows = append(group.Rows, row)
		}
	}
	return page, nil
}

func matches(f artifacts.File, view artifacts.View) bool {
	text, shown := f.Name+" "+f.FileName, view.Show == artifacts.ShowAll
	for _, use := range f.Uses {
		text += " " + use.Name + " " + use.Account
		shown = shown || string(use.Kind) == string(view.Show)
	}
	shown = shown || view.Show == artifacts.ShowUnused && len(f.Uses) == 0 || view.Show == artifacts.ShowBroken && f.State != artifacts.Here
	return shown && (view.Kind == "" || view.Kind == f.Kind) && strings.Contains(strings.ToLower(text), strings.ToLower(view.Search))
}

// at returns the place of a file. Callers hold the lock.
func (e *example) at(fileID string) (int, error) {
	i := slices.IndexFunc(e.files, func(f artifacts.File) bool { return f.ID == fileID })
	if i < 0 {
		return 0, kernel.ErrNotFound
	}
	return i, nil
}

func (e *example) File(_ context.Context, fileID string) (artifacts.File, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	i, err := e.at(fileID)
	if err != nil {
		return artifacts.File{}, err
	}
	out := e.files[i]
	out.Row, out.Uses = e.row(out), slices.Clone(out.Uses)
	out.CanRemoveUsed = len(out.Uses) > 0 && !slices.ContainsFunc(out.Uses, func(use artifacts.Use) bool {
		return use.Kind != artifacts.ForTransaction && use.Kind != artifacts.ForAccount && use.Kind != artifacts.ForGoal
	})
	return out, nil
}

func (e *example) Contents(ctx context.Context, fileID string) (artifacts.Contents, error) {
	f, err := e.File(ctx, fileID)
	out := artifacts.Contents{Name: f.FileName, MIME: "text/plain", Data: []byte("This is a made-up file.")}
	if strings.HasSuffix(f.FileName, ".jpg") {
		out.MIME, out.Data = "image/png", exampleReceipt()
	}
	return out, err
}

// exampleReceipt draws a slip of paper with lines on it.
func exampleReceipt() []byte {
	slip := image.NewGray(image.Rect(0, 0, 240, 360))
	for y := range 360 {
		for x := range 240 {
			line := y > 40 && y%24 < 6 && (x > 24 && x < 60+(y*37)%90 || x > 180 && x < 216)
			slip.SetGray(x, y, color.Gray{Y: map[bool]uint8{true: 90, false: 245}[line]})
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, slip) // a buffer takes everything
	return out.Bytes()
}

func (e *example) Targets(context.Context, string) (artifacts.Targets, error) {
	groceries, washer := money.New(-6120, "USD"), money.New(-74900, "USD")
	return artifacts.Targets{
		Transactions: []artifacts.Choice{{ID: "groceries", Name: "Greenfield Market", Amount: &groceries, Day: exampleDay(time.December, 17)}, {ID: "washer", Name: "Northside Appliances", Amount: &washer, Day: exampleDay(time.July, 8)}},
		Accounts:     []artifacts.Choice{{ID: "rent", Name: "Harbor Checking"}, {ID: "savings", Name: "Joint Savings"}},
	}, nil
}

// change edits one file. The receipt is empty, because nothing here can be undone.
func (e *example) change(fileID string, do func(*artifacts.File)) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	i, err := e.at(fileID)
	if err == nil {
		do(&e.files[i])
		e.refresh()
	}
	return kernel.Receipt{}, err
}

func (e *example) Add(_ context.Context, draft artifacts.Draft) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	kind := artifacts.Other
	if strings.HasPrefix(draft.MIME, "image/") {
		kind = artifacts.Picture
	}
	name, _, _ := strings.Cut(draft.Name, ".")
	e.files = append(e.files, file(draft.FileID, name, draft.Name, kind, int64(len(draft.Data)), exampleToday))
	e.refresh()
	return kernel.Receipt{}, nil
}

func (e *example) Restore(_ context.Context, fileID string, upload artifacts.Upload) (kernel.Receipt, error) {
	return e.change(fileID, func(f *artifacts.File) { f.State, f.Bytes = artifacts.Here, int64(len(upload.Data)) })
}

func (e *example) Rename(_ context.Context, fileID, name string, _ kernel.Stamp) (kernel.Receipt, error) {
	if strings.TrimSpace(name) == "" {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "name", Code: artifacts.ProblemName}}}
	}
	return e.change(fileID, func(f *artifacts.File) { f.Name = strings.TrimSpace(name) })
}

func (e *example) Attach(ctx context.Context, fileID string, to artifacts.Target) (kernel.Receipt, error) {
	targets, _ := e.Targets(ctx, fileID)
	return e.change(fileID, func(f *artifacts.File) {
		for _, choice := range slices.Concat(targets.Transactions, targets.Accounts) {
			if choice.ID == to.RecordID {
				f.Uses = append(f.Uses, artifacts.Use{Target: to, Name: choice.Name, Amount: choice.Amount, Day: cmp.Or(choice.Day, exampleToday), CanDetach: true})
			}
		}
	})
}

func (e *example) AttachAll(ctx context.Context, fileIDs []string, to artifacts.Target) (kernel.Receipt, error) {
	for _, id := range fileIDs {
		if _, err := e.Attach(ctx, id, to); err != nil {
			return kernel.Receipt{}, err
		}
	}
	return kernel.Receipt{}, nil
}

func (e *example) Detach(_ context.Context, fileID string, from artifacts.Target) (kernel.Receipt, error) {
	return e.change(fileID, func(f *artifacts.File) {
		f.Uses = slices.DeleteFunc(slices.Clone(f.Uses), func(use artifacts.Use) bool { return use.Target == from })
	})
}

func (e *example) Remove(_ context.Context, fileIDs []string) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, f := range e.files {
		if slices.Contains(fileIDs, f.ID) && len(f.Uses) > 0 {
			return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Code: artifacts.ProblemInUse, Args: []any{f.Name, f.Uses[0].Name}}}}
		}
	}
	e.files = slices.DeleteFunc(e.files, func(f artifacts.File) bool { return slices.Contains(fileIDs, f.ID) })
	e.refresh()
	return kernel.Receipt{}, nil
}

func (e *example) RemoveUsed(_ context.Context, fileID string, known []artifacts.Target) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	i, err := e.at(fileID)
	if err != nil {
		return kernel.Receipt{}, err
	}
	if len(known) != len(e.files[i].Uses) {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	e.files = slices.Delete(e.files, i, i+1)
	e.refresh()
	return kernel.Receipt{}, nil
}

// Stray, StrayContents and DropStray are for tests that bring their own: see leftovers.
func (e *example) Stray(context.Context) ([]artifacts.Stray, error) { return nil, nil }

func (e *example) StrayContents(context.Context, string) (artifacts.Contents, error) {
	return artifacts.Contents{}, kernel.ErrNotFound
}

func (e *example) DropStray(context.Context, []artifacts.Stray) error { return nil }
