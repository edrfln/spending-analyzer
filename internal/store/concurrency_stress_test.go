package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/store"
)

// TestChallenger_HighVolumeConcurrency_FileBased stress-tests a file-based SQLite store
// with 100 parallel goroutines (50 transaction writers and 50 concurrent readers),
// verifying zero SQLITE_BUSY or "database is locked" errors and strict data integrity.
func TestChallenger_HighVolumeConcurrency_FileBased(t *testing.T) {
	tempDir := filepath.Join("/tmp", fmt.Sprintf("challenger_stress_%d", time.Now().UnixNano()))
	require.NoError(t, os.MkdirAll(tempDir, 0755))
	t.Cleanup(func() {
		_ = os.RemoveAll(tempDir)
	})

	dbPath := filepath.Join(tempDir, "concurrent_stress.db")
	s, err := store.Open(dbPath)
	require.NoError(t, err)
	require.NotNil(t, s)
	defer func() {
		require.NoError(t, s.Close())
	}()

	db := s.DB()
	require.NotNil(t, db)

	// Verify single-writer connection pool limit
	stats := db.Stats()
	assert.Equal(t, 1, stats.MaxOpenConnections, "MaxOpenConnections must be 1")

	const numWriters = 50
	const numReaders = 50
	const opsPerWorker = 10 // Total: 500 multi-statement write transactions, 500 queries

	var (
		wg             sync.WaitGroup
		writeSuccesses atomic.Int64
		readSuccesses  atomic.Int64
		busyErrors     atomic.Int64
		errListMu      sync.Mutex
		errList        []error
	)

	start := time.Now()

	// 50 parallel transaction writers
	for w := 0; w < numWriters; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for op := 0; op < opsPerWorker; op++ {
				func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()

					tx, err := db.BeginTx(ctx, nil)
					if err != nil {
						errListMu.Lock()
						errList = append(errList, fmt.Errorf("writer %d op %d BeginTx: %w", workerID, op, err))
						errListMu.Unlock()
						if isBusyOrLocked(err) {
							busyErrors.Add(1)
						}
						return
					}

					fileHash := fmt.Sprintf("filehash_w%d_op%d_%d", workerID, op, time.Now().UnixNano())
					res, err := tx.ExecContext(ctx, `
						INSERT INTO imports (account_id, file_hash, period_start, period_end, opening_balance, closing_balance)
						VALUES (1, ?, '2026-01-01', '2026-01-31', 1000000, 2000000)
					`, fileHash)
					if err != nil {
						_ = tx.Rollback()
						errListMu.Lock()
						errList = append(errList, fmt.Errorf("writer %d op %d insert import: %w", workerID, op, err))
						errListMu.Unlock()
						if isBusyOrLocked(err) {
							busyErrors.Add(1)
						}
						return
					}

					importID, err := res.LastInsertId()
					if err != nil {
						_ = tx.Rollback()
						errListMu.Lock()
						errList = append(errList, fmt.Errorf("writer %d op %d LastInsertId: %w", workerID, op, err))
						errListMu.Unlock()
						return
					}

					// Insert 5 transactions within this single transaction
					for tIdx := 0; tIdx < 5; tIdx++ {
						rowHash := fmt.Sprintf("rowhash_w%d_op%d_t%d_%d", workerID, op, tIdx, time.Now().UnixNano())
						_, err := tx.ExecContext(ctx, `
							INSERT INTO transactions (account_id, import_id, posted_at, amount_minor, balance_minor, raw_description, txn_type, row_hash)
							VALUES (1, ?, '2026-01-15T12:00:00Z', -50000, 950000, 'Stress Item', 'DB', ?)
						`, importID, rowHash)
						if err != nil {
							_ = tx.Rollback()
							errListMu.Lock()
							errList = append(errList, fmt.Errorf("writer %d op %d tx %d: %w", workerID, op, tIdx, err))
							errListMu.Unlock()
							if isBusyOrLocked(err) {
								busyErrors.Add(1)
							}
							return
						}
					}

					if err := tx.Commit(); err != nil {
						errListMu.Lock()
						errList = append(errList, fmt.Errorf("writer %d op %d Commit: %w", workerID, op, err))
						errListMu.Unlock()
						if isBusyOrLocked(err) {
							busyErrors.Add(1)
						}
						return
					}

					writeSuccesses.Add(1)
				}()
			}
		}(w)
	}

	// 50 parallel concurrent readers executing complex queries
	for r := 0; r < numReaders; r++ {
		wg.Add(1)
		go func(readerID int) {
			defer wg.Done()
			for op := 0; op < opsPerWorker; op++ {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				var count int
				err := db.QueryRowContext(ctx, `
					SELECT COUNT(*)
					FROM transactions t
					JOIN accounts a ON t.account_id = a.id
				`).Scan(&count)
				cancel()
				if err != nil {
					errListMu.Lock()
					errList = append(errList, fmt.Errorf("reader %d op %d: %w", readerID, op, err))
					errListMu.Unlock()
					if isBusyOrLocked(err) {
						busyErrors.Add(1)
					}
					continue
				}
				readSuccesses.Add(1)
			}
		}(r)
	}

	wg.Wait()
	duration := time.Since(start)
	t.Logf("File-based 100-worker concurrency completed in %v: %d/%d writes ok, %d/%d reads ok",
		duration, writeSuccesses.Load(), numWriters*opsPerWorker, readSuccesses.Load(), numReaders*opsPerWorker)

	assert.Equal(t, int64(0), busyErrors.Load(), "no SQLITE_BUSY or database is locked errors allowed")
	assert.Empty(t, errList, "all operations should succeed without error")
	assert.Equal(t, int64(numWriters*opsPerWorker), writeSuccesses.Load())
	assert.Equal(t, int64(numReaders*opsPerWorker), readSuccesses.Load())

	// Data integrity check: exact counts
	var finalImports, finalTxns int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM imports").Scan(&finalImports))
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM transactions").Scan(&finalTxns))
	assert.Equal(t, numWriters*opsPerWorker, finalImports)
	assert.Equal(t, (numWriters*opsPerWorker)*5, finalTxns)
}

