package ingest

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/edrfln/spending-analyzer/internal/domain"
	"github.com/edrfln/spending-analyzer/internal/ingest/blu"
	"github.com/edrfln/spending-analyzer/internal/ingest/pdfparser"
	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// IngestResult encapsulates the metadata and row counts produced by a statement import.
type IngestResult struct {
	ImportID       int64     `json:"import_id"`
	AccountID      int64     `json:"account_id"`
	AccountName    string    `json:"account_name"`
	Provider       string    `json:"provider"`
	FileHash       string    `json:"file_hash"`
	PeriodStart    time.Time `json:"period_start"`
	PeriodEnd      time.Time `json:"period_end"`
	OpeningBalance int64     `json:"opening_balance"`
	ClosingBalance int64     `json:"closing_balance"`
	ImportedAt     time.Time `json:"imported_at"`
	TotalRows      int       `json:"total_rows"`
	AddedRows      int       `json:"added_rows"`
	SkippedRows    int       `json:"skipped_rows"`
	// ExcludedRows counts statement rows left out on purpose, e.g. GoPay purchases paid
	// from a bank account that already has them in its own statement.
	ExcludedRows int `json:"excluded_rows"`
	// Duplicate is true when this exact file was imported before and nothing new was stored.
	Duplicate bool `json:"duplicate"`
}

// Service manages statement format detection, parsing, validation, and transactional persistence.
type Service struct {
	store      *store.Store
	uploadsDir string
	parsersDir string
}

// Option configures Service dependencies and directories.
type Option func(*Service)

// WithUploadsDir sets the directory where raw statement uploads are content-addressed.
func WithUploadsDir(dir string) Option {
	return func(s *Service) { s.uploadsDir = dir }
}

// WithParsersDir sets the root directory for Python statement parsers.
func WithParsersDir(dir string) Option {
	return func(s *Service) { s.parsersDir = dir }
}

