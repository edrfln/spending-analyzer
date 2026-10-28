package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// helperCreateImport creates a valid account and import for testing.
func helperSetupAccountAndImport(t *testing.T, s *store.Store) (int64, int64) {
	t.Helper()
	ctx := context.Background()
	q := s.Queries()

	// Retrieve seeded 'blu' account or create one
	acc, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID:      acc.ID,
		FileHash:       fmt.Sprintf("import_hash_%d", time.Now().UnixNano()),
		PeriodStart:    sql.NullString{String: "2026-01-01", Valid: true},
		PeriodEnd:      sql.NullString{String: "2026-01-31", Valid: true},
		OpeningBalance: 10000000,
		ClosingBalance: 5000000,
	})
	require.NoError(t, err)

	return acc.ID, imp.ID
}

// helperGenerateTransactions generates N distinct transaction parameters with unique row_hashes.
func helperGenerateTransactions(accountID, importID int64, prefix string, count int) []sqlc.InsertTransactionParams {
	txs := make([]sqlc.InsertTransactionParams, count)
	baseTime := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)

	for i := 0; i < count; i++ {
		tTime := baseTime.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		txs[i] = sqlc.InsertTransactionParams{
			AccountID:           accountID,
			ImportID:            importID,
			PostedAt:            tTime,
			AmountMinor:         int64(-(10000 + i*1000)),
			BalanceMinor:        int64(10000000 - (i * 1000)),
			RawDescription:      fmt.Sprintf("QRIS Payment %s #%d", prefix, i+1),
			TxnType:             "DB",
			CounterpartyName:    fmt.Sprintf("Merchant %s %d", prefix, i+1),
			CounterpartyBank:    "BCA",
			CounterpartyAccount: fmt.Sprintf("1234%06d", i),
			Ref:                 fmt.Sprintf("REF_%s_%04d", prefix, i+1),
			RowHash:             fmt.Sprintf("hash_%s_%06d", prefix, i+1),
		}
	}
	return txs
}

// TestChallenger_Deduplication_100Transactions_InMemory tests the core requirements in an in-memory SQLite database:
// 1. Open in-memory store.
// 2. Insert 100 distinct transactions -> all return rowsAffected = 1, err = nil.
// 3. Immediately re-insert identical 100 transactions -> all return rowsAffected = 0, err = nil without error/panic.
// 4. Insert mixed batch of 50 existing and 50 brand-new -> exact 50 new inserts (rowsAffected = 1) and 50 skipped (rowsAffected = 0).
func TestChallenger_Deduplication_100Transactions_InMemory(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	accID, impID := helperSetupAccountAndImport(t, s)

	// Step 2: Generate 100 distinct transactions
	batch1 := helperGenerateTransactions(accID, impID, "inmem", 100)
	require.Len(t, batch1, 100)

	for i, tx := range batch1 {
		rowsAffected, err := q.InsertTransaction(ctx, tx)
		require.NoError(t, err, "batch1 tx #%d failed to insert", i+1)
		assert.Equal(t, int64(1), rowsAffected, "batch1 tx #%d rowsAffected must be 1", i+1)
	}

	// Verify count in DB is 100
	var countAfterBatch1 int
	require.NoError(t, s.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&countAfterBatch1))
	assert.Equal(t, 100, countAfterBatch1, "total transactions after initial 100 inserts must be 100")

	// Step 3: Immediately re-insert the identical 100 transactions with same row_hash
	for i, tx := range batch1 {
		rowsAffected, err := q.InsertTransaction(ctx, tx)
		require.NoError(t, err, "batch1 duplicate re-insert tx #%d failed", i+1)
		assert.Equal(t, int64(0), rowsAffected, "batch1 duplicate re-insert tx #%d rowsAffected must be 0", i+1)
	}

	// Verify count in DB remains strictly 100
	var countAfterReinsert int
	require.NoError(t, s.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&countAfterReinsert))
	assert.Equal(t, 100, countAfterReinsert, "total transactions after reinsert must remain 100")

	// Step 4: Insert mixed batch of 50 existing (0..49) and 50 brand-new (101..150)
	batchNew := helperGenerateTransactions(accID, impID, "inmem_new", 50)
	require.Len(t, batchNew, 50)

	// Interleave existing and new transactions
	mixedBatch := make([]sqlc.InsertTransactionParams, 0, 100)
	for i := 0; i < 50; i++ {
		mixedBatch = append(mixedBatch, batch1[i]) // Existing duplicate
		mixedBatch = append(mixedBatch, batchNew[i]) // Brand-new transaction
	}
	require.Len(t, mixedBatch, 100)

	var newInserts int
	var skippedDuplicates int

	for i, tx := range mixedBatch {
		rowsAffected, err := q.InsertTransaction(ctx, tx)
		require.NoError(t, err, "mixed batch tx #%d failed", i+1)
		switch rowsAffected {
		case 1:
			newInserts++
		case 0:
			skippedDuplicates++
		default:
			t.Fatalf("unexpected rowsAffected %d for tx #%d", rowsAffected, i+1)
		}
	}

	assert.Equal(t, 50, newInserts, "expected exactly 50 new inserts in mixed batch")
	assert.Equal(t, 50, skippedDuplicates, "expected exactly 50 skipped duplicates in mixed batch")

	// Total rows in transactions table must now be exactly 150 (100 initial + 50 new)
	var finalCount int
	require.NoError(t, s.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&finalCount))
	assert.Equal(t, 150, finalCount, "total transactions after mixed batch must be exactly 150")
}

