package bills

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestFilterPaidSuppressesPostedLoanInstallment205(t *testing.T) {
	due := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	upcoming := []Bill{
		{AccountID: "loan-1", Name: "Student Loan", Amount: money.New(32000, "USD"), DueDate: due},
		{AccountID: "recurring:r2", Name: "Software", Amount: money.New(3900, "USD"), DueDate: due},
	}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "loan-1", Date: due, Amount: money.New(32000, "USD"), TransferAccountID: "chk"},
	}
	// A purchase of $320.00 on the same day pays nothing (#736).
	if left := FilterPaid(upcoming, nil, []domain.Transaction{{ID: "t1", AccountID: "loan-1", Date: due, Amount: money.New(-32000, "USD")}}); len(left) != 2 {
		t.Fatalf("a purchase counts as the payment: %+v", left)
	}
	got := FilterPaid(upcoming, func(b Bill) bool { return false }, txns)
	if len(got) != 1 || got[0].AccountID != "recurring:r2" {
		t.Fatalf("expected posted loan installment to be suppressed, got %+v", got)
	}
}
