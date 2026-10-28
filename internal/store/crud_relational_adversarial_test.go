package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// helper to assert that foreign keys are completely consistent in SQLite
func assertNoFKViolations(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query("PRAGMA foreign_key_check;")
	require.NoError(t, err)
	defer rows.Close()

	var violations []string
	for rows.Next() {
		var table, parent string
		var rowid int64
		var fkid int
		require.NoError(t, rows.Scan(&table, &rowid, &parent, &fkid))
		violations = append(violations, fmt.Sprintf("table=%s rowid=%d parent=%s fkid=%d", table, rowid, parent, fkid))
	}
	require.NoError(t, rows.Err())
	assert.Empty(t, violations, "PRAGMA foreign_key_check detected FK violations: %v", violations)
}

// TestAdversarial_All8Entities_CRUD exercises Create, Read, Update, Delete methods
// across all 8 entities using store.Queries().
func TestAdversarial_All8Entities_CRUD(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	require.NotNil(t, q)

	// ---------------------------------------------------------
	// 1. Accounts CRUD
	// ---------------------------------------------------------
	acc, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
		Provider:  "octo",
		AccountNo: "705123456789",
		Name:      "CIMB Niaga Octo",
		Kind:      "bank",
		IsOwn:     1,
		Tracked:   1,
	})
	require.NoError(t, err)
	assert.Positive(t, acc.ID)
	assert.Equal(t, "octo", acc.Provider)

	// Read
	byIDAcc, err := q.GetAccountByID(ctx, acc.ID)
	require.NoError(t, err)
	assert.Equal(t, acc, byIDAcc)

	byProvAcc, err := q.GetAccountByProvider(ctx, "octo")
	require.NoError(t, err)
	assert.Equal(t, acc.ID, byProvAcc.ID)

	// Update
	updatedAcc, err := q.UpdateAccount(ctx, sqlc.UpdateAccountParams{
		ID:        acc.ID,
		Provider:  "octo_savings",
		AccountNo: "705999999999",
		Name:      "CIMB Niaga Octo Savers",
		Kind:      "bank",
		IsOwn:     1,
		Tracked:   0,
	})
	require.NoError(t, err)
	assert.Equal(t, "octo_savings", updatedAcc.Provider)
	assert.Equal(t, "705999999999", updatedAcc.AccountNo)
	assert.Equal(t, int64(0), updatedAcc.Tracked)

	// Delete
	err = q.DeleteAccount(ctx, acc.ID)
	require.NoError(t, err)
	_, err = q.GetAccountByID(ctx, acc.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// Re-create an account for downstream entity tests
	testAcc, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
		Provider:  "testbank",
		AccountNo: "111222333",
		Name:      "Test Account",
		Kind:      "bank",
		IsOwn:     1,
		Tracked:   1,
	})
	require.NoError(t, err)

	// ---------------------------------------------------------
	// 2. Imports CRUD
	// ---------------------------------------------------------
	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID:      testAcc.ID,
		FileHash:       "adversarial_hash_import_001",
		PeriodStart:    sql.NullString{String: "2026-02-01", Valid: true},
		PeriodEnd:      sql.NullString{String: "2026-02-28", Valid: true},
		OpeningBalance: 500000000,
		ClosingBalance: 650000000,
	})
	require.NoError(t, err)
	assert.Positive(t, imp.ID)
	assert.Equal(t, "adversarial_hash_import_001", imp.FileHash)

	// Read
	byIDImp, err := q.GetImportByID(ctx, imp.ID)
	require.NoError(t, err)
	assert.Equal(t, imp.ID, byIDImp.ID)
	assert.Equal(t, imp.FileHash, byIDImp.FileHash)

	byHashImp, err := q.GetImportByFileHash(ctx, imp.FileHash)
	require.NoError(t, err)
	assert.Equal(t, imp.ID, byHashImp.ID)

	importsList, err := q.ListImports(ctx)
	require.NoError(t, err)
	assert.NotEmpty(t, importsList)

	// Note on Update: Imports are immutable statement records, no UpdateImport method in querier.
	// Delete
	impToDelete, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID: testAcc.ID,
		FileHash:  "import_to_delete_hash",
	})
	require.NoError(t, err)
	err = q.DeleteImport(ctx, impToDelete.ID)
	require.NoError(t, err)
	_, err = q.GetImportByID(ctx, impToDelete.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// ---------------------------------------------------------
	// 3. Transactions CRUD
	// ---------------------------------------------------------
	now := time.Now().UTC().Format(time.RFC3339)
	txParams := sqlc.InsertTransactionParams{
		AccountID:           testAcc.ID,
		ImportID:            imp.ID,
		PostedAt:            now,
		AmountMinor:         -7500000, // -75.000 IDR
		BalanceMinor:        492500000,
		RawDescription:      "WARUNG KOPI ADVERSARIAL",
		TxnType:             "DB",
		CounterpartyName:    "Warung Kopi",
		CounterpartyBank:    "BCA",
		CounterpartyAccount: "888999",
		Ref:                 "REF-CRUD-001",
		RowHash:             "row_hash_crud_001",
	}

	rowsAff, err := q.InsertTransaction(ctx, txParams)
	require.NoError(t, err)
	assert.Equal(t, int64(1), rowsAff)

	// Read
	txByHash, err := q.GetTransactionByRowHash(ctx, "row_hash_crud_001")
	require.NoError(t, err)
	assert.Equal(t, txParams.RawDescription, txByHash.RawDescription)

	txByID, err := q.GetTransactionByID(ctx, txByHash.ID)
	require.NoError(t, err)
	assert.Equal(t, txByHash.ID, txByID.ID)

	byAccList, err := q.ListTransactionsByAccount(ctx, testAcc.ID)
	require.NoError(t, err)
	assert.Len(t, byAccList, 1)

	byImpList, err := q.ListTransactionsByImport(ctx, imp.ID)
	require.NoError(t, err)
	assert.Len(t, byImpList, 1)

	// Note on Update: Financial ledger transactions are immutable by design; mutations are captured via enrichments.
	// Delete
	txToDeleteParams := txParams
	txToDeleteParams.RowHash = "row_hash_crud_delete"
	_, err = q.InsertTransaction(ctx, txToDeleteParams)
	require.NoError(t, err)
	txToDelete, err := q.GetTransactionByRowHash(ctx, txToDeleteParams.RowHash)
	require.NoError(t, err)

	err = q.DeleteTransaction(ctx, txToDelete.ID)
	require.NoError(t, err)
	_, err = q.GetTransactionByID(ctx, txToDelete.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// ---------------------------------------------------------
	// 4. Categories CRUD
	// ---------------------------------------------------------
	cat, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:                 "Hobbies & Gaming",
		Color:                "#4A90E2",
		ParentID:             sql.NullInt64{Valid: false},
		ExcludedFromSpending: 0,
	})
	require.NoError(t, err)
	assert.Positive(t, cat.ID)

	// Read
	catByID, err := q.GetCategoryByID(ctx, cat.ID)
	require.NoError(t, err)
	assert.Equal(t, cat.Name, catByID.Name)

	catByName, err := q.GetCategoryByName(ctx, "Hobbies & Gaming")
	require.NoError(t, err)
	assert.Equal(t, cat.ID, catByName.ID)

	// Update
	catUpdated, err := q.UpdateCategory(ctx, sqlc.UpdateCategoryParams{
		ID:                   cat.ID,
		Name:                 "Hobbies, Board Games & Gaming",
		Color:                "#50E3C2",
		ParentID:             sql.NullInt64{Valid: false},
		ExcludedFromSpending: 1,
	})
	require.NoError(t, err)
	assert.Equal(t, "Hobbies, Board Games & Gaming", catUpdated.Name)
	assert.Equal(t, int64(1), catUpdated.ExcludedFromSpending)

	// Delete
	catToDelete, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:  "Temp Category To Delete",
		Color: "#999999",
	})
	require.NoError(t, err)
	err = q.DeleteCategory(ctx, catToDelete.ID)
	require.NoError(t, err)
	_, err = q.GetCategoryByID(ctx, catToDelete.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// ---------------------------------------------------------
	// 5. Platforms CRUD
	// ---------------------------------------------------------
	plat, err := q.CreatePlatform(ctx, "Tokopedia")
	require.NoError(t, err)
	assert.Positive(t, plat.ID)
	assert.Equal(t, "Tokopedia", plat.Name)

	// Read
	platByID, err := q.GetPlatformByID(ctx, plat.ID)
	require.NoError(t, err)
	assert.Equal(t, plat.Name, platByID.Name)

	platByName, err := q.GetPlatformByName(ctx, "Tokopedia")
	require.NoError(t, err)
	assert.Equal(t, plat.ID, platByName.ID)

	// Delete
	platToDelete, err := q.CreatePlatform(ctx, "TempPlatform")
	require.NoError(t, err)
	err = q.DeletePlatform(ctx, platToDelete.ID)
	require.NoError(t, err)
	_, err = q.GetPlatformByID(ctx, platToDelete.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// ---------------------------------------------------------
	// 6. Merchants CRUD
	// ---------------------------------------------------------
	merch, err := q.CreateMerchant(ctx, sqlc.CreateMerchantParams{
		Name:              "Gramedia Book Store",
		DefaultCategoryID: sql.NullInt64{Int64: cat.ID, Valid: true},
		DefaultPlatformID: sql.NullInt64{Int64: plat.ID, Valid: true},
	})
	require.NoError(t, err)
	assert.Positive(t, merch.ID)

	// Read
	merchByID, err := q.GetMerchantByID(ctx, merch.ID)
	require.NoError(t, err)
	assert.Equal(t, merch.Name, merchByID.Name)

	merchByName, err := q.GetMerchantByName(ctx, "Gramedia Book Store")
	require.NoError(t, err)
	assert.Equal(t, merch.ID, merchByName.ID)

	// Update
	merchUpdated, err := q.UpdateMerchant(ctx, sqlc.UpdateMerchantParams{
		ID:                merch.ID,
		Name:              "Gramedia Matraman",
		DefaultCategoryID: sql.NullInt64{Valid: false},
		DefaultPlatformID: sql.NullInt64{Valid: false},
	})
	require.NoError(t, err)
	assert.Equal(t, "Gramedia Matraman", merchUpdated.Name)
	assert.False(t, merchUpdated.DefaultCategoryID.Valid)

	// Delete
	merchToDelete, err := q.CreateMerchant(ctx, sqlc.CreateMerchantParams{
		Name: "Temp Merchant To Delete",
	})
	require.NoError(t, err)
	err = q.DeleteMerchant(ctx, merchToDelete.ID)
	require.NoError(t, err)
	_, err = q.GetMerchantByID(ctx, merchToDelete.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// ---------------------------------------------------------
	// 7. Category Rules CRUD
	// ---------------------------------------------------------
	rule, err := q.CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
		Priority:     88,
		MatchField:   "raw_description",
		Pattern:      "GRAMEDIA",
		CategoryID:   sql.NullInt64{Int64: cat.ID, Valid: true},
		PlatformID:   sql.NullInt64{Int64: plat.ID, Valid: true},
		MerchantID:   sql.NullInt64{Int64: merch.ID, Valid: true},
		KindOverride: sql.NullString{String: "shopping", Valid: true},
	})
	require.NoError(t, err)
	assert.Positive(t, rule.ID)
	assert.Equal(t, int64(88), rule.Priority)

	// Read
	ruleByID, err := q.GetCategoryRuleByID(ctx, rule.ID)
	require.NoError(t, err)
	assert.Equal(t, rule.Pattern, ruleByID.Pattern)

	rulesList, err := q.ListCategoryRules(ctx)
	require.NoError(t, err)
	assert.NotEmpty(t, rulesList)

	// Update
	ruleUpdated, err := q.UpdateCategoryRule(ctx, sqlc.UpdateCategoryRuleParams{
		ID:           rule.ID,
		Priority:     95,
		MatchField:   "counterparty_name",
		Pattern:      "GRAMEDIA STORE",
		CategoryID:   sql.NullInt64{Valid: false},
		PlatformID:   sql.NullInt64{Valid: false},
		MerchantID:   sql.NullInt64{Valid: false},
		KindOverride: sql.NullString{Valid: false},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(95), ruleUpdated.Priority)
	assert.Equal(t, "GRAMEDIA STORE", ruleUpdated.Pattern)
	assert.False(t, ruleUpdated.CategoryID.Valid)

	// Delete
	ruleToDelete, err := q.CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
		Priority:   1,
		MatchField: "ref",
		Pattern:    "DELETE_ME",
	})
	require.NoError(t, err)
	err = q.DeleteCategoryRule(ctx, ruleToDelete.ID)
	require.NoError(t, err)
	_, err = q.GetCategoryRuleByID(ctx, ruleToDelete.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// ---------------------------------------------------------
	// 8. Enrichments CRUD
	// ---------------------------------------------------------
	// Create (via Upsert)
	enr, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: txByID.ID,
		Kind:          "spend",
		CategoryID:    sql.NullInt64{Int64: cat.ID, Valid: true},
		PlatformID:    sql.NullInt64{Int64: plat.ID, Valid: true},
		MerchantID:    sql.NullInt64{Int64: merch.ID, Valid: true},
		RuleID:        sql.NullInt64{Int64: rule.ID, Valid: true},
		IsOneOff:      0,
		IsManual:      0,
	})
	require.NoError(t, err)
	assert.Equal(t, txByID.ID, enr.TransactionID)
	assert.Equal(t, "spend", enr.Kind)

	// Read
	enrByID, err := q.GetEnrichmentByTransactionID(ctx, txByID.ID)
	require.NoError(t, err)
	assert.Equal(t, enr.TransactionID, enrByID.TransactionID)

	// Update (via Upsert override)
	enrUpdated, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: txByID.ID,
		Kind:          "recreational_spend",
		CategoryID:    sql.NullInt64{Valid: false},
		PlatformID:    sql.NullInt64{Valid: false},
		MerchantID:    sql.NullInt64{Valid: false},
		RuleID:        sql.NullInt64{Valid: false},
		IsOneOff:      1,
		IsManual:      1,
	})
	require.NoError(t, err)
	assert.Equal(t, "recreational_spend", enrUpdated.Kind)
	assert.Equal(t, int64(1), enrUpdated.IsManual)
	assert.False(t, enrUpdated.CategoryID.Valid)

	// Delete
	err = q.DeleteEnrichment(ctx, txByID.ID)
	require.NoError(t, err)
	_, err = q.GetEnrichmentByTransactionID(ctx, txByID.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// Underlying transaction remains intact
	txStillExists, err := q.GetTransactionByID(ctx, txByID.ID)
	require.NoError(t, err)
	assert.Equal(t, txByID.ID, txStillExists.ID)

	assertNoFKViolations(t, s.DB())
}

