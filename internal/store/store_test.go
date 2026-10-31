package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

func TestOpen_InMemory(t *testing.T) {
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	require.NotNil(t, s)
	defer func() {
		require.NoError(t, s.Close())
	}()

	db := s.DB()
	require.NotNil(t, db)

	// 1. Verify accounts table seed data (6 accounts: 4 tracked, 2 untracked)
	var accountCount int
	err = db.QueryRow("SELECT COUNT(*) FROM accounts").Scan(&accountCount)
	require.NoError(t, err)
	assert.Equal(t, 6, accountCount)

	type accountRow struct {
		provider string
		name     string
		kind     string
		isOwn    int
		tracked  int
	}
	expectedAccounts := map[string]accountRow{
		"blu":     {name: "Blu (BCA Digital)", kind: "bank", isOwn: 1, tracked: 1},
		"jago":    {name: "Jago · Kantong Utama", kind: "bank", isOwn: 1, tracked: 1},
		"seabank": {name: "SeaBank", kind: "bank", isOwn: 1, tracked: 1},
		"gopay":   {name: "GoPay", kind: "ewallet", isOwn: 1, tracked: 1},
		"saqu":    {name: "Saqu", kind: "bank", isOwn: 1, tracked: 1},
		"bca":     {name: "BCA", kind: "bank", isOwn: 1, tracked: 0},
	}

	rows, err := db.Query("SELECT provider, name, kind, is_own, tracked FROM accounts")
	require.NoError(t, err)
	defer rows.Close()

	for rows.Next() {
		var provider, name, kind string
		var isOwn, tracked int
		err := rows.Scan(&provider, &name, &kind, &isOwn, &tracked)
		require.NoError(t, err)

		expected, ok := expectedAccounts[provider]
		require.True(t, ok, "unexpected provider: %s", provider)
		assert.Equal(t, expected.name, name)
		assert.Equal(t, expected.kind, kind)
		assert.Equal(t, expected.isOwn, isOwn)
		assert.Equal(t, expected.tracked, tracked)
	}
	require.NoError(t, rows.Err())

	// 2. Verify categories table seed data (11 categories with Rupiah banknote palette)
	var categoryCount int
	err = db.QueryRow("SELECT COUNT(*) FROM categories").Scan(&categoryCount)
	require.NoError(t, err)
	assert.Equal(t, 13, categoryCount)

	expectedCategories := map[string]struct {
		color    string
		excluded int
	}{
		"Food":                {color: "#C8344B", excluded: 0},
		"Groceries":           {color: "#2E6DB4", excluded: 0},
		"Shopping":            {color: "#3E8E5A", excluded: 0},
		"Transport & travel":  {color: "#7A4FA0", excluded: 0},
		"Bills & utilities":   {color: "#8C6A3A", excluded: 0},
		"Entertainment":       {color: "#6E7B85", excluded: 0},
		"Pets":                {color: "#2F8C8C", excluded: 0},
		"Transfers to people": {color: "#B4772A", excluded: 0},
		"PayLater":            {color: "#9A3E7A", excluded: 0},
		"Cash":                {color: "#6B7F1F", excluded: 0},
		"Health":              {color: "#D45D8A", excluded: 0},
		"Savings":             {color: "#55615F", excluded: 1},
		"Uncategorized":       {color: "#6E7B85", excluded: 0},
	}

	catRows, err := db.Query("SELECT name, color, excluded_from_spending FROM categories")
	require.NoError(t, err)
	defer catRows.Close()

	for catRows.Next() {
		var name, color string
		var excluded int
		err := catRows.Scan(&name, &color, &excluded)
		require.NoError(t, err)

		exp, ok := expectedCategories[name]
		require.True(t, ok, "unexpected category: %s", name)
		assert.Equal(t, exp.color, color, "color mismatch for category %s", name)
		assert.Equal(t, exp.excluded, excluded, "excluded mismatch for category %s", name)
	}
	require.NoError(t, catRows.Err())

	// 3. Verify platforms table seed data (6 platforms)
	var platformCount int
	err = db.QueryRow("SELECT COUNT(*) FROM platforms").Scan(&platformCount)
	require.NoError(t, err)
	assert.Equal(t, 6, platformCount)

	expectedPlatforms := []string{"GoFood", "Indomaret", "Astro", "Shopee", "GoRide", "TIX ID"}
	for _, p := range expectedPlatforms {
		var id int
		err := db.QueryRow("SELECT id FROM platforms WHERE name = ?", p).Scan(&id)
		require.NoError(t, err, "expected platform %s to exist", p)
		assert.Positive(t, id)
	}

	// 4. Verify merchants table seed data (16 merchants)
	var merchantCount int
	err = db.QueryRow("SELECT COUNT(*) FROM merchants").Scan(&merchantCount)
	require.NoError(t, err)
	assert.Equal(t, 17, merchantCount)

	expectedMerchants := []string{
		"Indomaret", "Astro", "Shopee", "GoRide", "DAMRI", "PLN", "XL", "Indosat",
		"TIX ID", "HoYoverse", "Kimi Petshop", "SpayLater", "Humble Baker",
		"A&W", "Tiket.Com", "Indodana",
	}
	for _, m := range expectedMerchants {
		var id int
		err := db.QueryRow("SELECT id FROM merchants WHERE name = ?", m).Scan(&id)
		require.NoError(t, err, "expected merchant %s to exist", m)
		assert.Positive(t, id)
	}

	// Verify GoRide merchant linkages
	var goRideCatName, goRidePlatName string
	err = db.QueryRow(`
		SELECT c.name, p.name
		FROM merchants m
		JOIN categories c ON m.default_category_id = c.id
		JOIN platforms p ON m.default_platform_id = p.id
		WHERE m.name = 'GoRide'
	`).Scan(&goRideCatName, &goRidePlatName)
	require.NoError(t, err)
	assert.Equal(t, "Transport & travel", goRideCatName)
	assert.Equal(t, "GoRide", goRidePlatName)

	// 5. Verify category_rules table seed data (19 rules)
	var ruleCount int
	err = db.QueryRow("SELECT COUNT(*) FROM category_rules").Scan(&ruleCount)
	require.NoError(t, err)
	assert.Equal(t, 32, ruleCount)

	// Verify SpayLater rule has kind_override = 'spend'
	var spayLaterKind string
	err = db.QueryRow("SELECT kind_override FROM category_rules WHERE pattern = 'SpayLater'").Scan(&spayLaterKind)
	require.NoError(t, err)
	assert.Equal(t, "spend", spayLaterKind)
}

