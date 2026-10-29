package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/edrfln/spending-analyzer/internal/enrich"
	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/report"
	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// Server implements gen.ServerInterface and embeds gen.Unimplemented for 501 fallbacks.
type Server struct {
	gen.Unimplemented
	store  *store.Store
	ingest *ingest.Service
	enrich *enrich.Pipeline
	report *report.Service
	logger *slog.Logger
}

// Compile-time assertion that *Server implements gen.ServerInterface.
var _ gen.ServerInterface = (*Server)(nil)

// ServerOption configures Server instances.
type ServerOption func(*Server)

// WithEnrichPipeline configures a custom enrichment pipeline.
func WithEnrichPipeline(p *enrich.Pipeline) ServerOption {
	return func(s *Server) {
		s.enrich = p
	}
}

// WithReportService configures a custom report service.
func WithReportService(r *report.Service) ServerOption {
	return func(s *Server) {
		s.report = r
	}
}

// NewServer constructs an HTTP API server instance.
func NewServer(st *store.Store, ingestSvc *ingest.Service, logger *slog.Logger, opts ...ServerOption) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		store:  st,
		ingest: ingestSvc,
		enrich: enrich.NewPipeline(st, nil, []string{"JOHN DOE", "JANE DOE"}),
		report: report.NewService(st),
		logger: logger,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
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
		s.logger.Warn("statement import failed",
			slog.String("file", filename),
			slog.Int("bytes", len(fileBytes)),
			slog.Int64("account_id", accountID),
			slog.String("error", err.Error()),
		)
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
		if errors.Is(err, ingest.ErrAccountMismatch) {
			writeError(w, http.StatusBadRequest, "account_mismatch", err.Error())
			return
		}
		if errors.Is(err, ingest.ErrResolveAccount) {
			writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("failed to resolve account: %v", err))
			return
		}
		if errors.Is(err, ingest.ErrParseFailed) {
			writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("failed to parse statement: %v", err))
			return
		}

		s.logger.Error("statement ingestion failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to import statement")
		return
	}

	// 5. Trigger automatic enrichment recompute
	if s.enrich != nil {
		if err := s.enrich.RecomputeAll(ctx); err != nil {
			s.logger.Error("enrichment recompute failed after import", slog.String("error", err.Error()))
			writeError(w, http.StatusInternalServerError, "enrichment_failed", "statement imported but enrichment failed; re-upload the file to retry")
			return
		}
	}

	// 6. Success -> HTTP 201 Created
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