// TestAdversarial_ForeignKeyCascades_AccountCascade tests that deleting an account
// cascades through imports, transactions, and enrichments, leaving no dangling rows.
func TestAdversarial_ForeignKeyCascades_AccountCascade(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	db := s.DB()

	// 1. Create an isolated account
	acc, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
		Provider: "isolated_bank",
		Name:     "Isolated Bank Account",
		Kind:     "bank",
	})
	require.NoError(t, err)

	// 2. Create 3 imports under this account
	var importIDs []int64
	for i := 1; i <= 3; i++ {
		imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
			AccountID: acc.ID,
			FileHash:  fmt.Sprintf("cascade_imp_hash_%d", i),
		})
		require.NoError(t, err)
		importIDs = append(importIDs, imp.ID)
	}

	// 3. Create 5 transactions under each import (total 15 transactions) and enrich each
	var txIDs []int64
	for impIdx, impID := range importIDs {
		for tIdx := 1; tIdx <= 5; tIdx++ {
			rowHash := fmt.Sprintf("cascade_tx_hash_%d_%d", impIdx, tIdx)
			aff, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
				AccountID:      acc.ID,
				ImportID:       impID,
				PostedAt:       "2026-03-01T10:00:00Z",
				AmountMinor:    100000,
				BalanceMinor:   500000,
				RawDescription: fmt.Sprintf("Cascade Item %d-%d", impIdx, tIdx),
				TxnType:        "CR",
				RowHash:        rowHash,
			})
			require.NoError(t, err)
			require.Equal(t, int64(1), aff)

			tx, err := q.GetTransactionByRowHash(ctx, rowHash)
			require.NoError(t, err)
			txIDs = append(txIDs, tx.ID)

			// Add enrichment
			_, err = q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
				TransactionID: tx.ID,
				Kind:          "income",
			})
			require.NoError(t, err)
		}
	}

	// Sanity checks prior to cascade deletion
	assert.Len(t, txIDs, 15)
	var preImpCount, preTxCount, preEnrCount int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM imports WHERE account_id = ?", acc.ID).Scan(&preImpCount))
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM transactions WHERE account_id = ?", acc.ID).Scan(&preTxCount))
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM enrichments WHERE transaction_id IN (SELECT id FROM transactions WHERE account_id = ?)", acc.ID).Scan(&preEnrCount))
	assert.Equal(t, 3, preImpCount)
	assert.Equal(t, 15, preTxCount)
	assert.Equal(t, 15, preEnrCount)

	// ACT: Delete the account
	err = q.DeleteAccount(ctx, acc.ID)
	require.NoError(t, err)

	// ASSERT: Account is deleted
	_, err = q.GetAccountByID(ctx, acc.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// ASSERT: All 3 imports are cascade deleted
	for _, impID := range importIDs {
		_, err := q.GetImportByID(ctx, impID)
		assert.ErrorIs(t, err, sql.ErrNoRows, "import %d should have been cascade deleted", impID)
	}

	// ASSERT: All 15 transactions are cascade deleted
	for _, txID := range txIDs {
		_, err := q.GetTransactionByID(ctx, txID)
		assert.ErrorIs(t, err, sql.ErrNoRows, "transaction %d should have been cascade deleted", txID)
	}

	// ASSERT: All 15 enrichments are cascade deleted
	for _, txID := range txIDs {
		_, err := q.GetEnrichmentByTransactionID(ctx, txID)
		assert.ErrorIs(t, err, sql.ErrNoRows, "enrichment for transaction %d should have been cascade deleted", txID)
	}

	// Verify database global consistency
	assertNoFKViolations(t, db)
}

