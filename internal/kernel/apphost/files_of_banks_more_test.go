// SPDX-License-Identifier: MIT

package apphost_test

import "github.com/monstercameron/CashFlux/internal/kernel/documents"

// purchasesPlus answers that a card's file writes purchases without a minus, which nothing in such a file says.
var purchasesPlus = map[documents.QuestionKind]string{documents.QuestionSign: documents.SignPlus}

var moreBankFiles = []bankFile{
	{bank: "DNB, Norway", from: "columns: " + firefly + "no/dnb and " + b2yConf + " [NO DNB]", kind: checking, currency: "NOK", before: 1000_00, left: 3501_00,
		file:    "\"Dato\";\"Forklaring\";\"Rentedato\";\"Ut fra konto\";\"Inn på konto\"\n\"14.09.2026\";\"Varekjøp Rema 1000\";\"14.09.2026\";\"499,00\";\"\"\n\"25.09.2026\";\"Lønn\";\"25.09.2026\";\"\";\"3.000,00\"\n",
		amounts: []int64{-499_00, 3000_00}},
	{bank: "Swedbank, Latvia", from: "columns: " + b2yConf + " [LV Swedbank], K and D", kind: checking, currency: "EUR", before: 0, left: 288_01,
		file: "\"Klienta konts\";\"Ieraksta tips\";\"Datums\";\"Saņēmējs/Maksātājs\";\"Informācija saņēmējam\";\"Summa\";\"Valūta\";\"Debets/Kredīts\";\"Arhīva kods\"\n" +
			"\"LV1\";\"20\";\"14.09.2026\";\"RIMI\";\"PIRKUMS\";\"11,99\";\"EUR\";\"D\";\"1\"\n\"LV1\";\"20\";\"25.09.2026\";\"FIRMA SIA\";\"ALGA\";\"300,00\";\"EUR\";\"K\";\"2\"\n",
		amounts: []int64{-11_99, 300_00}},
	{bank: "Erste, Hungary", from: "sample: " + b2y + "W80844_EBH_201945.202122.csv, words beside a signed amount", kind: checking, currency: "HUF", before: 0, left: 940_00,
		file: "Tranzakció dátuma,Partner neve,Partner számlaszáma,Számla neve,Számlaszám,Tranzakció típusa,Tranzakció összege,Tranzakció devizaneme,Bevétel/Kiadás,Kártyaszám,Értéknap,Közlemény,Megbízás azonosító,Részletek,Egyenleg,Devizanem\n" +
			"2026.09.19.,Bolt,1,Számla,2,kártya,-350,HUF,outflow,3,2026.09.19.,,,x,940,HUF\n2026.09.17.,Cég,1,Számla,2,átutalás,1290,HUF,inflow,3,2026.09.18.,,,x,1290,HUF\n",
		amounts: []int64{-350_00, 1290_00}},
	{bank: "Raiffeisenbank, Czech Republic", from: "sample: " + b2y + "Movements_1234512345_201805271848.csv", kind: checking, currency: "CZK", before: 10_00, left: 509_00,
		file: "Datum provedení;Datum zaúčtování;Číslo účtu;Název účtu;Kategorie transakce;Číslo protiúčtu;Název protiúčtu;Typ transakce;Zpráva;Poznámka;VS;KS;SS;Zaúčtovaná částka;Měna účtu;Původní částka a měna;Poplatek;Id transakce\n" +
			"27.09.2026;\"27.09.2026\";\"1\";\"Já\";\"Platba\";\"2\";\"Obchod\";\"Jednorázová platba\";\"Nákup\";\" \";\"\";\"\";\"\";\"-1,00\";\"CZK\";\"\";\"\";31\n" +
			"28.09.2026;\"28.09.2026\";\"1\";\"Já\";\"Platba\";\"2\";\"Kamarád\";\"Příchozí platba\";\"Dluh\";\" \";\"\";\"\";\"\";\"500,00\";\"CZK\";\"\";\"\";32\n",
		amounts: []int64{-1_00, 500_00}},
	{bank: "Bank of Ireland", from: "sample: " + b2y + "test_BOI_TransactionExport.csv, a balance once a day", kind: checking, currency: "EUR", before: 100_00, left: 24_92,
		file:    "Date,Details,Debit,Credit,Balance\n01/09/2026,Random Name      GP,,428.03,\n01/09/2026,Random Bill,512.03,,16.00\n14/09/2026,POS31AUG Online,20.0,,\n14/09/2026,POS CHG USD        5 ,0.08,,\n14/09/2026,Refund,,29,24.92\n",
		amounts: []int64{428_03, -512_03, -20_00, -8, 29_00}},
	{bank: "Lloyds, Britain", from: "columns: " + firefly + "gb/lloyds", kind: checking, currency: "GBP", before: 100_00, left: 1087_50,
		file:    "Transaction Date,Transaction Type,Sort Code,Account Number,Transaction Description,Debit Amount,Credit Amount,Balance\n25/09/2026,FPI,'30-00-00,1,EMPLOYER,,1000.00,1087.50\n14/09/2026,DEB,'30-00-00,1,TESCO STORES,12.50,,87.50\n",
		amounts: []int64{1000_00, -12_50}},
	{bank: "M&S Bank, Britain, a card", from: "sample: " + b2y + "MS_JANE_SMITH_01-12-2019_14-12-2019.csv", kind: card, currency: "GBP", before: 0, left: -1202_12, asks: purchasesPlus,
		file:    "\ufeffDate Processed,Description,Amount,\n14-Sep-2026,ROYAL LONDON INSURANCE        01222 61234  GBR,\"£1,183.23\",\n12-Sep-2026,DELIVEROO.CO.UK        LONDON        LND,£18.89,\n",
		amounts: []int64{-1183_23, -18_89}},
	{bank: "Monzo, Britain", from: "page: https://ledgerbridge-2ja.pages.dev/convert/monzo", kind: checking, currency: "GBP", before: 50_00, left: 135_40,
		file: "Transaction ID,Date,Time,Type,Name,Emoji,Category,Amount,Currency,Local amount,Local currency,Notes and #tags,Address,Receipt,Description,Category split,Money Out,Money In\n" +
			"tx_1,14/09/2026,12:34:56,Card payment,Tesco,,Groceries,-14.60,GBP,-14.60,GBP,,,,TESCO STORES,,-14.60,\ntx_2,15/09/2026,08:00:00,Faster payment,Sam,,General,100.00,GBP,100.00,GBP,Thanks,,,Thanks,,,100.00\n",
		amounts: []int64{-14_60, 100_00}},
	{bank: "Revolut", from: "page: https://ledgerbridge-2ja.pages.dev/convert/revolut", kind: checking, currency: "EUR", before: 100_00, left: 29_50, off: 2,
		file: "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\nCARD_PAYMENT,Current,2026-09-14 23:58:01,2026-09-15 03:00:00,Lidl,-20.00,0.00,EUR,COMPLETED,80.00\n" +
			"EXCHANGE,Current,2026-09-16 10:00:00,2026-09-16 10:00:00,Exchanged to USD,-50.00,0.50,EUR,COMPLETED,29.50\nCARD_PAYMENT,Current,2026-09-17 10:00:00,,Hotel,-10.00,0.00,EUR,REVERTED,\nCARD_PAYMENT,Current,2026-09-18 10:00:00,,Taxi,-9.00,0.00,EUR,DECLINED,\n",
		amounts: []int64{-20_00, -50_50}},
	{bank: "Banco Bradesco, Brazil", from: "columns: " + b2yConf + " [BR Banco Bradesco Checking]", kind: checking, currency: "BRL", before: 100_00, left: 1019_10,
		file:    "Extrato de: Ag: 1 | Conta: 2\nData;Histórico;Docto.;Crédito (R$);Débito (R$);Saldo (R$)\n14/09/2026;COMPRA CARTAO;1;;80,90;19,10\n25/09/2026;SALARIO;2;1.000,00;;1.019,10\n",
		amounts: []int64{-80_90, 1000_00}},
	{bank: "OCBC, Singapore", from: "sample: " + b2y + "TransactionHistory_20180418043121.csv", kind: checking, currency: "SGD", before: 20_00, left: 63_34,
		file:    "Account details for:,FRANK Account 666\nAvailable Balance,\"63.34\"\nLedger Balance,\"63.34\"\n\nTransaction History \nTransaction date,Value date,Description,Withdrawals (SGD),Deposits (SGD)\n18/09/2026,18/09/2026,DEBIT PURCHASE,6.66,\n19/09/2026,19/09/2026,GIRO SALARY,,50.00\n",
		amounts: []int64{-6_66, 50_00}},
	{bank: "Chase, United States", from: "page: " + bcPages + "chase", kind: checking, currency: "USD", before: 0, left: 945_90,
		file:    "Details,Posting Date,Description,Amount,Type,Balance,Check or Slip #\r\nDEBIT,09/15/2026,\"KROGER #42, AUSTIN\",-54.10,DEBIT_CARD,945.90,,\r\nCREDIT,09/14/2026,\"ACME PAYROLL\",1200.00,ACH_CREDIT,1000.00,,\r\nCHECK,09/03/2026,\"CHECK 101\",-200.00,CHECK_PAID,-200.00,101,\r\n",
		amounts: []int64{-54_10, 1200_00, -200_00}},
	{bank: "Chase, United States, a card", from: "page: " + bcPages + "chase", kind: card, currency: "USD", before: -300_00, left: -12_45,
		file:    "Transaction Date,Post Date,Description,Category,Type,Amount,Memo\n08/31/2026,09/01/2026,AMZN Mktp US,Shopping,Sale,-23.45,\n09/10/2026,09/10/2026,Payment Thank You,,Payment,300.00,\n09/12/2026,09/13/2026,TARGET,Shopping,Return,11.00,\n",
		amounts: []int64{-23_45, 300_00, 11_00}},
	{bank: "Citi, United States, a card", from: "page: " + bcPages + "citi, money in has a minus", kind: card, currency: "USD", before: -41_00, left: -126_44,
		file:    "Status,Date,Description,Debit,Credit,Member Name\nCleared,09/15/2026,\"WHOLE FOODS\",126.44,,ANA\nCleared,09/18/2026,\"ONLINE PAYMENT, THANK YOU\",,-41.00,ANA\n",
		amounts: []int64{-126_44, 41_00}},
	{bank: "Capital One, United States, a card", from: "page: " + bcPages + "capital-one", kind: card, currency: "USD", before: 0, left: 39_01,
		file:    "Transaction Date,Posted Date,Card No.,Description,Category,Debit,Credit\n2026-09-15,2026-09-16,1234,SPOTIFY,Entertainment,10.99,\n2026-09-20,2026-09-20,1234,CAPITAL ONE MOBILE PYMT,Payment/Credit,,50.00\n",
		amounts: []int64{-10_99, 50_00}},
	{bank: "Discover, United States, a card", from: "page: " + bcPages + "discover", kind: card, currency: "USD", before: -200_00, left: -45_00, asks: purchasesPlus,
		file:    "Trans. Date,Post Date,Description,Amount,Category\n09/15/2026,09/16/2026,\"SHELL OIL\",45.00,Gasoline\n09/20/2026,09/20/2026,\"INTERNET PAYMENT - THANK YOU\",-200.00,Payments and Credits\n",
		amounts: []int64{-45_00, 200_00}},
	{bank: "American Express, a card", from: "page: " + bcPages + "amex", kind: card, currency: "USD", before: -100_00, left: -18_25, asks: purchasesPlus,
		file:    "Date,Description,Card Member,Account #,Amount\n09/15/2026,UBER TRIP,ANA,-1001,18.25\n09/20/2026,AUTOPAY PAYMENT - THANK YOU,ANA,-1001,-100.00\n",
		amounts: []int64{-18_25, 100_00}},
	{bank: "Apple Card", from: "page: " + bcPages + "apple-card, Purchase and Payment beside signed amounts", kind: card, currency: "USD", before: -60_00, left: -7_99,
		file: "Transaction Date,Clearing Date,Description,Merchant,Category,Type,Amount (USD),Purchased By\n09/15/2026,09/16/2026,\"APPLE.COM/BILL\",\"Apple Services\",\"Other\",\"Purchase\",\"9.99\",\"Ana\"\n" +
			"09/16/2026,09/17/2026,\"SHOP RETURN\",\"Shop\",\"Other\",\"Credit\",\"-2.00\",\"Ana\"\n09/30/2026,09/30/2026,\"ACH DEPOSIT INTERNET TRANSFER\",\"Ach\",\"Payment\",\"Payment\",\"-60.00\",\"Ana\"\n",
		amounts: []int64{-9_99, 2_00, 60_00}},
}