// DeleteApiImports deletes all imported statements and their associated transactions.
// (DELETE /api/imports)
func (s *Server) DeleteApiImports(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	impCount, err := s.store.Queries().CountImports(ctx)
	if err != nil {
		s.logger.Error("failed to count imports before deletion", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to count imports")
		return
	}

	txCount, err := s.store.Queries().CountAllTransactions(ctx)
	if err != nil {
		s.logger.Error("failed to count transactions before deletion", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to count transactions")
		return
	}

	if err := s.store.Queries().DeleteAllImports(ctx); err != nil {
		s.logger.Error("failed to delete all imports", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to delete all imports")
		return
	}

	if s.enrich != nil {
		if err := s.enrich.RecomputeAll(ctx); err != nil {
			s.logger.Warn("recompute after deleting all imports failed", slog.String("error", err.Error()))
		}
	}

	writeJSON(w, http.StatusOK, gen.DeleteImportsResponse{
		DeletedImportsCount:      int(impCount),
		DeletedTransactionsCount: int(txCount),
		Message:                  fmt.Sprintf("All %d imports and %d transactions deleted successfully", impCount, txCount),
	})
}

// DeleteApiImportsId deletes a single import record and cascades to its transactions and enrichments.
// (DELETE /api/imports/{id})
func (s *Server) DeleteApiImportsId(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()

	imp, err := s.store.Queries().GetImportByID(ctx, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", fmt.Sprintf("import %d not found", id))
		return
	}

	txCount, err := s.store.Queries().CountTransactionsByImport(ctx, id)
	if err != nil {
		s.logger.Error("failed to count transactions for import", slog.Int64("import_id", id), slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to count transactions for import")
		return
	}

	if err := s.store.Queries().DeleteImport(ctx, imp.ID); err != nil {
		s.logger.Error("failed to delete import", slog.Int64("import_id", id), slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", fmt.Sprintf("failed to delete import %d", id))
		return
	}

	if s.enrich != nil {
		if err := s.enrich.RecomputeAll(ctx); err != nil {
			s.logger.Warn("recompute after deleting import failed", slog.Int64("import_id", id), slog.String("error", err.Error()))
		}
	}

	writeJSON(w, http.StatusOK, gen.DeleteImportResponse{
		DeletedImportId:          id,
		DeletedTransactionsCount: int(txCount),
		Message:                  fmt.Sprintf("Import %d and %d associated transactions deleted successfully", id, txCount),
	})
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

// GetApiCategories lists all categories with palette colors.
// (GET /api/categories)
func (s *Server) GetApiCategories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cats, err := s.store.Queries().ListCategories(ctx)
	if err != nil {
		s.logger.Error("failed to list categories", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list categories")
		return
	}

	items := make([]gen.Category, 0, len(cats))
	for _, c := range cats {
		var parentID *int64
		if c.ParentID.Valid {
			v := c.ParentID.Int64
			parentID = &v
		}
		items = append(items, gen.Category{
			Id:                   c.ID,
			Name:                 c.Name,
			Color:                c.Color,
			ParentId:             parentID,
			ExcludedFromSpending: c.ExcludedFromSpending == 1,
		})
	}
	writeJSON(w, http.StatusOK, items)
}

// GetApiRules lists all categorization rules in priority order.
// (GET /api/rules)
func (s *Server) GetApiRules(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rules, err := s.store.Queries().ListCategoryRulesWithDetails(ctx)
	if err != nil {
		s.logger.Error("failed to list category rules", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list category rules")
		return
	}

	items := make([]gen.CategoryRule, 0, len(rules))
	for _, r := range rules {
		rule := gen.CategoryRule{
			Id:         r.ID,
			Priority:   int(r.Priority),
			MatchField: r.MatchField,
			Pattern:    r.Pattern,
		}
		if r.CategoryID.Valid {
			v := r.CategoryID.Int64
			rule.CategoryId = &v
		}
		if r.CategoryName.Valid {
			rule.CategoryName = &r.CategoryName.String
		}
		if r.PlatformID.Valid {
			v := r.PlatformID.Int64
			rule.PlatformId = &v
		}
		if r.PlatformName.Valid {
			rule.PlatformName = &r.PlatformName.String
		}
		if r.MerchantID.Valid {
			v := r.MerchantID.Int64
			rule.MerchantId = &v
		}
		if r.MerchantName.Valid {
			rule.MerchantName = &r.MerchantName.String
		}
		if r.KindOverride.Valid {
			rule.KindOverride = &r.KindOverride.String
		}
		items = append(items, rule)
	}
	writeJSON(w, http.StatusOK, items)
}

// PostApiRules creates a new categorization rule and triggers a recompute.
// (POST /api/rules)
func (s *Server) PostApiRules(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req gen.CreateCategoryRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}

	pattern := strings.TrimSpace(req.Pattern)
	if pattern == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "pattern is required")
		return
	}
	if req.CategoryId <= 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "valid category_id is required")
		return
	}

	priority := 100
	if req.Priority != nil {
		priority = *req.Priority
	}
	matchField := "raw_description"
	if req.MatchField != nil && strings.TrimSpace(*req.MatchField) != "" {
		matchField = strings.TrimSpace(*req.MatchField)
	}

	var catID sql.NullInt64
	catID = sql.NullInt64{Int64: req.CategoryId, Valid: true}

	var platID sql.NullInt64
	if req.PlatformId != nil && *req.PlatformId > 0 {
		platID = sql.NullInt64{Int64: *req.PlatformId, Valid: true}
	}

	var merchID sql.NullInt64
	if req.MerchantId != nil && *req.MerchantId > 0 {
		merchID = sql.NullInt64{Int64: *req.MerchantId, Valid: true}
	}

	var kindOverride sql.NullString
	if req.KindOverride != nil && strings.TrimSpace(*req.KindOverride) != "" {
		kindOverride = sql.NullString{String: strings.TrimSpace(*req.KindOverride), Valid: true}
	}

	created, err := s.store.Queries().CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
		Priority:     int64(priority),
		MatchField:   matchField,
		Pattern:      pattern,
		CategoryID:   catID,
		PlatformID:   platID,
		MerchantID:   merchID,
		KindOverride: kindOverride,
	})
	if err != nil {
		s.logger.Error("failed to create category rule", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", fmt.Sprintf("creating rule: %v", err))
		return
	}

	// Trigger pipeline recompute
	if s.enrich != nil {
		if err := s.enrich.RecomputeAll(ctx); err != nil {
			s.logger.Error("enrichment recompute failed after rule creation", slog.String("error", err.Error()))
			writeError(w, http.StatusInternalServerError, "enrichment_failed", "rule saved but recompute failed")
			return
		}
	}

	// Retrieve joined details
	details, err := s.store.Queries().ListCategoryRulesWithDetails(ctx)
	var responseRule gen.CategoryRule
	found := false
	if err == nil {
		for _, rd := range details {
			if rd.ID == created.ID {
				responseRule = gen.CategoryRule{
					Id:         rd.ID,
					Priority:   int(rd.Priority),
					MatchField: rd.MatchField,
					Pattern:    rd.Pattern,
				}
				if rd.CategoryID.Valid {
					v := rd.CategoryID.Int64
					responseRule.CategoryId = &v
				}
				if rd.CategoryName.Valid {
					responseRule.CategoryName = &rd.CategoryName.String
				}
				if rd.PlatformID.Valid {
					v := rd.PlatformID.Int64
					responseRule.PlatformId = &v
				}
				if rd.PlatformName.Valid {
					responseRule.PlatformName = &rd.PlatformName.String
				}
				if rd.MerchantID.Valid {
					v := rd.MerchantID.Int64
					responseRule.MerchantId = &v
				}
				if rd.MerchantName.Valid {
					responseRule.MerchantName = &rd.MerchantName.String
				}
				if rd.KindOverride.Valid {
					responseRule.KindOverride = &rd.KindOverride.String
				}
				found = true
				break
			}
		}
	}
	if !found {
		responseRule = gen.CategoryRule{
			Id:         created.ID,
			Priority:   int(created.Priority),
			MatchField: created.MatchField,
			Pattern:    created.Pattern,
		}
		if created.CategoryID.Valid {
			v := created.CategoryID.Int64
			responseRule.CategoryId = &v
		}
		if created.PlatformID.Valid {
			v := created.PlatformID.Int64
			responseRule.PlatformId = &v
		}
		if created.MerchantID.Valid {
			v := created.MerchantID.Int64
			responseRule.MerchantId = &v
		}
		if created.KindOverride.Valid {
			responseRule.KindOverride = &created.KindOverride.String
		}
	}

	writeJSON(w, http.StatusCreated, responseRule)
}

// GetApiRulesId retrieves a single categorization rule by ID.
// (GET /api/rules/{id})
func (s *Server) GetApiRulesId(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	rules, err := s.store.Queries().ListCategoryRulesWithDetails(ctx)
	if err != nil {
		s.logger.Error("failed to query rule details", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to retrieve rule")
		return
	}

	for _, rd := range rules {
		if rd.ID == id {
			rule := gen.CategoryRule{
				Id:         rd.ID,
				Priority:   int(rd.Priority),
				MatchField: rd.MatchField,
				Pattern:    rd.Pattern,
			}
			if rd.CategoryID.Valid {
				v := rd.CategoryID.Int64
				rule.CategoryId = &v
			}
			if rd.CategoryName.Valid {
				rule.CategoryName = &rd.CategoryName.String
			}
			if rd.PlatformID.Valid {
				v := rd.PlatformID.Int64
				rule.PlatformId = &v
			}
			if rd.PlatformName.Valid {
				rule.PlatformName = &rd.PlatformName.String
			}
			if rd.MerchantID.Valid {
				v := rd.MerchantID.Int64
				rule.MerchantId = &v
			}
			if rd.MerchantName.Valid {
				rule.MerchantName = &rd.MerchantName.String
			}
			if rd.KindOverride.Valid {
				rule.KindOverride = &rd.KindOverride.String
			}
			writeJSON(w, http.StatusOK, rule)
			return
		}
	}

	writeError(w, http.StatusNotFound, "not_found", fmt.Sprintf("rule %d not found", id))
}

// PutApiRulesId updates a categorization rule by ID and triggers pipeline recompute.
// (PUT /api/rules/{id})
func (s *Server) PutApiRulesId(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	existing, err := s.store.Queries().GetCategoryRuleByID(ctx, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", fmt.Sprintf("rule %d not found", id))
		return
	}

	var req gen.UpdateCategoryRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}

	priority := existing.Priority
	if req.Priority != nil {
		priority = int64(*req.Priority)
	}

	matchField := existing.MatchField
	if req.MatchField != nil && strings.TrimSpace(*req.MatchField) != "" {
		matchField = strings.TrimSpace(*req.MatchField)
	}

	pattern := existing.Pattern
	if req.Pattern != nil && strings.TrimSpace(*req.Pattern) != "" {
		pattern = strings.TrimSpace(*req.Pattern)
	}

	categoryID := existing.CategoryID
	if req.CategoryId != nil {
		if *req.CategoryId > 0 {
			categoryID = sql.NullInt64{Int64: *req.CategoryId, Valid: true}
		} else {
			categoryID = sql.NullInt64{}
		}
	}

	platformID := existing.PlatformID
	if req.PlatformId != nil {
		if *req.PlatformId > 0 {
			platformID = sql.NullInt64{Int64: *req.PlatformId, Valid: true}
		} else {
			platformID = sql.NullInt64{}
		}
	}

	merchantID := existing.MerchantID
	if req.MerchantId != nil {
		if *req.MerchantId > 0 {
			merchantID = sql.NullInt64{Int64: *req.MerchantId, Valid: true}
		} else {
			merchantID = sql.NullInt64{}
		}
	}

	kindOverride := existing.KindOverride
	if req.KindOverride != nil {
		trimmed := strings.TrimSpace(*req.KindOverride)
		if trimmed != "" {
			kindOverride = sql.NullString{String: trimmed, Valid: true}
		} else {
			kindOverride = sql.NullString{}
		}
	}

	updated, err := s.store.Queries().UpdateCategoryRule(ctx, sqlc.UpdateCategoryRuleParams{
		ID:           id,
		Priority:     priority,
		MatchField:   matchField,
		Pattern:      pattern,
		CategoryID:   categoryID,
		PlatformID:   platformID,
		MerchantID:   merchantID,
		KindOverride: kindOverride,
	})
	if err != nil {
		s.logger.Error("failed to update category rule", slog.Int64("rule_id", id), slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", fmt.Sprintf("updating rule: %v", err))
		return
	}

	if s.enrich != nil {
		if err := s.enrich.RecomputeAll(ctx); err != nil {
			s.logger.Warn("recompute after updating rule failed", slog.Int64("rule_id", id), slog.String("error", err.Error()))
		}
	}

	// Retrieve joined details
	details, err := s.store.Queries().ListCategoryRulesWithDetails(ctx)
	for _, rd := range details {
		if rd.ID == updated.ID {
			rule := gen.CategoryRule{
				Id:         rd.ID,
				Priority:   int(rd.Priority),
				MatchField: rd.MatchField,
				Pattern:    rd.Pattern,
			}
			if rd.CategoryID.Valid {
				v := rd.CategoryID.Int64
				rule.CategoryId = &v
			}
			if rd.CategoryName.Valid {
				rule.CategoryName = &rd.CategoryName.String
			}
			if rd.PlatformID.Valid {
				v := rd.PlatformID.Int64
				rule.PlatformId = &v
			}
			if rd.PlatformName.Valid {
				rule.PlatformName = &rd.PlatformName.String
			}
			if rd.MerchantID.Valid {
				v := rd.MerchantID.Int64
				rule.MerchantId = &v
			}
			if rd.MerchantName.Valid {
				rule.MerchantName = &rd.MerchantName.String
			}
			if rd.KindOverride.Valid {
				rule.KindOverride = &rd.KindOverride.String
			}
			writeJSON(w, http.StatusOK, rule)
			return
		}
	}

	writeJSON(w, http.StatusOK, gen.CategoryRule{
		Id:         updated.ID,
		Priority:   int(updated.Priority),
		MatchField: updated.MatchField,
		Pattern:    updated.Pattern,
	})
}

// DeleteApiRulesId deletes a categorization rule by ID and triggers pipeline recompute.
// (DELETE /api/rules/{id})
func (s *Server) DeleteApiRulesId(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	_, err := s.store.Queries().GetCategoryRuleByID(ctx, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", fmt.Sprintf("rule %d not found", id))
		return
	}

	if err := s.store.Queries().DeleteCategoryRule(ctx, id); err != nil {
		s.logger.Error("failed to delete category rule", slog.Int64("rule_id", id), slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", fmt.Sprintf("deleting rule %d: %v", id, err))
		return
	}

	if s.enrich != nil {
		if err := s.enrich.RecomputeAll(ctx); err != nil {
			s.logger.Warn("recompute after deleting rule failed", slog.Int64("rule_id", id), slog.String("error", err.Error()))
		}
	}

	writeJSON(w, http.StatusOK, gen.DeleteCategoryRuleResponse{
		DeletedRuleId: id,
		Message:       fmt.Sprintf("Rule %d deleted successfully", id),
	})
}

// PatchApiTransactionsId updates a transaction's enrichment/category with manual flag set.
// (PATCH /api/transactions/{id})
func (s *Server) PatchApiTransactionsId(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	var req gen.UpdateTransactionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}

	txn, err := s.store.Queries().GetTransactionByID(ctx, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", fmt.Sprintf("transaction %d not found", id))
		return
	}

	existing, _ := s.store.Queries().GetEnrichmentByTransactionID(ctx, id)

	kind := "spend"
	if existing.Kind != "" {
		kind = existing.Kind
	}
	if req.Kind != nil && strings.TrimSpace(*req.Kind) != "" {
		kind = strings.TrimSpace(*req.Kind)
	}

	catID := existing.CategoryID
	if req.CategoryId != nil {
		if *req.CategoryId > 0 {
			catID = sql.NullInt64{Int64: *req.CategoryId, Valid: true}
		} else {
			catID = sql.NullInt64{}
		}
	}

	platID := existing.PlatformID
	if req.PlatformId != nil {
		if *req.PlatformId > 0 {
			platID = sql.NullInt64{Int64: *req.PlatformId, Valid: true}
		} else {
			platID = sql.NullInt64{}
		}
	}

	merchID := existing.MerchantID
	if req.MerchantName != nil {
		mName := strings.TrimSpace(*req.MerchantName)
		if mName != "" {
			m, err := s.store.Queries().GetMerchantByName(ctx, mName)
			if err == nil {
				merchID = sql.NullInt64{Int64: m.ID, Valid: true}
			} else {
				createdM, err := s.store.Queries().CreateMerchant(ctx, sqlc.CreateMerchantParams{
					Name:              mName,
					DefaultCategoryID: catID,
					DefaultPlatformID: platID,
				})
				if err == nil {
					merchID = sql.NullInt64{Int64: createdM.ID, Valid: true}
				}
			}
		} else {
			merchID = sql.NullInt64{}
		}
	}

	isOneOff := existing.IsOneOff
	if req.IsOneOff != nil {
		if *req.IsOneOff {
			isOneOff = 1
		} else {
			isOneOff = 0
		}
	}

	// Save rule if requested
	if req.SaveRule != nil && *req.SaveRule && catID.Valid {
		pattern := strings.TrimSpace(txn.CounterpartyName)
		if pattern == "" {
			pattern = strings.TrimSpace(txn.RawDescription)
		}
		if pattern != "" {
			_, _ = s.store.Queries().CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
				Priority:   100,
				MatchField: "raw_description",
				Pattern:    pattern,
				CategoryID: catID,
				PlatformID: platID,
				MerchantID: merchID,
			})
		}
	}

	// Upsert enrichment as manual
	_, err = s.store.Queries().UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID:       id,
		Kind:                kind,
		CategoryID:          catID,
		PlatformID:          platID,
		MerchantID:          merchID,
		ParentTransactionID: existing.ParentTransactionID,
		TransferPairID:      existing.TransferPairID,
		RuleID:              existing.RuleID,
		IsOneOff:            isOneOff,
		IsManual:            1, // Manual override
	})
	if err != nil {
		s.logger.Error("failed to update enrichment", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", fmt.Sprintf("saving enrichment: %v", err))
		return
	}

	// If save_rule was requested, trigger pipeline recompute for other non-manual transactions
	if req.SaveRule != nil && *req.SaveRule && s.enrich != nil {
		_ = s.enrich.RecomputeAll(ctx)
	}

	updatedRow, err := s.store.Queries().GetTransactionWithEnrichment(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, mapGetTransactionWithEnrichment(updatedRow))
}