// TestAdversarial_ForeignKeyCascades_ImportCascade tests that deleting an import
// cascades through its transactions and enrichments, but preserves the parent account.
func TestAdversarial_ForeignKeyCascades_ImportCascade(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	db := s.DB()

	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID: blu.ID,
		FileHash:  "import_cascade_test_hash",
	})
	require.NoError(t, err)

	var txIDs []int64
	for i := 1; i <= 5; i++ {
		rowHash := fmt.Sprintf("imp_cascade_tx_%d", i)
		_, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
			AccountID:      blu.ID,
			ImportID:       imp.ID,
			PostedAt:       "2026-03-05T12:00:00Z",
			AmountMinor:    -50000,
			BalanceMinor:   1000000,
			RawDescription: fmt.Sprintf("Import Cascade Tx %d", i),
			TxnType:        "DB",
			RowHash:        rowHash,
		})
		require.NoError(t, err)
		tx, err := q.GetTransactionByRowHash(ctx, rowHash)
		require.NoError(t, err)
		txIDs = append(txIDs, tx.ID)

		_, err = q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
			TransactionID: tx.ID,
			Kind:          "spend",
		})
		require.NoError(t, err)
	}

	// Delete the import
	err = q.DeleteImport(ctx, imp.ID)
	require.NoError(t, err)

	// Import is gone
	_, err = q.GetImportByID(ctx, imp.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// All transactions in that import are gone
	for _, txID := range txIDs {
		_, err := q.GetTransactionByID(ctx, txID)
		assert.ErrorIs(t, err, sql.ErrNoRows)

		_, err = q.GetEnrichmentByTransactionID(ctx, txID)
		assert.ErrorIs(t, err, sql.ErrNoRows)
	}

	// Account remains intact
	bluAccountStillThere, err := q.GetAccountByID(ctx, blu.ID)
	require.NoError(t, err)
	assert.Equal(t, blu.ID, bluAccountStillThere.ID)

	assertNoFKViolations(t, db)
}

