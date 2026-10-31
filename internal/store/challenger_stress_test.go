package store_test

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/store"
)

// TestChallenger_NestedDirectoryCreation tests calling store.Open("/tmp/nested/deeply/new_db.db")
// where parent directories do not exist, verifying directories are created and database auto-migrates cleanly.
func TestChallenger_NestedDirectoryCreation(t *testing.T) {
	testDir := "/tmp/nested/deeply"
	dbPath := filepath.Join(testDir, "new_db.db")

	// Ensure clean starting state
	_ = os.RemoveAll("/tmp/nested")
	t.Cleanup(func() {
		_ = os.RemoveAll("/tmp/nested")
	})

	// Verify directory does NOT exist prior to Open
	_, err := os.Stat(testDir)
	require.True(t, os.IsNotExist(err), "parent directory /tmp/nested/deeply should not exist prior to test")

	// Call store.Open
	s, err := store.Open(dbPath)
	require.NoError(t, err, "store.Open should succeed creating parent dirs and running migrations")
	require.NotNil(t, s)
	defer func() {
		require.NoError(t, s.Close())
	}()

	// 1. Verify parent directory was created
	dirInfo, err := os.Stat(testDir)
	require.NoError(t, err, "parent directory should exist now")
	assert.True(t, dirInfo.IsDir(), "parent path should be a directory")

	// 2. Verify database file was created
	fileInfo, err := os.Stat(dbPath)
	require.NoError(t, err, "database file should exist")
	assert.False(t, fileInfo.IsDir(), "database path should be a file")
	assert.Positive(t, fileInfo.Size(), "database file should have non-zero size")

	// 3. Verify auto-migration and all 8 tables + goose version table exist
	db := s.DB()
	tables := []string{
		"accounts",
		"imports",
		"transactions",
		"enrichments",
		"categories",
		"platforms",
		"merchants",
		"category_rules",
		"goose_db_version",
	}

	for _, tbl := range tables {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name = ?", tbl).Scan(&name)
		require.NoError(t, err, "expected table %s to exist", tbl)
		assert.Equal(t, tbl, name)
	}

	// 4. Verify seed data counts
	var accountCount, categoryCount, platformCount, merchantCount, ruleCount, gooseVersion int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM accounts").Scan(&accountCount))
	assert.Equal(t, 6, accountCount, "accounts seed count mismatch")

	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM categories").Scan(&categoryCount))
	assert.Equal(t, 13, categoryCount, "categories seed count mismatch")

	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM platforms").Scan(&platformCount))
	assert.Equal(t, 6, platformCount, "platforms seed count mismatch")

	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM merchants").Scan(&merchantCount))
	assert.Equal(t, 17, merchantCount, "merchants seed count mismatch")

	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM category_rules").Scan(&ruleCount))
	assert.Equal(t, 33, ruleCount, "category_rules seed count mismatch")

	require.NoError(t, db.QueryRow("SELECT MAX(version_id) FROM goose_db_version").Scan(&gooseVersion))
	assert.Equal(t, 15, gooseVersion, "goose migration version should be 15")
}

// TestChallenger_PRAGMAs verifies PRAGMAs on the open database:
// PRAGMA foreign_keys = 1, PRAGMA journal_mode = wal, PRAGMA busy_timeout = 5000, PRAGMA synchronous = 1.
func TestChallenger_PRAGMAs(t *testing.T) {
	testDir := "/tmp/nested/pragmas"
	dbPath := filepath.Join(testDir, "pragmas_test.db")

	_ = os.RemoveAll("/tmp/nested")
	t.Cleanup(func() {
		_ = os.RemoveAll("/tmp/nested")
	})

	s, err := store.Open(dbPath)
	require.NoError(t, err)
	defer func() {
		_ = s.Close()
	}()

	db := s.DB()

	// 1. foreign_keys
	var foreignKeys int
	err = db.QueryRow("PRAGMA foreign_keys;").Scan(&foreignKeys)
	require.NoError(t, err)
	assert.Equal(t, 1, foreignKeys, "PRAGMA foreign_keys must be 1")

	// 2. journal_mode
	var journalMode string
	err = db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode)
	require.NoError(t, err)
	assert.Equal(t, "wal", journalMode, "PRAGMA journal_mode must be wal")

	// 3. busy_timeout
	var busyTimeout int
	err = db.QueryRow("PRAGMA busy_timeout;").Scan(&busyTimeout)
	require.NoError(t, err)
	assert.Equal(t, 5000, busyTimeout, "PRAGMA busy_timeout must be 5000")

	// 4. synchronous
	var synchronous int
	err = db.QueryRow("PRAGMA synchronous;").Scan(&synchronous)
	require.NoError(t, err)
	assert.Equal(t, 1, synchronous, "PRAGMA synchronous must be 1 (NORMAL)")

	// 5. Functional FK constraint check
	_, err = db.Exec("INSERT INTO imports (account_id, file_hash, period_start, period_end, opening_balance, closing_balance) VALUES (99999, 'bad_hash', '2026-01-01', '2026-01-31', 0, 0)")
	require.Error(t, err, "foreign key violation should fail")
	assert.Contains(t, err.Error(), "FOREIGN KEY constraint failed")
}