// GetApiTransactions lists paginated and filtered transactions.
// (GET /api/transactions)
func (s *Server) GetApiTransactions(w http.ResponseWriter, r *http.Request, params gen.GetApiTransactionsParams) {
	ctx := r.Context()
	rows, err := s.store.Queries().ListTransactionsWithEnrichment(ctx)
	if err != nil {
		s.logger.Error("failed to list transactions", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list transactions")
		return
	}

	filtered := make([]gen.TransactionWithEnrichment, 0, len(rows))
	// Dates are compared against the stored local date (first 10 chars of
	// posted_at), matching the report queries, not the UTC-converted instant.
	var fromDate, toDate string
	if params.From != nil {
		fromDate = params.From.Time.Format("2006-01-02")
	}
	if params.To != nil {
		toDate = params.To.Time.Format("2006-01-02")
	}

	qFilter := ""
	if params.Q != nil {
		qFilter = strings.ToLower(strings.TrimSpace(*params.Q))
	}

	kindFilter := ""
	if params.Kind != nil {
		kindFilter = strings.ToLower(string(*params.Kind))
	}

	accountFilter := ""
	if params.Account != nil {
		accountFilter = strings.ToLower(strings.TrimSpace(*params.Account))
	}

	for _, row := range rows {
		item := mapListTransactionWithEnrichment(row)

		// Date filter
		localDate := row.PostedAt
		if len(localDate) > 10 {
			localDate = localDate[:10]
		}
		if fromDate != "" && localDate < fromDate {
			continue
		}
		if toDate != "" && localDate > toDate {
			continue
		}

		// Account filter
		if accountFilter != "" {
			accIDStr := strconv.FormatInt(item.AccountId, 10)
			accNameStr := ""
			if item.AccountName != nil {
				accNameStr = strings.ToLower(*item.AccountName)
			}
			if accIDStr != accountFilter && !strings.Contains(accNameStr, accountFilter) {
				continue
			}
		}

		// Kind filter
		if kindFilter != "" && kindFilter != "all" {
			enrichKind := ""
			if item.Enrichment != nil && item.Enrichment.Kind != nil {
				enrichKind = strings.ToLower(*item.Enrichment.Kind)
			}
			switch kindFilter {
			case "spend":
				if enrichKind != "spend" {
					continue
				}
			case "internal":
				if enrichKind != "internal_transfer" && enrichKind != "untracked_transfer" {
					continue
				}
			case "income":
				if enrichKind != "income" {
					continue
				}
			case "oneoff":
				if item.Enrichment == nil || item.Enrichment.IsOneOff == nil || !*item.Enrichment.IsOneOff {
					continue
				}
			}
		}

		// Search term filter
		if qFilter != "" {
			desc := strings.ToLower(item.RawDescription)
			cp := ""
			if item.CounterpartyName != nil {
				cp = strings.ToLower(*item.CounterpartyName)
			}
			ref := ""
			if item.Ref != nil {
				ref = strings.ToLower(*item.Ref)
			}
			if !strings.Contains(desc, qFilter) && !strings.Contains(cp, qFilter) && !strings.Contains(ref, qFilter) {
				continue
			}
		}

		filtered = append(filtered, item)
	}

	limit := 50
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}

	// Cursor is the ID of the last item on the previous page; resume after it.
	if params.Cursor != nil && *params.Cursor != "" {
		cursorID, err := strconv.ParseInt(*params.Cursor, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid cursor")
			return
		}
		found := false
		for i, item := range filtered {
			if item.Id == cursorID {
				filtered = filtered[i+1:]
				found = true
				break
			}
		}
		if !found {
			writeError(w, http.StatusBadRequest, "bad_request", "cursor not found in result set")
			return
		}
	}

	hasMore := len(filtered) > limit
	var nextCursor *string
	if hasMore {
		filtered = filtered[:limit]
		lastID := strconv.FormatInt(filtered[len(filtered)-1].Id, 10)
		nextCursor = &lastID
	}

	writeJSON(w, http.StatusOK, gen.TransactionListResponse{
		Items:      filtered,
		HasMore:    &hasMore,
		NextCursor: nextCursor,
	})
}