// TestAdversarial_ForeignKeyCascades_TransactionCascade tests that deleting a single
// transaction cascade deletes its enrichment.
func TestAdversarial_ForeignKeyCascades_TransactionCascade(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	db := s.DB()

	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID: blu.ID,
		FileHash:  "single_tx_cascade_hash",
	})
	require.NoError(t, err)

	const rowHash = "single_tx_cascade_row_hash"
	_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:      blu.ID,
		ImportID:       imp.ID,
		PostedAt:       "2026-03-01T00:00:00Z",
		AmountMinor:    12345,
		BalanceMinor:   67890,
		RawDescription: "Single Tx",
		TxnType:        "CR",
		RowHash:        rowHash,
	})
	require.NoError(t, err)

	tx, err := q.GetTransactionByRowHash(ctx, rowHash)
	require.NoError(t, err)

	_, err = q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: tx.ID,
		Kind:          "income",
	})
	require.NoError(t, err)

	// Delete transaction
	err = q.DeleteTransaction(ctx, tx.ID)
	require.NoError(t, err)

	// Transaction is deleted
	_, err = q.GetTransactionByID(ctx, tx.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// Enrichment is deleted
	_, err = q.GetEnrichmentByTransactionID(ctx, tx.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	assertNoFKViolations(t, db)
}

// TestAdversarial_ForeignKeySetNull_AllRelations tests ON DELETE SET NULL for:
// - Category: child category, merchant, rule, enrichment
// - Platform: merchant, rule, enrichment
// - Merchant: rule, enrichment
// - Rule: enrichment
// - Transaction: enrichment parent_transaction_id
func TestAdversarial_ForeignKeySetNull_AllRelations(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	db := s.DB()

	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID: blu.ID,
		FileHash:  "set_null_test_imp",
	})
	require.NoError(t, err)

	// Create 2 transactions (Tx1 and Tx2)
	_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:      blu.ID,
		ImportID:       imp.ID,
		PostedAt:       "2026-03-10T10:00:00Z",
		AmountMinor:    100,
		BalanceMinor:   100,
		RawDescription: "Tx 1",
		TxnType:        "CR",
		RowHash:        "setnull_tx1_hash",
	})
	require.NoError(t, err)
	tx1, err := q.GetTransactionByRowHash(ctx, "setnull_tx1_hash")
	require.NoError(t, err)

	_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:      blu.ID,
		ImportID:       imp.ID,
		PostedAt:       "2026-03-10T10:05:00Z",
		AmountMinor:    200,
		BalanceMinor:   300,
		RawDescription: "Tx 2",
		TxnType:        "CR",
		RowHash:        "setnull_tx2_hash",
	})
	require.NoError(t, err)
	tx2, err := q.GetTransactionByRowHash(ctx, "setnull_tx2_hash")
	require.NoError(t, err)

	// 1. Categories SET NULL
	parentCat, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:  "Parent Cat",
		Color: "#111111",
	})
	require.NoError(t, err)

	childCat, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:     "Child Cat",
		Color:    "#222222",
		ParentID: sql.NullInt64{Int64: parentCat.ID, Valid: true},
	})
	require.NoError(t, err)

	testPlat, err := q.CreatePlatform(ctx, "SetNullPlatform")
	require.NoError(t, err)

	testMerch, err := q.CreateMerchant(ctx, sqlc.CreateMerchantParams{
		Name:              "SetNullMerchant",
		DefaultCategoryID: sql.NullInt64{Int64: parentCat.ID, Valid: true},
		DefaultPlatformID: sql.NullInt64{Int64: testPlat.ID, Valid: true},
	})
	require.NoError(t, err)

	testRule, err := q.CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
		Priority:   50,
		MatchField: "raw_description",
		Pattern:    "SETNULL",
		CategoryID: sql.NullInt64{Int64: parentCat.ID, Valid: true},
		PlatformID: sql.NullInt64{Int64: testPlat.ID, Valid: true},
		MerchantID: sql.NullInt64{Int64: testMerch.ID, Valid: true},
	})
	require.NoError(t, err)

	testEnr, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID:       tx1.ID,
		Kind:                "spend",
		CategoryID:          sql.NullInt64{Int64: parentCat.ID, Valid: true},
		PlatformID:          sql.NullInt64{Int64: testPlat.ID, Valid: true},
		MerchantID:          sql.NullInt64{Int64: testMerch.ID, Valid: true},
		ParentTransactionID: sql.NullInt64{Int64: tx2.ID, Valid: true},
		RuleID:              sql.NullInt64{Int64: testRule.ID, Valid: true},
	})
	require.NoError(t, err)
	assert.Equal(t, parentCat.ID, testEnr.CategoryID.Int64)

	// ACTION 1: Delete parentCat -> check SET NULL on childCat, testMerch, testRule, testEnr
	err = q.DeleteCategory(ctx, parentCat.ID)
	require.NoError(t, err)

	cCatAfter, err := q.GetCategoryByID(ctx, childCat.ID)
	require.NoError(t, err)
	assert.False(t, cCatAfter.ParentID.Valid, "child category parent_id should be NULL")

	merchAfterCat, err := q.GetMerchantByID(ctx, testMerch.ID)
	require.NoError(t, err)
	assert.False(t, merchAfterCat.DefaultCategoryID.Valid, "merchant default_category_id should be NULL")

	ruleAfterCat, err := q.GetCategoryRuleByID(ctx, testRule.ID)
	require.NoError(t, err)
	assert.False(t, ruleAfterCat.CategoryID.Valid, "rule category_id should be NULL")

	enrAfterCat, err := q.GetEnrichmentByTransactionID(ctx, tx1.ID)
	require.NoError(t, err)
	assert.False(t, enrAfterCat.CategoryID.Valid, "enrichment category_id should be NULL")
	assertNoFKViolations(t, db)

	// ACTION 2: Delete testPlat -> check SET NULL on testMerch, testRule, testEnr
	err = q.DeletePlatform(ctx, testPlat.ID)
	require.NoError(t, err)

	merchAfterPlat, err := q.GetMerchantByID(ctx, testMerch.ID)
	require.NoError(t, err)
	assert.False(t, merchAfterPlat.DefaultPlatformID.Valid, "merchant default_platform_id should be NULL")

	ruleAfterPlat, err := q.GetCategoryRuleByID(ctx, testRule.ID)
	require.NoError(t, err)
	assert.False(t, ruleAfterPlat.PlatformID.Valid, "rule platform_id should be NULL")

	enrAfterPlat, err := q.GetEnrichmentByTransactionID(ctx, tx1.ID)
	require.NoError(t, err)
	assert.False(t, enrAfterPlat.PlatformID.Valid, "enrichment platform_id should be NULL")
	assertNoFKViolations(t, db)

	// ACTION 3: Delete testMerch -> check SET NULL on testRule, testEnr
	err = q.DeleteMerchant(ctx, testMerch.ID)
	require.NoError(t, err)

	ruleAfterMerch, err := q.GetCategoryRuleByID(ctx, testRule.ID)
	require.NoError(t, err)
	assert.False(t, ruleAfterMerch.MerchantID.Valid, "rule merchant_id should be NULL")

	enrAfterMerch, err := q.GetEnrichmentByTransactionID(ctx, tx1.ID)
	require.NoError(t, err)
	assert.False(t, enrAfterMerch.MerchantID.Valid, "enrichment merchant_id should be NULL")
	assertNoFKViolations(t, db)

	// ACTION 4: Delete testRule -> check SET NULL on testEnr (rule_id)
	err = q.DeleteCategoryRule(ctx, testRule.ID)
	require.NoError(t, err)

	enrAfterRule, err := q.GetEnrichmentByTransactionID(ctx, tx1.ID)
	require.NoError(t, err)
	assert.False(t, enrAfterRule.RuleID.Valid, "enrichment rule_id should be NULL")
	assertNoFKViolations(t, db)

	// ACTION 5: Delete tx2 -> check SET NULL on testEnr (parent_transaction_id)
	assert.True(t, enrAfterRule.ParentTransactionID.Valid)
	assert.Equal(t, tx2.ID, enrAfterRule.ParentTransactionID.Int64)

	err = q.DeleteTransaction(ctx, tx2.ID)
	require.NoError(t, err)

	enrAfterParentTx, err := q.GetEnrichmentByTransactionID(ctx, tx1.ID)
	require.NoError(t, err)
	assert.False(t, enrAfterParentTx.ParentTransactionID.Valid, "enrichment parent_transaction_id should be NULL")
	assertNoFKViolations(t, db)
}