func TestOpen_FileBased_Reopen(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "nested", "data", "spending.db")

	// 1. Initial Open should create nested directories and initialize db
	s1, err := store.Open(dbPath)
	require.NoError(t, err)
	require.NotNil(t, s1)

	// Verify file was created on disk
	fi, err := os.Stat(dbPath)
	require.NoError(t, err)
	assert.False(t, fi.IsDir())
	assert.Positive(t, fi.Size())

	// Verify seed data exists
	var accountCount1 int
	err = s1.DB().QueryRow("SELECT COUNT(*) FROM accounts").Scan(&accountCount1)
	require.NoError(t, err)
	assert.Equal(t, 6, accountCount1)

	// Insert an extra account to verify state persistence across restarts
	_, err = s1.DB().Exec("INSERT INTO accounts (provider, account_no, name, kind, is_own, tracked) VALUES ('test_bank', '999', 'Test Bank', 'bank', 1, 1)")
	require.NoError(t, err)

	// Close store
	require.NoError(t, s1.Close())

	// 2. Re-open existing database: migrations should be idempotent with no conflict
	s2, err := store.Open(dbPath)
	require.NoError(t, err)
	require.NotNil(t, s2)
	defer func() {
		require.NoError(t, s2.Close())
	}()

	var accountCount2 int
	err = s2.DB().QueryRow("SELECT COUNT(*) FROM accounts").Scan(&accountCount2)
	require.NoError(t, err)
	assert.Equal(t, 7, accountCount2, "should persist previous writes across reopening")
}