// GetApiBreakdown handles spending breakdown queries.
// (GET /api/breakdown)
func (s *Server) GetApiBreakdown(w http.ResponseWriter, r *http.Request, params gen.GetApiBreakdownParams) {
	ctx := r.Context()
	resp, err := s.report.GetBreakdown(ctx, params)
	if err != nil {
		s.logger.Error("failed to get breakdown", slog.String("error", err.Error()))
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GetApiNotCounted handles summary of excluded transactions.
// (GET /api/not-counted)
func (s *Server) GetApiNotCounted(w http.ResponseWriter, r *http.Request, params gen.GetApiNotCountedParams) {
	ctx := r.Context()
	resp, err := s.report.GetNotCounted(ctx, params)
	if err != nil {
		s.logger.Error("failed to get not-counted summary", slog.String("error", err.Error()))
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func mapTxFields(
	id int64, accountID int64, accountName string, postedAtStr string,
	amountMinor int64, balanceMinor int64, rawDesc string, txnType string,
	counterpartyName string, counterpartyBank string, counterpartyAccount string,
	refStr string, rowHash string, enrichmentKind sql.NullString,
	categoryID sql.NullInt64, categoryName sql.NullString, categoryColor sql.NullString,
	platformID sql.NullInt64, platformName sql.NullString,
	merchantID sql.NullInt64, merchantName sql.NullString,
	isManual sql.NullInt64, isOneOff sql.NullInt64,
) gen.TransactionWithEnrichment {
	postedAt := parseTimestamp(postedAtStr)
	var cpName *string
	if counterpartyName != "" {
		cpName = &counterpartyName
	}
	var cpBank *string
	if counterpartyBank != "" {
		cpBank = &counterpartyBank
	}
	var cpAccount *string
	if counterpartyAccount != "" {
		cpAccount = &counterpartyAccount
	}
	var ref *string
	if refStr != "" {
		ref = &refStr
	}

	accName := accountName
	item := gen.TransactionWithEnrichment{
		Id:                  id,
		AccountId:           accountID,
		AccountName:         &accName,
		PostedAt:            postedAt,
		AmountMinor:         amountMinor,
		BalanceMinor:        balanceMinor,
		RawDescription:      rawDesc,
		TxnType:             txnType,
		CounterpartyName:    cpName,
		CounterpartyBank:    cpBank,
		CounterpartyAccount: cpAccount,
		Ref:                 ref,
		RowHash:             rowHash,
	}

	if enrichmentKind.Valid && enrichmentKind.String != "" {
		manual := isManual.Valid && isManual.Int64 == 1
		oneOff := isOneOff.Valid && isOneOff.Int64 == 1
		enrich := gen.EnrichmentInfo{
			Kind:     &enrichmentKind.String,
			IsManual: &manual,
			IsOneOff: &oneOff,
		}
		if categoryID.Valid {
			cid := categoryID.Int64
			enrich.CategoryId = &cid
		}
		if categoryName.Valid {
			enrich.CategoryName = &categoryName.String
		}
		if categoryColor.Valid {
			enrich.CategoryColor = &categoryColor.String
		}
		if platformID.Valid {
			pid := platformID.Int64
			enrich.PlatformId = &pid
		}
		if platformName.Valid {
			enrich.PlatformName = &platformName.String
		}
		if merchantID.Valid {
			mid := merchantID.Int64
			enrich.MerchantId = &mid
		}
		if merchantName.Valid {
			enrich.MerchantName = &merchantName.String
		}
		item.Enrichment = &enrich
	}

	return item
}

func mapListTransactionWithEnrichment(row sqlc.ListTransactionsWithEnrichmentRow) gen.TransactionWithEnrichment {
	return mapTxFields(row.ID, row.AccountID, row.AccountName, row.PostedAt, row.AmountMinor, row.BalanceMinor,
		row.RawDescription, row.TxnType, row.CounterpartyName, row.CounterpartyBank, row.CounterpartyAccount,
		row.Ref, row.RowHash, row.EnrichmentKind, row.CategoryID, row.CategoryName, row.CategoryColor,
		row.PlatformID, row.PlatformName, row.MerchantID, row.MerchantName, row.IsManual, row.IsOneOff)
}

func mapGetTransactionWithEnrichment(row sqlc.GetTransactionWithEnrichmentRow) gen.TransactionWithEnrichment {
	return mapTxFields(row.ID, row.AccountID, row.AccountName, row.PostedAt, row.AmountMinor, row.BalanceMinor,
		row.RawDescription, row.TxnType, row.CounterpartyName, row.CounterpartyBank, row.CounterpartyAccount,
		row.Ref, row.RowHash, row.EnrichmentKind, row.CategoryID, row.CategoryName, row.CategoryColor,
		row.PlatformID, row.PlatformName, row.MerchantID, row.MerchantName, row.IsManual, row.IsOneOff)
}
