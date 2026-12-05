package importdraft

import (
	"strings"
	"testing"
)

func TestCSVReasonPreservesAccountCurrencyMismatch211(t *testing.T) {
	translate := func(key string, _ ...any) string { return "TRANSLATED:" + key }
	reason := "currency USD does not match account currency EUR"
	got := CSVReason(reason, translate)
	if got != reason {
		t.Fatalf("CSVReason(%q) = %q, want verbatim mismatch message", reason, got)
	}
	if strings.Contains(got, "tc4n6.currencyInvalid") {
		t.Fatalf("must not relabel valid currency mismatch as invalid currency: %q", got)
	}
}
