// SPDX-License-Identifier: MIT

package store

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/samplepicture"
)

// samplePaper is a paper that belongs to a payment of the example: what was bought, in cents.
type samplePaper struct {
	payment string
	items   []samplePosition
}

type samplePosition struct {
	name  string
	cents int64
}

// samplePapers are the receipts and the order. Their positions add up to the payment.
var samplePapers = []samplePaper{
	{"tx-anniv-dinner-2026-02", []samplePosition{{"Tasting menu x2", 160_00}, {"Black cod", 38_00}, {"Mochi", 14_00}, {"Green tea x2", 8_00}, {"Tip", 20_00}}},
	{"tx-receipt-grocery-2026-06", []samplePosition{{"Vegetables", 23_45}, {"Fruit", 18_90}, {"Chicken", 21_60}, {"Salmon", 26_75}, {"Rice and pasta", 12_30}, {"Milk and eggs", 14_85}, {"Coffee", 16_50}, {"Bread", 8_45}}},
	{"tx-receipt-pharmacy-2026-06", []samplePosition{{"Prenatal vitamins", 32_50}, {"Hand cream", 9_20}, {"Tissues", 6_50}}},
	{"tx-receipt-hardware-2026-06", []samplePosition{{"Wall paint, 1 gal", 42_00}, {"Primer", 21_50}, {"Roller set", 14_00}, {"Painter's tape", 9_00}}},
	{"tx-receipt-dining-2026-06", []samplePosition{{"Pho", 13_50}, {"Spring rolls", 6_90}, {"Iced coffee", 5_50}, {"Tip", 5_50}}},
	{"tx-nursery-2026-05", []samplePosition{{"Dresser", 420_00}, {"Glider chair", 315_00}, {"Rug", 85_00}, {"Shipping", 30_00}}},
}

// papers are the files attached to the payments in samplePapers: a picture of the receipt, or a PDF
// when the payment says so.
func (s sampleStory) papers() []domain.Artifact {
	var out []domain.Artifact
	for _, paper := range samplePapers {
		i := slices.IndexFunc(s.txns, func(t domain.Transaction) bool { return t.ID == paper.payment })
		if i < 0 {
			continue
		}
		t, file := s.txns[i], s.txns[i].Attachments[0]
		day, total := t.Date.Format("Jan 2, 2006"), sampleDollars(-t.Amount.Amount)
		if file.Kind == "image" {
			slip := samplepicture.Slip{Shop: t.Payee, When: day, Total: total}
			for _, item := range paper.items {
				slip.Items = append(slip.Items, samplepicture.Item{Name: item.name, Amount: sampleDollars(item.cents)})
			}
			out = append(out, samplePicture(file.ArtifactID, file.Name, t.Date, samplepicture.Receipt(slip)))
			continue
		}
		lines := []string{"Thank you for your order of " + day + ".", ""}
		for _, item := range paper.items {
			lines = append(lines, item.name+"\t"+sampleDollars(item.cents))
		}
		page := samplepicture.Letter(t.Payee, append(lines, "", "Total\t"+total, "", "Delivery in two to three weeks."))
		out = append(out, domain.Artifact{ID: file.ArtifactID, Name: file.Name, Kind: file.Kind, MIME: file.MIME, Bytes: page, Size: len(page), CreatedAt: t.Date})
	}
	return out
}
