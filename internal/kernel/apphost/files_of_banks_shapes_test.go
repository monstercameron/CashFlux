// SPDX-License-Identifier: MIT

package apphost_test

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
)

// bankFile is a file as a bank gives it, with made-up payments, and what a person works out by hand from it.
type bankFile struct {
	bank string
	// from is where the shape comes from: "sample" is a file in the tests of bank2ynab, "columns" the order of
	// columns in its settings with the names that the bank prints above them, and "page" a page about the export.
	from     string
	kind     domain.AccountType
	currency string
	// before and left are what the account holds, below zero for a debt.
	before, left int64
	file         string
	// asks are the questions that stay open, with the answer for each.
	asks map[documents.QuestionKind]string
	// amounts are those of the lines that are offered, in the order of the file.
	amounts []int64
	// off is how many lines the bank called off.
	off int
}

const (
	b2y      = "https://github.com/bank2ynab/bank2ynab/tree/master/test/test-data/"
	b2yConf  = "https://github.com/bank2ynab/bank2ynab/blob/master/bank2ynab.conf"
	firefly  = "https://github.com/firefly-iii/import-configurations/tree/main/"
	bcPages  = "https://beancount.io/tools/csv-to-beancount/"
	checking = domain.TypeChecking
	card     = domain.TypeCreditCard
)