// NewService creates a new Ingest Service instance.
func NewService(st *store.Store, opts ...Option) *Service {
	s := &Service{
		store:      st,
		uploadsDir: "data/uploads",
		parsersDir: resolveParsersDir("parsers"),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// New is an alias for NewService.
func New(st *store.Store, opts ...Option) *Service {
	return NewService(st, opts...)
}

// ImportPath reads a statement file from disk and ingests it.
func (s *Service) ImportPath(ctx context.Context, accountID int64, filePath string) (*IngestResult, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("reading statement file: %w", err)
	}
	return s.ImportBytes(ctx, accountID, filepath.Base(filePath), data)
}

// ImportBytes processes statement bytes through hashing, validation, storage, and atomic DB insertion.
// If accountID <= 0, the target account is automatically resolved from the parsed statement provider.
func (s *Service) ImportBytes(ctx context.Context, accountID int64, filename string, data []byte) (*IngestResult, error) {
	return s.ImportBytesWithPassword(ctx, accountID, filename, data, "")
}

// ImportBytesWithPassword is ImportBytes for a statement PDF that may be password-protected.
// The password is only used to open the file for parsing; it is never stored.
func (s *Service) ImportBytesWithPassword(ctx context.Context, accountID int64, filename string, data []byte, password string) (*IngestResult, error) {
	if len(data) == 0 {
		return nil, ErrEmptyFile
	}

	// 1. Compute SHA-256 file hash
	fileHash := ComputeFileHash(data)

	// 2. Check idempotency: if this exact file hash already exists, return existing metadata
	existing, err := s.store.Queries().GetImportByFileHash(ctx, fileHash)
	if err == nil {
		acct, err := s.store.Queries().GetAccountByID(ctx, existing.AccountID)
		if err != nil {
			return nil, fmt.Errorf("fetching account for existing import: %w", err)
		}
		rowCount, err := s.store.Queries().CountImportTransactions(ctx, existing.ID)
		if err != nil {
			return nil, fmt.Errorf("counting rows of existing import: %w", err)
		}
		totalRows := int(rowCount)
		return &IngestResult{
			ImportID:       existing.ID,
			AccountID:      existing.AccountID,
			AccountName:    acct.Name,
			Provider:       acct.Provider,
			FileHash:       existing.FileHash,
			PeriodStart:    parseNullTime(existing.PeriodStart),
			PeriodEnd:      parseNullTime(existing.PeriodEnd),
			OpeningBalance: existing.OpeningBalance,
			ClosingBalance: existing.ClosingBalance,
			ImportedAt:     parseTimestamp(existing.ImportedAt),
			TotalRows:      totalRows,
			AddedRows:      0,
			SkippedRows:    totalRows,
			Duplicate:      true,
		}, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("checking file hash idempotency: %w", err)
	}

	// 3. Format detection from raw content
	format, err := DetectFormat(data)
	if err != nil {
		// Real bank PDFs use font-encoded text, so the raw-byte sniffer can miss
		// the provider. Fall back to the filename hint, then to the Python
		// parser's own auto-detection (pdfplumber text extraction).
		if !errors.Is(err, ErrUnsupportedFormat) || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("%PDF-")) {
			return nil, err
		}
		format = pdfFormatFromFilename(filename)
	}

	// 4. In-memory statement parsing and balance verification
	var stmt *domain.ParsedStatement
	switch format {
	case FormatBluCSV:
		stmt, err = blu.Parse(bytes.NewReader(data))
		if err != nil {
			if balErr, ok := AsBalanceError(err); ok {
				return nil, balErr
			}
			return nil, fmt.Errorf("%w: parsing blu csv: %w", ErrParseFailed, err)
		}

	case FormatJagoPDF, FormatSeaBankPDF, FormatSaquPDF, FormatGoPayPDF, FormatBCAPDF, FormatAutoPDF:
		tmpFile, err := os.CreateTemp("", "statement-*.pdf")
		if err != nil {
			return nil, fmt.Errorf("creating temp file for pdf parsing: %w", err)
		}
		tmpPath := tmpFile.Name()
		defer os.Remove(tmpPath)

		if _, err := tmpFile.Write(data); err != nil {
			_ = tmpFile.Close()
			return nil, fmt.Errorf("writing temp pdf: %w", err)
		}
		_ = tmpFile.Close()

		stmt, err = pdfparser.ParseWithPassword(ctx, s.parsersDir, tmpPath, string(format), password)
		if err != nil {
			if errors.Is(err, pdfparser.ErrPasswordRequired) {
				return nil, ErrPasswordRequired
			}
			if balErr, ok := AsBalanceError(err); ok {
				return nil, balErr
			}
			return nil, fmt.Errorf("%w: parsing pdf statement: %w", ErrParseFailed, err)
		}

	default:
		return nil, ErrUnsupportedFormat
	}

	// An empty parse almost always means the parser did not understand the
	// layout; importing it would silently record a 0-row "success".
	if len(stmt.Transactions) == 0 && len(stmt.PaymentHints) == 0 {
		return nil, fmt.Errorf("%w: no transactions found in statement", ErrParseFailed)
	}

	// 5. Secondary defense guard: enforce running balance check on all rows
	if len(stmt.Transactions) > 0 {
		currBal := stmt.OpeningBalance
		for i, tx := range stmt.Transactions {
			expected := currBal + tx.AmountMinor
			if expected != tx.BalanceMinor {
				page := tx.Page
				if page <= 0 {
					page = 1
				}
				row := tx.Row
				if row <= 0 {
					row = i + 1
				}
				return nil, &BalanceError{
					Page:            page,
					Row:             row,
					PreviousBalance: currBal,
					Amount:          tx.AmountMinor,
					ExpectedBalance: expected,
					ActualBalance:   tx.BalanceMinor,
					Message: fmt.Sprintf("balance check failed on page %d, row %d: previous_balance (%d) + amount (%d) = expected %d, got %d",
						page, row, currBal, tx.AmountMinor, expected, tx.BalanceMinor),
				}
			}
			currBal = tx.BalanceMinor
		}
	}

	// 6. Resolve target account
	var account sqlc.Account
	if accountID > 0 {
		account, err = s.store.Queries().GetAccountByID(ctx, accountID)
		if err != nil {
			return nil, fmt.Errorf("%w: account ID %d: %w", ErrResolveAccount, accountID, err)
		}
		if stmt.AccountProvider != "" && !strings.EqualFold(account.Provider, stmt.AccountProvider) {
			return nil, fmt.Errorf("%w: account %d is %q but statement is from %q",
				ErrAccountMismatch, accountID, account.Provider, stmt.AccountProvider)
		}
	} else {
		account, err = s.store.Queries().GetAccountByProvider(ctx, stmt.AccountProvider)
		if err != nil {
			return nil, fmt.Errorf("%w: provider %q: %w", ErrResolveAccount, stmt.AccountProvider, err)
		}
	}

	// 7. Balance check passed: save raw bytes to content-addressed storage
	if err := os.MkdirAll(s.uploadsDir, 0755); err != nil {
		return nil, fmt.Errorf("creating uploads directory: %w", err)
	}
	uploadPath := filepath.Join(s.uploadsDir, fileHash)
	_, statErr := os.Stat(uploadPath)
	uploadIsNew := errors.Is(statErr, os.ErrNotExist)
	if err := os.WriteFile(uploadPath, data, 0644); err != nil {
		return nil, fmt.Errorf("saving statement file to uploads: %w", err)
	}

	// 8. Atomic database transaction via store.WithTx
	var result IngestResult
	err = s.store.WithTx(ctx, func(q *sqlc.Queries) error {
		// Double-check if another worker imported this file concurrently
		existing, err := q.GetImportByFileHash(ctx, fileHash)
		if err == nil {
			rowCount, err := q.CountImportTransactions(ctx, existing.ID)
			if err != nil {
				return fmt.Errorf("counting rows of existing import: %w", err)
			}
			result = IngestResult{
				ImportID:       existing.ID,
				AccountID:      existing.AccountID,
				AccountName:    account.Name,
				Provider:       account.Provider,
				FileHash:       existing.FileHash,
				PeriodStart:    parseNullTime(existing.PeriodStart),
				PeriodEnd:      parseNullTime(existing.PeriodEnd),
				OpeningBalance: existing.OpeningBalance,
				ClosingBalance: existing.ClosingBalance,
				ImportedAt:     parseTimestamp(existing.ImportedAt),
				TotalRows:      int(rowCount),
				AddedRows:      0,
				SkippedRows:    int(rowCount),
				Duplicate:      true,
			}
			return nil
		}

		var pStart, pEnd sql.NullString
		if !stmt.PeriodStart.IsZero() {
			pStart = sql.NullString{String: stmt.PeriodStart.Format(time.RFC3339), Valid: true}
		}
		if !stmt.PeriodEnd.IsZero() {
			pEnd = sql.NullString{String: stmt.PeriodEnd.Format(time.RFC3339), Valid: true}
		}

		imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
			AccountID:      account.ID,
			FileHash:       fileHash,
			PeriodStart:    pStart,
			PeriodEnd:      pEnd,
			OpeningBalance: stmt.OpeningBalance,
			ClosingBalance: stmt.ClosingBalance,
		})
		if err != nil {
			return fmt.Errorf("inserting import record: %w", err)
		}

		// Remember the account number printed on the statement so transfers to this
		// account from the user's other banks are recognised as their own.
		if acctNo := domain.NormalizeAccountNo(stmt.AccountNo); acctNo != "" {
			if err := q.SetAccountNoIfEmpty(ctx, sqlc.SetAccountNoIfEmptyParams{AccountNo: acctNo, ID: account.ID}); err != nil {
				return fmt.Errorf("saving account number: %w", err)
			}
		}

		addedRows := 0
		skippedRows := 0

		for _, tx := range stmt.Transactions {
			postedAtStr := tx.PostedAt.Format(time.RFC3339)
			rowHash := ComputeRowHash(account.ID, tx.PostedAt, tx.AmountMinor, tx.BalanceMinor, tx.Ref, tx.RawDescription)

			affected, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
				AccountID:           account.ID,
				ImportID:            imp.ID,
				PostedAt:            postedAtStr,
				AmountMinor:         tx.AmountMinor,
				BalanceMinor:        tx.BalanceMinor,
				RawDescription:      tx.RawDescription,
				TxnType:             tx.TxnType,
				CounterpartyName:    tx.CounterpartyName,
				CounterpartyBank:    tx.CounterpartyBank,
				CounterpartyAccount: tx.CounterpartyAccount,
				Ref:                 tx.Ref,
				RowHash:             rowHash,
			})
			if err != nil {
				return fmt.Errorf("inserting transaction: %w", err)
			}

			if affected > 0 {
				addedRows++
			} else {
				skippedRows++
			}

			// Link the row to this import even when it was skipped as a
			// duplicate, so deleting an overlapping import keeps it.
			stored, err := q.GetTransactionByRowHash(ctx, rowHash)
			if err != nil {
				return fmt.Errorf("looking up transaction by row hash: %w", err)
			}
			if err := q.LinkImportTransaction(ctx, sqlc.LinkImportTransactionParams{
				ImportID:      imp.ID,
				TransactionID: stored.ID,
			}); err != nil {
				return fmt.Errorf("linking transaction to import: %w", err)
			}
		}

		for _, h := range stmt.PaymentHints {
			if err := q.InsertPaymentHint(ctx, sqlc.InsertPaymentHintParams{
				ImportID:    imp.ID,
				PostedAt:    h.PostedAt.Format(time.RFC3339),
				AmountMinor: h.AmountMinor,
				Merchant:    h.Merchant,
				Ref:         h.Ref,
			}); err != nil {
				return fmt.Errorf("inserting payment hint: %w", err)
			}
		}

		result = IngestResult{
			ImportID:       imp.ID,
			AccountID:      account.ID,
			AccountName:    account.Name,
			Provider:       account.Provider,
			FileHash:       fileHash,
			PeriodStart:    stmt.PeriodStart,
			PeriodEnd:      stmt.PeriodEnd,
			OpeningBalance: stmt.OpeningBalance,
			ClosingBalance: stmt.ClosingBalance,
			ImportedAt:     parseTimestamp(imp.ImportedAt),
			TotalRows:      len(stmt.Transactions),
			AddedRows:      addedRows,
			SkippedRows:    skippedRows,
			ExcludedRows:   stmt.ExcludedRows,
		}
		return nil
	})

	if err != nil {
		// Clean up the upload only if this call created it; an existing file
		// may belong to a previously committed import with the same hash.
		if uploadIsNew {
			_ = os.Remove(uploadPath)
		}
		return nil, err
	}

	return &result, nil
}