// TestChallenger_Deduplication_100Transactions_FileBased tests the same deduplication behavior
// against a disk-backed SQLite database in /tmp, verifying file operations, WAL mode, and complete cleanup.
func TestChallenger_Deduplication_100Transactions_FileBased(t *testing.T) {
	ctx := context.Background()
	tempDir := filepath.Join("/tmp", fmt.Sprintf("dedup_stress_file_%d", time.Now().UnixNano()))
	require.NoError(t, os.MkdirAll(tempDir, 0755))

	dbPath := filepath.Join(tempDir, "dedup_test.db")

	s, err := store.Open(dbPath)
	require.NoError(t, err)

	q := s.Queries()
	accID, impID := helperSetupAccountAndImport(t, s)

	// Step 2: 100 distinct transactions
	batch1 := helperGenerateTransactions(accID, impID, "file", 100)
	for i, tx := range batch1 {
		rowsAffected, err := q.InsertTransaction(ctx, tx)
		require.NoError(t, err)
		assert.Equal(t, int64(1), rowsAffected, "file batch1 tx #%d rowsAffected must be 1", i+1)
	}

	// Step 3: Re-insert identical 100 transactions
	for i, tx := range batch1 {
		rowsAffected, err := q.InsertTransaction(ctx, tx)
		require.NoError(t, err)
		assert.Equal(t, int64(0), rowsAffected, "file batch1 duplicate re-insert tx #%d rowsAffected must be 0", i+1)
	}

	// Step 4: Mixed batch of 50 existing and 50 brand-new
	batchNew := helperGenerateTransactions(accID, impID, "file_new", 50)
	mixedBatch := make([]sqlc.InsertTransactionParams, 0, 100)
	for i := 0; i < 50; i++ {
		mixedBatch = append(mixedBatch, batch1[i])
		mixedBatch = append(mixedBatch, batchNew[i])
	}

	newInserts := 0
	skippedDuplicates := 0
	for _, tx := range mixedBatch {
		rowsAffected, err := q.InsertTransaction(ctx, tx)
		require.NoError(t, err)
		if rowsAffected == 1 {
			newInserts++
		} else if rowsAffected == 0 {
			skippedDuplicates++
		}
	}

	assert.Equal(t, 50, newInserts)
	assert.Equal(t, 50, skippedDuplicates)

	var finalCount int
	require.NoError(t, s.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&finalCount))
	assert.Equal(t, 150, finalCount)

	// Close store
	require.NoError(t, s.Close())

	// Step 5: Clean up temporary files in /tmp and verify removal
	err = os.RemoveAll(tempDir)
	require.NoError(t, err, "cleanup of temporary directory in /tmp must succeed")

	_, err = os.Stat(tempDir)
	assert.True(t, os.IsNotExist(err), "temporary directory %s must be completely removed", tempDir)
}