// TestAdversarial_TypeFidelity_IntegerMinorUnits tests exact integer minor units
// preservation (no floating point imprecision, full int64 range, negative balances, math.MaxInt64).
func TestAdversarial_TypeFidelity_IntegerMinorUnits(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	testCases := []struct {
		name         string
		amount       int64
		balance      int64
		openingBal   int64
		closingBal   int64
		expectedDiff int64
	}{
		{
			name:         "Standard Rupiah 50k debit",
			amount:       -5000000, // Rp -50.000,00
			balance:      95000000, // Rp 950.000,00
			openingBal:   100000000,
			closingBal:   95000000,
			expectedDiff: -5000000,
		},
		{
			name:         "One cent minor unit (Rp 0,01)",
			amount:       1,
			balance:      1,
			openingBal:   0,
			closingBal:   1,
			expectedDiff: 1,
		},
		{
			name:         "Negative balance (Overdraft)",
			amount:       -200000000, // Rp -2.000.000
			balance:      -50000000,  // Rp -500.000
			openingBal:   150000000,
			closingBal:   -50000000,
			expectedDiff: -200000000,
		},
		{
			name:         "Large commercial amount (10 Billion Rupiah)",
			amount:       1000000000000,  // Rp 10.000.000.000,00
			balance:      50000000000000, // Rp 500.000.000.000,00
			openingBal:   49000000000000,
			closingBal:   50000000000000,
			expectedDiff: 1000000000000,
		},
		{
			name:         "Max int64 boundary",
			amount:       math.MaxInt64,
			balance:      math.MaxInt64,
			openingBal:   0,
			closingBal:   math.MaxInt64,
			expectedDiff: math.MaxInt64,
		},
		{
			name:         "Min int64 boundary",
			amount:       math.MinInt64,
			balance:      math.MinInt64,
			openingBal:   0,
			closingBal:   math.MinInt64,
			expectedDiff: math.MinInt64,
		},
	}

	for idx, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
				AccountID:      blu.ID,
				FileHash:       fmt.Sprintf("int_fidelity_imp_%d", idx),
				OpeningBalance: tc.openingBal,
				ClosingBalance: tc.closingBal,
			})
			require.NoError(t, err)
			assert.Equal(t, tc.openingBal, imp.OpeningBalance)
			assert.Equal(t, tc.closingBal, imp.ClosingBalance)

			rowHash := fmt.Sprintf("int_fidelity_tx_%d", idx)
			_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
				AccountID:      blu.ID,
				ImportID:       imp.ID,
				PostedAt:       "2026-03-15T00:00:00Z",
				AmountMinor:    tc.amount,
				BalanceMinor:   tc.balance,
				RawDescription: tc.name,
				TxnType:        "DB",
				RowHash:        rowHash,
			})
			require.NoError(t, err)

			tx, err := q.GetTransactionByRowHash(ctx, rowHash)
			require.NoError(t, err)
			assert.Equal(t, tc.amount, tx.AmountMinor, "amount_minor int64 fidelity failed")
			assert.Equal(t, tc.balance, tx.BalanceMinor, "balance_minor int64 fidelity failed")
		})
	}
}

// TestAdversarial_TypeFidelity_Booleans tests integer boolean flags across
// accounts (tracked, is_own), categories (excluded_from_spending), and enrichments (is_one_off, is_manual).
func TestAdversarial_TypeFidelity_Booleans(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	// 1. Accounts tracked / is_own
	// Case 1: is_own=0, tracked=0
	acc0, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
		Provider: "ext_bank",
		Name:     "External Account",
		Kind:     "bank",
		IsOwn:    0,
		Tracked:  0,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(0), acc0.IsOwn)
	assert.Equal(t, int64(0), acc0.Tracked)

	// Update to is_own=1, tracked=1
	accUpdated, err := q.UpdateAccount(ctx, sqlc.UpdateAccountParams{
		ID:        acc0.ID,
		Provider:  acc0.Provider,
		AccountNo: acc0.AccountNo,
		Name:      acc0.Name,
		Kind:      acc0.Kind,
		IsOwn:     1,
		Tracked:   1,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), accUpdated.IsOwn)
	assert.Equal(t, int64(1), accUpdated.Tracked)

	// 2. Categories excluded_from_spending
	cat0, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:                 "Bool Cat 0",
		Color:                "#000000",
		ExcludedFromSpending: 0,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(0), cat0.ExcludedFromSpending)

	cat1, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:                 "Bool Cat 1",
		Color:                "#111111",
		ExcludedFromSpending: 1,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), cat1.ExcludedFromSpending)

	// 3. Enrichments is_one_off, is_manual
	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID: acc0.ID,
		FileHash:  "bool_test_imp",
	})
	require.NoError(t, err)

	_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:      acc0.ID,
		ImportID:       imp.ID,
		PostedAt:       "2026-03-01T00:00:00Z",
		AmountMinor:    100,
		BalanceMinor:   100,
		RawDescription: "Bool Tx",
		TxnType:        "CR",
		RowHash:        "bool_tx_hash",
	})
	require.NoError(t, err)
	tx, err := q.GetTransactionByRowHash(ctx, "bool_tx_hash")
	require.NoError(t, err)

	enr0, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: tx.ID,
		Kind:          "spend",
		IsOneOff:      0,
		IsManual:      0,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(0), enr0.IsOneOff)
	assert.Equal(t, int64(0), enr0.IsManual)

	enr1, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: tx.ID,
		Kind:          "spend",
		IsOneOff:      1,
		IsManual:      1,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), enr1.IsOneOff)
	assert.Equal(t, int64(1), enr1.IsManual)
}

