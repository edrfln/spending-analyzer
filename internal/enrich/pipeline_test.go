package enrich

import (
	"context"
	"database/sql"
	"math"
	"os"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

func setupTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory store: %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
	})
	return st
}

func TestPipeline_BluAndSeaBankSeptIntegration(t *testing.T) {
	ctx := context.Background()
	st := setupTestStore(t)

	// Owner names includes both JOHN DOE and JANE DOE (redacted golden test name)
	ownerNames := []string{"JOHN DOE", "JANE DOE"}
	cat := categorize.NewCategorizer(st)
	pipeline := NewPipeline(st, cat, ownerNames)

	// 1. Ingest Blu September 2026 CSV
	bluCSVBytes, err := os.ReadFile("../../testdata/blu_sept_2026.csv")
	if err != nil {
		t.Fatalf("failed to read blu_sept_2026.csv: %v", err)
	}

	ingestSvc := ingest.NewService(st, ingest.WithParsersDir("../../parsers"))
	bluResult, err := ingestSvc.ImportBytes(ctx, 0, "blu_sept_2026.csv", bluCSVBytes)
	if err != nil {
		t.Fatalf("failed to ingest blu statement: %v", err)
	}
	if bluResult.AddedRows != 82 {
		t.Fatalf("expected 82 rows added from Blu, got %d", bluResult.AddedRows)
	}

	// 2. Ingest SeaBank sample PDF
	seabankPDFBytes, err := os.ReadFile("../../parsers/tests/golden/seabank_sample.pdf")
	if err != nil {
		t.Fatalf("failed to read seabank_sample.pdf: %v", err)
	}

	seabankResult, err := ingestSvc.ImportBytes(ctx, 0, "seabank_sample.pdf", seabankPDFBytes)
	if err != nil {
		t.Fatalf("failed to ingest seabank statement: %v", err)
	}
	if seabankResult.AddedRows == 0 {
		t.Fatalf("expected rows added from SeaBank, got %d", seabankResult.AddedRows)
	}

	// 3. Execute enrichment pipeline
	if err := pipeline.RecomputeAll(ctx); err != nil {
		t.Fatalf("pipeline.RecomputeAll failed: %v", err)
	}

	// 4. Verify Criterion 1: Blu + SeaBank Sept transfers on 1 Sep pair up
	allTxns, err := st.Queries().ListAllTransactions(ctx)
	if err != nil {
		t.Fatalf("listing transactions: %v", err)
	}

	var blu1SepTxn *sqlc.Transaction
	var seabank1SepTxn *sqlc.Transaction

	for _, tx := range allTxns {
		if tx.ImportID == bluResult.ImportID && tx.AmountMinor == -200000000 { // -Rp2.000.000
			blu1SepTxn = &tx
		}
		if tx.ImportID == seabankResult.ImportID && tx.AmountMinor == 200000000 { // +Rp2.000.000
			seabank1SepTxn = &tx
		}
	}

	if blu1SepTxn == nil {
		t.Fatal("could not find Blu 1 Sep transfer of -2.000.000")
	}
	if seabank1SepTxn == nil {
		t.Fatal("could not find SeaBank 1 Sep transfer of +2.000.000")
	}

	bluEnrich, err := st.Queries().GetEnrichmentByTransactionID(ctx, blu1SepTxn.ID)
	if err != nil {
		t.Fatalf("getting blu 1 Sep enrichment: %v", err)
	}
	seabankEnrich, err := st.Queries().GetEnrichmentByTransactionID(ctx, seabank1SepTxn.ID)
	if err != nil {
		t.Fatalf("getting seabank 1 Sep enrichment: %v", err)
	}

	if bluEnrich.Kind != "internal_transfer" {
		t.Errorf("expected blu 1 Sep kind to be 'internal_transfer', got %q", bluEnrich.Kind)
	}
	if seabankEnrich.Kind != "internal_transfer" {
		t.Errorf("expected seabank 1 Sep kind to be 'internal_transfer', got %q", seabankEnrich.Kind)
	}
	if !bluEnrich.TransferPairID.Valid || bluEnrich.TransferPairID.String == "" {
		t.Error("expected valid TransferPairID for blu 1 Sep")
	}
	if bluEnrich.TransferPairID.String != seabankEnrich.TransferPairID.String {
		t.Errorf("transfer_pair_id mismatch: blu=%s, seabank=%s", bluEnrich.TransferPairID.String, seabankEnrich.TransferPairID.String)
	}

	// 5. Verify Criterion 2: Blu Sept real spending ≈ Rp7.2M (not Rp14.9M)
	var totalBluDebitMinor int64
	var bluRealSpendMinor int64
	var spendRowCount int
	var uncategorizedRowCount int

	uncatCat, err := st.Queries().GetCategoryByName(ctx, "Uncategorized")
	if err != nil {
		t.Fatalf("getting Uncategorized category: %v", err)
	}

	for _, tx := range allTxns {
		if tx.ImportID != bluResult.ImportID {
			continue
		}
		if tx.AmountMinor < 0 {
			totalBluDebitMinor += int64(math.Abs(float64(tx.AmountMinor)))
		}

		enrich, err := st.Queries().GetEnrichmentByTransactionID(ctx, tx.ID)
		if err != nil {
			t.Fatalf("getting enrichment for txn %d: %v", tx.ID, err)
		}

		if enrich.Kind == "spend" {
			spendRowCount++
			bluRealSpendMinor += int64(math.Abs(float64(tx.AmountMinor)))
			if enrich.CategoryID.Valid && enrich.CategoryID.Int64 == uncatCat.ID {
				uncategorizedRowCount++
			}
		}
	}

	// Raw Blu expense was ~14.9M (1491641250 cents)
	if totalBluDebitMinor != 1491641250 {
		t.Errorf("total raw blu expense = %d; want 1491641250", totalBluDebitMinor)
	}

	// Real spending should exclude transfers to own accounts (~Rp7.7M):
	// Blu Sept real spending ≈ Rp7.2M not Rp14.9M (around 6.9M - 7.3M cents)
	const minExpectedRealSpend = 690000000 // Rp6.9M in cents
	const maxExpectedRealSpend = 730000000 // Rp7.3M in cents
	if bluRealSpendMinor < minExpectedRealSpend || bluRealSpendMinor > maxExpectedRealSpend {
		t.Errorf("real spending = %d cents (~Rp%.2fM); want ≈ Rp7.2M (between %d and %d cents)",
			bluRealSpendMinor, float64(bluRealSpendMinor)/1e8, minExpectedRealSpend, maxExpectedRealSpend)
	}

	// 6. Verify Criterion 3: <5% Uncategorized
	uncatPercentage := float64(uncategorizedRowCount) / float64(spendRowCount) * 100.0
	if uncatPercentage >= 5.0 {
		t.Errorf("uncategorized rate = %.2f%% (%d/%d); want < 5%%",
			uncatPercentage, uncategorizedRowCount, spendRowCount)
	}

	// 7. Verify Fees folded with parent
	var feeFound bool
	for _, tx := range allTxns {
		enrich, _ := st.Queries().GetEnrichmentByTransactionID(ctx, tx.ID)
		if enrich.Kind == "fee" {
			feeFound = true
			if !enrich.ParentTransactionID.Valid || enrich.ParentTransactionID.Int64 == 0 {
				t.Errorf("expected fee txn %d to link to parent_transaction_id", tx.ID)
			}
		}
	}
	if !feeFound {
		t.Error("expected at least one fee transaction in Blu dataset")
	}

	// 8. Verify Manual Overrides Survive Recompute
	// Manually update one transaction
	manualTxn := allTxns[10]
	_, err = st.Queries().UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: manualTxn.ID,
		Kind:          "spend",
		CategoryID:    sql.NullInt64{Int64: uncatCat.ID, Valid: true},
		IsOneOff:      1,
		IsManual:      1,
	})
	if err != nil {
		t.Fatalf("setting manual enrichment: %v", err)
	}

	// Recompute again
	if err := pipeline.RecomputeAll(ctx); err != nil {
		t.Fatalf("recompute failed: %v", err)
	}

	afterEnrich, err := st.Queries().GetEnrichmentByTransactionID(ctx, manualTxn.ID)
	if err != nil {
		t.Fatalf("fetching manual enrichment after recompute: %v", err)
	}
	if afterEnrich.IsManual != 1 || afterEnrich.IsOneOff != 1 {
		t.Errorf("manual override was not preserved: is_manual=%d, is_one_off=%d", afterEnrich.IsManual, afterEnrich.IsOneOff)
	}
}
