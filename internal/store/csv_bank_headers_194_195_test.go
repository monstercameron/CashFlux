package store

import "testing"

func TestCSVUnsignedAmountWithDebitCreditTypeColumn194(t *testing.T) {
	csvData := []byte("date,payee,amount,type\n" +
		"2026-11-11,QA stationery purchase,32.50,Debit\n" +
		"2026-11-12,QA returned item,7.25,Credit\n")

	txns, skipped, err := TransactionsFromCSVResilient(csvData, "USD", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(skipped) != 0 {
		t.Fatalf("expected 0 skipped rows, got %+v", skipped)
	}
	if len(txns) != 2 {
		t.Fatalf("expected 2 txns, got %d", len(txns))
	}
	if txns[0].Amount.Amount != -3250 {
		t.Fatalf("Debit row amount = %d, want -3250", txns[0].Amount.Amount)
	}
	if txns[1].Amount.Amount != 725 {
		t.Fatalf("Credit row amount = %d, want 725", txns[1].Amount.Amount)
	}
	if net := txns[0].Amount.Amount + txns[1].Amount.Amount; net != -2525 {
		t.Fatalf("net = %d, want -2525", net)
	}

	// Unrecognized direction must fail explicitly rather than silently importing as income.
	badCSV := []byte("date,payee,amount,type\n2026-11-11,Mystery,10.00,Sideways\n")
	_, badSkipped, err := TransactionsFromCSVResilient(badCSV, "USD", nil)
	if err != nil {
		t.Fatalf("unexpected fatal error: %v", err)
	}
	if len(badSkipped) != 1 {
		t.Fatalf("expected 1 skipped row for unrecognized direction, got %+v", badSkipped)
	}
}

func TestCSVBankHeadersAndSeparateMoneyOutMoneyInColumns195(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{
			name: "Posted,Merchant,Money Out,Money In,Balance",
			data: "Posted,Merchant,Money Out,Money In,Balance\n" +
				"2026-11-11,QA stationery purchase,32.50,,967.50\n" +
				"2026-11-12,QA returned item,,7.25,974.75\n",
		},
		{
			name: "date,payee,debit,credit",
			data: "date,payee,debit,credit\n" +
				"2026-11-11,QA stationery purchase,32.50,\n" +
				"2026-11-12,QA returned item,,7.25\n",
		},
		{
			name: "Date,Description,Amount",
			data: "Date,Description,Amount\n" +
				"2026-11-11,QA stationery purchase,-32.50\n" +
				"2026-11-12,QA returned item,7.25\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			txns, skipped, err := TransactionsFromCSVResilient([]byte(tc.data), "USD", nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(skipped) != 0 {
				t.Fatalf("expected 0 skipped rows, got %+v", skipped)
			}
			if len(txns) != 2 {
				t.Fatalf("expected 2 txns, got %d", len(txns))
			}
			if txns[0].Amount.Amount != -3250 || txns[0].Payee != "QA stationery purchase" {
				t.Fatalf("row 0 = %+v, want -3250 QA stationery purchase", txns[0])
			}
			if txns[1].Amount.Amount != 725 || txns[1].Payee != "QA returned item" {
				t.Fatalf("row 1 = %+v, want +725 QA returned item", txns[1])
			}
		})
	}
}