// TestChallenger_SequentialReopenIdempotency verifies that calling store.Open(...)
// repeatedly on the same file is completely idempotent with no migration collision.
func TestChallenger_SequentialReopenIdempotency(t *testing.T) {
	testDir := "/tmp/nested/idempotent"
	dbPath := filepath.Join(testDir, "idempotent.db")

	_ = os.RemoveAll("/tmp/nested")
	t.Cleanup(func() {
		_ = os.RemoveAll("/tmp/nested")
	})

	const iterations = 10

	// Repeated sequential opens
	for i := 1; i <= iterations; i++ {
		s, err := store.Open(dbPath)
		require.NoError(t, err, "iteration %d store.Open failed", i)
		require.NotNil(t, s)

		db := s.DB()

		// Verify table counts remain consistent
		var accountCount int
		require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM accounts").Scan(&accountCount))
		assert.Equal(t, 6, accountCount, "iteration %d: account count changed", i)

		var gooseVersion int
		require.NoError(t, db.QueryRow("SELECT MAX(version_id) FROM goose_db_version").Scan(&gooseVersion))
		assert.Equal(t, 15, gooseVersion, "iteration %d: goose version mismatch", i)

		// Close connection
		require.NoError(t, s.Close(), "iteration %d: store.Close failed", i)
	}
}

// TestChallenger_StressConcurrentOpenDemonstration investigates multi-opener behavior
// when busy_timeout is set prior to journal_mode.
func TestChallenger_StressConcurrentOpenDemonstration(t *testing.T) {
	testDir := "/tmp/nested/concurrent_demo"
	dbPath := filepath.Join(testDir, "concurrent_demo.db")

	_ = os.RemoveAll("/tmp/nested")
	t.Cleanup(func() {
		_ = os.RemoveAll("/tmp/nested")
	})

	// Pre-create the store
	s0, err := store.Open(dbPath)
	require.NoError(t, err)
	require.NoError(t, s0.Close())

	// Helper function opening with busy_timeout applied FIRST
	openWithEarlyBusyTimeout := func(path string) (*sql.DB, error) {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)

		// Setting busy_timeout FIRST ensures any subsequent lock acquisition waits up to 5s
		if _, err := db.Exec("PRAGMA busy_timeout = 5000;"); err != nil {
			_ = db.Close()
			return nil, err
		}
		if _, err := db.Exec("PRAGMA journal_mode = WAL;"); err != nil {
			_ = db.Close()
			return nil, err
		}
		if _, err := db.Exec("PRAGMA foreign_keys = ON;"); err != nil {
			_ = db.Close()
			return nil, err
		}
		if _, err := db.Exec("PRAGMA synchronous = NORMAL;"); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := store.RunMigrations(db); err != nil {
			_ = db.Close()
			return nil, err
		}
		return db, nil
	}

	const concurrentOpeners = 5
	var wg sync.WaitGroup
	errCh := make(chan error, concurrentOpeners)

	for i := 0; i < concurrentOpeners; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			db, err := openWithEarlyBusyTimeout(dbPath)
			if err != nil {
				errCh <- fmt.Errorf("worker %d Open failed: %w", workerID, err)
				return
			}
			defer func() {
				_ = db.Close()
			}()

			var catCount int
			if err := db.QueryRow("SELECT COUNT(*) FROM categories").Scan(&catCount); err != nil {
				errCh <- fmt.Errorf("worker %d query failed: %w", workerID, err)
				return
			}
			if catCount != 13 {
				errCh <- fmt.Errorf("worker %d: unexpected category count %d", workerID, catCount)
				return
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		assert.NoError(t, err, "with early busy_timeout, concurrent opens succeed cleanly")
	}
}

// TestChallenger_EdgeCases tests edge cases such as invalid directory paths, URI format, and cleanup.
func TestChallenger_EdgeCases(t *testing.T) {
	t.Run("URI path with nested directories", func(t *testing.T) {
		testDir := "/tmp/nested/uridir"
		dbPath := "file:" + filepath.Join(testDir, "uri_test.db") + "?_pragma=foreign_keys(1)"

		_ = os.RemoveAll("/tmp/nested")
		t.Cleanup(func() {
			_ = os.RemoveAll("/tmp/nested")
		})

		s, err := store.Open(dbPath)
		require.NoError(t, err)
		require.NotNil(t, s)
		defer func() {
			require.NoError(t, s.Close())
		}()

		var fk int
		require.NoError(t, s.DB().QueryRow("PRAGMA foreign_keys;").Scan(&fk))
		assert.Equal(t, 1, fk)
	})

	t.Run("Directory creation failure when parent path is a file", func(t *testing.T) {
		blockerFile := "/tmp/nested/file_blocker"
		_ = os.RemoveAll("/tmp/nested")
		require.NoError(t, os.MkdirAll("/tmp/nested", 0755))
		t.Cleanup(func() {
			_ = os.RemoveAll("/tmp/nested")
		})

		// Create a regular file at blockerFile
		err := os.WriteFile(blockerFile, []byte("i am a file"), 0644)
		require.NoError(t, err)

		// Try to open a db inside blockerFile/new_db.db
		impossiblePath := filepath.Join(blockerFile, "new_db.db")
		s, err := store.Open(impossiblePath)
		require.Error(t, err, "expected error when parent path is an existing regular file")
		assert.Nil(t, s)
		assert.Contains(t, err.Error(), "creating database directory")
	})
}

// TestChallenger_CleanupTmp verifies that temporary test directories in /tmp can be cleaned up cleanly.
func TestChallenger_CleanupTmp(t *testing.T) {
	testDir := "/tmp/nested/cleanup_check"
	dbPath := filepath.Join(testDir, "test.db")

	s, err := store.Open(dbPath)
	require.NoError(t, err)
	require.NoError(t, s.Close())

	// Perform explicit cleanup
	err = os.RemoveAll("/tmp/nested")
	require.NoError(t, err)

	_, err = os.Stat("/tmp/nested")
	assert.True(t, os.IsNotExist(err), "/tmp/nested must be removed")
}