// TestAdversarial_TypeFidelity_NullabilityHandling verifies nullability transitions
// across all nullable foreign keys and string columns.
func TestAdversarial_TypeFidelity_NullabilityHandling(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	// 1. Categories parent_id NULL -> Non-NULL -> NULL
	catA, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:     "Cat A",
		Color:    "#AAAAAA",
		ParentID: sql.NullInt64{Valid: false},
	})
	require.NoError(t, err)
	assert.False(t, catA.ParentID.Valid)

	catB, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:     "Cat B",
		Color:    "#BBBBBB",
		ParentID: sql.NullInt64{Valid: false},
	})
	require.NoError(t, err)

	// Transition NULL -> Non-NULL
	catBUpdated, err := q.UpdateCategory(ctx, sqlc.UpdateCategoryParams{
		ID:       catB.ID,
		Name:     catB.Name,
		Color:    catB.Color,
		ParentID: sql.NullInt64{Int64: catA.ID, Valid: true},
	})
	require.NoError(t, err)
	assert.True(t, catBUpdated.ParentID.Valid)
	assert.Equal(t, catA.ID, catBUpdated.ParentID.Int64)

	// Transition Non-NULL -> NULL
	catBNullAgain, err := q.UpdateCategory(ctx, sqlc.UpdateCategoryParams{
		ID:       catB.ID,
		Name:     catB.Name,
		Color:    catB.Color,
		ParentID: sql.NullInt64{Valid: false},
	})
	require.NoError(t, err)
	assert.False(t, catBNullAgain.ParentID.Valid)

	// 2. Merchants default_category_id / default_platform_id NULL transitions
	plat, err := q.CreatePlatform(ctx, "MerchPlatform")
	require.NoError(t, err)

	merch, err := q.CreateMerchant(ctx, sqlc.CreateMerchantParams{
		Name:              "Nullability Merchant",
		DefaultCategoryID: sql.NullInt64{Valid: false},
		DefaultPlatformID: sql.NullInt64{Valid: false},
	})
	require.NoError(t, err)
	assert.False(t, merch.DefaultCategoryID.Valid)
	assert.False(t, merch.DefaultPlatformID.Valid)

	// Update to valid IDs
	merchUpdated, err := q.UpdateMerchant(ctx, sqlc.UpdateMerchantParams{
		ID:                merch.ID,
		Name:              merch.Name,
		DefaultCategoryID: sql.NullInt64{Int64: catA.ID, Valid: true},
		DefaultPlatformID: sql.NullInt64{Int64: plat.ID, Valid: true},
	})
	require.NoError(t, err)
	assert.True(t, merchUpdated.DefaultCategoryID.Valid)
	assert.True(t, merchUpdated.DefaultPlatformID.Valid)

	// Update back to NULL
	merchCleared, err := q.UpdateMerchant(ctx, sqlc.UpdateMerchantParams{
		ID:                merch.ID,
		Name:              merch.Name,
		DefaultCategoryID: sql.NullInt64{Valid: false},
		DefaultPlatformID: sql.NullInt64{Valid: false},
	})
	require.NoError(t, err)
	assert.False(t, merchCleared.DefaultCategoryID.Valid)
	assert.False(t, merchCleared.DefaultPlatformID.Valid)

	// 3. CategoryRule nullability transitions
	rule, err := q.CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
		Priority:     10,
		MatchField:   "raw_description",
		Pattern:      "NULLTEST",
		CategoryID:   sql.NullInt64{Valid: false},
		PlatformID:   sql.NullInt64{Valid: false},
		MerchantID:   sql.NullInt64{Valid: false},
		KindOverride: sql.NullString{Valid: false},
	})
	require.NoError(t, err)
	assert.False(t, rule.CategoryID.Valid)
	assert.False(t, rule.PlatformID.Valid)
	assert.False(t, rule.MerchantID.Valid)
	assert.False(t, rule.KindOverride.Valid)

	ruleSet, err := q.UpdateCategoryRule(ctx, sqlc.UpdateCategoryRuleParams{
		ID:           rule.ID,
		Priority:     20,
		MatchField:   rule.MatchField,
		Pattern:      rule.Pattern,
		CategoryID:   sql.NullInt64{Int64: catA.ID, Valid: true},
		PlatformID:   sql.NullInt64{Int64: plat.ID, Valid: true},
		MerchantID:   sql.NullInt64{Int64: merch.ID, Valid: true},
		KindOverride: sql.NullString{String: "spend", Valid: true},
	})
	require.NoError(t, err)
	assert.True(t, ruleSet.CategoryID.Valid)
	assert.True(t, ruleSet.PlatformID.Valid)
	assert.True(t, ruleSet.MerchantID.Valid)
	assert.True(t, ruleSet.KindOverride.Valid)

	ruleCleared, err := q.UpdateCategoryRule(ctx, sqlc.UpdateCategoryRuleParams{
		ID:           rule.ID,
		Priority:     30,
		MatchField:   rule.MatchField,
		Pattern:      rule.Pattern,
		CategoryID:   sql.NullInt64{Valid: false},
		PlatformID:   sql.NullInt64{Valid: false},
		MerchantID:   sql.NullInt64{Valid: false},
		KindOverride: sql.NullString{Valid: false},
	})
	require.NoError(t, err)
	assert.False(t, ruleCleared.CategoryID.Valid)
	assert.False(t, ruleCleared.PlatformID.Valid)
	assert.False(t, ruleCleared.MerchantID.Valid)
	assert.False(t, ruleCleared.KindOverride.Valid)

	// 4. Imports period_start / period_end nullability
	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	impNullPeriod, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID:   blu.ID,
		FileHash:    "null_period_hash",
		PeriodStart: sql.NullString{Valid: false},
		PeriodEnd:   sql.NullString{Valid: false},
	})
	require.NoError(t, err)
	assert.False(t, impNullPeriod.PeriodStart.Valid)
	assert.False(t, impNullPeriod.PeriodEnd.Valid)

	assertNoFKViolations(t, s.DB())
}