var bankFiles = []bankFile{
	{bank: "ING, Netherlands", from: "columns: " + b2yConf + " [NL ING Checking 2020]", kind: checking, currency: "EUR", before: 100_00, left: 1245_90,
		file: "\"Datum\";\"Naam / Omschrijving\";\"Rekening\";\"Tegenrekening\";\"Code\";\"Af Bij\";\"Bedrag (EUR)\";\"Mutatiesoort\";\"Mededelingen\"\n" +
			"\"20260915\";\"ALBERT HEIJN 1234\";\"NL00INGB0001\";\"\";\"BA\";\"Af\";\"54,10\";\"Betaalautomaat\";\"Pasvolgnr: 001\"\n" +
			"\"20260901\";\"WERKGEVER BV\";\"NL00INGB0001\";\"NL00ABNA0002\";\"OV\";\"Bij\";\"1200,00\";\"Overschrijving\";\"Salaris\"\n",
		amounts: []int64{-54_10, 1200_00}},
	{bank: "ING, Netherlands, a card", from: "columns: " + b2yConf + " [NL ING Checking 2020]", kind: card, currency: "EUR", before: -100_00, left: -54_10,
		file: "\"Datum\",\"Naam / Omschrijving\",\"Rekening\",\"Tegenrekening\",\"Code\",\"Af Bij\",\"Bedrag (EUR)\",\"Mutatiesoort\",\"Mededelingen\"\n" +
			"\"20260915\",\"ALBERT HEIJN\",\"NL1\",\"\",\"BA\",\"Af\",\"54,10\",\"Betaalautomaat\",\"\"\n" +
			"\"20260920\",\"AFLOSSING\",\"NL1\",\"\",\"OV\",\"Bij\",\"100,00\",\"Overschrijving\",\"\"\n",
		amounts: []int64{-54_10, 100_00}},
	{bank: "Rabobank, Netherlands", from: "sample: " + b2y + "CSV_A_20180414_112204.csv", kind: checking, currency: "EUR", before: 5594_77, left: 4557_28,
		file: "\"IBAN/BBAN\",\"Munt\",\"BIC\",\"Volgnr\",\"Datum\",\"Rentedatum\",\"Bedrag\",\"Saldo na trn\",\"Tegenrekening IBAN/BBAN\",\"Naam tegenpartij\",\"Code\",\"Omschrijving-1\",\"Omschrijving-2\"\n" +
			"\"NL77\",\"EUR\",\"RABONL2U\",\"000000000000009565\",\"2026-09-01\",\"2026-09-01\",\"-337,49\",\"+5257,28\",\"31\",\"\",\"db\",\"RENTE LENING\",\" \"\n" +
			"\"NL77\",\"EUR\",\"RABONL2U\",\"000000000000009590\",\"2026-09-14\",\"2026-09-14\",\"+50,00\",\"+5307,28\",\"NL62\",\"Loterij\",\"cb\",\"Gewonnen\",\" \"\n" +
			"\"NL77\",\"EUR\",\"RABONL2U\",\"000000000000009591\",\"2026-09-16\",\"2026-09-16\",\"-750,00\",\"+4557,28\",\"NL47\",\"J. Jansen\",\"bg\",\"Naar bunq\",\" \"\n",
		amounts: []int64{-337_49, 50_00, -750_00}},
	{bank: "KNAB, Netherlands", from: "columns: " + b2yConf + " [NL KNAB]", kind: checking, currency: "EUR", before: 0, left: 87_50,
		file: "KNAB EXPORT;;;;;;;;;;;;;;;\n" +
			"Rekeningnummer;Transactiedatum;Valutacode;CreditDebet;Bedrag;Tegenrekeningnummer;Tegenrekeninghouder;Valutadatum;Betaalwijze;Omschrijving;Type betaling\n" +
			"NL1;14-09-2026;EUR;D;12,50;NL2;Bakker;14-09-2026;Betaalautomaat;Brood;\nNL1;15-09-2026;EUR;C;100,00;NL3;Vriend;15-09-2026;Overboeking;Terug;\n",
		amounts: []int64{-12_50, 100_00}},
	{bank: "Volksbank, Germany", from: "columns: " + b2yConf + " [DE Fiducia], S and H below a blank name", kind: checking, currency: "EUR", before: 1000_00, left: 1954_10,
		file: "Volksbank eG\n\nUmsatzanzeige\n\nBLZ:;10090000;;Datum:;30.09.2026\nKonto:;123456;;Uhrzeit:;10:00:00\n\n" +
			"Buchungstag;Valuta;Auftraggeber/Zahlungsempfänger;Empfänger/Zahlungspflichtiger;Konto-Nr.;IBAN;BLZ;BIC;Vorgang/Verwendungszweck;Kundenreferenz;Währung;Umsatz; \n" +
			"28.09.2026;28.09.2026;Ich;Vermieter;;DE1;;X;Miete;;EUR;1.045,90;S\n" +
			"25.09.2026;25.09.2026;Ich;Firma GmbH;;DE2;;Y;Gehalt;;EUR;2.000,00;H\n",
		amounts: []int64{-1045_90, 2000_00}},
	{bank: "Sparkasse, Germany", from: "sample: " + b2y + "20180226-1000594757-umsatz.CSV", kind: checking, currency: "EUR", before: 50_00, left: 1013_01,
		file: "\"Auftragskonto\";\"Buchungstag\";\"Valutadatum\";\"Buchungstext\";\"Verwendungszweck\";\"Beguenstigter/Zahlungspflichtiger\";\"Kontonummer\";\"BLZ\";\"Betrag\";\"Waehrung\";\"Info\"\n" +
			"\"1000\";\"22.09.26\";\"22.09.26\";\"FOLGELASTSCHRIFT\";\"Rechnung September\";\"Kabel GmbH\";\"DE1\";\"DEUTDEDK\";\"-36,99\";\"EUR\";\"Umsatz gebucht\"\n" +
			"\"1000\";\"25.09.26\";\"25.09.26\";\"GUTSCHRIFT\";\"Lohn\";\"Firma\";\"DE2\";\"DEUTDEDK\";\"1.000,00\";\"EUR\";\"Umsatz gebucht\"\n",
		amounts: []int64{-36_99, 1000_00}},
	{bank: "Sparkasse, Germany, a card", from: "sample: " + b2y + "umsatz-1234________1234-20180227.CSV", kind: card, currency: "EUR", before: -5_00, left: -5_00,
		file: "\"Umsatz getätigt von\";\"Belegdatum\";\"Buchungsdatum\";\"Originalbetrag\";\"Originalwährung\";\"Umrechnungskurs\";\"Buchungsbetrag\";\"Buchungswährung\";\"Transaktionsbeschreibung\";\"Transaktionsbeschreibung Zusatz\";\"Buchungsreferenz\"\n" +
			"\"51_5\";\"20.09.26\";\"20.09.26\";\"-5,00\";\"EUR\";\"1,00\";\"-5,00\";\"EUR\";\"CAFE BERLIN\";\"\";\"1\"\n" +
			"\"51_5\";\"25.09.26\";\"25.09.26\";\"5,00\";\"EUR\";\"1,00\";\"5,00\";\"EUR\";\"LASTSCHRIFT\";\"\";\"2\"\n",
		amounts: []int64{-5_00, 5_00}},
	{bank: "Commerzbank, Germany", from: "sample: " + b2y + "Umsaetze_KtoNr538917600_EUR_02-03-2018_1503.CSV", kind: checking, currency: "EUR", before: 20_00, left: 2_78,
		file: "Buchungstag;Wertstellung;Umsatzart;Buchungstext;Betrag;Währung;Auftraggeberkonto;Bankleitzahl Auftraggeberkonto;IBAN Auftraggeberkonto\n" +
			"02.09.2026;02.09.2026;Lastschrift;\"Kartenzahlung REWE\";-17,22;EUR;5389;20040000;DE44\n",
		amounts: []int64{-17_22}},
	{bank: "Deutsche Bank, Germany", from: "columns: " + b2yConf + " [DE Deutsche Bank], the column Soll has a minus", kind: checking, currency: "EUR", before: 100_00, left: 1150_01,
		file: "Umsätze;;;Kundennummer: 100 1\n01.09.2026 - 30.09.2026\nLetzter Kontostand;;;;100,00;EUR\nVorgemerkte und noch nicht gebuchte Umsätze sind nicht Bestandteil dieser Übersicht.\n" +
			"Buchungstag;Wert;Umsatzart;Begünstigter / Auftraggeber;Verwendungszweck;IBAN;BIC;Kundenreferenz;Mandatsreferenz;Gläubiger ID;Fremde Gebühren;Betrag;Abweichender Empfänger;Anzahl der Aufträge;Anzahl der Schecks;Soll;Haben;Währung\n" +
			"02.09.2026;02.09.2026;Lastschrift;Stadtwerke;Strom;DE1;X;;;;;;;;;-149,99;;EUR\n" +
			"25.09.2026;25.09.2026;Gutschrift;Firma;Gehalt;DE2;Y;;;;;;;;;;1.200,00;EUR\n",
		amounts: []int64{-149_99, 1200_00}},
	{bank: "UBS, Switzerland", from: "columns: " + b2yConf + " [CH UBS Checking account]", kind: checking, currency: "CHF", before: 500_00, left: 5269_45,
		file: "Bewertungsdatum;Bankbeziehung;Portfolio;Produkt;IBAN;Whrg.;Datum von;Datum bis;Beschreibung;Abschluss;Buchungsdatum;Valutadatum;Beschreibung 1;Beschreibung 2;Transaktions-Nr.;Einzelbetrag;Belastung;Gutschrift;Saldo\n" +
			"30.09.2026;0240;;Konto;CH1;CHF;01.09.2026;30.09.2026;UBS Konto;5269.45;25.09.2026;25.09.2026;Lohn;Firma AG;ZX1;;;5'000.00;5'269.45\n" +
			"30.09.2026;0240;;Konto;CH1;CHF;01.09.2026;30.09.2026;UBS Konto;5269.45;03.09.2026;03.09.2026;Einkauf;Migros;ZX2;;230.55;;269.45\n",
		amounts: []int64{5000_00, -230_55}},
	{bank: "Raiffeisen, Austria, without names", from: "sample: " + b2y + "test_raiffeisen_01.csv", kind: checking, currency: "EUR", before: 100_00, left: 542_58,
		file:    "18.09.2026;\"HOFER DANKT  0527  K2   18.09. 17:20\";18.09.2026;-33,87;EUR;;\n18.09.2026;\"POS          23,55 AT  K1   16.09. 11:32 SPAR DANKT\";16.09.2026;-23,55;EUR;;\n25.09.2026;\"GEHALT\";25.09.2026;500,00;EUR;;\n",
		amounts: []int64{-33_87, -23_55, 500_00}},
	{bank: "KBC, Belgium", from: "sample: " + b2y + "export_BE11123456789012_20180304_1422.csv, both columns beside a signed amount", kind: checking, currency: "EUR", before: 223_35, left: 419_95,
		file: "Rekeningnummer;Rubrieknaam;Naam;Munt;Afschriftnummer;Datum;Omschrijving;Valuta;Bedrag;Saldo;credit;debet;rekeningnummer tegenpartij;Vrije mededeling\n" +
			"BE11;  ;SMITH JOHN;EUR;  02026038;28/09/2026;BIJDRAGE 28-09 KBC-PLUSREKENING;28/09/2026;-3,40;219,95;              ;-3,40;  ; \n" +
			"BE11;  ;SMITH JOHN;EUR;  02026039;29/09/2026;OVERSCHRIJVING;29/09/2026;200,00;419,95;200,00;              ;  ; \n",
		amounts: []int64{-3_40, 200_00}},
	{bank: "KBC, Belgium, a card", from: "sample: " + b2y + "export_KBC-Mastercard Business Essential_20200204_1604.csv", kind: card, currency: "EUR", before: -35_77, left: -16_52,
		file: "kredietkaart;kaarthouder;uitgavenstaat;datum verrichting;Datum verrekening;bedrag;credit;debet;munt;koers;bedrag in EUR;Kosten op verrichting;Handelaar;locatie;land;toelichting\n" +
			"1234;SMITH JOHN;;01/09/2026;03/09/2026;-16,52;;-16,52;EUR;1;-16,52;0;Shop;;;\n;;;24/09/2026;24/09/2026;35,77;35,77;;EUR;1;35,77;0;Payment from Checking account;;;\n",
		amounts: []int64{-16_52, 35_77}},
	{bank: "Boursorama, France", from: "columns: " + firefly + "fr/boursorama", kind: checking, currency: "EUR", before: 0, left: 1954_50,
		file: "dateOp;dateVal;label;category;categoryParent;supplierFound;amount;accountNum;accountLabel;accountbalance\n" +
			"2026-09-14;2026-09-14;\"CARTE 12/09 CAFE\";\"Restaurants\";\"Loisirs\";\"cafe\";\"-45,50\";0004;BoursoBank;1954.50\n2026-09-01;2026-09-01;\"VIR SALAIRE\";\"Salaire\";\"Revenus\";\"\";\"2 000,00\";0004;BoursoBank;1954.50\n",
		amounts: []int64{-45_50, 2000_00}},
	{bank: "Fineco, Italy", from: "columns: " + firefly + "it/fineco, money out has a minus", kind: checking, currency: "EUR", before: 10_00, left: 1447_70,
		file: "Conto Corrente: 1\nIntestazione Conto Corrente: ROSSI\nPeriodo Dal: 01/09/2026 Al: 30/09/2026\n\nData_Operazione;Data_Valuta;Entrate;Uscite;Descrizione;Descrizione_Completa;Stato;Moneymap\n" +
			"27/09/2026;27/09/2026;1.500,00;;Stipendio;Stipendio settembre;Contabilizzato;Entrate\n15/09/2026;14/09/2026;;-62,30;PagoBancomat;ESSELUNGA;Contabilizzato;Spesa\n",
		amounts: []int64{1500_00, -62_30}},
}
