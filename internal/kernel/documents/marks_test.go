// SPDX-License-Identifier: MIT

package documents

import "testing"

// The sign that is written on an amount says which money it is, on a statement, a receipt and a list of orders. It is
// never taken off and the number read as that of the account.
func TestASignOnAnAmountIsNotIgnored(t *testing.T) {
	h := newHome(t)
	r := h.read("bank", "checking", "06/13/2026,Cafe Nord,-€12.50\n06/14/2026,Corner Shop,-$4.00\n06/15/2026,Ramen,-¥1200\n")
	if r.Counts.New != 1 || r.Counts.Need != 2 {
		t.Fatalf("got %+v, %+v", r.Counts, r.Lines)
	}
	for i, want := range []string{"EUR", "JPY"} {
		if got := r.Lines.Need[i]; got.Currency != want {
			t.Errorf("%s: got %q, want %s", got.Text, got.Currency, want)
		}
	}
	h.decide("bank", Decision{Kind: Leave}, r.Lines.Need[0].ID, r.Lines.Need[1].ID)
	h.add("bank")
	h.want("checking 06-14 Corner Shop -4.00")

	receipt := h.receipt("till", "CORNER MARKET\n06/14/2026\nBread £3.20\nMilk £1.10\nTOTAL £4.30\n", File{})
	if receipt.Receipt == nil || receipt.Receipt.Total.Currency != "GBP" || receipt.Receipt.Total.Amount != 4_30 {
		t.Errorf("a receipt in pounds: %+v", receipt.Receipt)
	}
	paste := "Order placed June 10, 2026\nOrder # 111-2222222-3333333\nTotal €45.99\nReading lamp with arm €45.99\n"
	bought := h.receipt("shop", paste, File{Name: "orders.txt"})
	if bought.Kind != Orders || len(bought.Lines.Need) != 1 || bought.Lines.Need[0].Amount == nil || bought.Lines.Need[0].Amount.Currency != "EUR" || bought.Lines.Need[0].Amount.Abs().Amount != 45_99 {
		t.Errorf("orders in euros: %+v, %+v", bought.Row, bought.Lines.Need)
	}
}