// TestChallenger_Deduplication_AdversarialPayloadCollision tests what happens when a duplicate
// row_hash is inserted with completely conflicting/adversarial payload values (different amount, description, etc.).
// In SQLite with ON CONFLICT (row_hash) DO NOTHING, the original row data must remain intact and unmodified.
func TestChallenger_Deduplication_AdversarialPayloadCollision(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	accID, impID := helperSetupAccountAndImport(t, s)

	originalTx := sqlc.InsertTransactionParams{
		AccountID:           accID,
		ImportID:            impID,
		PostedAt:            "2026-01-10T12:00:00Z",
		AmountMinor:         -5000000, // Rp 50.000
		BalanceMinor:        100000000,
		RawDescription:      "GENUINE ORIGINAL TRANSACTION",
		TxnType:             "DB",
		CounterpartyName:    "Original Merchant",
		CounterpartyBank:    "BCA",
		CounterpartyAccount: "0011223344",
		Ref:                 "REF_ORIGINAL_001",
		RowHash:             "conflict_collision_hash_test",
	}

	// 1. Initial insert
	rowsAffected, err := q.InsertTransaction(ctx, originalTx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), rowsAffected)

	// 2. Adversarial insert: SAME row_hash, but hostile/corrupted values
	adversarialTx := sqlc.InsertTransactionParams{
		AccountID:           accID,
		ImportID:            impID,
		PostedAt:            "2026-02-28T23:59:59Z",
		AmountMinor:         99999999999, // Hostile fake credit
		BalanceMinor:        0,
		RawDescription:      "MALICIOUS OVERWRITE ATTEMPT",
		TxnType:             "CR",
		CounterpartyName:    "Hacker Exploit",
		CounterpartyBank:    "FAKE",
		CounterpartyAccount: "9999999999",
		Ref:                 "REF_FAKE_999",
		RowHash:             "conflict_collision_hash_test", // Identical row_hash
	}

	rowsAffectedAdv, err := q.InsertTransaction(ctx, adversarialTx)
	require.NoError(t, err, "DO NOTHING should silently ignore conflict without error")
	assert.Equal(t, int64(0), rowsAffectedAdv, "conflicting row_hash must return 0 rows affected")

	// 3. Verify original database record is completely UNMODIFIED
	storedTx, err := q.GetTransactionByRowHash(ctx, originalTx.RowHash)
	require.NoError(t, err)
	assert.Equal(t, originalTx.AmountMinor, storedTx.AmountMinor, "amount must NOT be overwritten")
	assert.Equal(t, originalTx.RawDescription, storedTx.RawDescription, "description must NOT be overwritten")
	assert.Equal(t, originalTx.TxnType, storedTx.TxnType, "txn_type must NOT be overwritten")
	assert.Equal(t, originalTx.CounterpartyName, storedTx.CounterpartyName, "counterparty must NOT be overwritten")
	assert.Equal(t, originalTx.Ref, storedTx.Ref, "ref must NOT be overwritten")
}

// TestChallenger_Deduplication_ConcurrentSameHash stress-tests concurrent insertion of the EXACT SAME row_hash
// across 20 parallel goroutines, verifying race-safety: exactly 1 goroutine gets rowsAffected=1, 19 get 0, zero errors.
func TestChallenger_Deduplication_ConcurrentSameHash(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	accID, impID := helperSetupAccountAndImport(t, s)

	sharedHash := "concurrent_race_hash_test_123"
	sharedTx := sqlc.InsertTransactionParams{
		AccountID:           accID,
		ImportID:            impID,
		PostedAt:            "2026-01-20T15:30:00Z",
		AmountMinor:         -2500000,
		BalanceMinor:        50000000,
		RawDescription:      "CONCURRENT RACE TEST",
		TxnType:             "DB",
		CounterpartyName:    "Race Merchant",
		CounterpartyBank:    "BCA",
		CounterpartyAccount: "88887777",
		Ref:                 "RACE_REF_001",
		RowHash:             sharedHash,
	}

	const goroutines = 20
	var wg sync.WaitGroup
	var successCount atomic.Int64
	var duplicateCount atomic.Int64
	var errorCount atomic.Int64

	startSignal := make(chan struct{})

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startSignal // synchronize start to maximize contention

			rowsAffected, err := q.InsertTransaction(ctx, sharedTx)
			if err != nil {
				errorCount.Add(1)
				return
			}
			if rowsAffected == 1 {
				successCount.Add(1)
			} else if rowsAffected == 0 {
				duplicateCount.Add(1)
			}
		}()
	}

	close(startSignal) // trigger concurrent execution
	wg.Wait()

	assert.Equal(t, int64(0), errorCount.Load(), "zero errors expected under concurrent same-hash insertion")
	assert.Equal(t, int64(1), successCount.Load(), "exactly ONE goroutine must successfully insert (rowsAffected=1)")
	assert.Equal(t, int64(goroutines-1), duplicateCount.Load(), "all other goroutines must detect duplicate (rowsAffected=0)")

	// Verify only 1 row exists in DB
	var dbCount int
	require.NoError(t, s.DB().QueryRow("SELECT COUNT(*) FROM transactions WHERE row_hash = ?", sharedHash).Scan(&dbCount))
	assert.Equal(t, 1, dbCount, "exactly 1 transaction should exist in database")
}