func TestPRAGMAs(t *testing.T) {
	t.Run("file-based PRAGMAs", func(t *testing.T) {
		tempDir := t.TempDir()
		dbPath := filepath.Join(tempDir, "test_pragmas.db")

		s, err := store.Open(dbPath)
		require.NoError(t, err)
		defer func() {
			_ = s.Close()
		}()

		db := s.DB()

		var foreignKeys int
		err = db.QueryRow("PRAGMA foreign_keys;").Scan(&foreignKeys)
		require.NoError(t, err)
		assert.Equal(t, 1, foreignKeys, "foreign_keys should be ON")

		var journalMode string
		err = db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode)
		require.NoError(t, err)
		assert.Equal(t, "wal", journalMode, "journal_mode should be WAL")

		var busyTimeout int
		err = db.QueryRow("PRAGMA busy_timeout;").Scan(&busyTimeout)
		require.NoError(t, err)
		assert.Equal(t, 5000, busyTimeout, "busy_timeout should be 5000ms")

		var synchronous int
		err = db.QueryRow("PRAGMA synchronous;").Scan(&synchronous)
		require.NoError(t, err)
		assert.Equal(t, 1, synchronous, "synchronous should be NORMAL (1)")
	})

	t.Run("in-memory PRAGMAs", func(t *testing.T) {
		s, err := store.Open(":memory:")
		require.NoError(t, err)
		defer func() {
			_ = s.Close()
		}()

		db := s.DB()

		var foreignKeys int
		err = db.QueryRow("PRAGMA foreign_keys;").Scan(&foreignKeys)
		require.NoError(t, err)
		assert.Equal(t, 1, foreignKeys, "foreign_keys should be ON")

		var busyTimeout int
		err = db.QueryRow("PRAGMA busy_timeout;").Scan(&busyTimeout)
		require.NoError(t, err)
		assert.Equal(t, 5000, busyTimeout, "busy_timeout should be 5000ms")
	})
}

func TestForeignKeys_Enforced(t *testing.T) {
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		_ = s.Close()
	}()

	db := s.DB()

	// Attempt to insert import referencing non-existent account_id = 99999
	_, err = db.Exec(`
		INSERT INTO imports (account_id, file_hash, period_start, period_end, opening_balance, closing_balance)
		VALUES (99999, 'hash_invalid_account', '2026-01-01', '2026-01-31', 0, 0)
	`)
	require.Error(t, err, "expected foreign key violation on invalid account_id")
	assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")

	// Insert import referencing valid account_id = 1
	res, err := db.Exec(`
		INSERT INTO imports (account_id, file_hash, period_start, period_end, opening_balance, closing_balance)
		VALUES (1, 'hash_valid_account', '2026-01-01', '2026-01-31', 0, 0)
	`)
	require.NoError(t, err)
	importID, err := res.LastInsertId()
	require.NoError(t, err)

	// Attempt to insert transaction referencing non-existent import_id = 88888
	_, err = db.Exec(`
		INSERT INTO transactions (account_id, import_id, posted_at, amount_minor, balance_minor, raw_description, txn_type, row_hash)
		VALUES (1, 88888, '2026-01-15T10:00:00Z', -5000000, 10000000, 'Test Tx', 'DB', 'row_hash_invalid_import')
	`)
	require.Error(t, err, "expected foreign key violation on invalid import_id")
	assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")

	// Insert transaction referencing valid account_id = 1 and valid importID
	_, err = db.Exec(`
		INSERT INTO transactions (account_id, import_id, posted_at, amount_minor, balance_minor, raw_description, txn_type, row_hash)
		VALUES (1, ?, '2026-01-15T10:00:00Z', -5000000, 10000000, 'Test Tx', 'DB', 'row_hash_valid')
	`, importID)
	require.NoError(t, err)
}

