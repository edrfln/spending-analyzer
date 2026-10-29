package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

var migrationMu sync.Mutex

// Store wraps the SQLite database connection and sqlc queries.
type Store struct {
	db      *sql.DB
	queries *sqlc.Queries
}

// Open initializes and returns a SQLite Store for the given database path.
// It creates any required parent directories, configures single-writer concurrency
// (SetMaxOpenConns(1)), applies essential SQLite PRAGMAs (WAL mode, foreign keys,
// busy timeout, synchronous), and executes embedded goose migrations on startup.
func Open(dbPath string) (*Store, error) {
	if !isInMemory(dbPath) && !strings.HasPrefix(dbPath, "file:") {
		dir := filepath.Dir(dbPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, fmt.Errorf("creating database directory %q: %w", dir, err)
			}
		}
	} else if strings.HasPrefix(dbPath, "file:") && !isInMemory(dbPath) {
		filePath := strings.TrimPrefix(dbPath, "file:")
		if idx := strings.Index(filePath, "?"); idx != -1 {
			filePath = filePath[:idx]
		}
		dir := filepath.Dir(filePath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, fmt.Errorf("creating database directory %q: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("opening sqlite database: %w", err)
	}

	// SQLite single-writer concurrency configuration
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	// Execute critical SQLite PRAGMAs
	if !isInMemory(dbPath) {
		if _, err := db.Exec("PRAGMA journal_mode = WAL;"); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("executing PRAGMA journal_mode = WAL: %w", err)
		}
	} else {
		// SQLite in-memory databases maintain journal_mode=memory and do not support WAL mode.
		// Execute gracefully without failing if journal_mode cannot be switched to WAL.
		_, _ = db.Exec("PRAGMA journal_mode = WAL;")
	}

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("executing %s: %w", p, err)
		}
	}

	// Run embedded goose migrations on startup
	if err := RunMigrations(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("running embedded migrations: %w", err)
	}

	return &Store{
		db:      db,
		queries: sqlc.New(db),
	}, nil
}

// New is an alias for Open to support standard constructor naming conventions.
func New(dbPath string) (*Store, error) {
	return Open(dbPath)
}

// RunMigrations applies all pending goose migrations using the embedded migrations filesystem.
func RunMigrations(db *sql.DB) error {
	migrationMu.Lock()
	defer migrationMu.Unlock()

	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("sqlite3"); err != nil {
		return fmt.Errorf("setting goose dialect: %w", err)
	}

	if err := goose.Up(db, "migrations"); err != nil {
		return fmt.Errorf("applying goose migrations: %w", err)
	}

	return nil
}

// DB returns the underlying *sql.DB database connection.
func (s *Store) DB() *sql.DB {
	return s.db
}

// Queries returns the sqlc Queries instance bound to this store.
func (s *Store) Queries() *sqlc.Queries {
	return s.queries
}

// WithTx executes fn within an atomic SQLite database transaction.
// If fn returns an error or panics, the transaction is rolled back.
// If fn returns nil, the transaction is committed.
//
// CRITICAL: Because Store operates with single-writer concurrency (SetMaxOpenConns(1)),
// all queries inside fn MUST be executed via the provided *sqlc.Queries instance (q),
// never via s.queries or s.db directly, to prevent connection pool deadlocks.
func (s *Store) WithTx(ctx context.Context, fn func(q *sqlc.Queries) error) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		} else if err != nil {
			_ = tx.Rollback()
		}
	}()

	q := s.queries.WithTx(tx)
	if err = fn(q); err != nil {
		return err
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}
	return nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func isInMemory(dbPath string) bool {
	return dbPath == ":memory:" || strings.Contains(dbPath, ":memory:") || strings.Contains(dbPath, "mode=memory")
}