// TestAdversarial_ForeignKeys_StrictRejection verifies that invalid foreign keys
// are strictly rejected by SQLite across all 8 entities.
func TestAdversarial_ForeignKeys_StrictRejection(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	const bogusID = int64(999999)

	t.Run("Import with bogus account_id fails", func(t *testing.T) {
		_, err := q.CreateImport(ctx, sqlc.CreateImportParams{
			AccountID: bogusID,
			FileHash:  "bogus_acc_import",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})

	t.Run("Transaction with bogus account_id fails", func(t *testing.T) {
		blu, err := q.GetAccountByProvider(ctx, "blu")
		require.NoError(t, err)
		imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
			AccountID: blu.ID,
			FileHash:  "fk_tx_valid_imp",
		})
		require.NoError(t, err)

		_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
			AccountID:      bogusID,
			ImportID:       imp.ID,
			PostedAt:       "2026-03-01T00:00:00Z",
			AmountMinor:    100,
			BalanceMinor:   100,
			RawDescription: "Bogus Acc Tx",
			TxnType:        "CR",
			RowHash:        "bogus_acc_tx_hash",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})

	t.Run("Transaction with bogus import_id fails", func(t *testing.T) {
		blu, err := q.GetAccountByProvider(ctx, "blu")
		require.NoError(t, err)

		_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
			AccountID:      blu.ID,
			ImportID:       bogusID,
			PostedAt:       "2026-03-01T00:00:00Z",
			AmountMinor:    100,
			BalanceMinor:   100,
			RawDescription: "Bogus Imp Tx",
			TxnType:        "CR",
			RowHash:        "bogus_imp_tx_hash",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})

	t.Run("Category with bogus parent_id fails", func(t *testing.T) {
		_, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
			Name:     "Bogus Parent Cat",
			Color:    "#000000",
			ParentID: sql.NullInt64{Int64: bogusID, Valid: true},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})

	t.Run("Merchant with bogus category_id fails", func(t *testing.T) {
		_, err := q.CreateMerchant(ctx, sqlc.CreateMerchantParams{
			Name:              "Bogus Cat Merchant",
			DefaultCategoryID: sql.NullInt64{Int64: bogusID, Valid: true},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})

	t.Run("Merchant with bogus platform_id fails", func(t *testing.T) {
		_, err := q.CreateMerchant(ctx, sqlc.CreateMerchantParams{
			Name:              "Bogus Plat Merchant",
			DefaultPlatformID: sql.NullInt64{Int64: bogusID, Valid: true},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})

	t.Run("CategoryRule with bogus category_id fails", func(t *testing.T) {
		_, err := q.CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
			Priority:   10,
			MatchField: "raw_description",
			Pattern:    "BOGUS",
			CategoryID: sql.NullInt64{Int64: bogusID, Valid: true},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})

	t.Run("Enrichment with bogus transaction_id fails", func(t *testing.T) {
		_, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
			TransactionID: bogusID,
			Kind:          "spend",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
	})
}

// TestAdversarial_FileBased_TempCleanup verifies that file-based database operations
// in /tmp clean up cleanly and leave no lingering files or locks.
func TestAdversarial_FileBased_TempCleanup(t *testing.T) {
	tempDir := filepath.Join("/tmp", fmt.Sprintf("challenger_m3_2_%d", time.Now().UnixNano()))
	require.NoError(t, os.MkdirAll(tempDir, 0755))
	t.Cleanup(func() {
		_ = os.RemoveAll(tempDir)
	})

	dbPath := filepath.Join(tempDir, "file_relational.db")
	s, err := store.Open(dbPath)
	require.NoError(t, err)
	defer func() {
		_ = s.Close()
	}()

	q := s.Queries()
	db := s.DB()

	// Verify PRAGMA foreign_keys is 1
	var fk int
	require.NoError(t, db.QueryRow("PRAGMA foreign_keys;").Scan(&fk))
	assert.Equal(t, 1, fk)

	// Exercise full cascade lifecycle on file-based DB
	acc, err := q.CreateAccount(context.Background(), sqlc.CreateAccountParams{
		Provider: "file_bank",
		Name:     "File Bank",
		Kind:     "bank",
	})
	require.NoError(t, err)

	imp, err := q.CreateImport(context.Background(), sqlc.CreateImportParams{
		AccountID: acc.ID,
		FileHash:  "file_hash_001",
	})
	require.NoError(t, err)

	_, err = q.InsertTransaction(context.Background(), sqlc.InsertTransactionParams{
		AccountID:      acc.ID,
		ImportID:       imp.ID,
		PostedAt:       "2026-03-20T00:00:00Z",
		AmountMinor:    -1000,
		BalanceMinor:   99000,
		RawDescription: "File Tx",
		TxnType:        "DB",
		RowHash:        "file_row_hash_001",
	})
	require.NoError(t, err)

	tx, err := q.GetTransactionByRowHash(context.Background(), "file_row_hash_001")
	require.NoError(t, err)

	_, err = q.UpsertEnrichment(context.Background(), sqlc.UpsertEnrichmentParams{
		TransactionID: tx.ID,
		Kind:          "spend",
	})
	require.NoError(t, err)

	assertNoFKViolations(t, db)

	// Cascade delete
	err = q.DeleteAccount(context.Background(), acc.ID)
	require.NoError(t, err)

	assertNoFKViolations(t, db)

	// Close store and verify file deletion
	require.NoError(t, s.Close())
	require.NoError(t, os.RemoveAll(tempDir))

	_, err = os.Stat(tempDir)
	assert.True(t, os.IsNotExist(err), "temporary test directory must be completely removed")
}

// TestAdversarial_StressHarness_1000Transactions_CascadingVerification builds a realistic
// relational hierarchy of 5 accounts, 10 imports, 1,000 transactions, and 1,000 enrichments.
// It verifies selective cascading deletion and runs PRAGMA foreign_key_check.
func TestAdversarial_StressHarness_1000Transactions_CascadingVerification(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	db := s.DB()

	// 1. Create 5 accounts
	accounts := make([]sqlc.Account, 5)
	for a := 0; a < 5; a++ {
		acc, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
			Provider:  fmt.Sprintf("stress_bank_%d", a),
			AccountNo: fmt.Sprintf("ACC-00%d", a),
			Name:      fmt.Sprintf("Stress Bank %d", a),
			Kind:      "bank",
			IsOwn:     1,
			Tracked:   1,
		})
		require.NoError(t, err)
		accounts[a] = acc
	}

	// 2. Create 2 imports per account (10 total)
	imports := make([]sqlc.Import, 10)
	for a := 0; a < 5; a++ {
		for i := 0; i < 2; i++ {
			impIdx := a*2 + i
			imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
				AccountID: accounts[a].ID,
				FileHash:  fmt.Sprintf("stress_imp_hash_a%d_i%d", a, i),
			})
			require.NoError(t, err)
			imports[impIdx] = imp
		}
	}

	// 3. Create categories, platforms, merchants, rules
	categories, err := q.ListCategories(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, categories)

	platforms, err := q.ListPlatforms(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, platforms)

	merchants, err := q.ListMerchants(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, merchants)

	rules, err := q.ListCategoryRules(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, rules)

	// 4. Insert 100 transactions per import (10 * 100 = 1,000 total) and enrich each
	const txPerImport = 100
	totalTx := len(imports) * txPerImport // 1000
	var insertedTxIDs []int64

	for impIdx, imp := range imports {
		for tIdx := 0; tIdx < txPerImport; tIdx++ {
			rowHash := fmt.Sprintf("stress_rowhash_imp%d_tx%d", impIdx, tIdx)
			aff, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
				AccountID:      imp.AccountID,
				ImportID:       imp.ID,
				PostedAt:       "2026-03-25T12:00:00Z",
				AmountMinor:    int64(tIdx * 1000),
				BalanceMinor:   int64(1000000 + tIdx*1000),
				RawDescription: fmt.Sprintf("Stress Tx Item %d-%d", impIdx, tIdx),
				TxnType:        "CR",
				RowHash:        rowHash,
			})
			require.NoError(t, err)
			require.Equal(t, int64(1), aff)

			tx, err := q.GetTransactionByRowHash(ctx, rowHash)
			require.NoError(t, err)
			insertedTxIDs = append(insertedTxIDs, tx.ID)

			cat := categories[tIdx%len(categories)]
			plat := platforms[tIdx%len(platforms)]
			merch := merchants[tIdx%len(merchants)]
			rule := rules[tIdx%len(rules)]

			_, err = q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
				TransactionID: tx.ID,
				Kind:          "spend",
				CategoryID:    sql.NullInt64{Int64: cat.ID, Valid: true},
				PlatformID:    sql.NullInt64{Int64: plat.ID, Valid: true},
				MerchantID:    sql.NullInt64{Int64: merch.ID, Valid: true},
				RuleID:        sql.NullInt64{Int64: rule.ID, Valid: true},
			})
			require.NoError(t, err)
		}
	}

	assert.Len(t, insertedTxIDs, totalTx)

	// Verify counts before deletion
	var countTx, countEnr, countImp int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM transactions WHERE account_id >= ?", accounts[0].ID).Scan(&countTx))
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM enrichments WHERE transaction_id >= ?", insertedTxIDs[0]).Scan(&countEnr))
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM imports WHERE account_id >= ?", accounts[0].ID).Scan(&countImp))
	assert.Equal(t, 1000, countTx)
	assert.Equal(t, 1000, countEnr)
	assert.Equal(t, 10, countImp)

	assertNoFKViolations(t, db)

	// Delete Account 0: should cascade delete its 2 imports, 200 transactions, and 200 enrichments
	targetAccount := accounts[0]
	err = q.DeleteAccount(ctx, targetAccount.ID)
	require.NoError(t, err)

	// Verify remaining counts
	var remTx, remEnr, remImp int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM transactions WHERE account_id >= ?", accounts[0].ID).Scan(&remTx))
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM enrichments WHERE transaction_id >= ?", insertedTxIDs[0]).Scan(&remEnr))
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM imports WHERE account_id >= ?", accounts[0].ID).Scan(&remImp))
	assert.Equal(t, 800, remTx, "800 transactions should remain")
	assert.Equal(t, 800, remEnr, "800 enrichments should remain")
	assert.Equal(t, 8, remImp, "8 imports should remain")

	assertNoFKViolations(t, db)
}