func TestSingleWriterConcurrency(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "concurrency.db")

	s, err := store.Open(dbPath)
	require.NoError(t, err)
	defer func() {
		_ = s.Close()
	}()

	db := s.DB()
	stats := db.Stats()
	assert.Equal(t, 1, stats.MaxOpenConnections, "MaxOpenConnections must be set to 1")

	// Run concurrent read and write operations
	const concurrency = 20
	var wg sync.WaitGroup
	errCh := make(chan error, concurrency)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()

			// Perform an insert
			fileHash := fmt.Sprintf("hash_%d", workerID)
			_, err := db.Exec(`
				INSERT INTO imports (account_id, file_hash, period_start, period_end, opening_balance, closing_balance)
				VALUES (1, ?, '2026-01-01', '2026-01-31', 0, 0)
			`, fileHash)
			if err != nil {
				errCh <- fmt.Errorf("worker %d insert error: %w", workerID, err)
				return
			}

			// Perform a read
			var count int
			err = db.QueryRow("SELECT COUNT(*) FROM imports WHERE account_id = 1").Scan(&count)
			if err != nil {
				errCh <- fmt.Errorf("worker %d query error: %w", workerID, err)
				return
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		assert.NoError(t, err)
	}

	var totalImports int
	err = db.QueryRow("SELECT COUNT(*) FROM imports").Scan(&totalImports)
	require.NoError(t, err)
	assert.Equal(t, concurrency, totalImports)
}

func TestStore_New_Alias(t *testing.T) {
	s, err := store.New(":memory:")
	require.NoError(t, err)
	require.NotNil(t, s)
	assert.NotNil(t, s.DB())
	require.NoError(t, s.Close())
}

func TestStore_WithTx(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer s.Close()

	// 1. Commit on nil error
	err = s.WithTx(ctx, func(q *sqlc.Queries) error {
		_, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
			Provider:  "test_tx_commit",
			AccountNo: "111",
			Name:      "Test Commit",
			Kind:      "bank",
			IsOwn:     1,
			Tracked:   1,
		})
		return err
	})
	require.NoError(t, err)

	acc, err := s.Queries().GetAccountByProvider(ctx, "test_tx_commit")
	require.NoError(t, err)
	assert.Equal(t, "test_tx_commit", acc.Provider)

	// 2. Rollback on error
	err = s.WithTx(ctx, func(q *sqlc.Queries) error {
		_, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
			Provider:  "test_tx_rollback",
			AccountNo: "222",
			Name:      "Test Rollback",
			Kind:      "bank",
			IsOwn:     1,
			Tracked:   1,
		})
		require.NoError(t, err)
		return fmt.Errorf("simulated rollback error")
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "simulated rollback error")

	_, err = s.Queries().GetAccountByProvider(ctx, "test_tx_rollback")
	require.ErrorIs(t, err, sql.ErrNoRows)

	// 3. Rollback on panic & unlock connection
	assert.Panics(t, func() {
		_ = s.WithTx(ctx, func(q *sqlc.Queries) error {
			_, _ = q.CreateAccount(ctx, sqlc.CreateAccountParams{
				Provider:  "test_tx_panic",
				AccountNo: "333",
				Name:      "Test Panic",
				Kind:      "bank",
				IsOwn:     1,
				Tracked:   1,
			})
			panic("unexpected boom")
		})
	})

	_, err = s.Queries().GetAccountByProvider(ctx, "test_tx_panic")
	require.ErrorIs(t, err, sql.ErrNoRows)

	// Verify connection is usable and not deadlocked
	count, err := s.Queries().ListAccounts(ctx)
	require.NoError(t, err)
	assert.NotEmpty(t, count)
}
