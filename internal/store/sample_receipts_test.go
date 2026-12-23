// SPDX-License-Identifier: MIT

package store

import (
	"net/http"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Every file that a payment of the example names is there, can be opened, and says the same amount.
func TestThePapersOfTheSample(t *testing.T) {
	ds := SampleDatasetAt(time.Date(2027, time.March, 15, 0, 0, 0, 0, time.UTC))
	files, payments := map[string]domain.Artifact{}, map[string]domain.Transaction{}
	for _, a := range ds.Artifacts {
		if _, twice := files[a.ID]; twice {
			t.Errorf("%s is there twice", a.ID)
		}
		files[a.ID] = a
	}
	attached := 0
	for _, txn := range ds.Transactions {
		payments[txn.ID] = txn
		for _, ref := range txn.Attachments {
			attached++
			a := files[ref.ArtifactID]
			if a.Name != ref.Name || a.Kind != ref.Kind || a.MIME != ref.MIME || !a.CreatedAt.Equal(txn.Date) {
				t.Errorf("%s names %+v, and the file is %s, %s, %s, %v", txn.ID, ref, a.Name, a.Kind, a.MIME, a.CreatedAt)
			}
			if got := http.DetectContentType(a.Bytes); got != ref.MIME || a.Size != len(a.Bytes) || a.Size < 500 || a.Size >= 40_000 {
				t.Errorf("%s is %s with %d bytes, recorded with %d", a.Name, got, len(a.Bytes), a.Size)
			}
		}
	}
	if attached != len(samplePapers) {
		t.Errorf("%d files are attached, and there are %d papers", attached, len(samplePapers))
	}
	for _, paper := range samplePapers {
		var sum int64
		for _, item := range paper.items {
			sum += item.cents
		}
		if got := payments[paper.payment].Amount.Amount; got != -sum {
			t.Errorf("%s is %d and its paper adds up to %d", paper.payment, got, sum)
		}
	}
}