// TestAdversarial_ConflictAndFKInteraction tests edge cases where conflict resolution
// interacts with foreign key violations.
func TestAdversarial_ConflictAndFKInteraction(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID: blu.ID,
		FileHash:  "conflict_fk_imp",
	})
	require.NoError(t, err)

	const existingHash = "existing_conflict_hash"
	aff, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:      blu.ID,
		ImportID:       imp.ID,
		PostedAt:       "2026-03-01T00:00:00Z",
		AmountMinor:    100,
		BalanceMinor:   100,
		RawDescription: "Initial Tx",
		TxnType:        "CR",
		RowHash:        existingHash,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), aff)

	// Attempt to insert duplicate row_hash with an INVALID account ID.
	// In SQLite with ON CONFLICT (row_hash) DO NOTHING:
	// When the UNIQUE constraint on row_hash conflicts, DO NOTHING immediately discards the insertion.
	// As a result, no invalid row is written to the table, rowsAffected is 0, and no FK error is raised.
	affBogus, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:      999999, // Bogus account ID
		ImportID:       imp.ID,
		PostedAt:       "2026-03-01T00:00:00Z",
		AmountMinor:    200,
		BalanceMinor:   300,
		RawDescription: "Bogus Tx with existing row_hash",
		TxnType:        "CR",
		RowHash:        existingHash,
	})
	require.NoError(t, err, "ON CONFLICT DO NOTHING discards insert cleanly without error")
	assert.Equal(t, int64(0), affBogus, "rows affected must be 0 for discarded duplicate")

	// Verify existing transaction data was NOT altered or corrupted by bogus payload
	persistedTx, err := q.GetTransactionByRowHash(ctx, existingHash)
	require.NoError(t, err)
	assert.Equal(t, blu.ID, persistedTx.AccountID, "account ID must still be original valid Blu account, not bogus ID")
	assert.Equal(t, "Initial Tx", persistedTx.RawDescription)

	assertNoFKViolations(t, s.DB())
}

// TestAdversarial_EnrichmentUpsert_UpdateBranchFKViolation verifies that the UPDATE
// branch of UpsertEnrichment enforces foreign key integrity when updating to an invalid ID.
func TestAdversarial_EnrichmentUpsert_UpdateBranchFKViolation(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID: blu.ID,
		FileHash:  "enr_update_fk_imp",
	})
	require.NoError(t, err)

	const rowHash = "enr_update_fk_tx_hash"
	_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:      blu.ID,
		ImportID:       imp.ID,
		PostedAt:       "2026-03-01T00:00:00Z",
		AmountMinor:    100,
		BalanceMinor:   100,
		RawDescription: "Enr Update Tx",
		TxnType:        "CR",
		RowHash:        rowHash,
	})
	require.NoError(t, err)
	tx, err := q.GetTransactionByRowHash(ctx, rowHash)
	require.NoError(t, err)

	// Initial valid upsert
	_, err = q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: tx.ID,
		Kind:          "spend",
	})
	require.NoError(t, err)

	// Second upsert (triggering ON CONFLICT DO UPDATE) with invalid category_id
	_, err = q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: tx.ID,
		Kind:          "spend",
		CategoryID:    sql.NullInt64{Int64: 999999, Valid: true}, // Invalid category
	})
	require.Error(t, err, "update branch of UpsertEnrichment must fail when category_id does not exist")
	assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
}

// TestAdversarial_SQLInjectionAndSpecialCharacters verifies parameterized query safety
// against SQL injection and special unicode character inputs across entities.
func TestAdversarial_SQLInjectionAndSpecialCharacters(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	maliciousStrings := []string{
		"'; DROP TABLE accounts; --",
		"' OR 1=1 --",
		"\" OR \"\"=\"",
		"Robert'); DROP TABLE transactions;--",
		"🎉 💸 💳 Rp 100.000 ☕ \u0000 \n \r \t",
		"<script>alert('pwned')</script>",
		"\\\\\\'''\"\"\"",
	}

	for idx, attack := range maliciousStrings {
		t.Run(fmt.Sprintf("Payload_%d", idx), func(t *testing.T) {
			// Account
			acc, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
				Provider:  fmt.Sprintf("prov_%d", idx),
				AccountNo: attack,
				Name:      attack,
				Kind:      "bank",
			})
			require.NoError(t, err)
			assert.Equal(t, attack, acc.Name)

			// Import
			imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
				AccountID: acc.ID,
				FileHash:  fmt.Sprintf("hash_%d_%s", idx, attack),
			})
			require.NoError(t, err)

			// Transaction
			rowHash := fmt.Sprintf("row_hash_%d", idx)
			aff, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
				AccountID:           acc.ID,
				ImportID:            imp.ID,
				PostedAt:            "2026-03-01T00:00:00Z",
				AmountMinor:         -100,
				BalanceMinor:        100,
				RawDescription:      attack,
				TxnType:             "DB",
				CounterpartyName:    attack,
				CounterpartyBank:    attack,
				CounterpartyAccount: attack,
				Ref:                 attack,
				RowHash:             rowHash,
			})
			require.NoError(t, err)
			assert.Equal(t, int64(1), aff)

			// Retrieve and assert exact character sequence preserved
			tx, err := q.GetTransactionByRowHash(ctx, rowHash)
			require.NoError(t, err)
			assert.Equal(t, attack, tx.RawDescription)
			assert.Equal(t, attack, tx.CounterpartyName)
			assert.Equal(t, attack, tx.CounterpartyBank)
			assert.Equal(t, attack, tx.Ref)
		})
	}

	// Verify all tables still exist and are healthy
	var count int
	require.NoError(t, s.DB().QueryRow("SELECT COUNT(*) FROM accounts").Scan(&count))
	assert.Greater(t, count, 0)
	assertNoFKViolations(t, s.DB())
}

// TestAdversarial_CategorySelfReference verifies self-referencing category behaviors.
func TestAdversarial_CategorySelfReference(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	// Create root category
	root, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:  "Root Category",
		Color: "#000000",
	})
	require.NoError(t, err)

	// Update category to set parent_id = root.ID (self-reference)
	// SQLite foreign key constraint is satisfied because the ID exists in the table.
	updatedRoot, err := q.UpdateCategory(ctx, sqlc.UpdateCategoryParams{
		ID:       root.ID,
		Name:     root.Name,
		Color:    root.Color,
		ParentID: sql.NullInt64{Int64: root.ID, Valid: true},
	})
	require.NoError(t, err)
	assert.True(t, updatedRoot.ParentID.Valid)
	assert.Equal(t, root.ID, updatedRoot.ParentID.Int64)
	assertNoFKViolations(t, s.DB())

	// Deleting the self-referencing category
	err = q.DeleteCategory(ctx, root.ID)
	require.NoError(t, err)

	_, err = q.GetCategoryByID(ctx, root.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
	assertNoFKViolations(t, s.DB())
}