// TestChallenger_HighVolumeConcurrency_InMemory tests 100 parallel workers against an in-memory database.
func TestChallenger_HighVolumeConcurrency_InMemory(t *testing.T) {
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	require.NotNil(t, s)
	defer func() {
		require.NoError(t, s.Close())
	}()

	db := s.DB()
	const numWorkers = 100
	const opsPerWorker = 5

	var (
		wg        sync.WaitGroup
		successes atomic.Int64
		errListMu sync.Mutex
		errList   []error
	)

	for w := 0; w < numWorkers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for op := 0; op < opsPerWorker; op++ {
				func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()

					tx, err := db.BeginTx(ctx, nil)
					if err != nil {
						errListMu.Lock()
						errList = append(errList, fmt.Errorf("mem worker %d: %w", workerID, err))
						errListMu.Unlock()
						return
					}

					fileHash := fmt.Sprintf("mem_hash_%d_%d", workerID, op)
					_, err = tx.ExecContext(ctx, `
						INSERT INTO imports (account_id, file_hash, period_start, period_end, opening_balance, closing_balance)
						VALUES (1, ?, '2026-01-01', '2026-01-31', 0, 0)
					`, fileHash)
					if err != nil {
						_ = tx.Rollback()
						errListMu.Lock()
						errList = append(errList, fmt.Errorf("mem insert: %w", err))
						errListMu.Unlock()
						return
					}

					if err := tx.Commit(); err != nil {
						errListMu.Lock()
						errList = append(errList, fmt.Errorf("mem commit: %w", err))
						errListMu.Unlock()
						return
					}
					successes.Add(1)
				}()
			}
		}(w)
	}

	wg.Wait()
	assert.Empty(t, errList)
	assert.Equal(t, int64(numWorkers*opsPerWorker), successes.Load())

	var total int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM imports").Scan(&total))
	assert.Equal(t, numWorkers*opsPerWorker, total)
}

