package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// Server implements gen.ServerInterface and embeds gen.Unimplemented for 501 fallbacks.
type Server struct {
	gen.Unimplemented
	store  *store.Store
	ingest *ingest.Service
	logger *slog.Logger
}

// Compile-time assertion that *Server implements gen.ServerInterface.
var _ gen.ServerInterface = (*Server)(nil)

// NewServer constructs an HTTP API server instance.
func NewServer(st *store.Store, ingestSvc *ingest.Service, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		store:  st,
		ingest: ingestSvc,
		logger: logger,
	}
}

// PostApiImports handles statement upload and ingestion via multipart form.
// (POST /api/imports)
func (s *Server) PostApiImports(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// 1. Parse multipart form with 32MB limit
	const maxMultipartMemory = 32 << 20 // 32 MB
	if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("invalid multipart form: %v", err))
		return
	}
	if r.MultipartForm != nil {
		defer func() {
			_ = r.MultipartForm.RemoveAll()
		}()
	}

	// 2. Extract uploaded file
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "multipart form field 'file' is required")
		return
	}
	defer file.Close()

	fileBytes, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("failed to read uploaded file: %v", err))
		return
	}
	if len(fileBytes) == 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "statement file is empty")
		return
	}

	// 3. Extract optional account_id from form field or query param
	var accountID int64
	accountIDStr := strings.TrimSpace(r.FormValue("account_id"))
	if accountIDStr == "" {
		accountIDStr = strings.TrimSpace(r.URL.Query().Get("account_id"))
	}
	if accountIDStr != "" {
		id, err := strconv.ParseInt(accountIDStr, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid account_id parameter")
			return
		}
		accountID = id
	}

	filename := header.Filename
	if filename == "" {
		filename = "statement"
	}

	// 4. Ingest via Ingest Service
	result, err := s.ingest.ImportBytes(ctx, accountID, filename, fileBytes)
	if err != nil {
		// Mandatory Balance Error check -> HTTP 422
		if balErr, ok := ingest.AsBalanceError(err); ok {
			msg := balErr.Message
			if msg == "" {
				msg = balErr.Error()
			}
			s.logger.Warn("statement rejected due to balance mismatch",
				slog.Int("page", balErr.Page),
				slog.Int("row", balErr.Row),
				slog.Int64("prev", balErr.PreviousBalance),
				slog.Int64("amt", balErr.Amount),
				slog.Int64("expected", balErr.ExpectedBalance),
				slog.Int64("actual", balErr.ActualBalance),
			)
			writeJSON(w, http.StatusUnprocessableEntity, gen.BalanceMismatchError{
				Error:           "balance_mismatch",
				Message:         msg,
				Page:            balErr.Page,
				Row:             balErr.Row,
				PreviousBalance: balErr.PreviousBalance,
				Amount:          balErr.Amount,
				ExpectedBalance: balErr.ExpectedBalance,
				ActualBalance:   balErr.ActualBalance,
			})
			return
		}

		if errors.Is(err, ingest.ErrEmptyFile) {
			writeError(w, http.StatusBadRequest, "bad_request", "statement file is empty")
			return
		}
		if errors.Is(err, ingest.ErrUnsupportedFormat) {
			writeError(w, http.StatusBadRequest, "unsupported_format", "unsupported statement format: must be Blu CSV, Jago PDF, or SeaBank PDF")
			return
		}
		if strings.Contains(err.Error(), "resolving account") {
			writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("failed to resolve account: %v", err))
			return
		}
		if strings.Contains(err.Error(), "parsing") {
			writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("failed to parse statement: %v", err))
			return
		}

		s.logger.Error("statement ingestion failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to import statement")
		return
	}

	// 5. Success -> HTTP 201 Created
	writeJSON(w, http.StatusCreated, gen.ImportResult{
		Id:             result.ImportID,
		AccountId:      result.AccountID,
		AccountName:    result.AccountName,
		Provider:       result.Provider,
		FileHash:       result.FileHash,
		PeriodStart:    result.PeriodStart,
		PeriodEnd:      result.PeriodEnd,
		OpeningBalance: result.OpeningBalance,
		ClosingBalance: result.ClosingBalance,
		ImportedAt:     result.ImportedAt,
		TotalRows:      result.TotalRows,
		AddedRows:      result.AddedRows,
		SkippedRows:    result.SkippedRows,
	})
}

