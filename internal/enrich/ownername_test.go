package enrich

import (
	"testing"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// BCA prints at most 18 characters of a name, so the owner's own transfers arrive with
// the name cut off.
func TestDetectSelfTransfer_CutOffOwnerName(t *testing.T) {
	bca := sqlc.Account{ID: 6, Provider: "bca", Name: "BCA", IsOwn: 1, Tracked: 1}
	jago := sqlc.Account{ID: 2, Provider: "jago", Name: "Jago · Kantong Utama", IsOwn: 1, Tracked: 1}
	own := []sqlc.Account{bca, jago}
	owners := []string{"Jane Doe Smitherson"}

	txn := sqlc.Transaction{
		AccountID:        bca.ID,
		AmountMinor:      -50000000,
		RawDescription:   "BI-FAST DB | BIF TRANSFER KE | Jago | JANE DOE SMITHERSO",
		CounterpartyName: "JANE DOE SMITHERSO",
		CounterpartyBank: "Jago",
	}
	info := DetectSelfTransfer(txn, bca, owners, own)
	if !info.IsSelfTransfer {
		t.Fatal("expected a transfer to the owner's cut-off name to be a self-transfer")
	}
	if info.TargetProvider != "jago" || info.TargetAccountID != jago.ID {
		t.Errorf("target = %s/%d, want jago/%d", info.TargetProvider, info.TargetAccountID, jago.ID)
	}

	// A short prefix of the owner's name could be someone else.
	for _, name := range []string{"JANE DOE", "JANE DOE SM", "JANE DOE SMYTHE"} {
		other := txn
		other.CounterpartyName = name
		other.RawDescription = "BI-FAST DB | BIF TRANSFER KE | Jago | " + name
		if DetectSelfTransfer(other, bca, owners, own).IsSelfTransfer {
			t.Errorf("%q: expected no self-transfer", name)
		}
	}
}