// TestChallenger_SetMaxOpenConns_SerializationProof proves that SetMaxOpenConns(1) is the critical
// setting that prevents SQLITE_BUSY. It runs concurrent write transactions with MaxOpenConns=1 (zero errors),
// then empirically tests with MaxOpenConns=10 without pooling serialization where SQLite write conflicts occur.
func TestChallenger_SetMaxOpenConns_SerializationProof(t *testing.T) {
	tempDir := filepath.Join("/tmp", fmt.Sprintf("challenger_proof_%d", time.Now().UnixNano()))
	require.NoError(t, os.MkdirAll(tempDir, 0755))
	t.Cleanup(func() {
		_ = os.RemoveAll(tempDir)
	})

	// Part 1: With SetMaxOpenConns(1) as configured by store.Open
	s, err := store.Open(filepath.Join(tempDir, "serialized.db"))
	require.NoError(t, err)
	defer func() {
		_ = s.Close()
	}()

	db := s.DB()
	assert.Equal(t, 1, db.Stats().MaxOpenConnections)

	const parallelWorkers = 40
	var (
		wg         sync.WaitGroup
		busyErrors atomic.Int64
		successes  atomic.Int64
	)

	for i := 0; i < parallelWorkers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				if isBusyOrLocked(err) {
					busyErrors.Add(1)
				}
				return
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO imports (account_id, file_hash, period_start, period_end, opening_balance, closing_balance)
				VALUES (1, ?, '2026-01-01', '2026-01-31', 0, 0)
			`, fmt.Sprintf("proof_hash_%d", id))
			if err != nil {
				_ = tx.Rollback()
				if isBusyOrLocked(err) {
					busyErrors.Add(1)
				}
				return
			}
			if err := tx.Commit(); err != nil {
				if isBusyOrLocked(err) {
					busyErrors.Add(1)
				}
				return
			}
			successes.Add(1)
		}(i)
	}

	wg.Wait()
	assert.Equal(t, int64(parallelWorkers), successes.Load(), "all parallel transactions must succeed under MaxOpenConns=1")
	assert.Equal(t, int64(0), busyErrors.Load(), "zero busy errors with MaxOpenConns=1")

	// Part 2: Negative verification — alter connection pool to SetMaxOpenConns(10) with multiple connections
	// competing for SQLite write locks with tight busy timeout, showing SQLITE_BUSY / lock contention occurs.
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(10)
	_, _ = db.Exec("PRAGMA busy_timeout = 50;") // Set low timeout to provoke lock contention

	var (
		unserializedBusy atomic.Int64
		unserializedWg   sync.WaitGroup
	)

	for i := 0; i < 30; i++ {
		unserializedWg.Add(1)
		go func(id int) {
			defer unserializedWg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()

			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				if isBusyOrLocked(err) {
					unserializedBusy.Add(1)
				}
				return
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO imports (account_id, file_hash, period_start, period_end, opening_balance, closing_balance)
				VALUES (1, ?, '2026-01-01', '2026-01-31', 0, 0)
			`, fmt.Sprintf("unserialized_hash_%d_%d", id, time.Now().UnixNano()))
			if err != nil {
				_ = tx.Rollback()
				if isBusyOrLocked(err) {
					unserializedBusy.Add(1)
				}
				return
			}
			time.Sleep(10 * time.Millisecond) // Hold write lock briefly across connection pool
			if err := tx.Commit(); err != nil {
				if isBusyOrLocked(err) {
					unserializedBusy.Add(1)
				}
				return
			}
		}(i)
	}

	unserializedWg.Wait()
	t.Logf("Empirical proof: without single-connection serialization (MaxOpenConns=10), %d operations encountered SQLITE_BUSY/lock contention",
		unserializedBusy.Load())
	assert.Greater(t, unserializedBusy.Load(), int64(0), "must demonstrate that MaxOpenConns>1 triggers SQLite lock contention")
}

// TestChallenger_ConcurrentRollbackRecovery verifies that transactions that fail or rollback
// cleanly release connection resources and do not poison subsequent transactions.
func TestChallenger_ConcurrentRollbackRecovery(t *testing.T) {
	tempDir := filepath.Join("/tmp", fmt.Sprintf("challenger_rollback_%d", time.Now().UnixNano()))
	require.NoError(t, os.MkdirAll(tempDir, 0755))
	t.Cleanup(func() {
		_ = os.RemoveAll(tempDir)
	})

	s, err := store.Open(filepath.Join(tempDir, "rollback.db"))
	require.NoError(t, err)
	defer func() {
		_ = s.Close()
	}()

	db := s.DB()

	// Seed one import and one transaction
	_, err = db.Exec(`
		INSERT INTO imports (id, account_id, file_hash, period_start, period_end, opening_balance, closing_balance)
		VALUES (100, 1, 'seed_import_hash', '2026-01-01', '2026-01-31', 0, 0)
	`)
	require.NoError(t, err)
	const collisionHash = "duplicate_row_hash_value"
	_, err = db.Exec(`
		INSERT INTO transactions (account_id, import_id, posted_at, amount_minor, balance_minor, raw_description, txn_type, row_hash)
		VALUES (1, 100, '2026-01-01T00:00:00Z', 100, 100, 'Initial Tx', 'CR', ?)
	`, collisionHash)
	require.NoError(t, err)

	const workers = 40
	var (
		wg             sync.WaitGroup
		committedCount atomic.Int64
		abortedCount   atomic.Int64
	)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			shouldAbort := (workerID%2 == 1) // 50% abort, 50% commit

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				return
			}

			if shouldAbort {
				// Deliberately cause UNIQUE constraint failure on row_hash
				_, err := tx.ExecContext(ctx, `
					INSERT INTO transactions (account_id, import_id, posted_at, amount_minor, balance_minor, raw_description, txn_type, row_hash)
					VALUES (1, 100, '2026-01-01T00:00:00Z', 200, 300, 'Colliding Tx', 'CR', ?)
				`, collisionHash)
				if err != nil {
					_ = tx.Rollback()
					abortedCount.Add(1)
					return
				}
				_ = tx.Commit()
			} else {
				// Valid transaction
				validHash := fmt.Sprintf("valid_hash_%d_%d", workerID, time.Now().UnixNano())
				_, err := tx.ExecContext(ctx, `
					INSERT INTO transactions (account_id, import_id, posted_at, amount_minor, balance_minor, raw_description, txn_type, row_hash)
					VALUES (1, 100, '2026-01-01T00:00:00Z', 500, 600, 'Valid Tx', 'CR', ?)
				`, validHash)
				if err != nil {
					_ = tx.Rollback()
					return
				}
				if err := tx.Commit(); err == nil {
					committedCount.Add(1)
				}
			}
		}(i)
	}

	wg.Wait()
	assert.Equal(t, int64(workers/2), abortedCount.Load(), "all 20 aborting workers should hit constraint failure and rollback")
	assert.Equal(t, int64(workers/2), committedCount.Load(), "all 20 valid workers should successfully commit")

	// Final count: 1 pre-seed + 20 committed = 21
	var totalTx int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM transactions").Scan(&totalTx))
	assert.Equal(t, 21, totalTx)
}

