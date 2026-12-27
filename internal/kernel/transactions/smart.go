// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

const (
	// smartKey is where the answers are kept, so that no text is sent twice.
	smartKey = "cashflux:smart-categories"
	// smartFeature is what the record of AI costs calls it.
	smartFeature = "categories"
	// smartLength is how much of a text is sent, in characters.
	smartLength = 200
	// smartPause is how long nothing is asked after a request that failed.
	smartPause = time.Minute
)

// smartAnswers are the names of categories by text, and empty for a text that the service is not sure of.
type smartAnswers struct {
	// Among stands for the categories that there were to choose from.
	Among string            `json:"among"`
	Texts map[string]string `json:"texts"`
}

// asker lets one request go at a time.
type asker struct {
	sync.Mutex
	notBefore time.Time
}

func readSmart(r kernel.Reader) (smartAnswers, error) {
	var out smartAnswers
	raw, ok, err := kernel.Value(r, kernel.Values, smartKey)
	if err != nil || !ok || raw == "" {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, fmt.Errorf("transactions: read the suggested categories: %w", err)
	}
	return out, nil
}

// smartText is what is sent of a transaction: what the bank wrote, or what somebody typed.
func smartText(t domain.Transaction) string {
	text := []rune(strings.Join(strings.Fields(cmp.Or(strings.TrimSpace(t.Desc), t.Payee)), " "))
	return string(text[:min(len(text), smartLength)])
}

// smart returns the category that the service is sure of, or nothing.
func (b *books) smart(t domain.Transaction) (categoryID string, err error) {
	if b.answers == nil {
		found, err := readSmart(b.r)
		if err != nil {
			return "", err
		}
		b.answers = &found
	}
	if len(b.answers.Texts) == 0 {
		return "", nil
	}
	return b.named(b.answers.Texts[smartText(t)], t), nil
}

// named finds a category by its name. Of two with one name the one that fits the direction counts. Money
// out never belongs to income, and money back can belong to what it was spent on.
func (b *books) named(name string, t domain.Transaction) (categoryID string) {
	if name == "" {
		return ""
	}
	for _, c := range b.categories {
		if strings.TrimSpace(c.Name) != name {
			continue
		}
		if c.Kind == kindFor(t) {
			return c.ID
		}
		if categoryID == "" && c.Kind == domain.KindExpense {
			categoryID = c.ID
		}
	}
	return categoryID
}

// smartQuestion is what a service would be asked.
type smartQuestion struct {
	texts, categories []string
	among             string
}

// waitingTexts are the texts of what waits for a category that neither a rule nor the past knows.
func (b *books) waitingTexts() ([]string, error) {
	var out []string
	seen := map[string]bool{"": true}
	for _, t := range b.newest() {
		tier, err := b.tier(t)
		if err != nil {
			return nil, err
		}
		if tier != TierOpen && tier != TierUnsure || !b.unfiled(t) {
			continue
		}
		known, err := b.suggest(t)
		if err != nil {
			return nil, err
		}
		if known != nil && known.Why != WhyKnown && known.Why != WhySmart {
			continue
		}
		if text := smartText(t); !seen[text] {
			seen[text] = true
			out = append(out, text)
		}
	}
	return out, nil
}

// smartAsks returns what there is to ask. A text is asked about again only when it has no answer and there
// are other categories now.
func (b *books) smartAsks() (smartQuestion, error) {
	names := map[string]bool{}
	for _, c := range b.categories {
		if name := strings.TrimSpace(c.Name); name != "" {
			names[name] = true
		}
	}
	out := smartQuestion{categories: slices.Sorted(maps.Keys(names))}
	sum := sha256.Sum256([]byte(strings.Join(out.categories, "\n")))
	out.among = hex.EncodeToString(sum[:8])
	texts, err := b.waitingTexts()
	if err != nil {
		return out, err
	}
	kept, err := readSmart(b.r)
	if err != nil {
		return out, err
	}
	for _, text := range texts {
		answer, asked := kept.Texts[text]
		if asked && (kept.Among == out.among || names[answer]) || len(out.texts) == aidesk.MostLines {
			continue
		}
		out.texts = append(out.texts, text)
	}
	return out, nil
}

func (s service) AskSmart(ctx context.Context) (found int, err error) {
	if !s.canEdit() || !s.asker.TryLock() {
		return 0, nil
	}
	defer s.asker.Unlock()
	if s.k.Now().Before(s.asker.notBefore) {
		return 0, nil
	}
	// Most households have no service for this, so that is asked before all transactions are read. The kind
	// has to be said: the only service that may be asked without a person takes no other.
	if check, err := s.desk.Terms(ctx, aidesk.Job{Kind: aidesk.KindCategories, For: smartFeature}); err != nil || !check.Standing || check.Blocked != "" {
		return 0, err
	}
	// Whoever leaves the page has paid for the answer all the same, so it is kept.
	ctx = context.WithoutCancel(ctx)
	asks, err := query(ctx, s, (*books).smartAsks)
	if err != nil || len(asks.texts) == 0 || len(asks.categories) == 0 {
		return 0, err
	}
	job, err := aidesk.PickCategories(asks.texts, asks.categories)
	if err != nil {
		return 0, err
	}
	job.For = smartFeature
	// Only a service that the person switched on for this is asked, because nobody is there to agree. While it
	// cannot be asked, the page goes without.
	terms, err := s.desk.Terms(ctx, job)
	if err != nil || !terms.Standing || terms.Blocked != "" {
		return 0, err
	}
	answer, err := s.desk.Do(ctx, job, terms)
	if err != nil {
		s.asker.notBefore = s.k.Now().Add(smartPause)
		return 0, err
	}
	_, err = s.k.Do(ctx, kernel.Command{Name: "transactions.keep-smart", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return keepSmart(tx, asks, answer.Picks)
	}})
	return len(answer.Picks), err
}

// keepSmart adds answers to those there are, and drops the ones that nothing waits for any more.
func keepSmart(tx *kernel.Tx, asks smartQuestion, picks map[int]string) error {
	b, err := readBooks(tx, tx.Now())
	if err != nil {
		return err
	}
	kept, err := readSmart(tx)
	if err != nil {
		return err
	}
	next := smartAnswers{Among: asks.among, Texts: map[string]string{}}
	waiting, err := b.waitingTexts()
	if err != nil {
		return err
	}
	for _, text := range waiting {
		// What has no answer from other categories is asked about again.
		if name, ok := kept.Texts[text]; ok && (name != "" || kept.Among == asks.among) {
			next.Texts[text] = name
		}
	}
	for i, text := range asks.texts {
		next.Texts[text] = picks[i]
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return fmt.Errorf("transactions: write the suggested categories: %w", err)
	}
	return kernel.SetValue(tx, kernel.Values, smartKey, string(raw))
}