// ImportBytesWithAccountString supports passing accountID as a string (e.g. from multipart form values).
func (s *Service) ImportBytesWithAccountString(ctx context.Context, accountIDStr string, filename string, data []byte) (*IngestResult, error) {
	var acctID int64
	if trimmed := strings.TrimSpace(accountIDStr); trimmed != "" {
		id, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("%w: invalid account ID %q", ErrResolveAccount, trimmed)
		}
		acctID = id
	}
	return s.ImportBytes(ctx, acctID, filename, data)
}

// pdfFormatFromFilename guesses the provider from the uploaded file name,
// returning FormatAutoPDF when there is no hint.
func pdfFormatFromFilename(name string) Format {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "jago"):
		return FormatJagoPDF
	case strings.Contains(n, "seabank"):
		return FormatSeaBankPDF
	case strings.Contains(n, "saqu"):
		return FormatSaquPDF
	case strings.Contains(n, "gopay"):
		return FormatGoPayPDF
	}
	return FormatAutoPDF
}

func parseTimestamp(s string) time.Time {
	if s == "" {
		return time.Now().UTC()
	}
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Now().UTC()
}

func parseNullTime(ns sql.NullString) time.Time {
	if !ns.Valid {
		return time.Time{}
	}
	return parseTimestamp(ns.String)
}

func resolveParsersDir(dir string) string {
	if dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			if abs, err := filepath.Abs(dir); err == nil {
				return abs
			}
			return dir
		}
	}
	candidates := []string{
		"parsers",
		"../parsers",
		"../../parsers",
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return dir
}