// TestChallenger_StoreCloseAndLifecycle verifies the store connection lifecycle:
// normal close, double close, behavior when executing queries on closed store,
// nil-safety, and in-flight query termination during store close.
func TestChallenger_StoreCloseAndLifecycle(t *testing.T) {
	tempDir := filepath.Join("/tmp", fmt.Sprintf("challenger_lifecycle_%d", time.Now().UnixNano()))
	require.NoError(t, os.MkdirAll(tempDir, 0755))
	t.Cleanup(func() {
		_ = os.RemoveAll(tempDir)
	})

	s, err := store.Open(filepath.Join(tempDir, "lifecycle.db"))
	require.NoError(t, err)

	db := s.DB()
	require.NotNil(t, db)

	// 1. Verify normal Close returns nil
	err = s.Close()
	assert.NoError(t, err, "first Close() should return nil")

	// 2. Verify second Close() does not panic
	err = s.Close()
	assert.NoError(t, err, "second Close() should be idempotent and return nil")

	// 3. QueryRow on closed database returns error containing 'closed'
	var dummy int
	err = db.QueryRow("SELECT 1").Scan(&dummy)
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "closed") || err == sql.ErrConnDone,
		"expected closed db error, got: %v", err)

	// 4. Exec on closed database returns error containing 'closed'
	_, err = db.Exec("CREATE TABLE should_fail (id int)")
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "closed") || err == sql.ErrConnDone,
		"expected closed db error, got: %v", err)

	// 5. BeginTx on closed database returns error containing 'closed'
	_, err = db.BeginTx(context.Background(), nil)
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "closed") || err == sql.ErrConnDone,
		"expected closed db error, got: %v", err)

	// 6. Calling Close on a zero-value store struct is nil-safe
	var uninitializedStore store.Store
	assert.NoError(t, uninitializedStore.Close(), "zero-value store Close() must not panic")

	// 7. Concurrent Close while queries are in-flight terminates gracefully without panicking
	sConcurrent, err := store.Open(filepath.Join(tempDir, "concurrent_close.db"))
	require.NoError(t, err)
	dbConcurrent := sConcurrent.DB()

	var (
		closeWg         sync.WaitGroup
		nonClosedErrors atomic.Int64
		closedErrors    atomic.Int64
	)

	for i := 0; i < 20; i++ {
		closeWg.Add(1)
		go func() {
			defer closeWg.Done()
			for j := 0; j < 50; j++ {
				var count int
				err := dbConcurrent.QueryRow("SELECT COUNT(*) FROM accounts").Scan(&count)
				if err != nil {
					if strings.Contains(err.Error(), "closed") || err == sql.ErrConnDone {
						closedErrors.Add(1)
					} else {
						nonClosedErrors.Add(1)
					}
				}
				time.Sleep(1 * time.Millisecond)
			}
		}()
	}

	time.Sleep(10 * time.Millisecond)
	require.NoError(t, sConcurrent.Close(), "closing store with active readers must succeed")
	closeWg.Wait()

	assert.Equal(t, int64(0), nonClosedErrors.Load(), "only closed-database errors should occur during/after close")
	assert.Greater(t, closedErrors.Load(), int64(0), "some queries must encounter closed database after Close()")
}

// isBusyOrLocked checks whether an error is caused by SQLite lock contention.
func isBusyOrLocked(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "busy") || strings.Contains(msg, "locked")
}
