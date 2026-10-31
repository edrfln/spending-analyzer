package enrich

import (
	"context"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// Jago "Transfer Keluar" rows carry no recipient name, only the destination bank and
// account number, so an own-account transfer is recognised by the number alone.
func TestDetectSelfTransfer_ByAccountNumber(t *testing.T) {
	blu := sqlc.Account{ID: 1, Provider: "blu", Name: "Blu (BCA Digital)", AccountNo: "003112568076", IsOwn: 1, Tracked: 1}
	jago := sqlc.Account{ID: 2, Provider: "jago", Name: "Jago · Kantong Utama", IsOwn: 1, Tracked: 1}
	bca := sqlc.Account{ID: 6, Provider: "bca", Name: "BCA", IsOwn: 1}
	own := []sqlc.Account{blu, jago, bca}

	txn := sqlc.Transaction{
		AccountID:           jago.ID,
		AmountMinor:         -124500000,
		RawDescription:      "Transfer Keluar ID# 261007JAGBIDJA00138800",
		CounterpartyBank:    "BCA Digital",
		CounterpartyAccount: "0031 1256-8076",
	}

	info := DetectSelfTransfer(txn, jago, []string{"SOMEONE ELSE"}, own)
	if !info.IsSelfTransfer {
		t.Fatal("expected a transfer to the user's own Blu account number to be a self-transfer")
	}
	// "BCA Digital" contains "BCA"; the account number must win over that bank-name guess.
	if info.TargetAccountID != blu.ID || info.TargetProvider != "blu" {
		t.Errorf("target = %s/%d, want blu/%d", info.TargetProvider, info.TargetAccountID, blu.ID)
	}

	// Without a stored number it is someone else's account as far as the app can tell.
	noNumbers := []sqlc.Account{{ID: 1, Provider: "blu", Name: "Blu (BCA Digital)", IsOwn: 1}, jago, bca}
	if DetectSelfTransfer(txn, jago, []string{"SOMEONE ELSE"}, noNumbers).IsSelfTransfer {
		t.Error("expected no self-transfer when no own account has that number")
	}

	// A different number at the same bank is a transfer to someone else.
	other := txn
	other.CounterpartyAccount = "003199999999"
	if DetectSelfTransfer(other, jago, []string{"SOMEONE ELSE"}, own).IsSelfTransfer {
		t.Error("expected a different BCA Digital account to stay a transfer to someone else")
	}
}

func TestPipeline_TransferToOwnAccountNumberIsNotSpending(t *testing.T) {
	ctx := context.Background()
	st := setupTestStore(t)
	q := st.Queries()

	if _, err := st.DB().Exec("UPDATE accounts SET account_no = '003112568076' WHERE provider = 'blu'"); err != nil {
		t.Fatalf("setting blu account number: %v", err)
	}
	jago, err := q.GetAccountByProvider(ctx, "jago")
	if err != nil {
		t.Fatalf("jago account: %v", err)
	}
	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{AccountID: jago.ID, FileHash: "accountno-test"})
	if err != nil {
		t.Fatalf("creating import: %v", err)
	}
	if _, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:           jago.ID,
		ImportID:            imp.ID,
		PostedAt:            "2026-10-07T09:00:00+07:00",
		AmountMinor:         -124500000,
		RawDescription:      "Transfer Keluar ID# 261007JAGBIDJA00138800",
		CounterpartyBank:    "BCA Digital",
		CounterpartyAccount: "003112568076",
		RowHash:             "accountno-test-1",
	}); err != nil {
		t.Fatalf("inserting transaction: %v", err)
	}

	if err := NewPipeline(st, categorize.NewCategorizer(st), []string{"SOMEONE ELSE"}).RecomputeAll(ctx); err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}

	txns, err := q.ListAllTransactions(ctx)
	if err != nil || len(txns) != 1 {
		t.Fatalf("listing transactions: %v (%d rows)", err, len(txns))
	}
	e, err := q.GetEnrichmentByTransactionID(ctx, txns[0].ID)
	if err != nil {
		t.Fatalf("enrichment: %v", err)
	}
	// No matching Blu row is imported, so it is set aside rather than paired.
	if e.Kind != "untracked_transfer" {
		t.Errorf("kind = %q, want untracked_transfer", e.Kind)
	}
}