// GetApiImports lists past import records with pagination and account metadata.
// (GET /api/imports)
func (s *Server) GetApiImports(w http.ResponseWriter, r *http.Request, params gen.GetApiImportsParams) {
	ctx := r.Context()

	limit := 50
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}
	offset := 0
	if params.Offset != nil && *params.Offset > 0 {
		offset = *params.Offset
	}

	imports, err := s.store.Queries().ListImports(ctx)
	if err != nil {
		s.logger.Error("failed to query imports", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list imports")
		return
	}

	accounts, err := s.store.Queries().ListAccounts(ctx)
	if err != nil {
		s.logger.Error("failed to query accounts", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list accounts")
		return
	}
	accountMap := make(map[int64]sqlc.Account, len(accounts))
	for _, acct := range accounts {
		accountMap[acct.ID] = acct
	}

	total := len(imports)
	if offset >= total {
		writeJSON(w, http.StatusOK, []gen.ImportHistoryItem{})
		return
	}
	end := offset + limit
	if end > total {
		end = total
	}
	paged := imports[offset:end]

	items := make([]gen.ImportHistoryItem, 0, len(paged))
	for _, imp := range paged {
		var acctName *string
		var provider *string
		if acct, ok := accountMap[imp.AccountID]; ok {
			n := acct.Name
			p := acct.Provider
			acctName = &n
			provider = &p
		}

		var totalRows *int
		txs, err := s.store.Queries().ListTransactionsByImport(ctx, imp.ID)
		if err == nil {
			count := len(txs)
			totalRows = &count
		}

		item := gen.ImportHistoryItem{
			Id:             imp.ID,
			AccountId:      imp.AccountID,
			AccountName:    acctName,
			Provider:       provider,
			FileHash:       imp.FileHash,
			PeriodStart:    parseTimestamp(imp.PeriodStart.String),
			PeriodEnd:      parseTimestamp(imp.PeriodEnd.String),
			OpeningBalance: imp.OpeningBalance,
			ClosingBalance: imp.ClosingBalance,
			ImportedAt:     parseTimestamp(imp.ImportedAt),
			TotalRows:      totalRows,
		}
		items = append(items, item)
	}

	writeJSON(w, http.StatusOK, items)
}

// GetApiAccounts handles GET /api/accounts.
// It returns a list of all accounts with tracked flag and latest import metadata.
func (s *Server) GetApiAccounts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.store.Queries().ListAccountsWithLastImport(ctx)
	if err != nil {
		s.logger.Error("failed to list accounts", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to retrieve accounts")
		return
	}

	accounts := make([]gen.Account, 0, len(rows))
	for _, row := range rows {
		accounts = append(accounts, mapAccountRowToGen(row))
	}

	writeJSON(w, http.StatusOK, accounts)
}

// mapAccountRowToGen converts a sqlc.ListAccountsWithLastImportRow to an OpenAPI gen.Account model.
func mapAccountRowToGen(row sqlc.ListAccountsWithLastImportRow) gen.Account {
	acc := gen.Account{
		Id:        row.ID,
		Provider:  gen.AccountProvider(row.Provider),
		AccountNo: row.AccountNo,
		Name:      row.Name,
		Kind:      gen.AccountKind(row.Kind),
		IsOwn:     row.IsOwn != 0,
		Tracked:   row.Tracked != 0,
	}

	if row.LastImportedAt != nil {
		acc.LastImportedAt = parseTime(row.LastImportedAt)
	}

	if row.ImportedUpto != nil {
		acc.ImportedUpto = parseImportedUpto(row.ImportedUpto)
	}

	return acc
}

// parseTime parses various database timestamp representations (string, []byte, time.Time) into *time.Time.
func parseTime(v interface{}) *time.Time {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case time.Time:
		utc := t.UTC()
		return &utc
	case *time.Time:
		if t == nil {
			return nil
		}
		utc := t.UTC()
		return &utc
	case string:
		return parseTimeString(t)
	case []byte:
		return parseTimeString(string(t))
	default:
		return parseTimeString(fmt.Sprint(v))
	}
}

func parseTimeString(s string) *time.Time {
	t := parseTimestamp(s)
	if t.IsZero() {
		return nil
	}
	return &t
}

// parseImportedUpto normalizes period end labels/dates into *string.
func parseImportedUpto(v interface{}) *string {
	if v == nil {
		return nil
	}
	var str string
	switch s := v.(type) {
	case string:
		str = strings.TrimSpace(s)
	case []byte:
		str = strings.TrimSpace(string(s))
	default:
		str = strings.TrimSpace(fmt.Sprint(v))
	}
	if str == "" {
		return nil
	}
	// If timestamp format like 2026-09-30T00:00:00Z, normalize to 2006-01-02
	if t := parseTimestamp(str); !t.IsZero() {
		formatted := t.Format("2006-01-02")
		return &formatted
	}
	return &str
}

// Helpers

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var pMsg *string
	if msg != "" {
		pMsg = &msg
	}
	writeJSON(w, status, gen.ErrorResponse{
		Error:   code,
		Message: pMsg,
	})
}

func parseTimestamp(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