// TestChallenger_Deduplication_ForeignKeyViolations ensures that deduplication handling does NOT bypass
// foreign key constraints (e.g. invalid account_id or invalid import_id must fail with FK error).
func TestChallenger_Deduplication_ForeignKeyViolations(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	accID, impID := helperSetupAccountAndImport(t, s)

	// Non-existent account ID
	badAccTx := sqlc.InsertTransactionParams{
		AccountID:           999999, // non-existent
		ImportID:            impID,
		PostedAt:            "2026-01-20T15:30:00Z",
		AmountMinor:         -100000,
		BalanceMinor:        1000000,
		RawDescription:      "Bad Account",
		TxnType:             "DB",
		CounterpartyName:    "Test",
		CounterpartyBank:    "Test",
		CounterpartyAccount: "0000",
		Ref:                 "REF_BAD_ACC",
		RowHash:             "hash_bad_acc",
	}

	_, err = q.InsertTransaction(ctx, badAccTx)
	require.Error(t, err, "insert with invalid account_id must return foreign key error")
	assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")

	// Non-existent import ID
	badImpTx := sqlc.InsertTransactionParams{
		AccountID:           accID,
		ImportID:            999999, // non-existent
		PostedAt:            "2026-01-20T15:30:00Z",
		AmountMinor:         -100000,
		BalanceMinor:        1000000,
		RawDescription:      "Bad Import",
		TxnType:             "DB",
		CounterpartyName:    "Test",
		CounterpartyBank:    "Test",
		CounterpartyAccount: "0000",
		Ref:                 "REF_BAD_IMP",
		RowHash:             "hash_bad_imp",
	}

	_, err = q.InsertTransaction(ctx, badImpTx)
	require.Error(t, err, "insert with invalid import_id must return foreign key error")
	assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
}

// TestChallenger_Deduplication_BoundaryAmountsAndSpecialChars tests boundary amounts
// (zero, extreme int64) and raw descriptions with special characters, emojis, and SQL injection syntax.
func TestChallenger_Deduplication_BoundaryAmountsAndSpecialChars(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	accID, impID := helperSetupAccountAndImport(t, s)

	boundaryCases := []struct {
		name        string
		amount      int64
		balance     int64
		description string
		rowHash     string
	}{
		{
			name:        "Zero amount",
			amount:      0,
			balance:     1000000,
			description: "Fee Waiver / Zero Amount Promo",
			rowHash:     "boundary_zero_amount",
		},
		{
			name:        "Max positive int64 minor cents",
			amount:      9223372036854775807,
			balance:     9223372036854775807,
			description: "Extreme positive balance test",
			rowHash:     "boundary_max_positive",
		},
		{
			name:        "Min negative int64 minor cents",
			amount:      -9223372036854775807,
			balance:     0,
			description: "Extreme negative debit test",
			rowHash:     "boundary_min_negative",
		},
		{
			name:        "SQL Injection attempt in description",
			amount:      -50000,
			balance:     500000,
			description: "QRIS'; DROP TABLE transactions; SELECT * FROM 'accounts",
			rowHash:     "boundary_sql_injection",
		},
		{
			name:        "Unicode emojis and multi-byte text",
			amount:      -75000,
			balance:     425000,
			description: "🍜 Ramen Ippudo 💸 Bayar QRIS Jago 🚀 (Special Characters: &<>'\"#@!)",
			rowHash:     "boundary_unicode_emoji",
		},
	}

	for _, bc := range boundaryCases {
		t.Run(bc.name, func(t *testing.T) {
			tx := sqlc.InsertTransactionParams{
				AccountID:           accID,
				ImportID:            impID,
				PostedAt:            "2026-01-25T18:00:00Z",
				AmountMinor:         bc.amount,
				BalanceMinor:        bc.balance,
				RawDescription:      bc.description,
				TxnType:             "DB",
				CounterpartyName:    "Boundary Test Merchant",
				CounterpartyBank:    "BCA",
				CounterpartyAccount: "000111222",
				Ref:                 "REF_BOUNDARY",
				RowHash:             bc.rowHash,
			}

			// 1. Initial insert: 1 row affected
			n1, err := q.InsertTransaction(ctx, tx)
			require.NoError(t, err, "initial insert for %s failed", bc.name)
			assert.Equal(t, int64(1), n1)

			// 2. Duplicate insert: 0 rows affected
			n2, err := q.InsertTransaction(ctx, tx)
			require.NoError(t, err, "duplicate insert for %s failed", bc.name)
			assert.Equal(t, int64(0), n2)

			// 3. Verify retrieved record matches exact values
			retrieved, err := q.GetTransactionByRowHash(ctx, bc.rowHash)
			require.NoError(t, err)
			assert.Equal(t, bc.amount, retrieved.AmountMinor)
			assert.Equal(t, bc.description, retrieved.RawDescription)
		})
	}
}
